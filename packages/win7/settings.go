//go:build windows

package main

import (
	"context"
	"fmt"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type fieldSpec struct {
	label     string
	hint      string
	value     string
	multiline bool
	password  bool
}

type SettingsWindow struct {
	parent    uintptr
	hwnd      uintptr
	app       *App
	edits     []uintptr
	regions   []hitRegion
	hoverID   string
	status    string
	statusOK  bool
	statusAt  time.Time
	testing   bool
	width     int
	height    int
	dib       *DIB
	dirty     int
	themeID   string
	dark      bool
	origTheme string
	origDark  bool
	saved     bool
}

var settingsWndProcPtr = syscall.NewCallback(settingsWndProc)

func (a *App) openSettings() {
	if a.hwnd == 0 {
		return
	}
	src := a.snapshotConfig()
	themeID := src.Theme
	if desktopThemeIndex(themeID) == 0 && themeID != desktopThemeDefs[0].ID {
		themeID = desktopThemeDefs[0].ID
	}
	d := &SettingsWindow{parent: a.hwnd, app: a, width: 680, height: 748,
		themeID: themeID, dark: src.DarkMode, origTheme: src.Theme, origDark: src.DarkMode}
	dialogRef = d
	registerClass("OpenCodeWin7Settings", settingsWndProcPtr, loadCursor(idcArrow))
	style := uintptr(wsOverlappedWindow &^ 0x00030000)        // no min/max boxes: WS_CAPTION|WS_SYSMENU|WS_VISIBLE...
	style = 0x00C00000 | 0x00080000 | 0x00040000 | 0x10000000 // WS_CAPTION|WS_SYSMENU|WS_THICKFRAME|WS_VISIBLE? simpler below
	style = wsOverlappedWindow
	px, py := clientToScreen(a.hwnd, 0, 0)
	_ = px
	_ = py
	// Center the dialog on the main window.
	mainW := getSystemMetrics(0)
	mainH := getSystemMetrics(1)
	ww := getSystemMetrics(0)
	_ = ww
	posX := (mainW - d.width) / 2
	posY := (mainH - d.height) / 2
	if posY < 20 {
		posY = 20
	}
	hwnd := createWindow("OpenCodeWin7Settings", "设置 - OpenCode for Windows 7", style, 0, a.hwnd, int32(posX), int32(posY), int32(d.width), int32(d.height), 0)
	if hwnd == 0 {
		dialogRef = nil
		return
	}
	d.hwnd = hwnd
	d.createEdits()
	enableWindow(a.hwnd, false)
	showWindow(hwnd, swShow)
	updateWindow(hwnd)

	var msg msgStruct
	for {
		r, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if int32(r) == -1 {
			break
		}
		user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
		if dialogRef == nil {
			break
		}
	}
	if dialogRef == d {
		dialogRef = nil
	}
	if !d.saved {
		// Cancelled / closed: restore the theme that was active before previewing.
		applyDesktopTheme(d.origTheme, d.origDark)
	}
	enableWindow(a.hwnd, true)
	setForeground(a.hwnd)
	invalidate(a.hwnd)
	if a.editHwnd != 0 {
		a.focusEdit()
	}
	a.postRefresh()
}

func (d *SettingsWindow) fields() []fieldSpec {
	c := d.app.snapshotConfig()
	return []fieldSpec{
		{label: "API 地址（OpenAI 兼容）", hint: "例如 http://192.168.31.3:8080/v1 或 https://api.openai.com/v1", value: c.BaseURL},
		{label: "API Key", hint: "sk-...（本地免鉴权服务可留空）", value: c.APIKey},
		{label: "模型名称", hint: "例如 deepseek-v4-flash / gpt-4o-mini", value: c.Model},
		{label: "HTTP 代理（可选）", hint: "例如 http://127.0.0.1:7890；留空则使用系统环境变量", value: c.Proxy},
		{label: "工作目录", hint: "模型可读写的工作区路径", value: c.Workspace},
		{label: "系统提示词", hint: "", value: c.SystemPrompt, multiline: true},
	}
}

func (d *SettingsWindow) createEdits() {
	specs := d.fields()
	top := float32(76)
	for i, sp := range specs {
		if i == 5 {
			// system prompt multiline
			eh := float32(86)
			h := createWindow("EDIT", "", uintptr(wsChild|wsVisible|wsVScroll|esMultiline|esAutoVScroll|esWantReturn|esNoHideSel), 0, d.hwnd, 32, int32(top), int32(d.width-64), int32(eh), uintptr(200+i))
			d.edits = append(d.edits, h)
			sendMessage(h, wmSetFont, createUIFont(), 1)
			setWindowText(h, sp.value)
			d.regions = append(d.regions, hitRegion{id: "field", arg: itoa(i), rect: rectF{float32(32), top, float32(d.width - 64), eh}})
			top += 28 + eh + 18
			continue
		}
		h := createWindow("EDIT", "", uintptr(wsChild|wsVisible|wsTabStop|esAutoVScroll|esNoHideSel), 0, d.hwnd, 32, int32(top), int32(d.width-64), 28, uintptr(200+i))
		if sp.password {
			// keep keys visible but read-only-ish is less convenient; left as normal text on purpose
		}
		d.edits = append(d.edits, h)
		sendMessage(h, wmSetFont, createUIFont(), 1)
		sendMessage(h, 0x00D3, 1|2, uintptr(8|(8<<16)))
		setWindowText(h, sp.value)
		top += 28 + 26 + 16
	}
}

func (d *SettingsWindow) paint(hdc uintptr) {
	if d.dib == nil {
		cw, ch := getClientRect(d.hwnd)
		d.width, d.height = cw, ch
		d.dib = newDIB(cw, ch)
	}
	g := newGraphics(d.dib.hdc, true)
	if g == nil {
		return
	}
	defer g.free()
	w, h := float32(d.width), float32(d.height)
	g.clear(colSurface)
	// header (Rune-style flat light settings sheet)
	g.fillRect(0, 57, w, 1, colLineSoft)
	g.text(font(uiFamily(), 19, 1), "设置", 32, 16, 100, 28, colInk, 0, false)
	g.text(font(uiFamily(), 12, 0), "配置模型、网络与工作区  ·  所有配置保存在本机  ·  Ctrl+, 打开", 96, 23, w-130, 18, colMuted, 0, false)

	specs := d.fields()
	// Input outlines (EDIT children are white like the sheet) + labels/hints.
	top := float32(76)
	for i, sp := range specs {
		g.text(font(uiFamily(), 12, 1), sp.label, 32, top-23, w-64, 18, colInk, 0, false)
		eh := float32(28)
		if i == 5 {
			eh = 86
		} else if sp.hint != "" {
			g.text(font(uiFamily(), 11, 0), sp.hint, 33, top+31, w-66, 15, colFaint, 0, true)
		}
		g.strokeRound(31.5, top-0.5, w-63, eh+1, 6, colLine, 1)
		if i == 5 {
			top += 28 + 86 + 18
		} else {
			top += 28 + 26 + 16
		}
	}
	// Appearance row: bundled themes.json picker + dark-mode toggle (live preview).
	rowY := float32(524)
	g.text(font(uiFamily(), 12, 1), "外观", 32, rowY+8, 52, 18, colInk, 0, false)
	idx := desktopThemeIndex(d.themeID)
	if idx < 0 || idx >= len(desktopThemeDefs) {
		idx = 0
	}
	def := desktopThemeDefs[idx]
	themeR := rectF{88, rowY, 326, 32}
	tbg := colLayer1
	if d.hoverID == "theme" {
		tbg = colLayer2
	}
	g.fillRound(themeR.x, themeR.y, themeR.w, themeR.h, 8, tbg)
	g.strokeRound(themeR.x+0.5, themeR.y+0.5, themeR.w-1, themeR.h-1, 8, colLine, 1)
	// small theme swatch dots (accent, surface, text)
	for i, sw := range []uint32{def.OverlayLight["background-bg-accent"], def.OverlayLight["surface-raised-stronger-non-alpha"], def.OverlayLight["text-strong"]} {
		if sw == 0 {
			switch i {
			case 0:
				sw = dtheme("background-bg-accent")
			case 1:
				sw = colSurface
			default:
				sw = colInk
			}
		}
		g.fillEllipse(themeR.x+12+float32(i)*11, themeR.y+11, 9, 9, sw)
		g.strokeEllipse(themeR.x+12+float32(i)*11, themeR.y+11, 9, 9, colLine, 1)
	}
	g.text(font(uiFamily(), 12, 0), def.Name+"  ("+def.ID+")", themeR.x+50, themeR.y+7, themeR.w-86, 18, colInk, 0, true)
	g.text(font(uiFamily(), 12, 1), itoa(idx+1)+"/"+itoa(len(desktopThemeDefs))+" ›", themeR.x+themeR.w-62, themeR.y+7, 54, 18, colMuted, 2, false)
	d.regions = append(d.regions, hitRegion{id: "theme", rect: themeR})

	darkR := rectF{426, rowY, 140, 32}
	dbg := colLayer1
	dcol := colInk
	if d.dark {
		dbg = colSubmit
		dcol = colSubmitText
	} else if d.hoverID == "dark" {
		dbg = colLayer2
	}
	g.fillRound(darkR.x, darkR.y, darkR.w, darkR.h, 8, dbg)
	if !d.dark {
		g.strokeRound(darkR.x+0.5, darkR.y+0.5, darkR.w-1, darkR.h-1, 8, colLine, 1)
	}
	// toggle track
	tx := darkR.x + 12
	g.fillRound(tx, darkR.y+9, 26, 14, 7, withAlpha(dcol, 60))
	knobX := tx + 2
	if d.dark {
		knobX = tx + 14
	}
	g.fillEllipse(knobX, darkR.y+11, 10, 10, dcol)
	g.text(font(uiFamily(), 12, 0), "深色模式", darkR.x+48, darkR.y+7, 80, 18, dcol, 0, false)
	d.regions = append(d.regions, hitRegion{id: "dark", rect: darkR})

	g.text(font(uiFamily(), 11, 0), "主题与浅色/深色取自上游 themes.json（共 "+itoa(len(desktopThemeDefs))+" 套），点击即可实时预览，保存后写入配置", 88, rowY+39, w-120, 16, colFaint, 0, true)

	// footer buttons
	btnY := h - 54
	// status text above buttons
	if d.testing {
		g.text(font(uiFamily(), 11.5, 0), "正在测试连接…", 32, btnY-28, 260, 18, colAmber, 0, false)
	} else if d.status != "" {
		col := colGreen
		if !d.statusOK {
			col = colRed
		}
		g.fillEllipse(32, btnY-21, 7, 7, col)
		g.text(font(uiFamily(), 11.5, 0), d.status, 46, btnY-28, w-360, 18, col, 0, true)
	} else {
		g.text(font(uiFamily(), 11.5, 0), "提示：Ctrl+, 可随时打开此窗口", 32, btnY-28, 300, 18, colFaint, 0, false)
	}
	buttons := []struct {
		id, label string
		x         float32
		primary   bool
		danger    bool
	}{
		{"test", "测试连接", 32, false, false},
		{"cancel", "取消", w - 32 - 108 - 10 - 108, false, false},
		{"save", "保存设置", w - 32 - 108, true, false},
	}
	for _, b := range buttons {
		r := rectF{b.x, btnY, 108, 36}
		bg := colSurface
		col := colInk
		if b.primary {
			bg = colSubmit
			col = colSubmitText
			if d.hoverID == b.id {
				bg = colSubmitHover
			}
		} else if d.hoverID == b.id {
			bg = colLayer1
		}
		g.fillRound(r.x, r.y, r.w, r.h, 8, bg)
		if !b.primary {
			g.strokeRound(r.x+0.5, r.y+0.5, r.w-1, r.h-1, 8, colLine, 1)
		}
		g.text(font(uiFamily(), 12.5, 1), b.label, r.x, r.y+8, r.w, 20, col, 1, false)
		d.regions = append(d.regions, hitRegion{id: b.id, rect: r})
	}
	// "x" close button is provided by the system title bar.
	a := d.app
	if a != nil {
		_ = a
	}
	d.dib.blit(hdc)
}

func (d *SettingsWindow) close() {
	hwnd := d.hwnd
	dialogRef = nil
	if hwnd != 0 {
		destroyWindow(hwnd)
	}
	if d.dib != nil {
		d.dib.free()
		d.dib = nil
	}
	d.hwnd = 0
}

func (d *SettingsWindow) save() {
	vals := make([]string, len(d.edits))
	for i, e := range d.edits {
		vals[i] = strings.TrimSpace(getWindowText(e))
	}
	cfg := Config{
		BaseURL:      vals[0],
		APIKey:       vals[1],
		Model:        vals[2],
		Proxy:        vals[3],
		Workspace:    vals[4],
		SystemPrompt: vals[5],
		Temperature:  d.app.snapshotConfig().Temperature,
		MaxTokens:    d.app.snapshotConfig().MaxTokens,
		AutoApprove:  d.app.snapshotConfig().AutoApprove,
		Theme:        d.themeID,
		DarkMode:     d.dark,
	}
	if cfg.Temperature <= 0 {
		cfg.Temperature = 0.3
	}
	fillConfigDefaults(&cfg)
	applyDesktopTheme(cfg.Theme, cfg.DarkMode)
	d.app.mu.Lock()
	d.app.cfg = cfg
	d.app.mu.Unlock()
	if err := SaveConfig(cfg); err != nil {
		d.status = "保存失败：" + err.Error()
		d.statusOK = false
		invalidate(d.hwnd)
		return
	}
	d.app.invalidateCache()
	d.saved = true
	d.close()
}

func (d *SettingsWindow) cycleTheme() {
	idx := desktopThemeIndex(d.themeID)
	idx = (idx + 1) % len(desktopThemeDefs)
	d.themeID = desktopThemeDefs[idx].ID
	applyDesktopTheme(d.themeID, d.dark)
	invalidate(d.hwnd)
	if d.app != nil && d.app.hwnd != 0 {
		invalidate(d.app.hwnd)
	}
}

func (d *SettingsWindow) toggleDark() {
	d.dark = !d.dark
	applyDesktopTheme(d.themeID, d.dark)
	invalidate(d.hwnd)
	if d.app != nil && d.app.hwnd != 0 {
		invalidate(d.app.hwnd)
	}
}

func (d *SettingsWindow) test() {
	if d.testing {
		return
	}
	vals := make([]string, len(d.edits))
	for i, e := range d.edits {
		vals[i] = strings.TrimSpace(getWindowText(e))
	}
	cfg := d.app.snapshotConfig()
	cfg.BaseURL = vals[0]
	cfg.APIKey = vals[1]
	cfg.Model = vals[2]
	cfg.Proxy = vals[3]
	cfg.Workspace = vals[4]
	fillConfigDefaults(&cfg)
	d.testing = true
	d.status = ""
	invalidate(d.hwnd)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		models, err := listModels(ctx, cfg)
		if err == nil && len(models) > 0 {
			// Check that the configured model exists when the server publishes a model list.
			found := false
			for _, m := range models {
				if m == cfg.Model {
					found = true
					break
				}
			}
			if !found && cfg.Model != "" {
				// Some gateways alias model names; probe a tiny chat request instead of failing hard.
				_, _, cerr := streamChat(ctx, cfg, []wireMessage{{Role: "user", Content: "ping"}}, false, streamHandlers{})
				if cerr == nil {
					err = nil
				} else {
					// If chat works but listing differs we do not get here; otherwise report the probe error.
					err = fmt.Errorf("模型 %s 不可用: %v", cfg.Model, cerr)
				}
			}
		}
		d.testing = false
		if err != nil {
			d.status = "连接失败：" + err.Error()
			d.statusOK = false
		} else {
			mm := cfg.Model
			if len(models) > 0 {
				mm = fmt.Sprintf("%s（服务端列出 %d 个模型）", cfg.Model, len(models))
			}
			d.status = "连接成功：" + mm
			d.statusOK = true
		}
		d.statusAt = time.Now()
		if dialogRef == d && d.hwnd != 0 {
			postMessage(d.hwnd, wmUserRefresh, 0, 0)
		}
	}()
}

func settingsWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	d := dialogRef
	switch msg {
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := user32.NewProc("BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if d != nil {
			d.paint(hdc)
		}
		user32.NewProc("EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmEraseBkgnd:
		return 1
	case wmCtlColorEdit:
		return handleEditColors(wparam)
	case wmMouseMove:
		if d != nil {
			x, y := lowLevelMouse(lparam)
			id := ""
			for i := len(d.regions) - 1; i >= 0; i-- {
				if d.regions[i].rect.contains(x, y) {
					id = d.regions[i].id
					break
				}
			}
			if id != d.hoverID {
				d.hoverID = id
				invalidate(hwnd)
			}
			if id != "" {
				setCursorHandle(loadCursor(idcHand))
			} else {
				setCursorHandle(loadCursor(idcArrow))
			}
		}
		return 0
	case wmLButtonDown:
		if d != nil {
			x, y := lowLevelMouse(lparam)
			for i := len(d.regions) - 1; i >= 0; i-- {
				if d.regions[i].rect.contains(x, y) {
					switch d.regions[i].id {
					case "test":
						d.test()
					case "save":
						d.save()
					case "cancel":
						d.close()
					case "theme":
						d.cycleTheme()
					case "dark":
						d.toggleDark()
					}
					break
				}
			}
		}
		return 0
	case wmUserRefresh:
		if hwnd != 0 {
			invalidate(hwnd)
		}
		return 0
	case wmKeyDown:
		if wparam == vkEscape && d != nil {
			d.close()
		}
		return 0
	case wmClose:
		if d != nil {
			if d.hwnd == hwnd {
				d.close()
			}
			return 0
		}
		user32.NewProc("DestroyWindow").Call(hwnd)
		return 0
	case wmDestroy:
		return 0
	}
	r, _, _ := user32.NewProc("DefWindowProcW").Call(hwnd, msg, wparam, lparam)
	return r
}

var _ = syscall.UTF16PtrFromString
