//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

const (
	editControlID        = 101
	termEditControlID    = 102
	browserEditControlID = 103
	findEditControlID    = 104
	cmdToggleTerminal    = 40001
	cmdToggleFiles       = 40002
)

var (
	appRef             *App
	dialogRef          *SettingsWindow
	editOldProc        uintptr
	termEditOldProc    uintptr
	browserEditOldProc uintptr
	findEditOldProc    uintptr
	swallowEnter       bool

	mainWndProcPtr = syscall.NewCallback(mainWndProc)
	editWndProcPtr = syscall.NewCallback(editWindowProc)
)

func getSystemMetrics(idx int) int {
	r, _, _ := user32.NewProc("GetSystemMetrics").Call(uintptr(idx))
	return int(r)
}

func getStockObject(idx int) uintptr {
	r, _, _ := gdi32.NewProc("GetStockObject").Call(uintptr(idx))
	return r
}

func createUIFont() uintptr {
	face, _ := syscall.UTF16PtrFromString("Microsoft YaHei")
	h, _, _ := gdi32.NewProc("CreateFontW").Call(
		uintptr(0xFFFFFFED), // -19 logical height (about 15px at 96 DPI with internal leading)
		0, 0, 0,
		400, // FW_NORMAL
		0, 0, 0,
		1, // DEFAULT_CHARSET
		0, 0,
		5, // CLEARTYPE_QUALITY
		0,
		uintptr(unsafe.Pointer(face)),
	)
	return h
}

func makeColor(r, g, b uint32) uintptr {
	return uintptr(r | g<<8 | b<<16)
}

func colorRefOf(c uint32) uintptr {
	return makeColor((c>>16)&0xff, (c>>8)&0xff, c&0xff)
}

var (
	editBrush      uintptr
	editBrushColor uint32
)

// handleEditColors keeps native EDIT children (composer, settings fields) on the
// active Rune theme surface/text colours so dark mode reads correctly.
func handleEditColors(hdc uintptr) uintptr {
	gdi32.NewProc("SetBkMode").Call(hdc, transparent)
	bg := colSurface
	gdi32.NewProc("SetBkColor").Call(hdc, colorRefOf(bg))
	gdi32.NewProc("SetTextColor").Call(hdc, colorRefOf(colInk))
	if editBrush == 0 || editBrushColor != bg {
		if editBrush != 0 {
			gdi32.NewProc("DeleteObject").Call(editBrush)
		}
		h, _, _ := gdi32.NewProc("CreateSolidBrush").Call(colorRefOf(bg))
		editBrush = h
		editBrushColor = bg
	}
	if editBrush != 0 {
		return editBrush
	}
	return getStockObject(0) // WHITE_BRUSH fallback
}

func (a *App) paintToScreen(hdc uintptr) {
	if a.dib == nil {
		a.onResize()
	}
	if a.dib == nil {
		return
	}
	g := newGraphics(a.dib.hdc, true)
	if g == nil {
		return
	}
	a.paintAll(g)
	g.free()
	a.dib.blit(hdc)
}

// paintEditPlaceholder draws the Rune composer placeholder inside the empty,
// focused native EDIT control. (EM_SETCUEBANNER is ignored by multiline edits,
// so the text is rendered directly after the control paints itself.)
func paintEditPlaceholder(hwnd uintptr) {
	if getWindowText(hwnd) != "" {
		return
	}
	hdc, _, _ := user32.NewProc("GetDC").Call(hwnd)
	if hdc == 0 {
		return
	}
	defer user32.NewProc("ReleaseDC").Call(hwnd, hdc)
	text := composerPlaceholder
	height := uintptr(0xFFFFFFEC) // -20 logical height (composer)
	top := 5
	if appRef != nil && hwnd == appRef.termEditHwnd {
		text = "输入命令，Enter 执行"
		height = uintptr(0xFFFFFFEF) // -17 logical height (terminal input)
		top = 6
	}
	if appRef != nil && hwnd == appRef.browserEditHwnd {
		text = "输入网址或工作区文件路径，Enter 打开"
		height = uintptr(0xFFFFFFF0) // -16 logical height (address bar)
		top = 5
	}
	face, _ := syscall.UTF16PtrFromString("Microsoft YaHei")
	hf, _, _ := gdi32.NewProc("CreateFontW").Call(
		height,
		0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(face)),
	)
	old, _, _ := gdi32.NewProc("SelectObject").Call(hdc, hf)
	gdi32.NewProc("SetBkMode").Call(hdc, transparent)
	gdi32.NewProc("SetTextColor").Call(hdc, colorRefOf(colFaint)) // Rune text-weak of the active theme
	ptr, _ := syscall.UTF16PtrFromString(text)
	gdi32.NewProc("TextOutW").Call(hdc, 8, uintptr(top), uintptr(unsafe.Pointer(ptr)), uintptr(len([]rune(text))))
	gdi32.NewProc("SelectObject").Call(hdc, old)
	gdi32.NewProc("DeleteObject").Call(hf)
}

func editWindowProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	isTerm := appRef != nil && hwnd == appRef.termEditHwnd
	isBrowser := appRef != nil && hwnd == appRef.browserEditHwnd
	isFind := appRef != nil && hwnd == appRef.findEditHwnd
	oldProc := editOldProc
	if isTerm {
		oldProc = termEditOldProc
	} else if isBrowser {
		oldProc = browserEditOldProc
	} else if isFind {
		oldProc = findEditOldProc
	}
	if msg == wmPaint {
		r := callWindowProc(oldProc, hwnd, msg, wparam, lparam)
		if appRef != nil && (hwnd == appRef.editHwnd || isTerm || isBrowser) {
			paintEditPlaceholder(hwnd)
		}
		return r
	}
	switch msg {
	case wmKeyDown:
		shift := getKeyState(vkShift)&0x8000 != 0
		ctrl := getKeyState(vkControl)&0x8000 != 0
		if isTerm {
			switch wparam {
			case vkReturn:
				swallowEnter = true
				if appRef != nil {
					appRef.submitTermFromEdit()
				}
				return 0
			case vkUp:
				appRef.termHistoryPrev()
				return 0
			case vkDown:
				appRef.termHistoryNext()
				return 0
			case vkEscape:
				if appRef != nil {
					appRef.focusEdit()
				}
				return 0
			}
			if ctrl && appRef != nil {
				switch wparam {
				case 0xC0:
					appRef.toggleTerminal()
					return 0
				case 'N', 'O', 0xBC, 0xBE, 'F':
					appRef.onKey(int(wparam))
					return 0
				}
			}
			break
		}
		if isBrowser {
			switch wparam {
			case vkReturn:
				swallowEnter = true
				if appRef != nil {
					appRef.submitBrowserURL()
				}
				return 0
			case vkEscape:
				if appRef != nil {
					appRef.focusEdit()
				}
				return 0
			}
			if ctrl && appRef != nil {
				switch wparam {
				case 0xC0, 'N', 'O', 0xBC, 0xBE, 'F':
					appRef.onKey(int(wparam))
					return 0
				}
			}
			break
		}
		if isFind {
			// Upstream find bar keys: Enter steps forward, Shift+Enter steps
			// back, Esc closes the bar (back to the composer).
			switch wparam {
			case vkReturn:
				swallowEnter = true
				if appRef != nil {
					if shift {
						appRef.fileFindStep(-1)
					} else {
						appRef.fileFindStep(1)
					}
				}
				return 0
			case vkEscape:
				if appRef != nil {
					appRef.closeFileFind()
				}
				return 0
			case 0x72: // F3: next match (Shift+F3: previous)
				if appRef != nil && !ctrl {
					if shift {
						appRef.fileFindStep(-1)
					} else {
						appRef.fileFindStep(1)
					}
					return 0
				}
			}
			if ctrl && appRef != nil {
				switch wparam {
				case 'A': // Win7 single-line EDIT has no Ctrl+A: select the whole query
					sendMessage(hwnd, 0x00B1, 0, ^uintptr(0)) // EM_SETSEL(0, -1)
					return 0
				case 0xC0, 'N', 'O', 0xBC, 0xBE:
					appRef.onKey(int(wparam))
					return 0
				}
			}
			break
		}
		if wparam == vkReturn && !shift {
			swallowEnter = true
			if appRef != nil && !appRef.anyStreaming() {
				appRef.submitFromEdit()
			}
			return 0
		}
		swallowEnter = false
		if ctrl && appRef != nil {
			switch wparam {
			case 'N', 'O', 0xBC, 0xBE, 0xC0, 'F':
				appRef.onKey(int(wparam))
				return 0
			}
		}
		if wparam == vkEscape && appRef != nil {
			appRef.onKey(vkEscape)
			return 0
		}
	case wmChar:
		if wparam == '\r' && swallowEnter {
			swallowEnter = false
			return 0
		}
	case wmMouseWheel:
		if appRef != nil {
			delta := int(int16((wparam >> 16) & 0xffff))
			appRef.onWheel(delta)
		}
		return 0
	case wmSetFocus:
		if appRef != nil {
			if isTerm {
				appRef.termEditFocus = true
			} else if isBrowser {
				appRef.browserEditFocus = true
			} else if isFind {
				appRef.findEditFocus = true
			} else {
				appRef.editFocus = true
			}
			appRef.syncEditVisibility()
			invalidate(appRef.hwnd)
		}
	case wmKillFocus:
		if appRef != nil {
			if isTerm {
				appRef.termEditFocus = false
			} else if isBrowser {
				appRef.browserEditFocus = false
			} else if isFind {
				appRef.findEditFocus = false
			} else {
				appRef.editFocus = false
			}
			appRef.syncEditVisibility()
			invalidate(appRef.hwnd)
		}
	}
	r := callWindowProc(oldProc, hwnd, msg, wparam, lparam)
	// Text mutations must erase the whole client area, otherwise the
	// placeholder pixels painted by paintEditPlaceholder linger underneath the
	// first typed characters.
	switch msg {
	case wmSetText, wmChar, wmKeyDown, 0x0302, 0x0303, 0x0304: // WM_PASTE/CLEAR/UNDO
		user32.NewProc("InvalidateRect").Call(hwnd, 0, 1)
	}
	if appRef != nil {
		if isFind {
			switch msg {
			case wmSetText, wmChar, wmKeyDown, 0x0302, 0x0303, 0x0304:
				appRef.fileFindChanged()
			}
		}
		switch msg {
		case wmChar, wmKeyUp, 0x0302, 0x0303, 0x0304:
			invalidate(appRef.hwnd)
		}
	}
	return r
}

func mainWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := user32.NewProc("BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if appRef != nil {
			appRef.paintToScreen(hdc)
		}
		user32.NewProc("EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmEraseBkgnd:
		return 1
	case wmSize:
		if appRef != nil && hwnd == appRef.hwnd {
			appRef.onResize()
		}
		return 0
	case wmMouseMove:
		if appRef != nil {
			x, y := lowLevelMouse(lparam)
			appRef.onMouseMove(x, y)
		}
		return 0
	case wmLButtonDown, wmLButtonDblClk:
		if appRef != nil {
			x, y := lowLevelMouse(lparam)
			appRef.onMouseDown(x, y)
		}
		return 0
	case wmLButtonUp:
		if appRef != nil {
			x, y := lowLevelMouse(lparam)
			appRef.onMouseUp(x, y)
		}
		return 0
	case wmMouseWheel:
		if appRef != nil {
			delta := int(int16((wparam >> 16) & 0xffff))
			appRef.onWheel(delta)
		}
		return 0
	case wmTimer:
		if appRef != nil {
			appRef.onTimer()
		}
		return 0
	case wmKeyDown:
		if appRef != nil {
			appRef.onKey(int(wparam))
		}
		return 0
	case wmUserRefresh:
		if appRef != nil {
			appRef.onRefresh()
		}
		return 0
	case wmCtlColorEdit:
		return handleEditColors(wparam)
	case wmGetMinMaxInfo:
		if lparam != 0 {
			mmi := (*minMaxInfo)(unsafe.Pointer(lparam))
			mmi.minTrackSize = point{920, 620}
		}
		return 0
	case wmCommand:
		if appRef != nil && (wparam&0xFFFF) == cmdToggleTerminal {
			appRef.toggleTerminal()
			return 0
		}
		if appRef != nil && (wparam&0xFFFF) == cmdToggleFiles {
			appRef.toggleFiles()
			return 0
		}
	case wmClose:
		if appRef != nil {
			appRef.shutdown()
		}
		// allow the nested settings loop to unwind too
		user32.NewProc("DestroyWindow").Call(hwnd)
		return 0
	case wmDestroy:
		killTimer(hwnd, 1)
		user32.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	r, _, _ := user32.NewProc("DefWindowProcW").Call(hwnd, msg, wparam, lparam)
	return r
}

func runMain(cfg Config) int {
	setProcessDPIAware()
	gfxStart()
	applyDesktopTheme(cfg.Theme, cfg.DarkMode)
	app := newApp(cfg)
	appRef = app
	app.autoScroll = true

	registerClass("OpenCodeWin7Main", mainWndProcPtr, loadCursor(idcArrow))
	screenW, screenH := getSystemMetrics(0), getSystemMetrics(1)
	w, h := 1320, 860
	if w > screenW-40 {
		w = screenW - 40
	}
	if h > screenH-70 {
		h = screenH - 70
	}
	if w < 920 {
		w = 920
	}
	if h < 620 {
		h = 620
	}
	x := (screenW - w) / 2
	y := (screenH - h) / 2
	const wsClipChildren = 0x02000000
	hwnd := createWindow("OpenCodeWin7Main", "OpenCode for Windows 7", wsOverlappedWindow|wsClipChildren, 0, 0, int32(x), int32(y), int32(w), int32(h), 0)
	if hwnd == 0 {
		return 1
	}
	app.hwnd = hwnd

	editStyle := uintptr(wsChild | wsVisible | wsTabStop | esMultiline | esAutoVScroll | esWantReturn | esNoHideSel)
	app.editHwnd = createWindow("EDIT", "", editStyle, 0, hwnd, 0, 0, 10, 10, editControlID)
	if app.editHwnd != 0 {
		hf := createUIFont()
		sendMessage(app.editHwnd, wmSetFont, hf, 1)
		sendMessage(app.editHwnd, 0x00D3, 1|2, uintptr(8|(8<<16))) // EM_SETMARGINS
		sendMessage(app.editHwnd, 0x00C5, 100000, 0)               // EM_SETLIMITTEXT
		if cue, err := syscall.UTF16PtrFromString(composerPlaceholder); err == nil {
			sendMessage(app.editHwnd, 0x1501, 1, uintptr(unsafe.Pointer(cue))) // EM_SETCUEBANNER (focused placeholder)
		}
		editOldProc = setWindowLongPtr(app.editHwnd, -4, editWndProcPtr)
	}

	// Terminal pane command input (single-line EDIT, hidden until the terminal
	// split pane is opened).
	const esAutoHScroll = 0x0080
	termStyle := uintptr(wsChild | wsVisible | wsTabStop | esAutoHScroll)
	app.termEditHwnd = createWindow("EDIT", "", termStyle, 0, hwnd, 0, 0, 10, 10, termEditControlID)
	if app.termEditHwnd != 0 {
		hf := createUIFont()
		sendMessage(app.termEditHwnd, wmSetFont, hf, 1)
		sendMessage(app.termEditHwnd, 0x00D3, 1|2, uintptr(4|(6<<16))) // EM_SETMARGINS
		sendMessage(app.termEditHwnd, 0x00C5, 4096, 0)                 // EM_SETLIMITTEXT
		termEditOldProc = setWindowLongPtr(app.termEditHwnd, -4, editWndProcPtr)
		showWindow(app.termEditHwnd, 0)
	}

	// Browser pane address bar (single-line EDIT, hidden until the browser
	// pane is opened; the IE ActiveX control is created lazily on first open).
	app.browserEditHwnd = createWindow("EDIT", "", termStyle, 0, hwnd, 0, 0, 10, 10, browserEditControlID)
	if app.browserEditHwnd != 0 {
		hf := createUIFont()
		sendMessage(app.browserEditHwnd, wmSetFont, hf, 1)
		sendMessage(app.browserEditHwnd, 0x00D3, 1|2, uintptr(6|(6<<16))) // EM_SETMARGINS
		sendMessage(app.browserEditHwnd, 0x00C5, 4096, 0)                 // EM_SETLIMITTEXT
		browserEditOldProc = setWindowLongPtr(app.browserEditHwnd, -4, editWndProcPtr)
		showWindow(app.browserEditHwnd, 0)
	}

	// Files pane find bar field (single-line EDIT inside the floating find
	// bar, hidden until a file tab opens its find bar).
	app.findEditHwnd = createWindow("EDIT", "", termStyle, 0, hwnd, 0, 0, 10, 10, findEditControlID)
	if app.findEditHwnd != 0 {
		hf := createUIFont()
		sendMessage(app.findEditHwnd, wmSetFont, hf, 1)
		sendMessage(app.findEditHwnd, 0x00D3, 1|2, uintptr(4|(4<<16))) // EM_SETMARGINS
		sendMessage(app.findEditHwnd, 0x00C5, 512, 0)                  // EM_SETLIMITTEXT
		if cue, err := syscall.UTF16PtrFromString("查找"); err == nil {
			sendMessage(app.findEditHwnd, 0x1501, 1, uintptr(unsafe.Pointer(cue))) // EM_SETCUEBANNER
		}
		findEditOldProc = setWindowLongPtr(app.findEditHwnd, -4, editWndProcPtr)
		showWindow(app.findEditHwnd, 0)
	}

	if screenH <= 900 {
		showWindow(hwnd, swShowMaximized)
	} else {
		showWindow(hwnd, swShowNormal)
	}
	updateWindow(hwnd)
	setTimer(hwnd, 1, 50)
	app.syncEditVisibility()
	app.focusEdit()

	// Thread accelerator for Ctrl+` so the terminal/browser pane keeps
	// toggling even when keyboard focus sits inside the ActiveX page or
	// another child control.
	type accelEntry struct {
		fVirt uint8
		key   uint16
		cmd   uint16
	}
	ae := [2]accelEntry{
		{fVirt: 0x09, key: 0xC0, cmd: cmdToggleTerminal}, // FVIRTKEY(0x01)|FCONTROL(0x08), VK_OEM_3 (Ctrl+`)
		{fVirt: 0x09, key: 0x50, cmd: cmdToggleFiles},    // Ctrl+P: workspace files pane
	}
	accel, _, _ := user32.NewProc("CreateAcceleratorTableW").Call(uintptr(unsafe.Pointer(&ae[0])), 2)

	var msg msgStruct
	for {
		r, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if accel != 0 {
			if tr, _, _ := user32.NewProc("TranslateAcceleratorW").Call(hwnd, accel, uintptr(unsafe.Pointer(&msg))); tr != 0 {
				continue
			}
		}
		user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
	if accel != 0 {
		user32.NewProc("DestroyAcceleratorTable").Call(accel)
	}
	return 0
}
