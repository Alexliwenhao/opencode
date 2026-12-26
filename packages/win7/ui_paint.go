//go:build windows

package main

import (
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// The paint routines below implement the visual language of OpenCode's native
// desktop client (packages/desktop, Rune): light oc-2 theme tokens generated
// from apps/desktop/assets/theme.json, Inter + OpenMono type, the top session
// tab strip, rounded white session card, Rune composer and settings surfaces.

type tabEntry struct {
	ID, Title       string
	Workspace       string // absolute project directory of the session
	Active, Running bool
	HasMessages     bool
	Updated         int64
}

func (a *App) tabEntries() []tabEntry {
	return a.sessionEntries(false)
}

// sessionEntries returns the session/tab rows, active first then by recency.
// The tab strip hides empty drafts that are not active; the sessions popover
// lists every session (includeEmpty) so drafts in other workspaces stay visible.
func (a *App) sessionEntries(includeEmpty bool) []tabEntry {
	a.mu.Lock()
	activeID := a.store.ActiveID
	streamSess := ""
	if a.streaming {
		streamSess = a.streamSession
	}
	var out []tabEntry
	for _, s := range a.store.Sessions {
		if s == nil {
			continue
		}
		hm := a.hasMessages(*s)
		if !hm && s.ID != activeID && !includeEmpty {
			continue
		}
		title := s.Title
		if title == "" {
			title = "新对话"
		}
		out = append(out, tabEntry{ID: s.ID, Title: title, Workspace: sessionWorkspaceDir(s, a.cfg.Workspace), Active: s.ID == activeID, Running: s.ID == streamSess, HasMessages: hm, Updated: s.UpdatedAt})
	}
	a.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Active != out[j].Active {
			return out[i].Active
		}
		return out[i].Updated > out[j].Updated
	})
	return out
}

func (a *App) paintAll(g *Graphics) {
	a.regions = a.regions[:0]
	g.clear(colBgDeep)
	a.paintTabBar(g)
	a.paintMainCard(g)
	if a.termOpen {
		a.paintTerminal(g)
	} else if a.browserOpen {
		a.paintBrowser(g)
	} else if a.filesOpen {
		a.paintFiles(g)
	}
	a.paintComposer(g)
	a.paintToast(g)
	a.paintPanels(g)
}

func drawGear(g *Graphics, cx, cy, r float32, col uint32) {
	g.strokeEllipse(cx-r+1.2, cy-r+1.2, 2*r-2.4, 2*r-2.4, col, 1.6)
	for i := 0; i < 8; i++ {
		a := float64(i) * math.Pi / 4
		x1 := cx + float32(math.Cos(a))*(r-1.4)
		y1 := cy + float32(math.Sin(a))*(r-1.4)
		x2 := cx + float32(math.Cos(a))*(r+1.6)
		y2 := cy + float32(math.Sin(a))*(r+1.6)
		g.line(x1, y1, x2, y2, col, 1.7)
	}
	g.fillEllipse(cx-1.2, cy-1.2, 2.4, 2.4, col)
}

func compactPath(p string, maxRunes int) string {
	r := []rune(p)
	if len(r) <= maxRunes {
		return p
	}
	keep := maxRunes - 1
	if keep < 1 {
		keep = 1
	}
	return "…" + string(r[len(r)-keep:])
}

func drawBadge(g *Graphics, x, y, size, radius float32, letter string, fontPx float32, bg, fg uint32) {
	g.fillRound(x, y, size, size, radius, bg)
	f := font(uiFamily(), fontPx, 1)
	g.text(f, letter, x, y+(size-fontPx*1.32)/2-0.5, size, size, fg, 1, false)
}

// --- top tab strip -----------------------------------------------------------

func (a *App) paintTabBar(g *Graphics) {
	w := float32(a.width)
	g.fillRect(0, 0, w, a.tabBarH(), colBgDeep)

	// Left chrome icons: sessions menu, workspace panel, quick open.
	iconBtn := func(id string, ix float32, draw func(cx, cy float32, col uint32)) {
		r := rectF{ix, 9, 28, 28}
		active := (id == "toggle_sessions" && a.panelOpen == "sessions") ||
			(id == "toggle_panel" && a.panelOpen == "workspace") ||
			(id == "toggle_terminal" && a.termOpen) ||
			(id == "toggle_browser" && a.browserOpen) ||
			(id == "toggle_files" && a.filesOpen) ||
			(id == "toggle_automations" && a.panelOpen == "automations") ||
			(id == "toggle_extensions" && a.panelOpen == "extensions")
		if a.hoverID == id || active {
			g.fillRound(r.x, r.y, r.w, r.h, 7, colLayer2)
		}
		col := colIconMuted
		if a.hoverID == id || active {
			col = colInk
		}
		draw(r.x+r.w/2, r.y+r.h/2, col)
		a.addRegion(id, "", r)
	}
	iconBtn("toggle_sessions", 12, func(cx, cy float32, col uint32) {
		for i := 0; i < 3; i++ {
			g.line(cx-7, cy-5+float32(i)*5, cx+7, cy-5+float32(i)*5, col, 1.6)
		}
	})
	iconBtn("toggle_panel", 44, func(cx, cy float32, col uint32) {
		g.strokeRound(cx-7, cy-7, 6, 6, 2, col, 1.5)
		g.strokeRound(cx+1, cy-7, 6, 6, 2, col, 1.5)
		g.strokeRound(cx-7, cy+1, 6, 6, 2, col, 1.5)
		g.strokeRound(cx+1, cy+1, 6, 6, 2, col, 1.5)
	})
	iconBtn("quick_open", 76, func(cx, cy float32, col uint32) {
		g.strokeEllipse(cx-7, cy-7, 11, 11, col, 1.6)
		g.line(cx+2, cy+2, cx+7, cy+7, col, 1.7)
	})
	// Terminal panel toggle (">_" glyph): opens the right-hand split pane.
	iconBtn("toggle_terminal", 108, func(cx, cy float32, col uint32) {
		g.strokeRound(cx-8, cy-7, 16, 14, 3.5, col, 1.5)
		g.line(cx-4.5, cy-3.5, cx-1, cy, col, 1.5)
		g.line(cx-1, cy, cx-4.5, cy+3.5, col, 1.5)
		g.line(cx+1.5, cy+3.5, cx+5.5, cy+3.5, col, 1.5)
	})
	// Embedded browser / preview pane toggle (globe glyph).
	iconBtn("toggle_browser", 140, func(cx, cy float32, col uint32) {
		g.strokeEllipse(cx-7, cy-7, 14, 14, col, 1.5)
		g.strokeEllipse(cx-3, cy-7, 6, 14, col, 1.1)
		g.line(cx-7, cy, cx+7, cy, col, 1.1)
	})
	// Automations panel toggle (clock glyph).
	iconBtn("toggle_automations", 172, func(cx, cy float32, col uint32) {
		g.strokeEllipse(cx-7.2, cy-7.2, 14.4, 14.4, col, 1.5)
		g.line(cx, cy-3.8, cx, cy, col, 1.5)
		g.line(cx, cy, cx+3.2, cy+1.8, col, 1.5)
	})
	// Extensions panel toggle (skills / plugins / LSP): plug glyph.
	iconBtn("toggle_extensions", 204, func(cx, cy float32, col uint32) {
		g.line(cx-3.2, cy-8, cx-3.2, cy-4, col, 1.5)
		g.line(cx+3.2, cy-8, cx+3.2, cy-4, col, 1.5)
		g.strokeRound(cx-6.5, cy-4, 13, 8.5, 3, col, 1.5)
		g.line(cx, cy+4.5, cx, cy+8, col, 1.5)
	})
	// Workspace files pane toggle: document glyph.
	iconBtn("toggle_files", 236, func(cx, cy float32, col uint32) {
		g.strokeRound(cx-6.5, cy-8, 13, 16, 2.2, col, 1.5)
		g.line(cx-3, cy-3, cx+3, cy-3, col, 1.4)
		g.line(cx-3, cy+1, cx+3, cy+1, col, 1.4)
	})

	// Right controls: status + settings gear.
	gearR := rectF{w - 12 - 28, 9, 28, 28}
	if a.hoverID == "settings" {
		g.fillRound(gearR.x, gearR.y, gearR.w, gearR.h, 7, colLayer2)
	}
	drawGear(g, gearR.x+14, gearR.y+14, 6.2, colInkSoft)
	a.addRegion("settings", "", gearR)

	status := "已就绪"
	dotCol := colGreen
	if a.isStreamingFor(a.activeSessionID()) {
		status = "生成中…"
		dotCol = colYellowIcon
	} else if a.anyStreaming() {
		status = "后台生成中…"
		dotCol = colYellowIcon
	}
	sf := font(uiFamily(), 11.5, 0)
	sw, _ := g.measure(sf, status)
	sx := gearR.x - 12 - sw
	g.fillEllipse(sx-12, 18, 7, 7, dotCol)
	g.text(sf, status, sx, 14, sw+6, 18, colMuted, 0, false)

	// Session tabs.
	tabs := a.tabEntries()
	x := float32(272)
	limit := sx - 26
	shown := 0
	for _, t := range tabs {
		titleW, _ := g.measure(font(uiFamily(), 12.5, 0), t.Title)
		if titleW > 138 {
			titleW = 138
		}
		tw := 10 + 18 + 6 + titleW + 12
		if tw < 92 {
			tw = 92
		}
		if x+tw > limit {
			break
		}
		shown++
		row := rectF{x, 8, tw, 30}
		hover := a.hoverID == "session" && a.hoverArg == t.ID
		bg := uint32(0)
		if t.Active {
			bg = colLayer3
		} else if hover {
			bg = colLayer2
		}
		if bg != 0 {
			g.fillRound(row.x, row.y, row.w, row.h, 8, bg)
		}
		drawBadge(g, row.x+10, row.y+6, 18, 4, sessionBadgeLetter(t.Title), 10.5, colInk, colBgBase)
		tf := font(uiFamily(), 12.5, 0)
		titleCol := colMuted
		if t.Active {
			titleCol = colInk
			tf = font(uiFamily(), 12.5, 1)
		}
		textW := tw - 10 - 18 - 6 - 10
		if hover || t.Running {
			textW -= 14
		}
		g.text(tf, t.Title, row.x+34, row.y+7, textW+4, 18, titleCol, 0, true)
		a.addRegion("session", t.ID, row)
		if hover {
			del := rectF{row.x + tw - 24, row.y + 6, 18, 18}
			if a.hoverID == "delete_session" && a.hoverArg == t.ID {
				g.fillRound(del.x, del.y, del.w, del.h, 5, colHover)
			}
			dc := colIconMuted
			if a.hoverID == "delete_session" && a.hoverArg == t.ID {
				dc = colInk
			}
			g.line(del.x+6, del.y+6, del.x+12, del.y+12, dc, 1.4)
			g.line(del.x+12, del.y+6, del.x+6, del.y+12, dc, 1.4)
			a.addRegion("delete_session", t.ID, del)
		} else if t.Running {
			g.fillEllipse(row.x+tw-17, row.y+12, 6, 6, colYellowIcon)
		}
		x += tw + 4
	}
	_ = shown
	// "+" new session button
	plus := rectF{x + 2, 9, 28, 28}
	if a.hoverID == "new_chat" {
		g.fillRound(plus.x, plus.y, plus.w, plus.h, 7, colLayer2)
	}
	pc := colIconMuted
	if a.hoverID == "new_chat" {
		pc = colInk
	}
	g.line(plus.x+14-6, plus.y+14, plus.x+14+6, plus.y+14, pc, 1.6)
	g.line(plus.x+14, plus.y+14-6, plus.x+14, plus.y+14+6, pc, 1.6)
	a.addRegion("new_chat", "", plus)
}

// --- main rounded session card ----------------------------------------------

func (a *App) paintMainCard(g *Graphics) {
	card := a.mainCardRect()
	g.fillRound(card.x, card.y+2, card.w, card.h, 12, 0x12000000)
	g.fillRound(card.x, card.y, card.w, card.h, 12, colSurface)
	g.strokeRound(card.x+0.5, card.y+0.5, card.w-1, card.h-1, 12, colLine, 1)

	sess := a.currentSessionCopy()
	title := sess.Title
	if title == "" {
		title = "新对话"
	}
	// Session header row inside the card.
	drawBadge(g, card.x+18, card.y+12, 22, 5, sessionBadgeLetter(title), 12, colInk, colBgBase)

	// Model pill on the right.
	model := firstNonEmpty(a.cfg.Model, "未配置模型")
	mf := font(uiFamily(), 12, 0)
	mw, _ := g.measure(mf, model)
	pillW := 26 + mw + 24
	pill := rectF{card.x + card.w - 16 - pillW, card.y + 9, pillW, 28}
	pbg := colLayer1
	if a.hoverID == "model" {
		pbg = colLayer2
	}
	g.fillRound(pill.x, pill.y, pill.w, pill.h, 14, pbg)
	g.strokeRound(pill.x+0.5, pill.y+0.5, pill.w-1, pill.h-1, 14, colLine, 1)
	dot := colGreen
	if a.anyStreaming() {
		dot = colYellowIcon
	}
	g.fillEllipse(pill.x+11, pill.y+10, 7, 7, dot)
	g.text(mf, model, pill.x+23, pill.y+5, mw+8, 18, colInkSoft, 0, true)
	a.addRegion("model", "", pill)

	// Session workspace chip left of the model pill: the project directory this
	// session is bound to; clicking opens the workspace panel.
	ws := a.activeWorkspace()
	wsName := wsLabel(ws)
	wsF := font(uiFamily(), 12, 0)
	wsW, _ := g.measure(wsF, wsName)
	if wsW > 128 {
		wsW = 128
	}
	chipW := 14 + 13 + 5 + wsW + 13
	chip := rectF{pill.x - 8 - chipW, card.y + 9, chipW, 28}
	cbg := colLayer1
	if a.hoverID == "ws_chip" || a.panelOpen == "workspace" {
		cbg = colLayer2
	}
	g.fillRound(chip.x, chip.y, chip.w, chip.h, 14, cbg)
	g.strokeRound(chip.x+0.5, chip.y+0.5, chip.w-1, chip.h-1, 14, colLine, 1)
	dfx, dfy := chip.x+20, chip.y+15
	g.fillRound(dfx-7, dfy-5, 7, 4, 1.2, colIconMuted)
	g.fillRound(dfx-7, dfy-3, 14, 9, 1.8, colIconMuted)
	g.text(wsF, wsName, chip.x+32, chip.y+5, wsW+6, 18, colInkSoft, 0, true)
	a.addRegion("ws_chip", "", chip)

	titleW := chip.x - (card.x + 49) - 10
	if titleW < 60 {
		titleW = 60
	}
	g.text(font(uiFamily(), 15, 1), title, card.x+49, card.y+11, titleW, 24, colInk, 0, true)

	g.fillRect(card.x+1, card.y+46, card.w-2, 1, colLineSoft)
	a.paintChat(g)
}

func (a *App) paintChat(g *Graphics) {
	chatR := a.chatRect()
	colX, colW := a.column()
	sess := a.currentSessionCopy()
	if !a.hasMessages(sess) {
		a.scrollMax = 0
		a.scrollY = 0
		a.paintWelcome(g, chatR, colX, colW)
		return
	}
	streaming := a.isStreamingFor(sess.ID)
	lastID := ""
	if streaming {
		a.mu.Lock()
		lastID = a.streamMsg
		a.mu.Unlock()
	}
	heights := make([]float32, len(sess.Messages))
	total := float32(0)
	const gap = float32(22)
	for i, m := range sess.Messages {
		if m.Role == "user" {
			_, _, bh := a.userBubble(g, m.Content, colW)
			heights[i] = bh
		} else {
			l := a.assistantMessageLayout(g, m, colW, streaming && m.ID == lastID)
			heights[i] = l.totalH
		}
		total += heights[i]
		if i > 0 {
			total += gap
		}
	}
	contentH := total + 24 + 20
	a.contentH = contentH
	a.scrollMax = contentH - chatR.h
	if a.scrollMax < 0 {
		a.scrollMax = 0
	}
	if a.autoScroll {
		a.scrollY = a.scrollMax
	}
	if a.scrollY < 0 {
		a.scrollY = 0
	}
	if a.scrollY > a.scrollMax {
		a.scrollY = a.scrollMax
	}

	clipState := g.save()
	g.clipRect(chatR.x, chatR.y, chatR.w, chatR.h)
	y := chatR.y + 20 - a.scrollY
	visTop, visBottom := chatR.y-40, chatR.y+chatR.h+40
	for i, m := range sess.Messages {
		hgt := heights[i]
		if y+hgt >= visTop && y <= visBottom {
			if m.Role == "user" {
				a.paintUserMessage(g, m, colX, colW, y)
			} else {
				a.paintAssistantMessage(g, m, colX, colW, y, streaming && m.ID == lastID)
			}
		}
		y += hgt + gap
	}
	g.restore(clipState)

	// Slim custom scrollbar.
	if a.scrollMax > 0 {
		track := rectF{chatR.x + chatR.w - 16, chatR.y + 10, 6, chatR.h - 20}
		thumbH := chatR.h * chatR.h / contentH
		if thumbH < 38 {
			thumbH = 38
		}
		if thumbH > track.h {
			thumbH = track.h
		}
		thumbY := track.y
		if a.scrollMax > 0 {
			thumbY = track.y + (a.scrollY/a.scrollMax)*(track.h-thumbH)
		}
		col := colScrollThumb
		if a.dragScroll {
			col = colScrollThumbDrag
		}
		g.fillRound(track.x, thumbY, track.w, thumbH, 3, col)
	}
}

func (a *App) paintUserMessage(g *Graphics, m Message, colX, colW, y float32) {
	lines, bw, bh := a.userBubble(g, m.Content, colW)
	bx := colX + colW - bw
	g.fillRound(bx, y, bw, bh, 14, colLayer2)
	fBase := fontForStyle(styleNormal, bodySpec)
	for i, line := range lines {
		ly := y + 10 + float32(i)*bodySpec.lineH
		for _, sp := range line.spans {
			ty := ly + (bodySpec.lineH-fBase.px*1.32)/2
			g.text(fBase, sp.text, bx+14+sp.x, ty, sp.w+8, bodySpec.lineH, colInk, 0, false)
		}
	}
}

func (a *App) paintAssistantMessage(g *Graphics, m Message, colX, colW, y float32, streaming bool) {
	// Small dark prompt badge, like the Rune session timeline.
	drawBadge(g, colX, y, 20, 5, ">", 11, colInk, colBgBase)

	textX := colX + 30
	textW := colW - 30
	g.text(font(uiFamily(), 13.5, 1), "OpenCode", textX, y-2, 86, 20, colInk, 0, false)
	g.text(font(uiFamily(), 11, 0), formatClock(m.CreatedAt), textX+74, y+1, 60, 16, colFaint, 0, false)
	if m.Error {
		badge := rectF{textX + textW - 62, y + 1, 62, 20}
		g.fillRound(badge.x, badge.y, badge.w, badge.h, 10, colRedBg)
		g.text(font(uiFamily(), 10.5, 1), "请求失败", badge.x+8, badge.y+3, 50, 15, colRed, 0, false)
	}

	l := a.assistantMessageLayout(g, m, colW, streaming)
	yCur := y + 24

	// Reasoning disclosure.
	if m.Reasoning != "" {
		row := rectF{textX, yCur, textW, 28}
		if a.hoverID == "reasoning" && a.hoverArg == m.ID {
			g.fillRound(row.x, row.y, row.w, row.h, 7, colLayer1)
		}
		if l.reasoningExpanded {
			g.polygon([]float32{textX + 3, yCur + 9, textX + 13, yCur + 9, textX + 8, yCur + 16}, colMuted)
		} else {
			g.polygon([]float32{textX + 5, yCur + 7, textX + 12, yCur + 12, textX + 5, yCur + 17}, colMuted)
		}
		g.text(font(uiFamily(), 12, 0), "思考过程", textX+20, yCur+5, 70, 18, colMuted, 0, false)
		cnt := utf8.RuneCountInString(m.Reasoning)
		g.text(font(uiFamily(), 11, 0), "· "+itoa(cnt)+" 字", textX+74, yCur+6, 100, 17, colFaint, 0, false)
		if streaming && strings.TrimSpace(m.Content) == "" {
			drawThinkingDots(g, textX+140, yCur+11, a.spinTick, colIconMuted)
		}
		a.addRegion("reasoning", m.ID, row)
		yCur += 28
		if l.reasoningExpanded {
			boxY := yCur
			g.fillRound(textX, boxY, textW, l.reasonBoxH, 10, colReasonBg)
			g.strokeRound(textX+0.5, boxY+0.5, textW-1, l.reasonBoxH-1, 10, colLineSoft, 1)
			for i, line := range l.reasonLines {
				ly := boxY + 10 + float32(i)*reasonSpec.lineH
				drawLineSpans(g, line, textX+14, ly, reasonSpec, colMuted, reasonSpec.lineH)
			}
			yCur += l.reasonBoxH + 8
		} else {
			yCur += 4
		}
	}

	bodyStart := yCur
	if m.Error {
		g.fillRound(textX, bodyStart, textW, l.bodyH, 10, colRedBg)
		g.strokeRound(textX+0.5, bodyStart+0.5, textW-1, l.bodyH-1, 10, colErrorBorder, 1)
		fBase := fontForStyle(styleNormal, bodySpec)
		for i, line := range l.errorLines {
			ly := bodyStart + 12 + float32(i)*26
			for _, sp := range line.spans {
				g.text(fBase, sp.text, textX+12+sp.x, ly+(26-fBase.px*1.32)/2, sp.w+8, 26, colRed, 0, false)
			}
		}
		yCur += l.bodyH
	} else {
		curX, curY, cursorValid := a.paintBlocks(g, l.blocks, textX, bodyStart, textW, colInk)
		yCur = bodyStart + l.bodyH
		emptyContent := strings.TrimSpace(m.Content) == "" && len(m.ToolCalls) == 0
		if emptyContent {
			if streaming {
				g.text(font(uiFamily(), 12.5, 0), "正在思考", textX, bodyStart+6, 70, 20, colMuted, 0, false)
				drawThinkingDots(g, textX+62, bodyStart+15, a.spinTick, colIconMuted)
			} else if m.Reasoning == "" {
				g.text(font(uiFamily(), 12.5, 0), "（没有文本内容）", textX, bodyStart+4, 240, 20, colFaint, 0, false)
			}
		} else if streaming && cursorValid && a.blinkOn {
			g.fillRound(curX+3, curY+4, 2.5, 17, 1.2, colAccent)
		} else if streaming && strings.TrimSpace(m.Content) != "" && !cursorValid {
			drawThinkingDots(g, textX, bodyStart+l.bodyH-16, a.spinTick, colIconMuted)
		}
	}
	if l.stoppedH > 0 {
		g.text(font(uiFamily(), 11.5, 0), "· 已停止生成", textX, yCur+4, 140, 18, colFaint, 0, false)
		yCur += l.stoppedH
	}
}

func drawThinkingDots(g *Graphics, x, cy float32, tick int, col uint32) {
	for i := 0; i < 3; i++ {
		phase := (tick/2 + i) % 3
		alpha := uint8(90)
		if phase == 0 {
			alpha = 255
		} else if phase == 1 {
			alpha = 170
		}
		g.fillEllipse(x+float32(i)*10, cy-3, 6, 6, withAlpha(col, alpha))
	}
}

func drawLineSpans(g *Graphics, line textLine, x, y float32, base fontSpec, normalColor uint32, lineH float32) {
	for _, sp := range line.spans {
		f := fontForStyle(sp.style, base)
		col := spanColor(sp.style, base, normalColor)
		if base.bold && sp.style == styleNormal {
			col = normalColor
		}
		ty := y + (lineH-f.px*1.32)/2
		if ty < y-2 {
			ty = y - 2
		}
		g.text(f, sp.text, x+sp.x, ty, sp.w+8, lineH+6, col, 0, false)
	}
}

func headingSpec(level int) fontSpec {
	size := float32(21)
	switch level {
	case 1:
		size = 22
	case 2:
		size = 19
	case 3:
		size = 17
	default:
		size = 15.5
	}
	return fontSpec{size: size, lineH: size*1.45 + 4, family: uiFamily(), bold: true}
}

// paintBlocks renders Markdown blocks and returns the end position of the last
// text line (for the streaming caret).
func (a *App) paintBlocks(g *Graphics, blocks []mdBlock, x, y, w float32, normalColor uint32) (cursorX, cursorY float32, cursorValid bool) {
	curY := y
	for _, b := range blocks {
		curY += b.marginTop
		switch b.kind {
		case blkParagraph:
			for _, line := range b.lines {
				drawLineSpans(g, line, x+b.indent, curY, bodySpec, normalColor, bodySpec.lineH)
				cursorX = x + b.indent + line.width
				cursorY = curY
				cursorValid = true
				curY += bodySpec.lineH
			}
		case blkHeading:
			spec := headingSpec(b.level)
			cursorValid = false
			for _, line := range b.lines {
				drawLineSpans(g, line, x, curY, spec, colInk, spec.lineH)
				curY += spec.lineH
			}
			curY += 2
		case blkBullet:
			fb := fontForStyle(styleNormal, bodySpec)
			for i, line := range b.lines {
				if i == 0 {
					ty := curY + (bodySpec.lineH-fb.px*1.32)/2
					g.fillEllipse(x+b.indent-13, ty+fb.px*0.5, 4.5, 4.5, colIconFaint)
				}
				drawLineSpans(g, line, x+b.indent, curY, bodySpec, normalColor, bodySpec.lineH)
				cursorX = x + b.indent + line.width
				cursorY = curY
				cursorValid = true
				curY += bodySpec.lineH
			}
		case blkNumber:
			fb := fontForStyle(styleNormal, bodySpec)
			fbold := fontForStyle(styleBold, bodySpec)
			for i, line := range b.lines {
				if i == 0 {
					ty := curY + (bodySpec.lineH-fb.px*1.32)/2
					g.text(fbold, b.marker, x+b.indent-38, ty, 30, bodySpec.lineH, colMuted, 2, false)
				}
				drawLineSpans(g, line, x+b.indent, curY, bodySpec, normalColor, bodySpec.lineH)
				cursorX = x + b.indent + line.width
				cursorY = curY
				cursorValid = true
				curY += bodySpec.lineH
			}
		case blkQuote:
			g.fillRound(x+1, curY+2, 2.5, b.height-4, 1.2, colBorderStrong)
			for _, line := range b.lines {
				drawLineSpans(g, line, x+16, curY, bodySpec, colMuted, bodySpec.lineH)
				curY += bodySpec.lineH
			}
			cursorValid = false
		case blkDivider:
			g.fillRect(x, curY, w, 1, colLine)
			curY += b.height
			cursorValid = false
		case blkCode:
			a.paintCodeBlock(g, b, x, curY, w)
			curY += b.height
			cursorValid = false
		case blkTool:
			info := describeTool(g, b.toolCall, b.toolResult, w)
			a.paintToolBlock(g, b.toolCall, info, x, curY, w)
			curY += b.height
			cursorValid = false
		default:
			curY += b.height
		}
		curY += b.marginBottom
	}
	return
}

func (a *App) paintCodeBlock(g *Graphics, b mdBlock, x, y, w float32) {
	h := b.height
	// Light code card in the Rune desktop style: #fcfcfc body, #fafafa header.
	g.fillRound(x, y, w, h, 10, colCodeBg)
	g.fillRound(x, y, w, 30, 10, colCodeHead)
	g.fillRect(x, y+20, w, 10, colCodeHead)
	lang := b.lang
	if lang == "" {
		lang = "code"
	}
	g.text(font("CommitMono", 11.2, 0), strings.ToLower(lang), x+14, y+6, w-80, 18, colCodeMuted, 0, false)
	// Copy button on the right of the code header (copies the raw block).
	copyR := rectF{x + w - 34, y + 3, 24, 24}
	hoverCopy := a.hoverID == "copy_code" && a.hoverArg == b.raw
	if hoverCopy {
		g.fillRound(copyR.x, copyR.y, copyR.w, copyR.h, 6, colHover)
	}
	cx, cy := x+w-22, y+15
	ccol := colIconFaint
	if hoverCopy {
		ccol = colInk
	}
	g.strokeRound(cx-5, cy-4, 8, 9, 1.5, ccol, 1.2)
	g.strokeRound(cx-1, cy-1, 8, 9, 1.5, ccol, 1.2)
	a.addRegion("copy_code", b.raw, copyR)

	st := g.save()
	g.clipRect(x+1, y+31, w-2, h-32)
	f := codeFont(12.8, false)
	lineH := float32(20)
	startY := y + 30 + 9
	for i, cl := range b.code {
		ly := startY + float32(i)*lineH
		sx := x + 14
		ty := ly + (lineH-f.px*1.32)/2
		for _, sp := range cl.spans {
			g.text(f, sp.text, sx, ty, w+200, lineH, sp.color, 0, false)
			sw, _ := g.measure(f, sp.text)
			if sp.text == "" {
				sw = 0
			}
			sx += sw
			if sx > x+w+40 {
				break
			}
		}
	}
	g.restore(st)
	g.strokeRound(x+0.5, y+0.5, w-1, h-1, 10, colLine, 1)
}

func drawToolIcon(g *Graphics, name string, cx, cy float32, col uint32) {
	switch name {
	case "list_directory":
		g.fillRound(cx-7, cy-6, 5, 3, 1, col)
		g.fillRound(cx-7, cy-1, 9, 2, 1, col)
		g.fillRound(cx-7, cy+3, 9, 2, 1, col)
	case "read_file":
		g.strokeRound(cx-6, cy-8, 12, 16, 2, col, 1.6)
		g.line(cx-3, cy-3, cx+3, cy-3, col, 1.5)
		g.line(cx-3, cy+1, cx+3, cy+1, col, 1.5)
	case "write_file":
		g.line(cx-6, cy+5, cx+3, cy-4, col, 1.8)
		g.line(cx-7, cy+7, cx-5, cy+2, col, 1.8)
		g.line(cx-6, cy+7, cx+7, cy+7, col, 1.6)
	case "run_command":
		g.line(cx-7, cy-4, cx-2, cy, col, 1.8)
		g.line(cx-2, cy, cx-7, cy+4, col, 1.8)
		g.line(cx+1, cy+5, cx+7, cy+5, col, 1.8)
	case "load_skill":
		g.line(cx-3.2, cy-8, cx-3.2, cy-4, col, 1.6)
		g.line(cx+3.2, cy-8, cx+3.2, cy-4, col, 1.6)
		g.strokeRound(cx-6.5, cy-4, 13, 8.5, 3, col, 1.6)
		g.line(cx, cy+4.5, cx, cy+8, col, 1.6)
	default:
		g.fillEllipse(cx-4, cy-4, 8, 8, col)
	}
}

func (a *App) paintToolBlock(g *Graphics, call ToolCall, info toolInfo, x, y, w float32) {
	h := info.height
	g.fillRound(x, y, w, h, 10, colCodeBg)
	border := colLine
	if info.isError {
		border = colErrorBorder
	}
	g.strokeRound(x+0.5, y+0.5, w-1, h-1, 10, border, 1)
	// icon square
	g.fillRound(x+12, y+10, 24, 24, 6, colLayer2)
	iconCol := colInkSoft
	if info.isError {
		iconCol = colRed
	}
	drawToolIcon(g, call.Name, x+24, y+22, iconCol)
	df := font(uiFamily(), 12.5, 1)
	g.text(df, info.display, x+44, y+13, 90, 20, colInk, 0, false)
	dw, _ := g.measure(df, info.display)
	g.text(font("CommitMono", 11.4, 0), info.summary, x+44+dw+10, y+15, w-(44+dw+10)-80, 18, colMuted, 0, true)
	// status on the right
	if info.pending {
		drawThinkingDots(g, x+w-38, y+21, a.spinTick, colYellowIcon)
	} else if info.isError {
		g.fillEllipse(x+w-50, y+19, 6, 6, colRed)
		g.text(font(uiFamily(), 11, 0), "失败", x+w-40, y+14, 32, 16, colRed, 0, false)
	} else {
		g.fillEllipse(x+w-50, y+19, 6, 6, colGreen)
		g.text(font(uiFamily(), 11, 0), "完成", x+w-40, y+14, 32, 16, colGreen, 0, false)
	}
	if len(info.lines) > 0 {
		g.fillRect(x+12, y+40, w-24, 1, colLineSoft)
		f := codeFont(12.2, false)
		col := colInkSoft
		if info.isError {
			col = colRed
		} else if info.pending {
			col = colMuted
		}
		for i, line := range info.lines {
			ly := y + 46 + float32(i)*18
			g.text(f, line, x+14, ly, w-28, 18, col, 0, true)
		}
	}
}

var suggestTitles = []string{"介绍一下你自己", "写一个示例", "探索工作区"}
var suggestDescs = []string{"你好，请介绍一下你的能力", "用 Go 写一个 Hello World 并解释", "列出工作区文件并说明项目结构"}
var suggestPrompts = []string{
	"你好，请用中文简单介绍一下你自己，以及你能帮我做什么？",
	"请用 Go 写一个 Hello World 程序，并解释每一行代码。",
	"请使用 list_directory 工具列出当前工作区的文件，并简要说明这个项目的目录结构。",
}

func (a *App) paintWelcome(g *Graphics, chatR rectF, colX, colW float32) {
	cx := colX + colW/2
	baseY := chatR.y + 30
	if chatR.h > 560 {
		baseY = chatR.y + (chatR.h-470)/2
	}
	if baseY < chatR.y+16 {
		baseY = chatR.y + 16
	}
	// Application icon from OpenCode Desktop (icon-prod/icon.png, embedded).
	iconSize := float32(60)
	iconPath := embeddedIconPath()
	if iconPath == "" || !g.image(iconPath, cx-iconSize/2, baseY, iconSize, iconSize) {
		g.fillRound(cx-iconSize/2, baseY, iconSize, iconSize, 15, colInk)
		g.line(cx-10, baseY+18, cx-2, baseY+26, colBgBase, 3)
		g.line(cx-2, baseY+26, cx-10, baseY+34, colBgBase, 3)
		g.line(cx+2, baseY+38, cx+12, baseY+38, colBgBase, 3)
	}
	g.text(font(uiFamily(), 26, 1), "OpenCode", cx-300, baseY+72, 600, 36, colInk, 1, false)
	g.text(font(uiFamily(), 13, 0), "Windows 7 版 · 原生 AI 编程助手", cx-300, baseY+108, 600, 20, colMuted, 1, false)

	cfg := a.cfg
	needsSetup := cfg.APIKey == "" && strings.Contains(cfg.BaseURL, "api.openai.com")
	nextY := baseY + 144
	if needsSetup {
		bw := float32(560)
		banner := rectF{cx - bw/2, nextY, bw, 42}
		g.fillRound(banner.x, banner.y, banner.w, banner.h, 10, colAmberBg)
		g.strokeRound(banner.x+0.5, banner.y+0.5, banner.w-1, banner.h-1, 10, colWarnBorder, 1)
		g.fillEllipse(banner.x+16, banner.y+17, 8, 8, colYellowIcon)
		g.text(font(uiFamily(), 12.5, 0), "尚未配置模型 API，请先在设置中填写 API 地址、密钥和模型", banner.x+34, banner.y+11, banner.w-150, 20, colWarnText, 0, false)
		btn := rectF{banner.x + banner.w - 102, banner.y + 7, 90, 28}
		g.fillRound(btn.x, btn.y, btn.w, btn.h, 8, colSubmit)
		g.text(font(uiFamily(), 12, 1), "打开设置", btn.x, btn.y+5, btn.w, 18, colSubmitText, 1, false)
		a.addRegion("settings", "", btn)
		nextY += 58
	}

	// Suggestion list, like Rune's new-session quick actions.
	cardsW := colW
	if cardsW > 620 {
		cardsW = 620
	}
	startX := cx - cardsW/2
	cardH := float32(52)
	gap := float32(8)
	icons := []string{"", "write_file", "list_directory"}
	iconBg := []uint32{colBlueBg, colGreenBg, colAmberBg}
	iconCol := []uint32{colBlueFg, colGreen, colAmber}
	for i := 0; i < 3; i++ {
		card := rectF{startX, nextY + float32(i)*(cardH+gap), cardsW, cardH}
		hover := a.hoverID == "suggestion" && a.hoverArg == itoa(i)
		bg := colSurface
		bd := colLine
		if hover {
			bg = colLayer1
			bd = colBorderStrong
		}
		g.fillRound(card.x, card.y, card.w, card.h, 12, bg)
		g.strokeRound(card.x+0.5, card.y+0.5, card.w-1, card.h-1, 12, bd, 1)
		g.fillRound(card.x+12, card.y+11, 30, 30, 8, iconBg[i])
		if i == 0 {
			g.strokeRound(card.x+20, card.y+19, 14, 10, 3, iconCol[i], 1.6)
			g.polygon([]float32{card.x + 23, card.y + 28, card.x + 23, card.y + 34, card.x + 29, card.y + 28}, iconCol[i])
		} else {
			drawToolIcon(g, icons[i], card.x+27, card.y+26, iconCol[i])
		}
		g.text(font(uiFamily(), 13, 1), suggestTitles[i], card.x+52, card.y+7, card.w-90, 20, colInk, 0, true)
		g.text(font(uiFamily(), 11.5, 0), suggestDescs[i], card.x+52, card.y+26, card.w-90, 18, colMuted, 0, true)
		// chevron
		g.line(card.x+card.w-22, card.y+21, card.x+card.w-17, card.y+26, colIconFaint, 1.6)
		g.line(card.x+card.w-17, card.y+26, card.x+card.w-22, card.y+31, colIconFaint, 1.6)
		a.addRegion("suggestion", itoa(i), card)
	}

	my := nextY + 3*(cardH+gap) + 16
	modelLine := "当前模型  " + firstNonEmpty(cfg.Model, "未配置") + "   ·   工作区  " + compactPath(a.activeWorkspace(), 46)
	pillW := float32(560)
	if colW-20 < pillW {
		pillW = colW - 20
	}
	if pillW < 120 {
		pillW = 120
	}
	pill := rectF{cx - pillW/2, my, pillW, 30}
	g.fillRound(pill.x, pill.y, pill.w, pill.h, 15, colLayer1)
	g.strokeRound(pill.x+0.5, pill.y+0.5, pill.w-1, pill.h-1, 15, colLineSoft, 1)
	g.fillEllipse(pill.x+14, pill.y+11, 7, 7, colGreen)
	g.text(font(uiFamily(), 11.5, 0), modelLine, pill.x+28, pill.y+6, pill.w-42, 18, colMuted, 1, true)

	hy := my + 42
	if hy < chatR.y+chatR.h-22 {
		g.text(font(uiFamily(), 11.5, 0), "Enter 发送  ·  Shift+Enter 换行  ·  Ctrl+N 新建对话  ·  Ctrl+, 打开设置", cx-320, hy, 640, 18, colFaint, 1, false)
	}
}

func (a *App) paintComposer(g *Graphics) {
	p := a.composerRect()
	// soft shadow + white rounded card
	g.fillRound(p.x, p.y+2, p.w, p.h, 14, 0x0D000000)
	bd := colLine
	if a.editFocus {
		bd = colBorderStrong
	}
	g.fillRound(p.x, p.y, p.w, p.h, 14, colSurface)
	g.strokeRound(p.x+0.5, p.y+0.5, p.w-1, p.h-1, 14, bd, 1)
	a.addRegion("composer", "", p)

	empty := strings.TrimSpace(a.editText()) == ""
	if empty && !a.editFocus {
		g.text(font(uiFamily(), 14.5, 0), composerPlaceholder, p.x+17, p.y+16, p.w-34, 24, colFaint, 0, true)
	}

	// Bottom toolbar row: + button, agent pill, model pill, hint, send/stop.
	rowY := p.y + p.h - 12 - 30
	plusR := rectF{p.x + 12, rowY, 26, 26}
	if a.hoverID == "new_chat" {
		g.fillRound(plusR.x, plusR.y, plusR.w, plusR.h, 13, colLayer2)
	}
	g.strokeRound(plusR.x+0.5, plusR.y+0.5, plusR.w-1, plusR.h-1, 13, colLine, 1)
	pc := colIconMuted
	if a.hoverID == "new_chat" {
		pc = colInk
	}
	g.line(plusR.x+13-5, plusR.y+13, plusR.x+13+5, plusR.y+13, pc, 1.5)
	g.line(plusR.x+13, plusR.y+13-5, plusR.x+13, plusR.y+13+5, pc, 1.5)
	a.addRegion("new_chat", "", plusR)

	// agent pill ("构建", from OpenCode's Build agent)
	agentText := "构建"
	af := font(uiFamily(), 12, 0)
	aw, _ := g.measure(af, agentText)
	ax := plusR.x + plusR.w + 12
	// small spark glyph
	spx, spy := ax+6, rowY+15
	g.line(spx-4, spy, spx+4, spy, colIconMuted, 1.4)
	g.line(spx, spy-4, spx, spy+4, colIconMuted, 1.4)
	g.line(spx-3, spy-3, spx+3, spy+3, colIconMuted, 1.2)
	g.line(spx-3, spy+3, spx+3, spy-3, colIconMuted, 1.2)
	g.text(af, agentText, ax+17, rowY+5, aw+8, 18, colMuted, 0, false)

	// model pill in the composer
	model := firstNonEmpty(a.cfg.Model, "未配置模型")
	mf := font(uiFamily(), 12, 0)
	mw, _ := g.measure(mf, model)
	mx := ax + 17 + aw + 18
	mr := rectF{mx - 8, rowY - 2, mw + 34, 30}
	if a.hoverID == "model" {
		g.fillRound(mr.x, mr.y, mr.w, mr.h, 8, colLayer1)
	}
	g.fillEllipse(mr.x+10, rowY+11, 6, 6, colGreen)
	g.text(mf, model, mr.x+22, rowY+6, mw+8, 18, colInkSoft, 0, true)
	// chevron
	g.line(mr.x+mr.w-16, rowY+12, mr.x+mr.w-12, rowY+16, colIconMuted, 1.4)
	g.line(mr.x+mr.w-12, rowY+16, mr.x+mr.w-8, rowY+12, colIconMuted, 1.4)
	a.addRegion("model", "", mr)

	sess := a.currentSessionCopy()
	streaming := a.isStreamingFor(sess.ID)
	sr := a.sendRect()
	cx, cy := sr.x+sr.w/2, sr.y+sr.h/2

	hint := "Enter 发送 · Shift+Enter 换行"
	hintCol := colFaint
	if streaming {
		hint = "正在生成回答… 点击右侧按钮可停止"
		hintCol = colAmber
	} else if a.anyStreaming() && sess.ID != a.sessionStreamingID() {
		hint = "另一个会话正在生成中，当前会话可继续输入"
	}
	hf := font(uiFamily(), 11.5, 0)
	hw, _ := g.measure(hf, hint)
	hintX := sr.x - 12 - hw
	if hintX > mr.x+mr.w+12 {
		g.text(hf, hint, hintX, rowY+7, hw+6, 18, hintCol, 0, true)
	}

	if streaming {
		bg := colSubmit
		if a.hoverID == "stop" {
			bg = colSubmitHover
		}
		g.fillRound(sr.x, sr.y, sr.w, sr.h, 8, bg)
		g.fillRound(cx-5, cy-5, 10, 10, 2, colSubmitText)
		a.addRegion("stop", "", sr)
	} else {
		enabled := !empty
		bg := colLayer3
		arrowCol := colIconFaint
		if enabled {
			bg = colSubmit
			arrowCol = colSubmitText
			if a.hoverID == "send" {
				bg = colSubmitHover
			}
		}
		g.fillRound(sr.x, sr.y, sr.w, sr.h, 8, bg)
		g.line(cx, cy+5, cx, cy-5, arrowCol, 2.0)
		g.line(cx-4.5, cy-0.5, cx, cy-5, arrowCol, 2.0)
		g.line(cx+4.5, cy-0.5, cx, cy-5, arrowCol, 2.0)
		if enabled {
			a.addRegion("send", "", sr)
		}
	}
}

func (a *App) sessionStreamingID() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.streaming {
		return a.streamSession
	}
	return ""
}

func (a *App) paintToast(g *Graphics) {
	if a.toast == "" || time.Now().After(a.toastUntil) {
		return
	}
	tw, _ := g.measure(font(uiFamily(), 12, 0), a.toast)
	w := tw + 36
	if w < 120 {
		w = 120
	}
	cx := float32(a.width) / 2
	y := a.composerRect().y - 46
	g.fillRound(cx-w/2, y, w, 32, 16, colInk)
	g.text(font(uiFamily(), 12, 0), a.toast, cx-w/2+18, y+7, w-36, 18, colBgBase, 1, false)
}

// --- Rune-style popover panels (sessions list / workspace info) ---------------

func (a *App) paintPanels(g *Graphics) {
	switch a.panelOpen {
	case "sessions":
		a.paintSessionsPanel(g)
	case "workspace":
		a.paintWorkspacePanel(g)
	case "automations":
		a.paintAutomationsPanel(g)
	case "extensions":
		a.paintExtensionsPanel(g)
	}
}

// sessionGroup is one workspace section of the sessions popover: all sessions
// bound to the same project directory (upstream Home's project-scoped list).
type sessionGroup struct {
	Dir      string
	Sessions []tabEntry
}

// groupedTabs groups the visible sessions by workspace directory. The active
// session's workspace comes first; the remaining groups follow by recency.
func groupedTabs(tabs []tabEntry) []sessionGroup {
	var groups []sessionGroup
	for _, t := range tabs {
		idx := -1
		for i := range groups {
			if sameWorkspace(groups[i].Dir, t.Workspace) {
				idx = i
				break
			}
		}
		if idx < 0 {
			groups = append(groups, sessionGroup{Dir: t.Workspace})
			idx = len(groups) - 1
		}
		groups[idx].Sessions = append(groups[idx].Sessions, t)
	}
	return groups
}

func (a *App) paintSessionsPanel(g *Graphics) {
	tabs := a.sessionEntries(true)
	groups := groupedTabs(tabs)
	const groupHeadH = 40
	const rowH = 44
	bodyH := 0
	for _, grp := range groups {
		bodyH += groupHeadH + len(grp.Sessions)*rowH
	}
	ph := float32(40 + bodyH + 46)
	if ph > float32(a.height)-72 {
		ph = float32(a.height) - 72
	}
	if ph < 160 {
		ph = 160
	}
	p := rectF{12, 48, 320, ph}
	g.fillRound(p.x, p.y+2, p.w, p.h, 12, 0x1A000000)
	g.fillRound(p.x, p.y, p.w, p.h, 12, colSurface)
	g.strokeRound(p.x+0.5, p.y+0.5, p.w-1, p.h-1, 12, colLine, 1)
	a.addRegion("panel_bg", "", p)
	g.text(font(uiFamily(), 12, 1), "会话", p.x+16, p.y+12, 100, 18, colMuted, 0, false)
	g.text(font(uiFamily(), 11, 0), itoa(len(tabs))+" 个 · "+itoa(len(groups))+" 个工作区", p.x+p.w-166, p.y+13, 150, 16, colFaint, 2, false)
	listTop := p.y + 40
	limitY := p.y + p.h - 46
	y := listTop
	for _, grp := range groups {
		if y+groupHeadH > limitY {
			break
		}
		// Group header: folder glyph, workspace name and the full path.
		fx, fy := p.x+22, y+20
		g.fillRound(fx-7, fy-5, 7, 4, 1.2, colIconMuted)
		g.fillRound(fx-7, fy-3, 14, 9, 1.8, colIconMuted)
		name := wsLabel(grp.Dir)
		g.text(font(uiFamily(), 12, 1), name, p.x+38, y+7, 120, 18, colInk, 0, true)
		count := itoa(len(grp.Sessions)) + " 个会话"
		g.text(font(uiFamily(), 10.5, 0), count, p.x+p.w-70, y+9, 58, 15, colFaint, 2, false)
		g.text(font("CommitMono", 10.2, 0), compactPath(grp.Dir, 45), p.x+38, y+24, p.w-52, 14, colFaint, 0, true)
		y += groupHeadH
		for _, t := range grp.Sessions {
			if y+rowH-4 > limitY {
				break
			}
			row := rectF{p.x + 8, y, p.w - 16, rowH - 4}
			hover := a.hoverID == "session" && a.hoverArg == t.ID
			if hover || t.Active {
				bg := colLayer1
				if t.Active {
					bg = colLayer2
				}
				g.fillRound(row.x, row.y, row.w, row.h, 8, bg)
			}
			drawBadge(g, row.x+8, row.y+8, 20, 5, sessionBadgeLetter(t.Title), 11, colInk, colBgBase)
			tf := font(uiFamily(), 13, 0)
			if t.Active {
				tf = font(uiFamily(), 13, 1)
			}
			g.text(tf, t.Title, row.x+36, row.y+2, row.w-44, 19, colInk, 0, true)
			sub := formatSessionStamp(t.Updated)
			if t.Running {
				sub = "生成中… · " + sub
			}
			g.text(font(uiFamily(), 11, 0), sub, row.x+36, row.y+19, row.w-44, 16, colFaint, 0, true)
			a.addRegion("session", t.ID, row)
			y += rowH
		}
	}
	// footer: new chat (starts in the active session's workspace)
	g.fillRect(p.x+1, p.y+p.h-42, p.w-2, 1, colLineSoft)
	newRow := rectF{p.x + 8, p.y + p.h - 38, p.w - 16, 32}
	if a.hoverID == "new_chat" {
		g.fillRound(newRow.x, newRow.y, newRow.w, newRow.h, 8, colLayer1)
	}
	g.line(newRow.x+16, newRow.y+16, newRow.x+28, newRow.y+16, colInkSoft, 1.6)
	g.line(newRow.x+22, newRow.y+10, newRow.x+22, newRow.y+22, colInkSoft, 1.6)
	g.text(font(uiFamily(), 12.5, 0), "新建对话", newRow.x+38, newRow.y+7, 160, 18, colInk, 0, false)
	g.text(font(uiFamily(), 10.5, 0), "Ctrl+N", newRow.x+newRow.w-62, newRow.y+8, 52, 16, colFaint, 2, false)
	a.addRegion("new_chat", "", newRow)
}

func (a *App) paintWorkspacePanel(g *Graphics) {
	recent := a.recentWorkspaces()
	ws := a.activeWorkspace()
	maxRecent := len(recent)
	if maxRecent > 4 {
		maxRecent = 4
	}
	recent = recent[:maxRecent]
	entries, readErr := os.ReadDir(ws)
	if readErr == nil {
		sort.SliceStable(entries, func(i, j int) bool {
			if entries[i].IsDir() != entries[j].IsDir() {
				return entries[i].IsDir()
			}
			return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
		})
	}
	fileRows := len(entries)
	if fileRows > 9 {
		fileRows = 9
	}
	if readErr != nil {
		fileRows = 0
	}
	// Dynamic height: header/buttons, recent workspaces, stats, tools, files, footer.
	ph := float32(412 + len(recent)*30 + fileRows*20)
	if readErr != nil {
		ph += 18
	}
	maxH := float32(a.height) - 72
	if ph > maxH {
		ph = maxH
	}
	if ph < 280 {
		ph = 280
	}
	p := rectF{float32(a.width) - 332, 48, 320, ph}
	g.fillRound(p.x, p.y+2, p.w, p.h, 12, 0x1A000000)
	g.fillRound(p.x, p.y, p.w, p.h, 12, colSurface)
	g.strokeRound(p.x+0.5, p.y+0.5, p.w-1, p.h-1, 12, colLine, 1)
	a.addRegion("panel_bg", "", p)
	g.text(font(uiFamily(), 12, 1), "工作区", p.x+16, p.y+12, 100, 18, colMuted, 0, false)
	g.text(font(uiFamily(), 10.5, 0), "各会话可独立选择工作区", p.x+p.w-152, p.y+13, 142, 16, colFaint, 2, false)
	g.text(font("CommitMono", 11.2, 0), compactPath(ws, 44), p.x+16, p.y+34, p.w-32, 16, colInkSoft, 0, true)
	g.fillRect(p.x+14, p.y+56, p.w-28, 1, colLineSoft)

	// Action buttons: pick another project folder / start a session here.
	btnY := p.y + 66
	changeR := rectF{p.x + 14, btnY, 152, 30}
	g.fillRound(changeR.x, changeR.y, changeR.w, changeR.h, 8, colSubmit)
	cfx, cfy := changeR.x+18, changeR.y+15
	g.fillRound(cfx-7, cfy-5, 7, 4, 1.2, colSubmitText)
	g.fillRound(cfx-7, cfy-3, 14, 9, 1.8, colSubmitText)
	g.text(font(uiFamily(), 12, 1), "切换工作区…", changeR.x+32, changeR.y+5, 112, 18, colSubmitText, 0, false)
	a.addRegion("ws_change", "", changeR)

	newR := rectF{p.x + 174, btnY, 132, 30}
	nbg := colLayer1
	if a.hoverID == "ws_new_session" {
		nbg = colLayer2
	}
	g.fillRound(newR.x, newR.y, newR.w, newR.h, 8, nbg)
	g.strokeRound(newR.x+0.5, newR.y+0.5, newR.w-1, newR.h-1, 8, colLine, 1)
	g.line(newR.x+17, newR.y+15, newR.x+29, newR.y+15, colInkSoft, 1.6)
	g.line(newR.x+23, newR.y+9, newR.x+23, newR.y+21, colInkSoft, 1.6)
	g.text(font(uiFamily(), 12, 1), "新建会话", newR.x+36, newR.y+5, 84, 18, colInk, 0, false)
	a.addRegion("ws_new_session", "", newR)

	y := btnY + 30 + 14
	g.text(font(uiFamily(), 11, 1), "最近工作区", p.x+16, y, 120, 16, colFaint, 0, false)
	g.text(font(uiFamily(), 10.5, 0), "点击切换", p.x+p.w-68, y, 54, 16, colFaint, 2, false)
	y += 18
	for _, rws := range recent {
		row := rectF{p.x + 8, y, p.w - 16, 30}
		active := sameWorkspace(rws, ws)
		hov := a.hoverID == "ws_recent" && a.hoverArg == rws
		if active {
			g.fillRound(row.x, row.y, row.w, row.h, 7, colLayer2)
		} else if hov {
			g.fillRound(row.x, row.y, row.w, row.h, 7, colLayer1)
		}
		rfx, rfy := p.x+22, y+15
		g.fillRound(rfx-7, rfy-5, 7, 4, 1.2, colIconMuted)
		g.fillRound(rfx-7, rfy-3, 14, 9, 1.8, colIconMuted)
		tagW := float32(0)
		if active {
			tag := rectF{p.x + p.w - 8 - 40, y + 3, 38, 16}
			g.fillRound(tag.x, tag.y, tag.w, tag.h, 8, colBlueBg)
			g.text(font(uiFamily(), 10, 0), "当前", tag.x, tag.y+2, tag.w, 13, colBlueFg, 1, false)
			tagW = 42
		} else if hov {
			g.text(font(uiFamily(), 10.5, 0), "切换", p.x+p.w-8-34, y+2, 30, 15, colFaint, 2, false)
			tagW = 36
		}
		name := wsLabel(rws)
		nameW, _ := g.measure(font(uiFamily(), 12, 1), name)
		if nameW > 120 {
			nameW = 120
		}
		g.text(font(uiFamily(), 12, 1), name, p.x+36, y+1, nameW+4, 17, colInk, 0, true)
		pathX := p.x + 36 + nameW + 8
		pathW := p.x + p.w - 8 - tagW - pathX
		if pathW > 30 {
			g.text(font("CommitMono", 10.2, 0), compactPath(rws, 36), pathX, y+15, pathW, 14, colFaint, 0, true)
		}
		a.addRegion("ws_recent", rws, row)
		y += 30
	}
	y += 4
	g.fillRect(p.x+14, y, p.w-28, 1, colLineSoft)
	y += 12

	// model + session stats
	sess := a.currentSessionCopy()
	stat := "模型  " + firstNonEmpty(a.cfg.Model, "未配置")
	g.text(font(uiFamily(), 12, 0), stat, p.x+16, y, p.w-32, 18, colInkSoft, 0, true)
	y += 20
	g.text(font(uiFamily(), 11.5, 0), "当前会话  "+itoa(len(sess.Messages))+" 条消息", p.x+16, y, p.w-32, 17, colMuted, 0, true)
	y += 24
	g.text(font(uiFamily(), 11, 1), "内置工具", p.x+16, y, 100, 16, colFaint, 0, false)
	y += 18
	tools := [][2]string{
		{"list_directory", "查看目录"},
		{"read_file", "读取文件"},
		{"write_file", "写入文件"},
		{"run_command", "执行命令"},
		{"load_skill", "加载技能"},
	}
	for _, t := range tools {
		g.fillRound(p.x+16, y+2, 18, 18, 5, colLayer2)
		drawToolIcon(g, t[0], p.x+25, y+11, colInkSoft)
		g.text(font("CommitMono", 11.4, 0), t[0], p.x+42, y+2, 130, 18, colInkSoft, 0, false)
		g.text(font(uiFamily(), 11, 0), t[1], p.x+180, y+2, 100, 18, colFaint, 0, false)
		y += 24
	}
	y += 4
	g.text(font(uiFamily(), 11, 1), "工作区文件", p.x+16, y, 120, 16, colFaint, 0, false)
	y += 18
	// Footer row: open the files pane on the workspace tree.
	footR := rectF{p.x + 8, p.y + p.h - 36, p.w - 16, 30}
	footTop := footR.y - 4
	g.fillRect(p.x+1, footTop, p.w-2, 1, colLineSoft)

	if readErr == nil {
		shown := 0
		for _, e := range entries {
			if shown >= 9 || y+20 > footTop-4 {
				break
			}
			name := e.Name()
			rel := name
			row := rectF{p.x + 8, y, p.w - 16, 20}
			hov := a.hoverID == "ws_open_file" && a.hoverArg == rel
			if hov {
				g.fillRound(row.x, row.y, row.w, row.h, 5, colLayer1)
			}
			if e.IsDir() {
				g.fillRound(p.x+17, y+4, 11, 7, 1.5, colIconFaint)
				g.fillRound(p.x+17, y+8, 11, 5, 1, colIconFaint)
			} else {
				g.strokeRound(p.x+19, y+2, 8, 12, 1.5, colIconFaint, 1.2)
			}
			col := colInkSoft
			if e.IsDir() {
				col = colInk
			}
			if hov {
				col = colInk
			}
			g.text(font("CommitMono", 11.2, 0), name, p.x+38, y+1, p.w-54, 17, col, 0, true)
			if hov {
				g.text(font(uiFamily(), 10.5, 0), "打开", p.x+p.w-54, y+2, 36, 15, colFaint, 2, false)
			}
			a.addRegion("ws_open_file", rel, row)
			y += 20
			shown++
		}
	} else if y+20 <= footTop-4 {
		g.text(font(uiFamily(), 11.5, 0), "无法读取目录", p.x+16, y, p.w-32, 17, colFaint, 0, false)
	}

	if a.hoverID == "ws_browse" {
		g.fillRound(footR.x, footR.y, footR.w, footR.h, 7, colLayer1)
	}
	// folder glyph
	fx, fy := footR.x+16, footR.y+15
	g.fillRound(fx-7, fy-5, 7, 4, 1.2, colIconMuted)
	g.fillRound(fx-7, fy-3, 14, 9, 1.8, colIconMuted)
	g.text(font(uiFamily(), 12, 1), "浏览工作区文件", footR.x+32, footR.y+5, 150, 18, colInk, 0, false)
	g.text(font(uiFamily(), 10.5, 0), "文件面板", footR.x+footR.w-68, footR.y+7, 60, 15, colFaint, 2, false)
	a.addRegion("ws_browse", "", footR)
}

var _ = filepath.Join
