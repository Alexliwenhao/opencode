//go:build windows

package main

import (
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// AutomationWindow is the modal editor for one automation (新建自动化 /
// 编辑自动化), modelled on the Rune-style flat dialog used by settings.go.
type AutomationWindow struct {
	parent  uintptr
	hwnd    uintptr
	app     *App
	edits   []uintptr
	regions []hitRegion
	hoverID string
	status  string
	isNew   bool
	orig    Automation
	width   int
	height  int
	dib     *DIB
}

var (
	automationDialogRef  *AutomationWindow
	automationWndProcPtr = syscall.NewCallback(automationWndProc)
)

func (a *App) openAutomationDialog(idx int) {
	if a.hwnd == 0 {
		return
	}
	d := &AutomationWindow{parent: a.hwnd, app: a, width: 580, height: 548}
	if idx >= 0 && idx < len(a.automations) {
		d.orig = *a.automations[idx]
		d.isNew = false
	} else {
		d.orig = Automation{EveryMin: 60, Enabled: true}
		d.isNew = true
	}
	automationDialogRef = d
	registerClass("OpenCodeWin7Automation", automationWndProcPtr, loadCursor(idcArrow))
	posX := (getSystemMetrics(0) - d.width) / 2
	posY := (getSystemMetrics(1) - d.height) / 2
	if posY < 20 {
		posY = 20
	}
	title := "编辑自动化 - OpenCode for Windows 7"
	if d.isNew {
		title = "新建自动化 - OpenCode for Windows 7"
	}
	hwnd := createWindow("OpenCodeWin7Automation", title, wsOverlappedWindow, 0, a.hwnd, int32(posX), int32(posY), int32(d.width), int32(d.height), 0)
	if hwnd == 0 {
		automationDialogRef = nil
		return
	}
	d.hwnd = hwnd
	d.createEdits()
	enableWindow(a.hwnd, false)
	showWindow(hwnd, swShow)
	updateWindow(hwnd)
	if len(d.edits) > 0 {
		setFocus(d.edits[0])
	}

	var msg msgStruct
	for {
		r, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 || int32(r) == -1 {
			break
		}
		user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
		if automationDialogRef == nil {
			break
		}
	}
	if automationDialogRef == d {
		automationDialogRef = nil
	}
	enableWindow(a.hwnd, true)
	setForeground(a.hwnd)
	if a.panelOpen == "automations" {
		// keep the popover open so the list refreshes in place
		invalidate(a.hwnd)
	}
	a.postRefresh()
}

func (d *AutomationWindow) createEdits() {
	ew := d.width - 80
	mk := func(text string, x, y, w, h int, multiline bool) uintptr {
		style := uintptr(wsChild | wsVisible | wsTabStop | esAutoVScroll | esNoHideSel)
		if multiline {
			style = uintptr(wsChild | wsVisible | wsVScroll | esMultiline | esAutoVScroll | esWantReturn | esNoHideSel)
		}
		ed := createWindow("EDIT", "", style, 0, d.hwnd, int32(x), int32(y), int32(w), int32(h), uintptr(300+len(d.edits)))
		sendMessage(ed, wmSetFont, createUIFont(), 1)
		if !multiline {
			sendMessage(ed, 0x00D3, 1|2, uintptr(8|(8<<16))) // EM_SETMARGINS
			sendMessage(ed, 0x00C5, 512, 0)                  // EM_SETLIMITTEXT
		}
		setWindowText(ed, text)
		d.edits = append(d.edits, ed)
		return ed
	}
	mk(d.orig.Name, 36, 90, ew, 28, false)
	every := ""
	if d.orig.EveryMin > 0 {
		every = itoa(d.orig.EveryMin)
	} else if d.isNew {
		every = "60"
	}
	mk(every, 36, 160, 170, 28, false)
	mk(d.orig.DailyAt, 254, 160, 170, 28, false)
	mk(d.orig.Prompt, 36, 242, ew, 120, true)
}

func (d *AutomationWindow) values() (name, every, daily, prompt string) {
	if len(d.edits) < 4 {
		return "", "", "", ""
	}
	return strings.TrimSpace(getWindowText(d.edits[0])), strings.TrimSpace(getWindowText(d.edits[1])),
		strings.TrimSpace(getWindowText(d.edits[2])), strings.TrimSpace(getWindowText(d.edits[3]))
}

func (d *AutomationWindow) previewNext() string {
	_, every, daily, _ := d.values()
	au := Automation{}
	if daily != "" {
		if _, _, ok := parseDailyAt(daily); !ok {
			return "时间格式无效（应为 HH:MM，例如 09:30）"
		}
		au.DailyAt = daily
	} else {
		n := atoiSafe(every)
		if n < 1 {
			return "请填写间隔（≥1 分钟）或每日时间（HH:MM）"
		}
		au.EveryMin = n
	}
	return formatAutoTime(autoComputeNext(&au, time.Now()))
}

func (d *AutomationWindow) paint(hdc uintptr) {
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
	title := "编辑自动化"
	if d.isNew {
		title = "新建自动化"
	}
	g.text(font(uiFamily(), 19, 1), title, 32, 16, 220, 28, colInk, 0, false)
	g.text(font(uiFamily(), 12, 0), "按计划自动向会话发送提示词  ·  本地时间", 148, 23, w-180, 18, colMuted, 0, false)
	g.fillRect(0, 57, w, 1, colLineSoft)

	g.text(font(uiFamily(), 12, 1), "名称", 32, 68, 200, 18, colInk, 0, false)
	g.strokeRound(35.5, 89.5, w-71, 29, 6, colLine, 1)

	g.text(font(uiFamily(), 12, 1), "间隔（分钟）", 32, 138, 180, 18, colInk, 0, false)
	g.strokeRound(35.5, 159.5, 171, 29, 6, colLine, 1)
	g.text(font(uiFamily(), 12, 1), "或 每日时间（HH:MM）", 250, 138, 200, 18, colInk, 0, false)
	g.strokeRound(253.5, 159.5, 171, 29, 6, colLine, 1)
	g.text(font(uiFamily(), 10.8, 0), "填写每日时间时按天运行（如 09:30），否则按间隔分钟数循环运行", 36, 194, w-72, 16, colFaint, 0, true)

	g.text(font(uiFamily(), 12, 1), "提示词", 32, 220, 200, 18, colInk, 0, false)
	g.strokeRound(35.5, 241.5, w-71, 121, 6, colLine, 1)

	g.text(font(uiFamily(), 11.5, 0), "下次运行："+d.previewNext(), 36, 374, w-72, 17, colInkSoft, 0, true)

	btnY := h - 54
	if d.status != "" {
		g.fillEllipse(32, btnY-21, 7, 7, colRed)
		g.text(font(uiFamily(), 11.5, 0), d.status, 46, btnY-28, w-330, 18, colRed, 0, true)
	} else {
		g.text(font(uiFamily(), 11.5, 0), "到点时若正在生成回复，会自动顺延 1 分钟；运行结果保存在对应会话中。", 32, btnY-28, w-64, 18, colFaint, 0, true)
	}
	buttons := []struct {
		id, label string
		x         float32
		primary   bool
		danger    bool
	}{
		{"save", "保存", w - 32 - 108, true, false},
		{"cancel", "取消", w - 32 - 108 - 10 - 108, false, false},
	}
	if !d.isNew {
		buttons = append(buttons, struct {
			id, label string
			x         float32
			primary   bool
			danger    bool
		}{"delete", "删除自动化", 32, false, true})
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
		} else if b.danger {
			col = colRed
			if d.hoverID == b.id {
				bg = colLayer1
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
	d.dib.blit(hdc)
}

func (d *AutomationWindow) close() {
	hwnd := d.hwnd
	automationDialogRef = nil
	if hwnd != 0 {
		destroyWindow(hwnd)
	}
	if d.dib != nil {
		d.dib.free()
		d.dib = nil
	}
	d.hwnd = 0
}

func (d *AutomationWindow) save() {
	name, every, daily, prompt := d.values()
	fail := func(msg string) {
		d.status = msg
		invalidate(d.hwnd)
	}
	if name == "" {
		fail("请输入名称")
		return
	}
	if prompt == "" {
		fail("提示词不能为空")
		return
	}
	au := d.orig
	au.Name = name
	au.Prompt = prompt
	if len([]rune(au.Name)) > 40 {
		au.Name = string([]rune(au.Name)[:40])
	}
	if daily != "" {
		h, m, ok := parseDailyAt(daily)
		if !ok {
			fail("时间格式无效，请输入 HH:MM（例如 09:30）")
			return
		}
		au.DailyAt = itoa(h/10) + itoa(h%10) + ":" + itoa(m/10) + itoa(m%10)
		au.EveryMin = 0
	} else {
		n := atoiSafe(every)
		if n < 1 {
			fail("请填写间隔（≥1 分钟）或每日时间（HH:MM）")
			return
		}
		if n > 10080 {
			n = 10080
		}
		au.EveryMin = n
		au.DailyAt = ""
	}
	au.NextRun = autoComputeNext(&au, time.Now())
	if d.isNew {
		au.ID = nextID("auto")
		au.Enabled = true
		au.CreatedAt = time.Now().UnixMilli()
		au.LastRun, au.RunCount, au.LastNote = 0, 0, ""
		d.app.automations = append(d.app.automations, &au)
	} else {
		for i, existing := range d.app.automations {
			if existing.ID == au.ID {
				d.app.automations[i] = &au
				break
			}
		}
	}
	d.app.saveAutomations()
	d.close()
}

func (d *AutomationWindow) deleteOrig() {
	if d.isNew {
		d.close()
		return
	}
	d.app.deleteAutomation(d.orig.ID)
	d.close()
}

func automationWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	d := automationDialogRef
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
	case wmCommand:
		// Child EDIT notifications (EN_CHANGE/EN_UPDATE) repaint the dialog so
		// the "下次运行" preview follows the fields live.
		if d != nil && hwnd != 0 {
			invalidate(hwnd)
		}
		return 0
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
					case "save":
						d.save()
					case "cancel":
						d.close()
					case "delete":
						d.deleteOrig()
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
		if d != nil && d.hwnd == hwnd {
			d.close()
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
