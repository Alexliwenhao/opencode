//go:build windows

package main

import (
	"strings"
	"time"
)

// editText returns the current composer text, falling back to the snapshot
// field when the app is rendered off-screen.
func (a *App) editText() string {
	if a.hwnd != 0 && a.editHwnd != 0 {
		return getWindowText(a.editHwnd)
	}
	return a.snapshotInput
}

func (a *App) syncEditVisibility() {
	if a.editHwnd == 0 || a.hwnd == 0 {
		return
	}
	r := a.editRect()
	sx, sy := clientToScreen(a.hwnd, int32(r.x), int32(r.y))
	_ = sx
	_ = sy
	moveWindow(a.editHwnd, int32(r.x), int32(r.y), int32(r.w), int32(r.h))
	empty := strings.TrimSpace(getWindowText(a.editHwnd)) == ""
	if empty && !a.editFocus {
		showWindow(a.editHwnd, 0) // SW_HIDE
	} else {
		showWindow(a.editHwnd, swShow)
	}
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
		case "composer":
			setCursorHandle(loadCursor(idcIBeam))
		case "new_chat", "session", "delete_session", "settings", "model", "suggestion", "send", "stop", "reasoning":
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
	track := rectF{chatR.x + chatR.w - 16, chatR.y + 10, 14, chatR.h - 20}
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
		setFocus(a.hwnd)
		return
	}
	switch r.id {
	case "composer":
		a.focusEdit()
	case "new_chat":
		a.newSession()
		a.focusEdit()
	case "session":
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
	default:
		setFocus(a.hwnd)
	}
}

func (a *App) onMouseUp(x, y int) {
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
	if vk == vkEscape {
		if a.anyStreaming() {
			a.stopStream()
		}
		return
	}
}

var _ = strings.TrimSpace
