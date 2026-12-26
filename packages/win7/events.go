//go:build windows

package main

import (
	"os"
	"path/filepath"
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
	if a.findEditHwnd != 0 {
		if a.filesOpen && fileFindShown(a.activeFileTab()) {
			r := a.fileFindEditRect()
			moveWindow(a.findEditHwnd, int32(r.x), int32(r.y), int32(r.w), int32(r.h))
			showWindow(a.findEditHwnd, swShow)
		} else {
			showWindow(a.findEditHwnd, 0)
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
	if a.dragFileH {
		// Drag the CSV/TSV table's horizontal scrollbar thumb.
		if t := a.activeFileTab(); t != nil && t.IsTable {
			body := a.filesBodyRect()
			track, thumb, ok := a.tableHScrollGeometry(t, body)
			if ok && track.w > thumb.w {
				dx := float32(x - a.dragFileStartX)
				sx := a.dragFileStartScr + dx/(track.w-thumb.w)*t.ScrollXMax
				if sx < 0 {
					sx = 0
				}
				if sx > t.ScrollXMax {
					sx = t.ScrollXMax
				}
				t.ScrollX = sx
			}
		}
		invalidate(a.hwnd)
		setCursorHandle(loadCursor(idcArrow))
		return
	}
	if a.filesOpen && a.splitRect().contains(x, y) {
		// The table's horizontal scrollbar strip wins over cell regions.
		if onTrack, _ := a.tableHScrollHit(x, y); onTrack {
			a.setHover("", "")
			setCursorHandle(loadCursor(idcHand))
			return
		}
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
			"toggle_browser", "browser_close", "browser_back", "browser_forward", "browser_reload", "browser_home",
			"term_tab", "term_tab_close", "term_new_tab",
			"toggle_automations", "toggle_extensions", "auto_new", "auto_toggle", "auto_run", "auto_edit", "auto_delete",
			"ext_skill", "ext_plugin", "ext_lsp", "ext_refresh",
			"toggle_files", "files_close", "file_tab", "file_tab_close", "file_row",
			"file_toggle_render", "file_toggle_wrap", "file_copy", "ws_open_file", "ws_browse",
			"ws_chip", "ws_change", "ws_recent", "ws_new_session",
			"file_copy_path", "file_open_browser", "file_find", "file_find_prev", "file_find_next", "file_find_close",
			"file_tcell_copy":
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
	if a.filesOpen && a.splitRect().contains(x, y) {
		if onTrack, onThumb := a.tableHScrollHit(x, y); onTrack {
			if t := a.activeFileTab(); t != nil && t.IsTable {
				body := a.filesBodyRect()
				_, thumb, ok := a.tableHScrollGeometry(t, body)
				if ok {
					if onThumb {
						a.dragFileH = true
						a.dragFileStartX = x
						a.dragFileStartScr = t.ScrollX
						user32.NewProc("SetCapture").Call(a.hwnd)
					} else {
						if float32(x) < thumb.x {
							t.ScrollX -= body.w * 0.8
						} else {
							t.ScrollX += body.w * 0.8
						}
						if t.ScrollX < 0 {
							t.ScrollX = 0
						}
						if t.ScrollX > t.ScrollXMax {
							t.ScrollX = t.ScrollXMax
						}
					}
					invalidate(a.hwnd)
				}
			}
			return
		}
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
		inside := r.id == "panel_bg" || r.id == "session" || r.id == "delete_session" || r.id == "new_chat" ||
			r.id == "auto_new" || r.id == "auto_toggle" || r.id == "auto_run" || r.id == "auto_edit" || r.id == "auto_delete" ||
			r.id == "ext_skill" || r.id == "ext_plugin" || r.id == "ext_refresh" || r.id == "ws_open_file" || r.id == "ws_browse" ||
			r.id == "ws_change" || r.id == "ws_recent" || r.id == "ws_new_session"
		toggle := r.id == "toggle_sessions" || r.id == "toggle_panel" || r.id == "quick_open" ||
			r.id == "toggle_automations" || r.id == "toggle_extensions"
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
	case "term_tab":
		if idx := atoiSafe(r.arg); idx >= 0 {
			a.switchTermTab(idx)
		}
	case "term_tab_close":
		if idx := atoiSafe(r.arg); idx >= 0 {
			a.closeTermTab(idx)
		}
	case "term_new_tab":
		a.addTermTab()
	case "toggle_automations":
		if a.panelOpen == "automations" {
			a.panelOpen = ""
		} else {
			a.panelOpen = "automations"
		}
		invalidate(a.hwnd)
	case "toggle_extensions":
		if a.panelOpen == "extensions" {
			a.panelOpen = ""
		} else {
			a.panelOpen = "extensions"
			a.refreshExtensions()
		}
		invalidate(a.hwnd)
	case "auto_new":
		a.openAutomationDialog(-1)
	case "auto_toggle":
		a.toggleAutomation(r.arg)
	case "auto_run":
		a.runAutomationNow(r.arg)
	case "auto_edit":
		a.openAutomationDialog(a.automationIndex(r.arg))
	case "auto_delete":
		a.deleteAutomation(r.arg)
	case "ext_skill":
		a.panelOpen = ""
		a.focusEdit()
		if a.editHwnd != 0 {
			setWindowText(a.editHwnd, "请使用 "+r.arg+" 技能：")
			// Put the caret after the prefix so typed text appends naturally.
			n := sendMessage(a.editHwnd, wmGetTextLength, 0, 0)
			sendMessage(a.editHwnd, 0x00B1, n, n) // EM_SETSEL
		}
		a.showToast("已填入技能提示：" + r.arg)
	case "ext_refresh":
		a.refreshExtensions()
		invalidate(a.hwnd)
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
	case "toggle_files":
		a.toggleFiles()
	case "files_close":
		a.closeFiles()
	case "file_tab":
		a.switchFileTab(r.arg)
	case "file_tab_close":
		a.closeFileTab(r.arg)
	case "file_row":
		if a.isWorkspaceDir(r.arg) {
			a.toggleFileDir(r.arg)
		} else {
			a.openFileInPane(r.arg)
		}
	case "file_toggle_render":
		if t := a.fileTabByPath(r.arg); t != nil {
			t.Rendered = !t.Rendered
			// Rendered Markdown previews close the find bar; CSV/TSV tables keep
			// it open and switch between cell matches and source-line matches.
			if t.Rendered && !t.IsTable {
				t.FindOpen = false
			}
			t.Scroll = 0
			t.ScrollX = 0
			t.FindCalcOK = false
			t.TableFindOK = false
			if t.FindOpen {
				t.FindJump = true
			}
			a.syncEditVisibility()
			invalidate(a.hwnd)
		}
	case "file_toggle_wrap":
		if t := a.fileTabByPath(r.arg); t != nil {
			t.Wrap = !t.Wrap
			t.Scroll = 0
			if t.FindOpen {
				t.FindJump = true
			}
			invalidate(a.hwnd)
		}
	case "file_copy":
		if t := a.fileTabByPath(r.arg); t != nil {
			if setClipboard(t.Content) {
				a.showToast("已复制文件内容")
			} else {
				a.showToast("复制失败")
			}
		}
	case "file_copy_path":
		if t := a.fileTabByPath(r.arg); t != nil {
			if setClipboard(t.Path) {
				a.showToast("已复制路径")
			} else {
				a.showToast("复制失败")
			}
		}
	case "file_open_browser":
		if t := a.fileTabByPath(r.arg); t != nil {
			a.openFileInBrowser(t)
		}
	case "file_find":
		a.toggleFileFind()
	case "file_find_prev":
		a.fileFindStep(-1)
		if a.findEditHwnd != 0 {
			setFocus(a.findEditHwnd)
		}
	case "file_find_next":
		a.fileFindStep(1)
		if a.findEditHwnd != 0 {
			setFocus(a.findEditHwnd)
		}
	case "file_find_close":
		a.closeFileFind()
	case "file_tcell_copy":
		if t := a.activeFileTab(); t != nil && t.IsTable && t.Table != nil && t.Rendered {
			rc := strings.SplitN(r.arg, ",", 2)
			if len(rc) == 2 {
				row, col := atoiSafe(rc[0]), atoiSafe(rc[1])
				if row >= 0 && col >= 0 {
					if setClipboard(t.Table.cell(row, col)) {
						a.showToast("已复制单元格")
					} else {
						a.showToast("无法复制此单元格")
					}
				}
			}
		}
	case "ws_open_file":
		a.panelOpen = ""
		if a.isWorkspaceDir(r.arg) {
			a.ensureFileMaps()
			a.fileTreeExpanded[normalizeRelPath(r.arg)] = true
			a.openFilesTree()
		} else {
			a.openFileInPane(r.arg)
		}
	case "ws_browse":
		a.panelOpen = ""
		a.openFilesTree()
	case "ws_chip":
		// The workspace chip in the session card header toggles the workspace panel.
		if a.panelOpen == "workspace" {
			a.panelOpen = ""
		} else {
			a.panelOpen = "workspace"
		}
		invalidate(a.hwnd)
	case "ws_change":
		a.pickWorkspace()
	case "ws_recent":
		a.panelOpen = ""
		a.switchWorkspace(r.arg)
	case "ws_new_session":
		a.panelOpen = ""
		a.newSession()
		a.showToast("已在工作区 " + wsLabel(a.activeWorkspace()) + " 新建会话")
		a.focusEdit()
	default:
		setFocus(a.hwnd)
	}
}

// isWorkspaceDir reports whether rel (workspace-relative) is an existing folder.
func (a *App) isWorkspaceDir(rel string) bool {
	ws := a.activeWorkspace()
	full, err := safeJoin(ws, filepath.FromSlash(normalizeRelPath(rel)))
	if err != nil {
		return false
	}
	info, err := os.Stat(full)
	return err == nil && info.IsDir()
}

func (a *App) onMouseUp(x, y int) {
	if a.dragSplit {
		a.dragSplit = false
		user32.NewProc("ReleaseCapture").Call()
		invalidate(a.hwnd)
		return
	}
	if a.dragFileH {
		a.dragFileH = false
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
	if a.filesOpen && a.splitRect().contains(a.mouseX, a.mouseY) {
		if t := a.activeFileTab(); t != nil {
			if t.IsTable && t.Rendered && t.ScrollXMax > 0 && getKeyState(vkShift)&0x8000 != 0 {
				// Shift+wheel scrolls the decoded table horizontally.
				t.ScrollX -= steps * 54
				if t.ScrollX < 0 {
					t.ScrollX = 0
				}
				if t.ScrollX > t.ScrollXMax {
					t.ScrollX = t.ScrollXMax
				}
			} else {
				t.Scroll -= steps * 54
				if t.Scroll < 0 {
					t.Scroll = 0
				}
				if t.Scroll > t.ScrollMax {
					t.Scroll = t.ScrollMax
				}
			}
		} else {
			a.fileTreeScroll -= steps * 54
			if a.fileTreeScroll < 0 {
				a.fileTreeScroll = 0
			}
			if a.fileTreeScroll > a.fileTreeScrollMax {
				a.fileTreeScroll = a.fileTreeScrollMax
			}
		}
		invalidate(a.hwnd)
		return
	}
	if t := a.activeTerm(); a.termOpen && t != nil && (a.splitRect().contains(a.mouseX, a.mouseY) || a.termEditFocus) {
		t.scroll -= steps * 54
		if t.scroll < 0 {
			t.scroll = 0
		}
		if t.scroll > t.scrollMax {
			t.scroll = t.scrollMax
		}
		t.follow = t.scroll >= t.scrollMax-2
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
	// A modal shell dialog (the folder picker) runs its own message loop, so
	// the hover caches can be stale when the app gains focus again.
	if a.asyncTick&1 == 0 && getAsyncKeyState(vkMenu)&0x8000 == 0 && getAsyncKeyState(vkShift)&0x8000 == 0 {
		a.hoverID, a.hoverArg = "", ""
	}
	a.syncEditVisibility()
	invalidate(a.hwnd)
}

func (a *App) onTimer() {
	a.animTick++
	a.spinTick++
	a.asyncTick++ // refresh cache lands on alternate ticks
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
	a.automationTick++
	if a.automationTick%20 == 0 {
		a.tickAutomations()
	}
	if a.filesOpen {
		a.watchTick++
		if a.watchTick%20 == 0 { // once per second at the 50 ms timer
			a.watchFiles()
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
	if ctrl && vk == 'F' { // Ctrl+F opens the in-file find bar in the files pane
		a.toggleFileFind()
		return
	}
	if vk == 0x72 { // F3: step to the next / previous find match
		if a.filesOpen {
			if t := a.activeFileTab(); t != nil && t.FindOpen {
				if getKeyState(vkShift)&0x8000 != 0 {
					a.fileFindStep(-1)
				} else {
					a.fileFindStep(1)
				}
				return
			}
		}
	}
	if vk == vkEscape {
		if a.filesOpen {
			if t := a.activeFileTab(); t != nil && t.FindOpen {
				a.closeFileFind()
				return
			}
		}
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
