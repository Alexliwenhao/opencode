//go:build windows

package main

import (
	"strings"
	"time"
)

// showToast announces a short Rune-style toast at the bottom of the session card.
func (a *App) showToast(msg string) {
	a.toast = msg
	a.toastUntil = time.Now().Add(1800 * time.Millisecond)
	invalidate(a.hwnd)
}

// editText returns the current composer text, falling back to the snapshot
// field when the app is rendered off-screen.
func (a *App) editText() string {
	if a.hwnd != 0 && a.editHwnd != 0 {
		return getWindowText(a.editHwnd)
	}
	return a.snapshotInput
}

func (a *App) syncEditVisibility() {
	if a.hwnd == 0 {
		return
	}
	if a.editHwnd != 0 {
		r := a.editRect()
		moveWindow(a.editHwnd, int32(r.x), int32(r.y), int32(r.w), int32(r.h))
		empty := strings.TrimSpace(getWindowText(a.editHwnd)) == ""
		if empty && !a.editFocus {
			showWindow(a.editHwnd, 0) // SW_HIDE
		} else {
			showWindow(a.editHwnd, swShow)
		}
	}
	if a.termEditHwnd != 0 {
		if a.termOpen {
			r := a.termInputRect()
			moveWindow(a.termEditHwnd, int32(r.x), int32(r.y), int32(r.w), int32(r.h))
			showWindow(a.termEditHwnd, swShow)
		} else {
			showWindow(a.termEditHwnd, 0)
		}
	}
	if a.browserEditHwnd != 0 {
		if a.browserOpen {
			r := a.browserInputRect()
			moveWindow(a.browserEditHwnd, int32(r.x), int32(r.y), int32(r.w), int32(r.h))
			showWindow(a.browserEditHwnd, swShow)
		} else {
			showWindow(a.browserEditHwnd, 0)
		}
	}
	a.placeBrowserWindow()
}

func (a *App) focusEdit() {
	if a.editHwnd == 0 {
		return
	}
	a.editFocus = true
	showWindow(a.editHwnd, swShow)
	setFocus(a.editHwnd)
	invalidate(a.hwnd)
}

func (a *App) submitFromEdit() {
	sessID := a.activeSessionID()
	if a.isStreamingFor(sessID) {
		a.stopStream()
		return
	}
	text := strings.TrimSpace(a.editText())
	if text == "" || a.anyStreaming() {
		return
	}
	if a.editHwnd != 0 {
		setWindowText(a.editHwnd, "")
	} else {
		a.snapshotInput = ""
	}
	a.editFocus = true
	a.syncEditVisibility()
	a.sendPrompt(text)
	a.focusEdit()
	invalidate(a.hwnd)
}

func (a *App) sendSuggestion(i int) {
	if i < 0 || i >= len(suggestPrompts) {
		return
	}
	if a.anyStreaming() {
		return
	}
	a.sendPrompt(suggestPrompts[i])
	a.focusEdit()
}

func (a *App) onResize() {
	w, h := getClientRect(a.hwnd)
	a.width, a.height = w, h
	if w <= 0 || h <= 0 {
		return
	}
	if a.dib == nil || a.dib.width != w || a.dib.height != h {
		if a.dib != nil {
			a.dib.free()
		}
		a.dib = newDIB(w, h)
	}
	a.syncEditVisibility()
}

func (a *App) setHover(id, arg string) {
	if a.hoverID == id && a.hoverArg == arg {
		return
	}
	a.hoverID, a.hoverArg = id, arg
	invalidate(a.hwnd)
}

func setCursorHandle(h uintptr) {
	user32.NewProc("SetCursor").Call(h)
}

func (a *App) onMouseMove(x, y int) {
	a.mouseX, a.mouseY = x, y
	if a.dragSplit {
		w := a.dragStartSplitW + float32(a.dragStartX-x)
		if m := a.maxSplitW(); w > m {
			w = m
		}
		if w < termMinSplitW {
			w = termMinSplitW
		}
		a.splitW = w
		a.syncEditVisibility()
		setCursorHandle(loadCursor(idcSizeWE))
		invalidate(a.hwnd)
		return
	}
	if a.dragScroll {
		chatR := a.chatRect()
		trackH := chatR.h - 20
		if trackH < 10 {
			trackH = 10
		}
		dy := float32(a.dragStartY-y) / trackH * a.scrollMax
		a.scrollY = a.dragStartScr + dy
		if a.scrollY < 0 {
			a.scrollY = 0
		}
		if a.scrollY > a.scrollMax {
			a.scrollY = a.scrollMax
		}
		a.autoScroll = a.scrollY >= a.scrollMax-2
		invalidate(a.hwnd)
		setCursorHandle(loadCursor(idcArrow))
		return
	}
	r, ok := a.hitTest(x, y)
	if ok {
		a.setHover(r.id, r.arg)
		switch r.id {
		case "composer", "term", "browser_edit":
			setCursorHandle(loadCursor(idcIBeam))
		case "split_drag":
			setCursorHandle(loadCursor(idcSizeWE))
		case "new_chat", "session", "delete_session", "settings", "model", "suggestion", "send", "stop", "reasoning",
			"toggle_sessions", "toggle_panel", "quick_open", "copy_code", "toggle_terminal", "term_close",
			"toggle_browser", "browser_close", "browser_back", "browser_forward", "browser_reload", "browser_home":
			setCursorHandle(loadCursor(idcHand))
		default:
			setCursorHandle(loadCursor(idcArrow))
		}
	} else {
		a.setHover("", "")
		setCursorHandle(loadCursor(idcArrow))
	}
}

func (a *App) scrollbarHit(x, y int) (onTrack bool, onThumb bool) {
	if a.scrollMax <= 0 {
		return false, false
	}
	chatR := a.chatRect()
	track := rectF{chatR.x + chatR.w - 20, chatR.y + 10, 14, chatR.h - 20}
	if !track.contains(x, y) {
		return false, false
	}
	thumbH := chatR.h * chatR.h / a.contentH
	if thumbH < 38 {
		thumbH = 38
	}
	trackH := chatR.h - 20
	if thumbH > trackH {
		thumbH = trackH
	}
	thumbY := track.y
	if a.scrollMax > 0 {
		thumbY = track.y + (a.scrollY/a.scrollMax)*(trackH-thumbH)
	}
	return true, float32(y) >= thumbY && float32(y) <= thumbY+thumbH
}

func (a *App) onMouseDown(x, y int) {
	a.mouseX, a.mouseY = x, y
	if a.paneOpen() && a.splitHandleRect().contains(x, y) {
		a.dragSplit = true
		a.dragStartX = x
		a.dragStartSplitW = a.curSplitW()
		user32.NewProc("SetCapture").Call(a.hwnd)
		setCursorHandle(loadCursor(idcSizeWE))
		return
	}
	setFocus(a.hwnd)
	onTrack, onThumb := a.scrollbarHit(x, y)
	if onTrack {
		chatR := a.chatRect()
		if onThumb {
			a.dragScroll = true
			a.dragStartY = y
			a.dragStartScr = a.scrollY
			user32.NewProc("SetCapture").Call(a.hwnd)
		} else {
			if y < int(chatR.y+chatR.h/2) {
				a.scrollY -= chatR.h * 0.82
			} else {
				a.scrollY += chatR.h * 0.82
			}
			if a.scrollY < 0 {
				a.scrollY = 0
			}
			if a.scrollY > a.scrollMax {
				a.scrollY = a.scrollMax
			}
			a.autoScroll = a.scrollY >= a.scrollMax-2
		}
		invalidate(a.hwnd)
		return
	}
	r, ok := a.hitTest(x, y)
	if !ok {
		if a.panelOpen != "" {
			a.panelOpen = ""
			invalidate(a.hwnd)
		}
		setFocus(a.hwnd)
		return
	}
	// Any click outside an open popover dismisses it (Rune-style overlay panels).
	if a.panelOpen != "" {
		inside := r.id == "panel_bg" || r.id == "session" || r.id == "delete_session" || r.id == "new_chat"
		toggle := r.id == "toggle_sessions" || r.id == "toggle_panel" || r.id == "quick_open"
		if !inside && !toggle {
			a.panelOpen = ""
			invalidate(a.hwnd)
		}
	}
	switch r.id {
	case "composer":
		a.focusEdit()
	case "toggle_sessions", "quick_open":
		if a.panelOpen == "sessions" {
			a.panelOpen = ""
		} else {
			a.panelOpen = "sessions"
		}
		invalidate(a.hwnd)
	case "toggle_panel":
		if a.panelOpen == "workspace" {
			a.panelOpen = ""
		} else {
			a.panelOpen = "workspace"
		}
		invalidate(a.hwnd)
	case "panel_bg":
		// click on popover background: keep it open
	case "new_chat":
		a.panelOpen = ""
		a.newSession()
		a.focusEdit()
	case "session":
		a.panelOpen = ""
		a.selectSession(r.arg)
	case "delete_session":
		a.deleteSession(r.arg)
	case "settings", "model":
		a.openSettings()
	case "send":
		a.submitFromEdit()
	case "stop":
		a.stopStream()
	case "suggestion":
		a.panelOpen = ""
		idx := 0
		for i := range suggestPrompts {
			if itoa(i) == r.arg {
				idx = i
			}
		}
		a.sendSuggestion(idx)
	case "reasoning":
		a.reasoningOpen[r.arg] = !a.reasoningOpen[r.arg]
		invalidate(a.hwnd)
	case "copy_code":
		if setClipboard(r.arg) {
			a.showToast("已复制代码")
		} else {
			a.showToast("复制失败")
		}
	case "toggle_terminal":
		a.toggleTerminal()
	case "term_close":
		a.closeTerminal()
	case "term":
		a.focusTermEdit()
	case "toggle_browser":
		a.toggleBrowser()
	case "browser_close":
		a.closeBrowser()
	case "browser_edit":
		a.focusBrowserEdit()
	case "browser_back":
		a.browserGoBack()
	case "browser_forward":
		a.browserGoForward()
	case "browser_reload":
		a.browserReload()
	case "browser_home":
		a.browserHome()
	default:
		setFocus(a.hwnd)
	}
}

func (a *App) onMouseUp(x, y int) {
	if a.dragSplit {
		a.dragSplit = false
		user32.NewProc("ReleaseCapture").Call()
		invalidate(a.hwnd)
		return
	}
	if a.dragScroll {
		a.dragScroll = false
		user32.NewProc("ReleaseCapture").Call()
		invalidate(a.hwnd)
	}
}

func (a *App) onWheel(delta int) {
	if delta == 0 {
		return
	}
	steps := float32(delta) / 120.0
	if a.termOpen && (a.splitRect().contains(a.mouseX, a.mouseY) || a.termEditFocus) {
		a.termScroll -= steps * 54
		if a.termScroll < 0 {
			a.termScroll = 0
		}
		if a.termScroll > a.termScrollMax {
			a.termScroll = a.termScrollMax
		}
		a.termFollow = a.termScroll >= a.termScrollMax-2
		invalidate(a.hwnd)
		return
	}
	a.scrollY -= steps * 72
	if a.scrollY < 0 {
		a.scrollY = 0
	}
	if a.scrollY > a.scrollMax {
		a.scrollY = a.scrollMax
	}
	a.autoScroll = a.scrollY >= a.scrollMax-2
	invalidate(a.hwnd)
}

func (a *App) onRefresh() {
	if a.anyStreaming() && a.autoScroll {
		a.scrollY = a.scrollMax
	}
	a.syncEditVisibility()
	invalidate(a.hwnd)
}

func (a *App) onTimer() {
	a.animTick++
	a.spinTick++
	a.blinkOn = (a.animTick/5)%2 == 0
	streaming := a.anyStreaming()
	if streaming {
		if a.autoScroll {
			a.scrollY = a.scrollMax
		}
		if a.animTick%2 == 0 {
			invalidate(a.hwnd)
		}
	}
	if a.browserOpen && a.browserHwnd != 0 {
		a.browserPoll++
		if a.browserPoll%10 == 0 {
			a.syncBrowserLocation()
		}
	}
	if a.toast != "" && time.Now().After(a.toastUntil) {
		a.toast = ""
		invalidate(a.hwnd)
	}
}

func (a *App) onKey(vk int) {
	ctrl := getKeyState(vkControl)&0x8000 != 0
	if ctrl && vk == 'N' {
		a.newSession()
		a.focusEdit()
		return
	}
	if ctrl && vk == 'O' {
		a.openSettings()
		return
	}
	if ctrl && (vk == 0xBC || vk == 0xBE) { // OEM_COMMA or OEM_PERIOD
		a.openSettings()
		return
	}
	if ctrl && vk == 0xC0 { // Ctrl+` toggles the terminal split pane
		a.toggleTerminal()
		return
	}
	if vk == vkEscape {
		if a.panelOpen != "" {
			a.panelOpen = ""
			invalidate(a.hwnd)
			return
		}
		if a.anyStreaming() {
			a.stopStream()
		}
		return
	}
}

var _ = strings.TrimSpace
