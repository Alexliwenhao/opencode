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
// (Rune desktop's side panel). It runs commands through cmd.exe in the active
// workspace, streaming stdout/stderr into a monospace transcript with history
// (Up/Down) and a resizable divider. Windows 7 has no ConPTY, so this is a
// command runner rather than a full VT100 emulator.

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

func (a *App) toggleTerminal() {
	a.termOpen = !a.termOpen
	if a.termOpen {
		// The right-hand pane hosts either the terminal or the browser.
		a.browserOpen = false
		if a.splitW <= 0 {
			a.splitW = 420
		}
		a.termFollow = true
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

func (a *App) termCwd() string {
	a.termMu.Lock()
	d := a.termDir
	a.termMu.Unlock()
	if strings.TrimSpace(d) == "" {
		return absWorkspace(a.cfg.Workspace)
	}
	return d
}

func (a *App) appendTermNotice(kind int, text string) {
	a.termMu.Lock()
	a.termLines = append(a.termLines, termLine{kind: kind, text: text})
	a.trimTermLinesLocked()
	a.termMu.Unlock()
	a.postRefresh()
}

func (a *App) trimTermLinesLocked() {
	if len(a.termLines) > termMaxLines {
		a.termLines = append([]termLine(nil), a.termLines[len(a.termLines)-termMaxLines:]...)
	}
}

// handleTermBuiltin implements the few shell built-ins that must not spawn a
// child cmd.exe process (clear/exit/cd/pwd) so the transcript stays coherent.
func (a *App) handleTermBuiltin(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "cls" || lower == "clear" {
		a.termMu.Lock()
		a.termLines = nil
		a.termBusy = false
		a.termMu.Unlock()
		a.termScroll, a.termFollow = 0, true
		a.postRefresh()
		return true
	}
	if lower == "exit" {
		a.termMu.Lock()
		a.termBusy = false
		a.termMu.Unlock()
		a.closeTerminal()
		return true
	}
	if lower == "pwd" {
		a.termMu.Lock()
		a.termBusy = false
		a.termMu.Unlock()
		a.appendTermNotice(termKindOut, a.termCwd())
		return true
	}
	if lower == "cd" || strings.HasPrefix(lower, "cd ") || strings.HasPrefix(lower, "cd\"") {
		arg := strings.TrimSpace(text[2:])
		arg = strings.Trim(arg, "\"")
		base := a.termCwd()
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
		a.termBusy = false
		if err != nil || !info.IsDir() {
			a.termLines = append(a.termLines, termLine{kind: termKindMeta, text: "系统找不到指定的路径。"})
		} else {
			a.termDir = target
			a.termLines = append(a.termLines, termLine{kind: termKindInfo, text: "当前目录: " + target})
		}
		a.trimTermLinesLocked()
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

// runTermCommand executes a command in the terminal pane's working directory
// and streams its output into the transcript.
func (a *App) runTermCommand(raw string) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return
	}
	a.termMu.Lock()
	if a.termBusy {
		a.termMu.Unlock()
		a.appendTermNotice(termKindInfo, "已有命令正在运行，请等待其完成…")
		return
	}
	a.termHist = append(a.termHist, text)
	a.termHistIdx = len(a.termHist)
	a.termBusy = true
	a.termMu.Unlock()
	if a.handleTermBuiltin(text) {
		return
	}
	a.termFollow = true
	a.appendTermNotice(termKindCmd, text)

	cwd := a.termCwd()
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
			a.termLines = append(a.termLines, termLine{kind: termKindOut, text: ln})
		}
		meta := "退出码 " + itoa(exitCode)
		if timedOut {
			meta += " · 超时（120 秒）已终止"
		}
		meta += " · " + formatSeconds(elapsed)
		a.termLines = append(a.termLines, termLine{kind: termKindMeta, text: meta})
		a.trimTermLinesLocked()
		a.termBusy = false
		a.termMu.Unlock()
		a.postRefresh()
	}()
}

func (a *App) termHistoryPrev() {
	a.termMu.Lock()
	defer a.termMu.Unlock()
	if len(a.termHist) == 0 {
		return
	}
	if a.termHistIdx > 0 {
		a.termHistIdx--
	}
	if a.termHistIdx >= len(a.termHist) {
		a.termHistIdx = len(a.termHist) - 1
	}
	if a.termEditHwnd != 0 {
		setWindowText(a.termEditHwnd, a.termHist[a.termHistIdx])
	}
}

func (a *App) termHistoryNext() {
	a.termMu.Lock()
	defer a.termMu.Unlock()
	if len(a.termHist) == 0 {
		return
	}
	if a.termHistIdx < len(a.termHist) {
		a.termHistIdx++
	}
	txt := ""
	if a.termHistIdx < len(a.termHist) {
		txt = a.termHist[a.termHistIdx]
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

	// Header: dark ">" badge, title, busy indicator, cwd, close button.
	drawBadge(g, r.x+16, r.y+12, 22, 5, ">", 12, colInk, colBgBase)
	g.text(font(uiFamily(), 15, 1), "终端", r.x+46, r.y+11, 44, 24, colInk, 0, false)
	a.termMu.Lock()
	busy := a.termBusy
	a.termMu.Unlock()
	if busy {
		g.fillEllipse(r.x+92, r.y+19, 7, 7, colYellowIcon)
		g.text(font(uiFamily(), 11, 0), "运行中…", r.x+103, r.y+15, 72, 18, colMuted, 0, false)
	}
	closeR := rectF{r.x + r.w - 14 - 26, r.y + 10, 26, 26}
	cwd := compactPath(a.termCwd(), 30)
	cf := font("CommitMono", 11, 0)
	cw, _ := g.measure(cf, cwd)
	cx := closeR.x - 10 - cw
	if cx > r.x+176 {
		g.text(cf, cwd, cx, r.y+17, cw+4, 16, colFaint, 0, true)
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
	lines := append([]termLine(nil), a.termLines...)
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
		g.text(hf, "Enter 执行 · ↑/↓ 历史命令 · Ctrl+` 收起面板", body.x+14, body.y+54, body.w-28, 18, colFaint, 0, true)
	}
	total := float32(len(rows))*termLineH + 12
	a.termScrollMax = total - body.h
	if a.termScrollMax < 0 {
		a.termScrollMax = 0
	}
	if a.termFollow {
		a.termScroll = a.termScrollMax
	}
	if a.termScroll < 0 {
		a.termScroll = 0
	}
	if a.termScroll > a.termScrollMax {
		a.termScroll = a.termScrollMax
	}
	y := body.y + 6 - a.termScroll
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
	if a.termScrollMax > 0 {
		track := rectF{body.x + body.w - 8, body.y + 6, 4, body.h - 12}
		thumbH := body.h * body.h / total
		if thumbH < 30 {
			thumbH = 30
		}
		if thumbH > track.h {
			thumbH = track.h
		}
		thumbY := track.y
		if a.termScrollMax > 0 {
			thumbY = track.y + (a.termScroll/a.termScrollMax)*(track.h-thumbH)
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
