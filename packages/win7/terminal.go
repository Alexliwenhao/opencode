//go:build windows

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// The terminal panel is a right-hand split pane next to the session card
// (Rune desktop's side panel). It hosts multiple terminal tabs (each with its
// own transcript, history, working directory and running command) and runs
// commands through cmd.exe in the active workspace, streaming stdout/stderr
// into a monospace transcript with history (Up/Down) and a resizable divider.
// Windows 7 has no ConPTY, so this is a command runner rather than a full
// VT100 emulator.

const (
	termKindCmd  = 0 // command echo (prompt chevron + bold text)
	termKindOut  = 1 // stdout / stderr lines
	termKindMeta = 2 // exit code / duration footer
	termKindInfo = 3 // informational notice
	termKindCont = 4 // continuation row of a wrapped command

	termMaxLines  = 800
	termMinSplitW = 320
	termGap       = 8
	termCardMinW  = 520
	termLineH     = float32(20)
)

type termLine struct {
	kind int
	text string
}

// termTab is one terminal tab. All fields are guarded by App.termMu except
// title/id which are immutable after creation.
type termTab struct {
	id        int
	title     string
	lines     []termLine
	busy      bool
	hist      []string
	histIdx   int
	dir       string
	scroll    float32
	scrollMax float32
	follow    bool
}

func (a *App) maxSplitW() float32 {
	m := float32(a.width) - 16 - termGap - termCardMinW
	if m < termMinSplitW {
		m = termMinSplitW
	}
	return m
}

// curSplitW is the current width of the right-hand pane (0 when closed).
func (a *App) curSplitW() float32 {
	if !a.paneOpen() {
		return 0
	}
	w := a.splitW
	if w <= 0 {
		w = 420
	}
	if m := a.maxSplitW(); w > m {
		w = m
	}
	if w < termMinSplitW {
		w = termMinSplitW
	}
	return w
}

// splitRect is the terminal pane rectangle; splitHandleRect is the draggable
// divider between the session card and the pane.
func (a *App) splitRect() rectF {
	card := a.mainCardRect()
	return rectF{card.x + card.w + termGap, card.y, a.curSplitW(), card.h}
}

func (a *App) splitHandleRect() rectF {
	card := a.mainCardRect()
	return rectF{card.x + card.w, card.y, termGap, card.h}
}

func (a *App) termInputRect() rectF {
	r := a.splitRect()
	return rectF{r.x + 16, r.y + r.h - 14 - 32, r.w - 32, 32}
}

func (a *App) termBodyRect() rectF {
	r := a.splitRect()
	in := a.termInputRect()
	top := r.y + 47
	return rectF{r.x + 1, top, r.w - 2, in.y - 8 - top}
}

// ensureTermTab returns the active terminal tab, creating the first tab when
// the pane is opened for the first time.
func (a *App) ensureTermTab() *termTab {
	if len(a.terms) == 0 {
		return a.newTermTab()
	}
	if a.termActive < 0 || a.termActive >= len(a.terms) {
		a.termActive = len(a.terms) - 1
	}
	return a.terms[a.termActive]
}

func (a *App) newTermTab() *termTab {
	a.termMu.Lock()
	a.termSeq++
	id := a.termSeq
	a.termMu.Unlock()
	t := &termTab{id: id, title: "终端 " + itoa(id), follow: true}
	a.terms = append(a.terms, t)
	a.termActive = len(a.terms) - 1
	return t
}

func (a *App) activeTerm() *termTab {
	if len(a.terms) == 0 {
		return nil
	}
	if a.termActive < 0 || a.termActive >= len(a.terms) {
		a.termActive = len(a.terms) - 1
	}
	return a.terms[a.termActive]
}

func (a *App) switchTermTab(idx int) {
	if idx < 0 || idx >= len(a.terms) {
		return
	}
	a.termActive = idx
	if a.termEditHwnd != 0 {
		setWindowText(a.termEditHwnd, "")
	}
	a.focusTermEdit()
	invalidate(a.hwnd)
}

func (a *App) addTermTab() {
	a.newTermTab()
	if a.termEditHwnd != 0 {
		setWindowText(a.termEditHwnd, "")
	}
	a.focusTermEdit()
	invalidate(a.hwnd)
}

// closeTermTab closes one tab. Closing the last remaining tab closes the pane.
func (a *App) closeTermTab(idx int) {
	if idx < 0 || idx >= len(a.terms) {
		return
	}
	a.terms = append(a.terms[:idx], a.terms[idx+1:]...)
	if len(a.terms) == 0 {
		a.termActive = 0
		a.closeTerminal()
		return
	}
	if a.termActive >= len(a.terms) {
		a.termActive = len(a.terms) - 1
	} else if a.termActive > idx {
		a.termActive--
	}
	if a.termOpen {
		a.focusTermEdit()
	}
	invalidate(a.hwnd)
}

func (a *App) toggleTerminal() {
	a.termOpen = !a.termOpen
	if a.termOpen {
		// The right-hand pane hosts either the terminal, the browser or the files panel.
		a.browserOpen = false
		a.filesOpen = false
		if a.splitW <= 0 {
			a.splitW = 420
		}
		t := a.ensureTermTab()
		t.follow = true
		a.syncEditVisibility()
		a.focusTermEdit()
	} else {
		a.syncEditVisibility()
		a.focusEdit()
	}
	invalidate(a.hwnd)
}

func (a *App) closeTerminal() {
	if !a.termOpen {
		return
	}
	a.termOpen = false
	a.syncEditVisibility()
	a.focusEdit()
	invalidate(a.hwnd)
}

func (a *App) terminalEditText() string {
	if a.termEditHwnd != 0 {
		return getWindowText(a.termEditHwnd)
	}
	return a.snapshotTermInput
}

func (a *App) focusTermEdit() {
	if a.termEditHwnd == 0 {
		return
	}
	showWindow(a.termEditHwnd, swShow)
	setFocus(a.termEditHwnd)
	invalidate(a.hwnd)
}

func (a *App) submitTermFromEdit() {
	text := strings.TrimSpace(a.terminalEditText())
	if text == "" {
		return
	}
	if a.termEditHwnd != 0 {
		setWindowText(a.termEditHwnd, "")
	}
	a.focusTermEdit()
	a.runTermCommand(text)
}

func (a *App) termCwd(t *termTab) string {
	a.termMu.Lock()
	d := ""
	if t != nil {
		d = t.dir
	}
	a.termMu.Unlock()
	if strings.TrimSpace(d) == "" {
		return absWorkspace(a.cfg.Workspace)
	}
	return d
}

func (a *App) appendTermNotice(t *termTab, kind int, text string) {
	if t == nil {
		return
	}
	a.termMu.Lock()
	t.lines = append(t.lines, termLine{kind: kind, text: text})
	a.trimTermLinesLocked(t)
	a.termMu.Unlock()
	a.postRefresh()
}

func (a *App) trimTermLinesLocked(t *termTab) {
	if len(t.lines) > termMaxLines {
		t.lines = append([]termLine(nil), t.lines[len(t.lines)-termMaxLines:]...)
	}
}

// handleTermBuiltin implements the few shell built-ins that must not spawn a
// child cmd.exe process (clear/exit/cd/pwd) so the transcript stays coherent.
func (a *App) handleTermBuiltin(t *termTab, text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "cls" || lower == "clear" {
		a.termMu.Lock()
		t.lines = nil
		t.busy = false
		a.termMu.Unlock()
		t.scroll, t.follow = 0, true
		a.postRefresh()
		return true
	}
	if lower == "exit" {
		a.termMu.Lock()
		t.busy = false
		a.termMu.Unlock()
		idx := -1
		for i, tt := range a.terms {
			if tt == t {
				idx = i
				break
			}
		}
		if idx >= 0 {
			a.closeTermTab(idx)
		} else {
			a.closeTerminal()
		}
		return true
	}
	if lower == "pwd" {
		a.termMu.Lock()
		t.busy = false
		a.termMu.Unlock()
		a.appendTermNotice(t, termKindOut, a.termCwd(t))
		return true
	}
	if lower == "cd" || strings.HasPrefix(lower, "cd ") || strings.HasPrefix(lower, "cd\"") {
		arg := strings.TrimSpace(text[2:])
		arg = strings.Trim(arg, "\"")
		base := a.termCwd(t)
		target := base
		switch arg {
		case "", "~":
			target = absWorkspace(a.cfg.Workspace)
		default:
			if filepath.IsAbs(arg) {
				target = filepath.Clean(arg)
			} else {
				target = filepath.Clean(filepath.Join(base, arg))
			}
		}
		info, err := os.Stat(target)
		a.termMu.Lock()
		t.busy = false
		if err != nil || !info.IsDir() {
			t.lines = append(t.lines, termLine{kind: termKindMeta, text: "系统找不到指定的路径。"})
		} else {
			t.dir = target
			t.lines = append(t.lines, termLine{kind: termKindInfo, text: "当前目录: " + target})
		}
		a.trimTermLinesLocked(t)
		a.termMu.Unlock()
		a.postRefresh()
		return true
	}
	return false
}

func formatSeconds(s float64) string {
	if s < 0 {
		s = 0
	}
	return fmt.Sprintf("%.2fs", s)
}

func sanitizeTermOutput(b []byte) string {
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	b = bytes.ReplaceAll(b, []byte("\r"), []byte("\n"))
	s := strings.ToValidUTF8(string(b), "\uFFFD")
	return strings.ReplaceAll(s, "\t", "    ")
}

func splitTermOutput(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 400 {
		tail := append([]string(nil), lines[len(lines)-400:]...)
		lines = append([]string{fmt.Sprintf("… 输出过长，仅显示最后 400 行（共 %d 行）", len(lines))}, tail...)
	}
	return lines
}

// runTermCommand executes a command in the active terminal tab's working
// directory and streams its output into that tab's transcript.
func (a *App) runTermCommand(raw string) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return
	}
	t := a.ensureTermTab()
	a.termMu.Lock()
	if t.busy {
		a.termMu.Unlock()
		a.appendTermNotice(t, termKindInfo, "已有命令正在运行，请等待其完成…")
		return
	}
	t.hist = append(t.hist, text)
	t.histIdx = len(t.hist)
	t.busy = true
	a.termMu.Unlock()
	if a.handleTermBuiltin(t, text) {
		return
	}
	t.follow = true
	a.appendTermNotice(t, termKindCmd, text)

	cwd := a.termCwd(t)
	start := time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		// Switch the console code page to UTF-8 for this command so cmd
		// built-ins emit UTF-8 instead of the OEM code page.
		cmd := exec.CommandContext(ctx, "cmd.exe", "/D", "/S", "/C", "chcp 65001>nul & "+text)
		cmd.Dir = cwd
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		out, err := cmd.CombinedOutput()
		elapsed := time.Since(start).Seconds()
		exitCode := 0
		timedOut := false
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				exitCode = ee.ExitCode()
			} else if ctx.Err() == context.DeadlineExceeded {
				exitCode = -1
				timedOut = true
			} else {
				exitCode = -1
				out = append(out, []byte("\n["+err.Error()+"]\n")...)
			}
		}
		lines := splitTermOutput(sanitizeTermOutput(out))
		a.termMu.Lock()
		for _, ln := range lines {
			t.lines = append(t.lines, termLine{kind: termKindOut, text: ln})
		}
		meta := "退出码 " + itoa(exitCode)
		if timedOut {
			meta += " · 超时（120 秒）已终止"
		}
		meta += " · " + formatSeconds(elapsed)
		t.lines = append(t.lines, termLine{kind: termKindMeta, text: meta})
		a.trimTermLinesLocked(t)
		t.busy = false
		a.termMu.Unlock()
		a.postRefresh()
	}()
}

func (a *App) termHistoryPrev() {
	t := a.activeTerm()
	if t == nil {
		return
	}
	a.termMu.Lock()
	defer a.termMu.Unlock()
	if len(t.hist) == 0 {
		return
	}
	if t.histIdx > 0 {
		t.histIdx--
	}
	if t.histIdx >= len(t.hist) {
		t.histIdx = len(t.hist) - 1
	}
	if a.termEditHwnd != 0 {
		setWindowText(a.termEditHwnd, t.hist[t.histIdx])
	}
}

func (a *App) termHistoryNext() {
	t := a.activeTerm()
	if t == nil {
		return
	}
	a.termMu.Lock()
	defer a.termMu.Unlock()
	if len(t.hist) == 0 {
		return
	}
	if t.histIdx < len(t.hist) {
		t.histIdx++
	}
	txt := ""
	if t.histIdx < len(t.hist) {
		txt = t.hist[t.histIdx]
	}
	if a.termEditHwnd != 0 {
		setWindowText(a.termEditHwnd, txt)
	}
}

// wrapMono wraps plain monospace text to maxW pixels. GDI+ renders CJK runes
// roughly twice as wide as ASCII in the fallback font, which is reflected here.
func wrapMono(g *Graphics, f *Font, s string, maxW float32) []string {
	if s == "" {
		return []string{""}
	}
	if maxW < 40 {
		maxW = 40
	}
	cell, _ := g.measure(f, "M")
	if cell <= 0 {
		cell = 7
	}
	type rcell struct {
		r rune
		w float32
	}
	var out []string
	var cur []rcell
	curW := float32(0)
	flush := func() {
		var b strings.Builder
		for _, c := range cur {
			b.WriteRune(c.r)
		}
		out = append(out, b.String())
		cur = cur[:0]
		curW = 0
	}
	for _, r := range s {
		w := cell
		if r > 0x2E7F {
			w = cell * 2
		}
		if curW+w > maxW && len(cur) > 0 {
			cut := -1
			for i := len(cur) - 1; i > 0; i-- {
				if cur[i].r == ' ' {
					cut = i
					break
				}
			}
			if cut > 0 && r != ' ' {
				rest := append([]rcell(nil), cur[cut+1:]...)
				cur = cur[:cut]
				flush()
				for _, c := range rest {
					cur = append(cur, c)
					curW += c.w
				}
			} else {
				flush()
			}
		}
		cur = append(cur, rcell{r: r, w: w})
		curW += w
	}
	if len(cur) > 0 || len(out) == 0 {
		var b strings.Builder
		for _, c := range cur {
			b.WriteRune(c.r)
		}
		out = append(out, b.String())
	}
	return out
}

// --- terminal painting ---------------------------------------------------------

func (a *App) paintTerminal(g *Graphics) {
	if !a.termOpen {
		return
	}
	r := a.splitRect()
	g.fillRound(r.x, r.y+2, r.w, r.h, 12, 0x12000000)
	g.fillRound(r.x, r.y, r.w, r.h, 12, colSurface)
	g.strokeRound(r.x+0.5, r.y+0.5, r.w-1, r.h-1, 12, colLine, 1)

	t := a.activeTerm()
	if t == nil {
		t = a.ensureTermTab()
	}

	// Header: dark ">" badge, title, tab strip (multi-tab terminal), "+" button,
	// busy indicator, cwd and close button.
	drawBadge(g, r.x+16, r.y+12, 22, 5, ">", 12, colInk, colBgBase)
	g.text(font(uiFamily(), 15, 1), "终端", r.x+46, r.y+11, 44, 24, colInk, 0, false)

	closeR := rectF{r.x + r.w - 14 - 26, r.y + 10, 26, 26}
	x := r.x + 94
	tabLimit := closeR.x - 6
	tf := font(uiFamily(), 11.5, 0)
	tfBold := font(uiFamily(), 11.5, 1)
	for i, tab := range a.terms {
		active := i == a.termActive
		title := tab.title
		// Reserve the close-button slot for every tab so hover never truncates
		// the title or shifts the layout.
		tw, _ := g.measure(tfBold, title)
		w := tw + 46
		if w < 70 {
			w = 70
		}
		if x+w > tabLimit {
			break
		}
		row := rectF{x, r.y + 10, w, 26}
		hoverTab := a.hoverID == "term_tab" && a.hoverArg == itoa(i)
		bg := uint32(0)
		if active {
			bg = colLayer2
		} else if hoverTab {
			bg = colLayer1
		}
		if bg != 0 {
			g.fillRound(row.x, row.y, row.w, row.h, 7, bg)
		}
		a.termMu.Lock()
		busy := tab.busy
		a.termMu.Unlock()
		tx := row.x + 10
		if busy {
			g.fillEllipse(row.x+9, row.y+10, 6, 6, colYellowIcon)
			tx += 10
		}
		col := colMuted
		f := tf
		if active {
			col = colInk
			f = tfBold
		}
		textW := row.w - (tx - row.x) - 8
		showClose := active || hoverTab
		if showClose {
			textW -= 16
		}
		g.text(f, title, tx, row.y+5, textW+2, 17, col, 0, true)
		a.addRegion("term_tab", itoa(i), rectF{row.x, row.y, row.w - 16, row.h})
		if showClose {
			del := rectF{row.x + row.w - 22, row.y + 4, 18, 18}
			hoverDel := a.hoverID == "term_tab_close" && a.hoverArg == itoa(i)
			if hoverDel {
				g.fillRound(del.x, del.y, del.w, del.h, 5, colHover)
			}
			dc := colIconMuted
			if hoverDel {
				dc = colInk
			}
			g.line(del.x+6, del.y+6, del.x+12, del.y+12, dc, 1.3)
			g.line(del.x+12, del.y+6, del.x+6, del.y+12, dc, 1.3)
			a.addRegion("term_tab_close", itoa(i), del)
		}
		x += w + 4
	}
	// "+" new terminal tab button
	if x+24 <= tabLimit {
		nr := rectF{x, r.y + 9, 24, 26}
		if a.hoverID == "term_new_tab" {
			g.fillRound(nr.x, nr.y, nr.w, nr.h, 6, colLayer1)
		}
		nc := colIconMuted
		if a.hoverID == "term_new_tab" {
			nc = colInk
		}
		g.line(nr.x+12-5, nr.y+13, nr.x+12+5, nr.y+13, nc, 1.5)
		g.line(nr.x+12, nr.y+13-5, nr.x+12, nr.y+13+5, nc, 1.5)
		a.addRegion("term_new_tab", "", nr)
		x += 28
	}

	// Right-aligned busy indicator + cwd before the close button.
	a.termMu.Lock()
	busy := t.busy
	a.termMu.Unlock()
	rightX := closeR.x - 10
	if busy {
		bf := font(uiFamily(), 11, 0)
		bw, _ := g.measure(bf, "运行中…")
		if rightX-16-bw > x+6 {
			g.fillEllipse(rightX-bw-13, r.y+19, 7, 7, colYellowIcon)
			g.text(bf, "运行中…", rightX-bw, r.y+15, bw+4, 18, colMuted, 0, false)
			rightX -= bw + 22
		}
	}
	cwd := compactPath(a.termCwd(t), 30)
	cf := font("CommitMono", 11, 0)
	cw, _ := g.measure(cf, cwd)
	if rightX-cw > x+6 {
		g.text(cf, cwd, rightX-cw, r.y+17, cw+4, 16, colFaint, 0, true)
	}
	if a.hoverID == "term_close" {
		g.fillRound(closeR.x, closeR.y, closeR.w, closeR.h, 6, colHover)
	}
	xc := colIconMuted
	if a.hoverID == "term_close" {
		xc = colInk
	}
	g.line(closeR.x+9, closeR.y+9, closeR.x+17, closeR.y+17, xc, 1.5)
	g.line(closeR.x+17, closeR.y+9, closeR.x+9, closeR.y+17, xc, 1.5)
	a.addRegion("term_close", "", closeR)
	g.fillRect(r.x+1, r.y+46, r.w-2, 1, colLineSoft)

	// Input box frame at the bottom (the native EDIT child sits inside).
	inR := a.termInputRect()
	box := rectF{inR.x - 8, inR.y - 5, inR.w + 16, inR.h + 10}
	bd := colLine
	if a.termEditFocus {
		bd = colBorderStrong
	}
	g.fillRound(box.x, box.y, box.w, box.h, 8, colSurface)
	g.strokeRound(box.x+0.5, box.y+0.5, box.w-1, box.h-1, 8, bd, 1)
	if a.hwnd == 0 {
		// Off-screen snapshot: no native EDIT child exists, draw its text.
		txt := a.terminalEditText()
		if txt == "" {
			g.text(font(uiFamily(), 12.5, 0), "输入命令，Enter 执行", inR.x+8, inR.y+7, inR.w-16, 18, colFaint, 0, true)
		} else {
			g.text(font("CommitMono", 11.8, 0), txt, inR.x+8, inR.y+8, inR.w-16, 18, colInk, 0, true)
		}
	}

	// Transcript area.
	body := a.termBodyRect()
	a.addRegion("term", "", rectF{r.x, r.y + 47, r.w, r.h - 47})
	clip := g.save()
	g.clipRect(body.x, body.y, body.w, body.h)
	a.termMu.Lock()
	lines := append([]termLine(nil), t.lines...)
	a.termMu.Unlock()
	mono := font("CommitMono", 11.4, 0)
	monoBold := font("CommitMono", 11.4, 1)
	wrapW := body.w - 30
	type vrow struct {
		kind int
		text string
	}
	rows := make([]vrow, 0, len(lines)+8)
	for _, l := range lines {
		switch l.kind {
		case termKindCmd:
			parts := wrapMono(g, monoBold, l.text, wrapW-14)
			for i, p := range parts {
				k := termKindCmd
				if i > 0 {
					k = termKindCont
				}
				rows = append(rows, vrow{kind: k, text: p})
			}
		case termKindInfo:
			for _, p := range wrapMono(g, mono, l.text, wrapW-4) {
				rows = append(rows, vrow{kind: termKindInfo, text: p})
			}
		case termKindMeta:
			for _, p := range wrapMono(g, mono, l.text, wrapW-10) {
				rows = append(rows, vrow{kind: termKindMeta, text: p})
			}
		default:
			if l.text == "" {
				rows = append(rows, vrow{kind: termKindOut, text: ""})
				continue
			}
			for _, p := range wrapMono(g, mono, l.text, wrapW) {
				rows = append(rows, vrow{kind: termKindOut, text: p})
			}
		}
	}
	empty := len(rows) == 0
	if empty {
		hf := font(uiFamily(), 12, 0)
		g.text(hf, "在此执行工作区命令（cmd.exe），输出显示在这里。", body.x+14, body.y+10, body.w-28, 18, colMuted, 0, true)
		g.text(hf, "试试：dir、go version、git status、cd src", body.x+14, body.y+32, body.w-28, 18, colFaint, 0, true)
		g.text(hf, "Enter 执行 · ↑/↓ 历史命令 · + 新建终端标签 · Ctrl+` 收起面板", body.x+14, body.y+54, body.w-28, 18, colFaint, 0, true)
	}
	total := float32(len(rows))*termLineH + 12
	t.scrollMax = total - body.h
	if t.scrollMax < 0 {
		t.scrollMax = 0
	}
	if t.follow {
		t.scroll = t.scrollMax
	}
	if t.scroll < 0 {
		t.scroll = 0
	}
	if t.scroll > t.scrollMax {
		t.scroll = t.scrollMax
	}
	y := body.y + 6 - t.scroll
	for _, row := range rows {
		if y+termLineH >= body.y-2 && y <= body.y+body.h {
			ty := y + 2
			switch row.kind {
			case termKindCmd:
				g.line(body.x+16, ty+5, body.x+21, ty+10, colAccent, 1.8)
				g.line(body.x+21, ty+10, body.x+16, ty+15, colAccent, 1.8)
				g.text(monoBold, row.text, body.x+29, ty, wrapW, termLineH, colInk, 0, true)
			case termKindCont:
				g.text(monoBold, row.text, body.x+29, ty, wrapW, termLineH, colInk, 0, true)
			case termKindMeta:
				g.text(mono, row.text, body.x+29, ty, wrapW, termLineH, colFaint, 0, true)
			case termKindInfo:
				g.text(mono, row.text, body.x+16, ty, wrapW-2, termLineH, colMuted, 0, true)
			default:
				g.text(mono, row.text, body.x+16, ty, wrapW, termLineH, colInkSoft, 0, true)
			}
		}
		y += termLineH
	}
	g.restore(clip)

	// Slim scrollbar.
	if t.scrollMax > 0 {
		track := rectF{body.x + body.w - 8, body.y + 6, 4, body.h - 12}
		thumbH := body.h * body.h / total
		if thumbH < 30 {
			thumbH = 30
		}
		if thumbH > track.h {
			thumbH = track.h
		}
		thumbY := track.y
		if t.scrollMax > 0 {
			thumbY = track.y + (t.scroll/t.scrollMax)*(track.h-thumbH)
		}
		g.fillRound(track.x, thumbY, track.w, thumbH, 2, colScrollThumb)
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
