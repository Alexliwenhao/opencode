//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Automations are scheduled prompts (upstream Rune desktop's "自动化" screen):
// each automation has a name, a prompt, a schedule (every N minutes or daily at
// HH:MM) and the session it sends the prompt to. A once-per-second tick on the
// UI thread fires due automations by running the normal agent loop in the
// automation's session. Automations persist in %APPDATA%\OpenCodeWin7\automations.json.

type Automation struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Prompt    string `json:"prompt"`
	EveryMin  int    `json:"everyMin,omitempty"` // interval schedule when DailyAt is empty
	DailyAt   string `json:"dailyAt,omitempty"`  // "HH:MM" local time
	Enabled   bool   `json:"enabled"`
	SessionID string `json:"sessionId,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	LastRun   int64  `json:"lastRun,omitempty"`
	NextRun   int64  `json:"nextRun,omitempty"`
	RunCount  int    `json:"runCount,omitempty"`
	LastNote  string `json:"lastNote,omitempty"`
}

type automationStore struct {
	Automations []*Automation `json:"automations"`
}

func automationsPath() string { return filepath.Join(dataDir(), "automations.json") }

func (a *App) loadAutomations() {
	raw, err := os.ReadFile(automationsPath())
	if err != nil {
		return
	}
	var st automationStore
	if json.Unmarshal(bytesTrimBOM(raw), &st) != nil {
		return
	}
	out := make([]*Automation, 0, len(st.Automations))
	for _, au := range st.Automations {
		if au == nil || strings.TrimSpace(au.Name) == "" {
			continue
		}
		out = append(out, au)
	}
	a.automations = out
}

func (a *App) saveAutomations() {
	raw, err := json.MarshalIndent(automationStore{Automations: a.automations}, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(automationsPath(), raw)
}

func (a *App) findAutomation(id string) *Automation {
	for _, au := range a.automations {
		if au.ID == id {
			return au
		}
	}
	return nil
}

// automationIndex maps an automation ID back to its row index for the editor
// dialog (-1 when the ID is unknown).
func (a *App) automationIndex(id string) int {
	for i, au := range a.automations {
		if au.ID == id {
			return i
		}
	}
	return -1
}

// parseDailyAt parses "HH:MM" (24h clock) into hour and minute.
func parseDailyAt(s string) (int, int, bool) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, 0, false
	}
	h, m := atoiSafe(strings.TrimSpace(parts[0])), atoiSafe(strings.TrimSpace(parts[1]))
	if h < 0 || h > 23 || m < 0 || m > 59 || len(strings.TrimSpace(parts[1])) == 0 || len(strings.TrimSpace(parts[1])) > 2 {
		return 0, 0, false
	}
	return h, m, true
}

func autoScheduleLabel(au *Automation) string {
	if au.DailyAt != "" {
		return "每天 " + au.DailyAt
	}
	if au.EveryMin > 0 {
		return "每 " + itoa(au.EveryMin) + " 分钟"
	}
	return "未设置计划"
}

// autoComputeNext returns the next fire time (Unix ms, local timezone) strictly
// after from for the automation's schedule.
func autoComputeNext(au *Automation, from time.Time) int64 {
	if au.DailyAt != "" {
		if h, m, ok := parseDailyAt(au.DailyAt); ok {
			t := time.Date(from.Year(), from.Month(), from.Day(), h, m, 0, 0, from.Location())
			if !t.After(from) {
				t = t.AddDate(0, 0, 1)
			}
			return t.UnixMilli()
		}
	}
	n := au.EveryMin
	if n < 1 {
		n = 60
	}
	if n > 10080 {
		n = 10080
	}
	return from.Add(time.Duration(n) * time.Minute).UnixMilli()
}

func formatAutoTime(ms int64) string {
	if ms <= 0 {
		return "—"
	}
	return time.UnixMilli(ms).Format("2006-01-02 15:04")
}

// tickAutomations is called once per second from onTimer; due automations run
// on the UI thread so they can reuse the normal prompt path.
func (a *App) tickAutomations() {
	if len(a.automations) == 0 {
		return
	}
	now := time.Now()
	changed := false
	for _, au := range a.automations {
		if !au.Enabled || au.NextRun == 0 {
			continue
		}
		if now.UnixMilli() < au.NextRun {
			continue
		}
		a.fireAutomation(au, false)
		changed = true
	}
	if changed {
		a.saveAutomations()
		if a.panelOpen == "automations" {
			invalidate(a.hwnd)
		}
	}
}

// fireAutomation runs an automation now (manual=true from the panel's "运行"
// button) or because its schedule is due. It switches to the automation's
// session (creating one on first use) and sends the prompt through the normal
// agent loop.
func (a *App) fireAutomation(au *Automation, manual bool) {
	if au == nil {
		return
	}
	now := time.Now()
	if a.anyStreaming() {
		if manual {
			a.showToast("正在生成回复，请稍候再运行自动化")
			return
		}
		au.NextRun = autoComputeNext(au, now.Add(time.Minute))
		au.LastNote = "已跳过（当时正在生成）"
		return
	}
	a.mu.Lock()
	s := a.findSessionLocked(au.SessionID)
	if s == nil {
		ms := now.UnixMilli()
		s = &Session{ID: nextID("ses"), Title: "自动化 · " + au.Name, Workspace: absWorkspace(a.cfg.Workspace), CreatedAt: ms, UpdatedAt: ms}
		a.store.Sessions = append([]*Session{s}, a.store.Sessions...)
		au.SessionID = s.ID
	}
	a.store.ActiveID = s.ID
	a.saveStoreLocked()
	a.mu.Unlock()

	au.LastRun = now.UnixMilli()
	au.NextRun = autoComputeNext(au, now)
	au.RunCount++
	au.LastNote = "已发送提示"
	a.saveAutomations()

	a.scrollY, a.scrollTarget = 0, 0
	a.invalidateCache()
	a.sendPrompt(au.Prompt)
	a.showToast("自动化已运行：" + au.Name)
	if a.hwnd != 0 {
		invalidate(a.hwnd)
	}
}

func (a *App) toggleAutomation(id string) {
	au := a.findAutomation(id)
	if au == nil {
		return
	}
	au.Enabled = !au.Enabled
	if au.Enabled {
		now := time.Now()
		if au.NextRun == 0 || au.NextRun <= now.UnixMilli() {
			au.NextRun = autoComputeNext(au, now)
		}
	}
	a.saveAutomations()
	invalidate(a.hwnd)
}

func (a *App) runAutomationNow(id string) {
	a.fireAutomation(a.findAutomation(id), true)
}

func (a *App) deleteAutomation(id string) {
	out := a.automations[:0]
	for _, au := range a.automations {
		if au.ID != id {
			out = append(out, au)
		}
	}
	a.automations = out
	a.saveAutomations()
	if a.hwnd != 0 {
		a.showToast("已删除自动化")
		invalidate(a.hwnd)
	}
}

// --- automations popover panel -------------------------------------------------

func (a *App) paintAutomationsPanel(g *Graphics) {
	pw := float32(392)
	x := float32(160)
	if x+pw > float32(a.width)-12 {
		pw = float32(a.width) - x - 12
	}
	rowH := float32(70)
	h := float32(54) + float32(len(a.automations))*rowH + float32(46) + 30
	if len(a.automations) == 0 {
		h = 54 + 70 + 46 + 30
	}
	maxH := float32(a.height) - 72
	if h > maxH {
		h = maxH
	}
	p := rectF{x, 48, pw, h}
	g.fillRound(p.x, p.y+2, p.w, p.h, 12, 0x1A000000)
	g.fillRound(p.x, p.y, p.w, p.h, 12, colSurface)
	g.strokeRound(p.x+0.5, p.y+0.5, p.w-1, p.h-1, 12, colLine, 1)
	a.addRegion("panel_bg", "", p)

	g.text(font(uiFamily(), 12, 1), "自动化", p.x+16, p.y+12, 100, 18, colMuted, 0, false)
	g.text(font(uiFamily(), 11, 0), itoa(len(a.automations))+" 个计划任务", p.x+p.w-110, p.y+13, 94, 16, colFaint, 2, false)
	g.fillRect(p.x+1, p.y+38, p.w-2, 1, colLineSoft)

	clip := g.save()
	g.clipRect(p.x, p.y+39, p.w, p.h-39-45)
	y := p.y + 46
	bottom := p.y + p.h - 46
	if len(a.automations) == 0 {
		g.text(font(uiFamily(), 12, 0), "还没有自动化。", p.x+16, y+4, p.w-32, 18, colInk, 0, false)
		g.text(font(uiFamily(), 11, 0), "点击下方「新建自动化」，按计划（每 N 分钟或每天 HH:MM）自动向会话发送提示词。", p.x+16, y+24, p.w-32, 32, colFaint, 0, true)
	}
	now := time.Now().UnixMilli()
	for _, au := range a.automations {
		if y+rowH > bottom+6 {
			break
		}
		row := rectF{p.x + 8, y, p.w - 16, rowH - 6}
		g.fillRound(row.x, row.y, row.w, row.h, 8, colLayer1)
		// enabled dot + name
		dot := colIconFaint
		if au.Enabled {
			dot = colGreen
		}
		g.fillEllipse(row.x+12, row.y+11, 7, 7, dot)
		g.text(font(uiFamily(), 13, 1), au.Name, row.x+26, row.y+5, row.w-26-64, 19, colInk, 0, true)
		// toggle switch at top-right
		tr := rectF{row.x + row.w - 50, row.y + 7, 38, 20}
		tbg := colLayer3
		if au.Enabled {
			tbg = colSubmit
		}
		g.fillRound(tr.x, tr.y, tr.w, tr.h, 10, tbg)
		kx := tr.x + 3
		if au.Enabled {
			kx = tr.x + tr.w - 17
		}
		kk := colBgBase
		if !au.Enabled {
			kk = colIconMuted
		}
		g.fillEllipse(kx, tr.y+3, 14, 14, kk)
		a.addRegion("auto_toggle", au.ID, rectF{tr.x - 4, tr.y - 4, tr.w + 8, tr.h + 8})

		// schedule + next run
		sched := autoScheduleLabel(au) + " · 下次 " + formatAutoTime(au.NextRun)
		if !au.Enabled {
			sched = autoScheduleLabel(au) + " · 已停用"
		} else if au.NextRun > 0 && au.NextRun <= now {
			sched = autoScheduleLabel(au) + " · 即将运行"
		}
		g.text(font(uiFamily(), 11.2, 0), sched, row.x+26, row.y+24, row.w-36, 16, colInkSoft, 0, true)
		last := "上次运行 " + formatAutoTime(au.LastRun)
		if au.RunCount > 0 {
			last += " · 已运行 " + itoa(au.RunCount) + " 次"
		} else {
			last += " · 尚未运行"
		}
		g.text(font(uiFamily(), 10.8, 0), last, row.x+26, row.y+41, row.w-36-100, 15, colFaint, 0, true)

		// per-row buttons: 运行 / 编辑 / 删除
		mkBtn := func(id, label string, rx, rw float32, primary bool) {
			br := rectF{rx, row.y + row.h - 26, rw, 20}
			hov := a.hoverID == id && a.hoverArg == au.ID
			bg := colSurface
			col := colInkSoft
			if primary {
				bg = colLayer3
				col = colInk
			}
			if hov {
				bg = colHover
				col = colInk
			}
			g.fillRound(br.x, br.y, br.w, br.h, 5, bg)
			g.text(font(uiFamily(), 10.8, 0), label, br.x, br.y+2, br.w, 15, col, 1, false)
			a.addRegion(id, au.ID, br)
		}
		rx := row.x + row.w - 10 - 34
		mkBtn("auto_delete", "删除", rx, 34, false)
		rx -= 40
		mkBtn("auto_edit", "编辑", rx, 36, false)
		rx -= 44
		mkBtn("auto_run", "运行", rx, 40, true)
		y += rowH
	}
	g.restore(clip)

	// footer: new automation
	g.fillRect(p.x+1, p.y+p.h-42, p.w-2, 1, colLineSoft)
	newRow := rectF{p.x + 8, p.y + p.h - 38, p.w - 16, 32}
	if a.hoverID == "auto_new" {
		g.fillRound(newRow.x, newRow.y, newRow.w, newRow.h, 8, colLayer1)
	}
	g.line(newRow.x+16, newRow.y+16, newRow.x+28, newRow.y+16, colInkSoft, 1.6)
	g.line(newRow.x+22, newRow.y+10, newRow.x+22, newRow.y+22, colInkSoft, 1.6)
	g.text(font(uiFamily(), 12.5, 0), "新建自动化", newRow.x+38, newRow.y+7, 160, 18, colInk, 0, false)
	g.text(font(uiFamily(), 10.5, 0), "到点自动向会话发送提示词", newRow.x+newRow.w-140, newRow.y+8, 132, 16, colFaint, 2, false)
	a.addRegion("auto_new", "", newRow)
}
