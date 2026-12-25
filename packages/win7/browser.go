//go:build windows

package main

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// The browser pane is a right-hand split pane (mutually exclusive with the
// terminal pane) that hosts Windows' built-in WebBrowser control
// (Shell.Explorer.2, the Internet Explorer / MSHTML engine) inside an AtlAxWin
// container created from atl.dll. Windows 7 ships both ATL and IE, so this
// gives the Win7 client a real embedded browser and local HTML preview without
// shipping Chromium/WebView2. A native EDIT in the toolbar acts as the address
// bar; the browser has back/forward/reload/home buttons and follows the active
// Rune theme for all surrounding chrome.

var (
	atlDLL     = syscall.NewLazyDLL("atl.dll")
	oleaut32   = syscall.NewLazyDLL("oleaut32.dll")
	ole32      = syscall.NewLazyDLL("ole32.dll")
	procAxInit = atlDLL.NewProc("AtlAxWinInit")
	procAxGet  = atlDLL.NewProc("AtlAxGetControl")
	procAlloc  = oleaut32.NewProc("SysAllocString")
	procFree   = oleaut32.NewProc("SysFreeString")
	procStrLen = oleaut32.NewProc("SysStringLen")
	procCoInit = ole32.NewProc("CoInitializeEx")
)

// comGUID mirrors the 16-byte Windows GUID layout.
type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// IID_IWebBrowser2 {D30C1661-CDAF-11D0-8A3E-00C04FC9E26E}
var iidIWebBrowser2 = comGUID{0xD30C1661, 0xCDAF, 0x11D0, [8]byte{0x8A, 0x3E, 0x00, 0xC0, 0x4F, 0xC9, 0xE2, 0x6E}}

// comCall invokes vtable method index on a COM interface pointer using the
// Windows x64 calling convention (this pointer first, then args).
func comCall(obj uintptr, index int, args ...uintptr) uintptr {
	if obj == 0 {
		return 0x80004003 // E_POINTER
	}
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(index)*unsafe.Sizeof(uintptr(0))))
	callArgs := make([]uintptr, 0, len(args)+1)
	callArgs = append(callArgs, obj)
	callArgs = append(callArgs, args...)
	r, _, _ := syscall.SyscallN(fn, callArgs...)
	return r
}

// --- geometry -----------------------------------------------------------------

func (a *App) paneOpen() bool { return a.termOpen || a.browserOpen || a.filesOpen }

func (a *App) browserBarRect() rectF {
	r := a.splitRect()
	return rectF{r.x + 1, r.y + 47, r.w - 2, 38}
}

// browserInputRect is where the native address-bar EDIT child sits.
func (a *App) browserInputRect() rectF {
	bar := a.browserBarRect()
	x := bar.x + 10 + 4*28 + 2
	return rectF{x, bar.y + 6, bar.x + bar.w - 10 - x, 26}
}

// browserViewRect is the page area below the header and toolbar, filled by the
// AtlAxWin/Shell.Explorer.2 child window on screen.
func (a *App) browserViewRect() rectF {
	r := a.splitRect()
	top := r.y + 86
	bottom := r.y + r.h - 1
	return rectF{r.x + 1, top, r.w - 2, bottom - top}
}

// --- URL handling -------------------------------------------------------------

func escapeFileURL(p string) string {
	u := "file:///" + filepath.ToSlash(p)
	u = strings.ReplaceAll(u, "%", "%25")
	u = strings.ReplaceAll(u, " ", "%20")
	u = strings.ReplaceAll(u, "#", "%23")
	u = strings.ReplaceAll(u, "?", "%3F")
	return u
}

func dirFileURL(dir string) string {
	u := escapeFileURL(filepath.Clean(dir))
	if !strings.HasSuffix(u, "/") {
		u += "/"
	}
	return u
}

func (a *App) browserHomeURL() string {
	return dirFileURL(absWorkspace(a.cfg.Workspace))
}

// normalizeBrowserURL turns what the user typed in the address bar into a URL
// IE can open: http/https/file/about URLs pass through, anything else is a
// filesystem path (absolute, or relative to the workspace) rendered as a
// file:// URL. Directories get a trailing slash so IE lists their contents.
func normalizeBrowserURL(raw, ws string) string {
	s := strings.TrimSpace(raw)
	lower := strings.ToLower(s)
	if s == "" {
		return dirFileURL(absWorkspace(ws))
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "file://") || strings.HasPrefix(lower, "about:") {
		return s
	}
	if strings.HasPrefix(lower, "www.") {
		return "http://" + s
	}
	path := s
	isAbs := len(path) >= 2 && path[1] == ':' &&
		((path[0] >= 'a' && path[0] <= 'z') || (path[0] >= 'A' && path[0] <= 'Z'))
	if !isAbs {
		path = filepath.Join(absWorkspace(ws), path)
	}
	path = filepath.Clean(path)
	u := escapeFileURL(path)
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		u = dirFileURL(path)
	}
	return u
}

func (a *App) browserEditText() string {
	if a.browserEditHwnd != 0 {
		return getWindowText(a.browserEditHwnd)
	}
	return a.snapshotBrowserInput
}

func (a *App) focusBrowserEdit() {
	if a.browserEditHwnd == 0 {
		return
	}
	showWindow(a.browserEditHwnd, swShow)
	setFocus(a.browserEditHwnd)
	invalidate(a.hwnd)
}

// --- control lifecycle --------------------------------------------------------

var browserEmulationSet bool

// ieMajorVersion returns the installed Internet Explorer major version from the
// registry (0 when it cannot be determined).
func ieMajorVersion() int {
	for _, v := range []string{"svcVersion", "Version"} {
		c := exec.Command("reg.exe", "query", `HKLM\SOFTWARE\Microsoft\Internet Explorer`, "/v", v)
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		out, err := c.Output()
		if err != nil {
			continue
		}
		for _, field := range strings.Fields(string(out)) {
			if i := strings.IndexByte(field, '.'); i > 0 {
				if n, err := strconv.Atoi(field[:i]); err == nil && n >= 6 && n <= 11 {
					return n
				}
			}
		}
	}
	return 0
}

// enableBrowserEmulation opts this executable into the newest installed
// Internet Explorer document mode for the hosted WebBrowser control (without
// it the control emulates IE7). It writes the standard per-user
// FEATURE_BROWSER_EMULATION value under HKCU before the control is created.
func enableBrowserEmulation() {
	if browserEmulationSet {
		return
	}
	browserEmulationSet = true
	mode := "8888"
	switch major := ieMajorVersion(); {
	case major >= 11:
		mode = "11001"
	case major == 10:
		mode = "10001"
	case major == 9:
		mode = "9999"
	case major >= 8:
		mode = "8888"
	}
	key := `HKCU\Software\Microsoft\Internet Explorer\Main\FeatureControl\FEATURE_BROWSER_EMULATION`
	seen := map[string]bool{}
	for _, name := range []string{filepath.Base(os.Args[0]), "opencode-win7.exe"} {
		if name == "" || name == "." || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		c := exec.Command("reg.exe", "add", key, "/v", name, "/t", "REG_DWORD", "/d", mode, "/f")
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_ = c.Run()
	}
}

func (a *App) ensureBrowser() bool {
	if a.browserInitFailed || a.hwnd == 0 {
		return false
	}
	if a.browserHwnd != 0 && a.browserWB != 0 {
		return true
	}
	enableBrowserEmulation()
	if err := procAxInit.Find(); err != nil {
		a.browserInitFailed = true
		a.browserErr = "缺少 ATL 组件（atl.dll）"
		return false
	}
	if err := procAxGet.Find(); err != nil {
		a.browserInitFailed = true
		a.browserErr = "ATL 缺少 AtlAxGetControl"
		return false
	}
	_ = procAlloc.Find()
	_ = procFree.Find()
	_ = procStrLen.Find()
	if procCoInit.Find() == nil {
		// COINIT_APARTMENTTHREADED: the WebBrowser control is an STA object.
		procCoInit.Call(0, 2)
	}
	procAxInit.Call()
	r := a.browserViewRect()
	hwnd := createWindow("AtlAxWin", "Shell.Explorer.2", wsChild|wsVisible, 0, a.hwnd,
		int32(r.x), int32(r.y), int32(r.w), int32(r.h), 0)
	if hwnd == 0 {
		a.browserInitFailed = true
		a.browserErr = "无法创建浏览器控件"
		return false
	}
	var unk uintptr
	if hr, _, _ := procAxGet.Call(hwnd, uintptr(unsafe.Pointer(&unk))); hr != 0 || unk == 0 {
		destroyWindow(hwnd)
		a.browserInitFailed = true
		a.browserErr = "浏览器控件初始化失败"
		return false
	}
	var wb uintptr
	hr := comCall(unk, 0, uintptr(unsafe.Pointer(&iidIWebBrowser2)), uintptr(unsafe.Pointer(&wb)))
	comCall(unk, 2) // Release the IUnknown returned by AtlAxGetControl.
	if hr != 0 || wb == 0 {
		destroyWindow(hwnd)
		a.browserInitFailed = true
		a.browserErr = "系统不支持 IWebBrowser2 接口"
		return false
	}
	a.browserHwnd = hwnd
	a.browserWB = wb
	a.browserShown = true
	a.browserPlacedRect = r
	// put_Silent(TRUE) suppresses script-error / security dialogs.
	comCall(wb, 60, 0xFFFF)
	// put_Visible(TRUE)
	comCall(wb, 41, 0xFFFF)
	a.browserErr = ""
	return true
}

// placeBrowserWindow moves/shows or hides the hosted control to match the pane.
// It is called from syncEditVisibility (resize, split drag, open/close).
func (a *App) placeBrowserWindow() {
	if a.browserHwnd == 0 {
		return
	}
	if !a.browserOpen {
		if a.browserShown {
			showWindow(a.browserHwnd, 0)
			a.browserShown = false
		}
		return
	}
	r := a.browserViewRect()
	if !a.browserShown || r != a.browserPlacedRect {
		moveWindow(a.browserHwnd, int32(r.x), int32(r.y), int32(r.w), int32(r.h))
		if !a.browserShown {
			showWindow(a.browserHwnd, swShow)
			a.browserShown = true
		}
		a.browserPlacedRect = r
	}
}

func (a *App) browserNavigateURL(target string) {
	if a.browserWB == 0 {
		return
	}
	u, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return
	}
	bstr, _, _ := procAlloc.Call(uintptr(unsafe.Pointer(u)))
	if bstr == 0 {
		return
	}
	comCall(a.browserWB, 11, bstr, 0, 0, 0, 0) // Navigate(BSTR, Flags, TargetFrame, PostData, Headers)
	procFree.Call(bstr)
}

func (a *App) navigateBrowser(raw string) {
	target := normalizeBrowserURL(raw, a.cfg.Workspace)
	a.browserURL = target
	a.snapshotBrowserInput = target
	if a.browserEditHwnd != 0 {
		setWindowText(a.browserEditHwnd, target)
	}
	if a.hwnd == 0 {
		return
	}
	if !a.ensureBrowser() {
		invalidate(a.hwnd)
		return
	}
	a.browserBusy = true
	a.browserNavigateURL(target)
	a.placeBrowserWindow()
	invalidate(a.hwnd)
}

func (a *App) browserLocation() string {
	if a.browserWB == 0 {
		return ""
	}
	var bstr uintptr
	if hr := comCall(a.browserWB, 30, uintptr(unsafe.Pointer(&bstr))); hr != 0 || bstr == 0 {
		return ""
	}
	defer procFree.Call(bstr)
	n, _, _ := procStrLen.Call(bstr)
	if n == 0 {
		return ""
	}
	buf := unsafe.Slice((*uint16)(unsafe.Pointer(bstr)), int(n))
	return syscall.UTF16ToString(buf)
}

func (a *App) browserBusyState() bool {
	if a.browserWB == 0 {
		return false
	}
	var b uint32
	if hr := comCall(a.browserWB, 31, uintptr(unsafe.Pointer(&b))); hr != 0 {
		return false
	}
	return b&0xFFFF != 0
}

// syncBrowserLocation polls get_LocationURL / get_Busy so the address bar and
// header reflect navigations triggered inside the page (link clicks etc.).
func (a *App) syncBrowserLocation() {
	if a.browserWB == 0 {
		return
	}
	busy := a.browserBusyState()
	changed := false
	if busy != a.browserBusy {
		a.browserBusy = busy
		changed = true
	}
	loc := a.browserLocation()
	if !busy && loc != "" && loc != "about:blank" && loc != a.browserURL {
		a.browserURL = loc
		a.snapshotBrowserInput = loc
		if !a.browserEditFocus && a.browserEditHwnd != 0 {
			setWindowText(a.browserEditHwnd, loc)
		}
		changed = true
	}
	if changed {
		invalidate(a.hwnd)
	}
}

func (a *App) toggleBrowser() {
	if a.browserOpen {
		a.closeBrowser()
		return
	}
	a.termOpen = false
	a.filesOpen = false
	a.browserOpen = true
	a.panelOpen = ""
	if a.splitW < 420 {
		a.splitW = 460
	}
	a.syncEditVisibility()
	if strings.TrimSpace(a.browserURL) == "" {
		a.navigateBrowser("")
	} else {
		a.navigateBrowser(a.browserURL)
	}
	a.syncEditVisibility()
	a.focusBrowserEdit()
	invalidate(a.hwnd)
}

func (a *App) closeBrowser() {
	if !a.browserOpen {
		return
	}
	a.browserOpen = false
	a.syncEditVisibility()
	a.focusEdit()
	invalidate(a.hwnd)
}

func (a *App) submitBrowserURL() {
	raw := strings.TrimSpace(a.browserEditText())
	if raw == "" {
		a.navigateBrowser("")
	} else {
		a.navigateBrowser(raw)
	}
	if a.browserEditHwnd != 0 {
		setFocus(a.browserEditHwnd)
		// Put the caret at the end of the normalized URL (not a full selection).
		n := sendMessage(a.browserEditHwnd, wmGetTextLength, 0, 0)
		sendMessage(a.browserEditHwnd, 0x00B1, n, n) // EM_SETSEL
	}
	invalidate(a.hwnd)
}

func (a *App) browserGoBack() {
	comCall(a.browserWB, 7) // GoBack
}

func (a *App) browserGoForward() {
	comCall(a.browserWB, 8) // GoForward
}

func (a *App) browserReload() {
	comCall(a.browserWB, 12) // Refresh
}

func (a *App) browserHome() {
	a.navigateBrowser("")
	a.focusBrowserEdit()
}

// --- painting -----------------------------------------------------------------

func (a *App) paintBrowser(g *Graphics) {
	if !a.browserOpen {
		return
	}
	r := a.splitRect()
	g.fillRound(r.x, r.y+2, r.w, r.h, 12, 0x12000000)
	g.fillRound(r.x, r.y, r.w, r.h, 12, colSurface)
	g.strokeRound(r.x+0.5, r.y+0.5, r.w-1, r.h-1, 12, colLine, 1)

	// Header: globe badge, title, busy/error indicator, close button.
	bx, by := r.x+16, r.y+12
	g.fillRound(bx, by, 22, 22, 5, colInk)
	gx, gy := bx+11, by+11
	g.strokeEllipse(gx-5.5, gy-5.5, 11, 11, colBgBase, 1.25)
	g.strokeEllipse(gx-2.4, gy-5.5, 4.8, 11, colBgBase, 1.0)
	g.line(gx-5.5, gy, gx+5.5, gy, colBgBase, 1.0)
	g.text(font(uiFamily(), 15, 1), "浏览器", r.x+46, r.y+11, 56, 24, colInk, 0, false)
	if a.browserErr != "" {
		g.text(font(uiFamily(), 11, 0), a.browserErr, r.x+102, r.y+15, r.w-102-56, 18, colErrorBorder, 0, true)
	} else if a.browserBusy {
		g.fillEllipse(r.x+102, r.y+19, 7, 7, colYellowIcon)
		g.text(font(uiFamily(), 11, 0), "加载中…", r.x+113, r.y+15, 72, 18, colMuted, 0, false)
	}

	closeR := rectF{r.x + r.w - 14 - 26, r.y + 10, 26, 26}
	if a.hoverID == "browser_close" {
		g.fillRound(closeR.x, closeR.y, closeR.w, closeR.h, 6, colHover)
	}
	xc := colIconMuted
	if a.hoverID == "browser_close" {
		xc = colInk
	}
	g.line(closeR.x+9, closeR.y+9, closeR.x+17, closeR.y+17, xc, 1.5)
	g.line(closeR.x+17, closeR.y+9, closeR.x+9, closeR.y+17, xc, 1.5)
	a.addRegion("browser_close", "", closeR)
	g.fillRect(r.x+1, r.y+46, r.w-2, 1, colLineSoft)

	// Toolbar: back / forward / reload / workspace home.
	bar := a.browserBarRect()
	drawTool := func(id string, i int, draw func(cx, cy float32, col uint32)) {
		br := rectF{bar.x + 10 + float32(i)*28, bar.y + 6, 26, 26}
		if a.hoverID == id {
			g.fillRound(br.x, br.y, br.w, br.h, 6, colLayer2)
		}
		col := colIconMuted
		if a.hoverID == id {
			col = colInk
		}
		draw(br.x+13, br.y+13, col)
		a.addRegion(id, "", br)
	}
	drawTool("browser_back", 0, func(cx, cy float32, col uint32) {
		g.line(cx-4, cy-4.5, cx-8.5, cy, col, 1.6)
		g.line(cx-8.5, cy, cx-4, cy+4.5, col, 1.6)
		g.line(cx-8, cy, cx+7, cy, col, 1.6)
	})
	drawTool("browser_forward", 1, func(cx, cy float32, col uint32) {
		g.line(cx+4, cy-4.5, cx+8.5, cy, col, 1.6)
		g.line(cx+8.5, cy, cx+4, cy+4.5, col, 1.6)
		g.line(cx+8, cy, cx-7, cy, col, 1.6)
	})
	drawTool("browser_reload", 2, func(cx, cy float32, col uint32) {
		g.arc(cx, cy, 5.6, -30, 300, col, 1.5)
		tipX, tipY := cx, cy-5.6
		g.line(tipX, tipY, tipX-4.4, tipY-3.2, col, 1.5)
		g.line(tipX, tipY, tipX-4.4, tipY+3.2, col, 1.5)
	})
	drawTool("browser_home", 3, func(cx, cy float32, col uint32) {
		g.line(cx-6.5, cy-0.5, cx, cy-6.5, col, 1.5)
		g.line(cx, cy-6.5, cx+6.5, cy-0.5, col, 1.5)
		g.line(cx-4.5, cy-1, cx-4.5, cy+6, col, 1.5)
		g.line(cx-4.5, cy+6, cx+4.5, cy+6, col, 1.5)
		g.line(cx+4.5, cy+6, cx+4.5, cy-1, col, 1.5)
	})

	// Address bar frame (the native EDIT child sits inside).
	editR := a.browserInputRect()
	box := rectF{editR.x - 3, editR.y - 1, editR.w + 6, editR.h + 2}
	bd := colLine
	if a.browserEditFocus {
		bd = colBorderStrong
	}
	g.fillRound(box.x, box.y, box.w, box.h, 7, colSurface)
	g.strokeRound(box.x+0.5, box.y+0.5, box.w-1, box.h-1, 7, bd, 1)
	if a.hwnd == 0 {
		// Off-screen snapshot: no native EDIT child exists, draw its text.
		txt := a.browserEditText()
		if strings.TrimSpace(txt) == "" {
			g.text(font(uiFamily(), 12.2, 0), "输入网址或工作区文件路径，Enter 打开", editR.x+4, editR.y+4, editR.w-8, 18, colFaint, 0, true)
		} else {
			g.text(font(uiFamily(), 12.2, 0), txt, editR.x+4, editR.y+4, editR.w-8, 18, colInk, 0, true)
		}
	}
	a.addRegion("browser_edit", "", box)
	g.fillRect(r.x+1, r.y+85, r.w-2, 1, colLineSoft)

	// Page area.
	view := a.browserViewRect()
	a.addRegion("browser", "", view)
	if a.browserErr != "" {
		ef := font(uiFamily(), 12.5, 0)
		g.text(ef, a.browserErr, view.x+18, view.y+18, view.w-36, 20, colErrorBorder, 0, true)
		g.text(font(uiFamily(), 11.5, 0), "请确认系统已安装 Internet Explorer 8 或更高版本后重试。", view.x+18, view.y+42, view.w-36, 18, colMuted, 0, true)
	} else if a.hwnd == 0 {
		a.paintBrowserPreview(g, view)
	} else {
		g.fillRect(view.x, view.y, view.w, view.h, colSurface)
	}

	// Draggable split divider grip between the card and the pane.
	card := a.mainCardRect()
	hx := card.x + card.w + termGap/2 - 1
	hy := card.y + card.h/2 - 24
	gcol := withAlpha(colIconFaint, 130)
	if a.dragSplit || a.hoverID == "split_drag" {
		gcol = colIconMuted
	}
	g.fillRound(hx, hy, 2, 48, 1, gcol)
	a.addRegion("split_drag", "", a.splitHandleRect())
}

// paintBrowserPreview renders a deterministic mock preview page for off-screen
// snapshots (-snapshot-view browser), since the IE ActiveX control only exists
// on a real window.
func (a *App) paintBrowserPreview(g *Graphics, view rectF) {
	if view.w < 80 || view.h < 80 {
		return
	}
	clip := g.save()
	g.clipRect(view.x, view.y, view.w, view.h)
	g.fillRect(view.x, view.y, view.w, view.h, colLayer1)

	x := view.x + 20
	w := view.w - 40
	if w < 140 {
		w = 140
	}
	y := view.y + 18

	name := "本地预览"
	if a.browserURL != "" {
		if i := strings.LastIndexAny(a.browserURL, "/\\"); i >= 0 && i+1 < len(a.browserURL) {
			name = a.browserURL[i+1:]
			if dec, err := url.PathUnescape(name); err == nil {
				name = dec
			}
		}
	}
	chipText := "本地 HTML 预览 · " + name
	cf := font(uiFamily(), 11, 0)
	cw, _ := g.measure(cf, chipText)
	if cw > w-28 {
		cw = w - 28
	}
	g.fillRound(x, y, cw+22, 24, 12, colSurface)
	g.strokeRound(x+0.5, y+0.5, cw+21, 23, 12, colLine, 1)
	g.fillEllipse(x+9, y+9, 6, 6, colGreen)
	g.text(cf, chipText, x+20, y+4, cw+6, 16, colMuted, 0, true)
	y += 38

	g.text(font(uiFamily(), 21, 1), "OpenCode for Windows 7", x, y, w, 30, colInk, 0, true)
	y += 38

	lead := "这是嵌入式浏览器窗格渲染的本地 HTML 预览。输入网址或工作区文件路径后按 Enter 打开，可用工具栏后退、前进、刷新或回到工作区目录。"
	lines := wrapSpans(g, []inlineSpan{{text: lead, style: styleNormal}}, w, bodySpec)
	for _, ln := range lines {
		if y+bodySpec.lineH > view.y+view.h-30 {
			break
		}
		drawLineSpans(g, ln, x, y, bodySpec, colInkSoft, bodySpec.lineH)
		y += bodySpec.lineH
	}
	y += 10

	codeLines := []string{"<h1>Hello, Windows 7!</h1>", "<p>本地文件 · 历史记录 · 主题感知</p>"}
	codeH := float32(len(codeLines))*20 + 18
	if y+codeH < view.y+view.h-70 {
		g.fillRound(x, y, w, codeH, 8, colSurface)
		g.strokeRound(x+0.5, y+0.5, w-1, codeH-1, 8, colLine, 1)
		mono := font("CommitMono", 11.4, 0)
		cy := y + 9
		for _, cl := range codeLines {
			g.text(mono, cl, x+12, cy, w-24, 18, colInkSoft, 0, true)
			cy += 20
		}
		y += codeH + 14
	}

	items := []string{"支持 file:// 本地文件与 http/https 网页", "后退 / 前进 / 刷新 / 回到工作区", "可拖动分隔条调整宽度，跟随 47 套主题与深色模式"}
	for _, it := range items {
		if y+20 > view.y+view.h-8 {
			break
		}
		g.fillEllipse(x+2, y+7, 6, 6, colAccent)
		g.text(font(uiFamily(), 12.5, 0), it, x+16, y, w-16, 20, colInkSoft, 0, true)
		y += 24
	}
	g.restore(clip)
}
