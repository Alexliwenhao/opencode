//go:build windows

package main

import (
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

func (a *App) paintAll(g *Graphics) {
	a.regions = a.regions[:0]
	g.clear(colWhite)
	a.paintSidebar(g)
	a.paintHeader(g)
	a.paintChat(g)
	a.paintComposer(g)
	a.paintToast(g)
}

func (a *App) paintSidebar(g *Graphics) {
	sw := a.sidebarW()
	h := float32(a.height)
	g.fillRect(0, 0, sw, h, colSidebar)
	// very subtle top panel tint
	g.fillRect(0, 0, sw, 76, 0xFF1B1E23)

	// Brand mark
	g.fillRound(22, 22, 36, 36, 11, colWhite)
	g.line(32, 33, 39, 40, colSidebar, 2.6)
	g.line(39, 40, 32, 47, colSidebar, 2.6)
	g.line(43, 47, 51, 47, colAccent, 2.8)
	g.text(font(uiFamily(), 17, 1), "OpenCode", 68, 23, sw-80, 26, colSidebarText, 0, false)
	g.text(font(uiFamily(), 10.5, 0), "Windows 7 Edition", 69, 46, sw-80, 16, colSidebarMute, 0, false)

	// New chat button
	btn := rectF{18, 86, sw - 36, 44}
	bg := colWhite
	if a.hoverID == "new_chat" {
		bg = 0xFFEFF3F8
	}
	g.fillRound(btn.x, btn.y, btn.w, btn.h, 12, bg)
	cx, cy := btn.x+23, btn.y+btn.h/2
	g.line(cx-6, cy, cx+6, cy, colInk, 2.2)
	g.line(cx, cy-6, cx, cy+6, colInk, 2.2)
	g.text(font(uiFamily(), 14, 1), "新建对话", btn.x+42, btn.y+11, 140, 22, colInk, 0, false)
	g.text(font("Segoe UI", 10.5, 0), "Ctrl+N", btn.x+btn.w-64, btn.y+14, 52, 16, colFaint, 2, false)
	a.addRegion("new_chat", "", btn)

	// Sessions header
	g.text(font(uiFamily(), 11.5, 1), "会话", 24, 148, 80, 18, colSidebarMute, 0, false)

	type sessionView struct {
		ID, Title, Preview string
		Updated            int64
		Active, Streaming  bool
		Stamp              string
	}
	var views []sessionView
	a.mu.Lock()
	activeID := a.store.ActiveID
	streamSess := ""
	if a.streaming {
		streamSess = a.streamSession
	}
	for _, s := range a.store.Sessions {
		if s == nil {
			continue
		}
		if !a.hasMessages(*s) && s.ID != activeID {
			continue
		}
		if !a.hasMessages(*s) && s.ID == activeID && len(a.store.Sessions) > 1 {
			continue
		}
		views = append(views, sessionView{
			ID: s.ID, Title: s.Title, Preview: sessionPreview(s), Updated: s.UpdatedAt,
			Active: s.ID == activeID, Streaming: s.ID == streamSess, Stamp: formatSessionStamp(s.UpdatedAt),
		})
	}
	a.mu.Unlock()
	sort.SliceStable(views, func(i, j int) bool { return views[i].Updated > views[j].Updated })

	listTop := float32(170)
	rowH := float32(58)
	gap := float32(4)
	bottomLimit := h - 124
	visible := int((bottomLimit - listTop + gap) / (rowH + gap))
	if visible < 0 {
		visible = 0
	}
	for i, v := range views {
		if i >= visible {
			break
		}
		row := rectF{10, listTop + float32(i)*(rowH+gap), sw - 20, rowH}
		hoverRow := a.hoverArg == v.ID && (a.hoverID == "session" || a.hoverID == "delete_session")
		if v.Active {
			g.fillRound(row.x, row.y, row.w, row.h, 10, colSidebarCard)
			g.fillRound(row.x, row.y+13, 3, row.h-26, 2, 0xFF60A5FA)
		} else if hoverRow {
			g.fillRound(row.x, row.y, row.w, row.h, 10, 0xFF202329)
		}
		titleColor := uint32(0xFFD7DAE0)
		if v.Active {
			titleColor = colWhite
		}
		tf := font(uiFamily(), 13.5, 0)
		if v.Active {
			tf = font(uiFamily(), 13.5, 1)
		}
		titleW := row.w - 34
		if hoverRow || v.Streaming {
			titleW = row.w - 62
		}
		g.text(tf, v.Title, row.x+14, row.y+9, titleW, 21, titleColor, 0, true)
		g.text(font(uiFamily(), 11, 0), v.Preview, row.x+14, row.y+31, row.w-30, 17, colSidebarMute, 0, true)
		a.addRegion("session", v.ID, row)
		if hoverRow {
			del := rectF{row.x + row.w - 32, row.y + 15, 26, 26}
			fill := uint32(0x00000000)
			if a.hoverID == "delete_session" {
				fill = 0xFF3A3F48
			}
			if fill != 0 {
				g.fillRound(del.x, del.y, del.w, del.h, 7, fill)
			}
			g.line(del.x+9, del.y+9, del.x+17, del.y+17, 0xFFCDD3DC, 1.8)
			g.line(del.x+17, del.y+9, del.x+9, del.y+17, 0xFFCDD3DC, 1.8)
			a.addRegion("delete_session", v.ID, del)
		} else if v.Streaming {
			pulse := float32(0.45 + 0.35*float32((a.animTick/3)%2))
			g.fillEllipse(row.x+row.w-24, row.y+24, 8, 8, withAlpha(0xFF60A5FA, uint8(255*pulse)))
		}
	}
	if len(views) > visible && visible >= 0 {
		y := listTop + float32(visible)*(rowH+gap) + 4
		if y < bottomLimit-10 {
			g.text(font(uiFamily(), 10.5, 0), "还有 "+itoa(len(views)-visible)+" 个更早会话", 24, y, sw-40, 16, 0xFF6B7280, 0, false)
		}
	}

	// Model card
	card := rectF{16, h - 112, sw - 32, 50}
	cardBg := uint32(0xFF1F2228)
	if a.hoverID == "model" {
		cardBg = 0xFF272B33
	}
	g.fillRound(card.x, card.y, card.w, card.h, 12, cardBg)
	dot := colGreen
	if a.anyStreaming() {
		dot = 0xFFF59E0B
	}
	g.fillEllipse(card.x+15, card.y+20, 9, 9, dot)
	g.fillEllipse(card.x+15, card.y+20, 9, 9, withAlpha(0xFFFFFFFF, 0)) // no-op, keeps layout stable
	modelName := a.cfg.Model
	if modelName == "" {
		modelName = "未配置模型"
	}
	g.text(font(uiFamily(), 12.5, 1), modelName, card.x+33, card.y+8, card.w-45, 19, colSidebarText, 0, true)
	g.text(font(uiFamily(), 10.5, 0), "当前模型 · 点击配置", card.x+33, card.y+27, card.w-45, 16, colSidebarMute, 0, false)
	a.addRegion("model", "", card)

	// Settings button
	setBtn := rectF{16, h - 54, sw - 32, 38}
	if a.hoverID == "settings" {
		g.fillRound(setBtn.x, setBtn.y, setBtn.w, setBtn.h, 10, 0xFF202329)
	}
	// gear icon
	gx, gy := setBtn.x+19, setBtn.y+19
	g.strokeEllipse(gx-5, gy-5, 10, 10, 0xFFB6BDC9, 1.7)
	g.fillEllipse(gx-2, gy-2, 4, 4, 0xFFB6BDC9)
	for i := 0; i < 8; i++ {
		// small spokes drawn via axis-aligned lines/circles to stay crisp on GDI+
		switch i {
		case 0:
			g.line(gx, gy-10, gx, gy-7, 0xFFB6BDC9, 1.7)
		case 1:
			g.line(gx, gy+7, gx, gy+10, 0xFFB6BDC9, 1.7)
		case 2:
			g.line(gx-10, gy, gx-7, gy, 0xFFB6BDC9, 1.7)
		case 3:
			g.line(gx+7, gy, gx+10, gy, 0xFFB6BDC9, 1.7)
		case 4:
			g.line(gx-7, gy-7, gx-5, gy-5, 0xFFB6BDC9, 1.7)
		case 5:
			g.line(gx+5, gy-5, gx+7, gy-7, 0xFFB6BDC9, 1.7)
		case 6:
			g.line(gx-7, gy+7, gx-5, gy+5, 0xFFB6BDC9, 1.7)
		case 7:
			g.line(gx+5, gy+5, gx+7, gy+7, 0xFFB6BDC9, 1.7)
		}
	}
	g.text(font(uiFamily(), 13, 0), "设置", setBtn.x+43, setBtn.y+9, 120, 21, 0xFFD7DAE0, 0, false)
	g.text(font("Segoe UI", 10.5, 0), "Ctrl+,", setBtn.x+setBtn.w-58, setBtn.y+11, 46, 16, 0xFF6B7280, 2, false)
	a.addRegion("settings", "", setBtn)
}

func (a *App) paintHeader(g *Graphics) {
	sw := a.sidebarW()
	w := float32(a.width)
	g.fillRect(sw, 0, w-sw, a.headerH(), colWhite)
	g.fillRect(sw, a.headerH()-1, w-sw, 1, colLineSoft)

	sess := a.currentSessionCopy()
	title := sess.Title
	if title == "" {
		title = "新对话"
	}
	streaming := a.isStreamingFor(sess.ID)
	pillW := float32(112)
	gearX := w - 28 - 34
	rightLimit := gearX - 18
	titleW := rightLimit - pillW - 20 - (sw + 30)
	if titleW < 120 {
		titleW = 120
	}
	g.text(font(uiFamily(), 17, 1), title, sw+30, 14, titleW, 26, colInk, 0, true)
	ws := compactPath(absWorkspace(a.cfg.Workspace), 58)
	sub := ws + "  ·  " + itoa(len(sess.Messages)) + " 条消息"
	g.text(font(uiFamily(), 11.5, 0), sub, sw+30, 41, titleW, 18, colMuted, 0, true)

	// status pill
	pill := rectF{rightLimit - pillW, 18, pillW, 32}
	g.fillRound(pill.x, pill.y, pill.w, pill.h, 16, 0xFFF3F4F6)
	dotCol := uint32(0xFF22C55E)
	label := "已就绪"
	if streaming {
		label = "生成中…"
		dotCol = 0xFFF59E0B
		t := float32(0.35 + 0.35*float32((a.animTick/2)%2))
		g.fillEllipse(pill.x+15, pill.y+9, 14, 14, withAlpha(0xFFF59E0B, uint8(90*t)))
	} else if a.anyStreaming() {
		label = "后台生成中"
		dotCol = 0xFFF59E0B
	}
	g.fillEllipse(pill.x+13, pill.y+12, 8, 8, dotCol)
	g.text(font(uiFamily(), 11.5, 1), label, pill.x+27, pill.y+7, pill.w-34, 19, colInkSoft, 0, false)

	// settings gear button
	gb := rectF{gearX, 17, 34, 34}
	if a.hoverID == "settings" {
		g.fillRound(gb.x, gb.y, gb.w, gb.h, 9, colPanel)
	}
	g.strokeRound(gb.x+0.5, gb.y+0.5, gb.w-1, gb.h-1, 9, colLineSoft, 1)
	drawGear(g, gb.x+17, gb.y+17, 6.5, colInkSoft)
	a.addRegion("settings", "", gb)
}

func drawGear(g *Graphics, cx, cy, r float32, col uint32) {
	g.strokeEllipse(cx-r*0.62, cy-r*0.62, r*1.24, r*1.24, col, 1.7)
	g.fillEllipse(cx-2, cy-2, 4, 4, col)
	g.line(cx, cy-r*1.42, cx, cy-r*0.88, col, 1.8)
	g.line(cx, cy+r*0.88, cx, cy+r*1.42, col, 1.8)
	g.line(cx-r*1.42, cy, cx-r*0.88, cy, col, 1.8)
	g.line(cx+r*0.88, cy, cx+r*1.42, cy, col, 1.8)
	d := r * 0.78
	g.line(cx-d, cy-d, cx-d*0.55, cy-d*0.55, col, 1.8)
	g.line(cx+d, cy-d, cx+d*0.55, cy-d*0.55, col, 1.8)
	g.line(cx-d, cy+d, cx-d*0.55, cy+d*0.55, col, 1.8)
	g.line(cx+d, cy+d, cx+d*0.55, cy+d*0.55, col, 1.8)
}

func compactPath(p string, maxRunes int) string {
	r := []rune(p)
	if len(r) <= maxRunes {
		return p
	}
	keep := maxRunes - 1
	if keep < 8 {
		keep = 8
	}
	return "…" + string(r[len(r)-keep:])
}

func (a *App) paintChat(g *Graphics) {
	chatR := a.chatRect()
	g.fillRect(chatR.x, chatR.y, chatR.w, chatR.h, colWhite)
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
	contentH := total + 24 + 26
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
	y := chatR.y + 24 - a.scrollY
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

	// Slim custom scrollbar
	if a.scrollMax > 0 {
		track := rectF{chatR.x + chatR.w - 10, chatR.y + 10, 6, chatR.h - 20}
		g.fillRound(track.x, track.y, track.w, track.h, 3, 0xFFF3F4F6)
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
		col := uint32(0xFFCBD1D9)
		if a.dragScroll {
			col = 0xFF9CA3AF
		}
		g.fillRound(track.x, thumbY, track.w, thumbH, 3, col)
	}
}

func (a *App) paintUserMessage(g *Graphics, m Message, colX, colW, y float32) {
	lines, bw, bh := a.userBubble(g, m.Content, colW)
	bx := colX + colW - bw
	g.fillRound(bx, y+2, bw, bh, 16, withAlpha(0xFF2563EB, 26))
	g.fillRound(bx, y, bw, bh, 16, colAccent)
	fBase := fontForStyle(styleNormal, bodySpec)
	for i, line := range lines {
		ly := y + 11 + float32(i)*24
		for _, sp := range line.spans {
			ty := ly + (24-fBase.px*1.3)/2
			g.text(fBase, sp.text, bx+14+sp.x, ty, sp.w+8, 24, colWhite, 0, false)
		}
	}
}

func (a *App) paintAssistantMessage(g *Graphics, m Message, colX, colW, y float32, streaming bool) {
	// avatar
	ax, ay := colX, y+1
	g.fillEllipse(ax, ay+1, 32, 32, withAlpha(0xFF111827, 24))
	g.fillEllipse(ax, ay, 32, 32, colInk)
	g.line(ax+9, ay+11, ax+14, ay+16, colWhite, 2.0)
	g.line(ax+14, ay+16, ax+9, ay+21, colWhite, 2.0)
	g.line(ax+18, ay+21, ax+24, ay+21, 0xFF60A5FA, 2.2)

	textX := colX + 44
	textW := colW - 44
	// header row
	g.text(font(uiFamily(), 13.5, 1), "OpenCode", textX, y-2, 86, 20, colInk, 0, false)
	g.text(font("Segoe UI", 10.5, 0), formatClock(m.CreatedAt), textX+76, y+1, 60, 16, colFaint, 0, false)
	if m.Error {
		badge := rectF{textX + textW - 66, y + 1, 62, 20}
		g.fillRound(badge.x, badge.y, badge.w, badge.h, 10, 0xFFFEE2E2)
		g.text(font(uiFamily(), 10.5, 1), "请求失败", badge.x+8, badge.y+3, 50, 15, 0xFFB91C1C, 0, false)
	}

	l := a.assistantMessageLayout(g, m, colW, streaming)
	yCur := y + 23

	// reasoning toggle
	if m.Reasoning != "" {
		row := rectF{textX, yCur, textW, 28}
		if a.hoverID == "reasoning" && a.hoverArg == m.ID {
			g.fillRound(row.x, row.y, row.w, row.h, 7, colReasonBg)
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
			drawThinkingDots(g, textX+140, yCur+11, a.spinTick, colAccent)
		}
		a.addRegion("reasoning", m.ID, row)
		yCur += 28
		if l.reasoningExpanded {
			boxY := yCur
			g.fillRound(textX, boxY, textW, l.reasonBoxH, 10, colReasonBg)
			g.strokeRound(textX+0.5, boxY+0.5, textW-1, l.reasonBoxH-1, 10, colLineSoft, 1)
			g.fillRound(textX, boxY+10, 3, l.reasonBoxH-20, 1.5, 0xFF93C5FD)
			for i, line := range l.reasonLines {
				ly := boxY + 10 + float32(i)*reasonSpec.lineH
				drawLineSpans(g, line, textX+16, ly, reasonSpec, 0xFF6B7280, reasonSpec.lineH)
			}
			yCur += l.reasonBoxH + 8
		} else {
			yCur += 4
		}
	}

	bodyStart := yCur
	if m.Error {
		g.fillRound(textX, bodyStart, textW, l.bodyH, 12, 0xFFFEF2F2)
		g.strokeRound(textX+0.5, bodyStart+0.5, textW-1, l.bodyH-1, 12, 0xFFFECACA, 1)
		fBase := fontForStyle(styleNormal, bodySpec)
		for i, line := range l.errorLines {
			ly := bodyStart + 12 + float32(i)*26
			for _, sp := range line.spans {
				g.text(fBase, sp.text, textX+12+sp.x, ly+(26-fBase.px*1.3)/2, sp.w+8, 26, 0xFFB91C1C, 0, false)
			}
		}
		yCur += l.bodyH
	} else {
		curX, curY, cursorValid := a.paintBlocks(g, l.blocks, textX, bodyStart, textW, 0xFF1F2937)
		yCur = bodyStart + l.bodyH
		emptyContent := strings.TrimSpace(m.Content) == "" && len(m.ToolCalls) == 0
		if emptyContent {
			if streaming {
				g.text(font(uiFamily(), 12.5, 0), "正在思考", textX, bodyStart+6, 70, 20, colMuted, 0, false)
				drawThinkingDots(g, textX+62, bodyStart+15, a.spinTick, colAccent)
			} else if m.Reasoning == "" {
				g.text(font(uiFamily(), 12.5, 0), "（没有文本内容）", textX, bodyStart+4, 240, 20, colFaint, 0, false)
			}
		} else if streaming && cursorValid && a.blinkOn {
			g.fillRound(curX+3, curY+4, 7, 18, 2, colAccent)
		} else if streaming && strings.TrimSpace(m.Content) != "" && !cursorValid {
			// last block was code/tool; show a small activity dot under it
			drawThinkingDots(g, textX, bodyStart+l.bodyH-16, a.spinTick, colAccent)
		}
	}
	if l.stoppedH > 0 {
		label := "已停止生成"
		g.text(font(uiFamily(), 11.5, 0), "■ "+label, textX, yCur+4, 140, 18, colFaint, 0, false)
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
		ty := y + (lineH-f.px*1.3)/2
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
					ty := curY + (bodySpec.lineH-fb.px*1.3)/2
					g.fillEllipse(x+b.indent-13, ty+fb.px*0.48, 5, 5, colAccent)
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
					ty := curY + (bodySpec.lineH-fb.px*1.3)/2
					g.text(fbold, b.marker, x+b.indent-38, ty, 30, bodySpec.lineH, colMuted, 2, false)
				}
				drawLineSpans(g, line, x+b.indent, curY, bodySpec, normalColor, bodySpec.lineH)
				cursorX = x + b.indent + line.width
				cursorY = curY
				cursorValid = true
				curY += bodySpec.lineH
			}
		case blkQuote:
			g.fillRound(x+1, curY+2, 3, b.height-4, 1.5, 0xFF93C5FD)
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
	// body background
	g.fillRound(x, y, w, h, 10, colCodeBg)
	// header bar (rounded on top, square at the bottom)
	g.fillRound(x, y, w, 34, 10, colCodeHead)
	g.fillRect(x, y+22, w, 12, colCodeHead)
	lang := b.lang
	if lang == "" {
		lang = "code"
	}
	g.text(font("Consolas", 11.5, 1), strings.ToLower(lang), x+14, y+6, w-100, 18, colCodeMuted, 0, false)
	// three window dots on the right for a familiar code-card feel
	g.fillEllipse(x+w-38, y+11, 6, 6, 0xFF475569)
	g.fillEllipse(x+w-26, y+11, 6, 6, 0xFF475569)
	g.fillEllipse(x+w-14, y+11, 6, 6, 0xFF475569)

	st := g.save()
	g.clipRect(x+1, y+36, w-2, h-37)
	f := codeFont(13.2, false)
	lineH := float32(20)
	startY := y + 36 + 8
	for i, cl := range b.code {
		ly := startY + float32(i)*lineH
		sx := x + 14
		ty := ly + (lineH-f.px*1.3)/2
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
	// subtle inner border
	g.strokeRound(x+0.5, y+0.5, w-1, h-1, 10, 0xFF1F2A3C, 1)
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
	default:
		g.fillEllipse(cx-4, cy-4, 8, 8, col)
	}
}

func (a *App) paintToolBlock(g *Graphics, call ToolCall, info toolInfo, x, y, w float32) {
	h := info.height
	g.fillRound(x, y, w, h, 10, 0xFFFAFBFC)
	border := colLine
	if info.isError {
		border = 0xFFFECACA
	}
	g.strokeRound(x+0.5, y+0.5, w-1, h-1, 10, border, 1)
	// icon square
	g.fillRound(x+12, y+13, 24, 24, 7, colAccentSoft)
	drawToolIcon(g, call.Name, x+24, y+25, colAccent)
	g.text(font(uiFamily(), 12.5, 1), info.display, x+44, y+17, 90, 20, colInk, 0, false)
	dw, _ := g.measure(font(uiFamily(), 12.5, 1), info.display)
	g.text(font(uiFamily(), 11.5, 0), info.summary, x+44+dw+10, y+18, w-(44+dw+10)-56, 18, colMuted, 0, true)
	// status label right
	if info.pending {
		drawThinkingDots(g, x+w-40, y+22, a.spinTick, colAmber)
	} else if info.isError {
		g.fillRound(x+w-56, y+15, 44, 21, 10, 0xFFFEE2E2)
		g.text(font(uiFamily(), 10.5, 1), "失败", x+w-46, y+18, 30, 15, 0xFFB91C1C, 0, false)
	} else {
		g.fillRound(x+w-56, y+15, 44, 21, 10, 0xFFDCFCE7)
		g.text(font(uiFamily(), 10.5, 1), "完成", x+w-46, y+18, 30, 15, 0xFF15803D, 0, false)
	}
	if len(info.lines) > 0 {
		// divider under header
		g.fillRect(x+12, y+41, w-24, 1, colLineSoft)
		f := codeFont(12.4, false)
		col := uint32(0xFF475569)
		if info.isError {
			col = 0xFFB91C1C
		} else if info.pending {
			col = colMuted
		}
		for i, line := range info.lines {
			ly := y + 48 + float32(i)*17
			g.text(f, line, x+14, ly, w-28, 18, col, 0, true)
		}
	}
}

var suggestTitles = []string{"自我介绍", "写一个示例", "探索工作区"}
var suggestDescs = []string{"你好，请介绍一下你的能力", "用 Go 写一个 Hello World 并解释", "列出工作区文件并说明项目结构"}
var suggestPrompts = []string{
	"你好，请用中文简单介绍一下你自己，以及你能帮我做什么。",
	"请用 Go 写一个 Hello World 程序，并解释每一行代码。",
	"请使用 list_directory 工具列出当前工作区的文件，并简要说明这个项目的目录结构。",
}

func (a *App) paintWelcome(g *Graphics, chatR rectF, colX, colW float32) {
	cx := colX + colW/2
	baseY := chatR.y + 24
	if chatR.h > 620 {
		baseY = chatR.y + (chatR.h-560)/2
	}
	// Logo
	lx, ly := cx-34, baseY
	g.fillRound(lx+3, ly+6, 68, 68, 20, withAlpha(0xFF111827, 22))
	g.fillRound(lx, ly, 68, 68, 20, colInk)
	g.line(lx+20, ly+22, lx+33, ly+34, colWhite, 3.4)
	g.line(lx+33, ly+34, lx+20, ly+46, colWhite, 3.4)
	g.line(lx+39, ly+46, lx+51, ly+46, 0xFF60A5FA, 3.6)

	g.text(font("Segoe UI", 27, 1), "OpenCode for Windows 7", cx-360, baseY+88, 720, 40, colInk, 1, false)
	g.text(font(uiFamily(), 13.5, 0), "原生桌面 AI 编程助手  ·  对话 / Markdown / 代码高亮 / 本地工具", cx-360, baseY+132, 720, 22, colMuted, 1, true)

	cfg := a.cfg
	needsSetup := cfg.APIKey == "" && strings.Contains(cfg.BaseURL, "api.openai.com")
	nextY := baseY + 170
	if needsSetup {
		bw := float32(560)
		banner := rectF{cx - bw/2, nextY, bw, 46}
		g.fillRound(banner.x, banner.y, banner.w, banner.h, 12, 0xFFFFFBEB)
		g.strokeRound(banner.x+0.5, banner.y+0.5, banner.w-1, banner.h-1, 12, 0xFFFDE68A, 1)
		g.fillEllipse(banner.x+16, banner.y+18, 9, 9, colAmber)
		g.text(font(uiFamily(), 12.5, 0), "尚未配置模型 API，请先在设置中填写 API 地址、密钥和模型", banner.x+34, banner.y+13, banner.w-150, 20, 0xFF92400E, 0, false)
		btn := rectF{banner.x + banner.w - 102, banner.y + 8, 90, 30}
		g.fillRound(btn.x, btn.y, btn.w, btn.h, 8, colAmber)
		g.text(font(uiFamily(), 12, 1), "打开设置", btn.x+12, btn.y+6, 70, 18, colWhite, 0, false)
		a.addRegion("settings", "", btn)
		nextY += 64
	}

	// suggestion cards
	cardsW := float32(840)
	if colW-20 < cardsW {
		cardsW = colW - 20
	}
	gap := float32(14)
	cw := (cardsW - 2*gap) / 3
	startX := cx - cardsW/2
	cardH := float32(98)
	for i := 0; i < 3; i++ {
		card := rectF{startX + float32(i)*(cw+gap), nextY, cw, cardH}
		hover := a.hoverID == "suggestion" && a.hoverArg == itoa(i)
		bg := uint32(0xFFFFFFFF)
		bd := colLine
		if hover {
			bg = 0xFFF8FAFF
			bd = colAccent
		}
		g.fillRound(card.x, card.y+2, card.w, card.h, 14, withAlpha(0xFF111827, 10))
		g.fillRound(card.x, card.y, card.w, card.h, 14, bg)
		g.strokeRound(card.x+0.5, card.y+0.5, card.w-1, card.h-1, 14, bd, 1)
		iconCol := []uint32{colAccent, 0xFF16A34A, 0xFFD97706}[i]
		iconBg := []uint32{colAccentSoft, 0xFFECFDF5, 0xFFFFFBEB}[i]
		g.fillRound(card.x+14, card.y+15, 32, 32, 9, iconBg)
		drawToolIcon(g, []string{"", "write_file", "list_directory"}[i], card.x+30, card.y+31, iconCol)
		if i == 0 {
			// chat bubble icon for the first card
			g.strokeRound(card.x+21, card.y+21, 16, 12, 4, iconCol, 1.6)
			g.polygon([]float32{card.x + 24, card.y + 32, card.x + 24, card.y + 38, card.x + 31, card.y + 32}, iconCol)
		}
		g.text(font(uiFamily(), 13.5, 1), suggestTitles[i], card.x+54, card.y+15, card.w-66, 21, colInk, 0, true)
		g.text(font(uiFamily(), 11.5, 0), suggestDescs[i], card.x+54, card.y+38, card.w-64, 36, colMuted, 0, true)
		g.text(font(uiFamily(), 11, 0), "点击发送", card.x+16, card.y+70, 80, 16, colFaint, 0, false)
		a.addRegion("suggestion", itoa(i), card)
	}
	// model + workspace line
	my := nextY + cardH + 22
	modelLine := "当前模型  " + firstNonEmpty(cfg.Model, "未配置") + "   ·   工作区  " + compactPath(absWorkspace(cfg.Workspace), 46)
	pillW := float32(520)
	if colW-20 < pillW {
		pillW = colW - 20
	}
	pill := rectF{cx - pillW/2, my, pillW, 32}
	g.fillRound(pill.x, pill.y, pill.w, pill.h, 16, 0xFFF7F8FA)
	g.fillEllipse(pill.x+16, pill.y+12, 8, 8, colGreen)
	g.text(font(uiFamily(), 11.5, 0), modelLine, pill.x+32, pill.y+7, pill.w-46, 19, colMuted, 1, true)

	hy := my + 46
	if hy < chatR.y+chatR.h-26 {
		g.text(font(uiFamily(), 11.5, 0), "Enter 发送   ·   Shift+Enter 换行   ·   Ctrl+N 新建对话   ·   Ctrl+, 打开设置", cx-330, hy, 660, 18, colFaint, 1, false)
	}
}

func (a *App) paintComposer(g *Graphics) {
	p := a.composerRect()
	sw := a.sidebarW()
	g.fillRect(sw, p.y-10, float32(a.width)-sw, float32(a.height)-p.y+10, colWhite)
	// soft shadow + panel
	g.fillRound(p.x, p.y+3, p.w, p.h, 18, withAlpha(0xFF111827, 14))
	bd := colLine
	if a.editFocus {
		bd = colAccent
	}
	g.fillRound(p.x, p.y, p.w, p.h, 18, colWhite)
	g.strokeRound(p.x+0.75, p.y+0.75, p.w-1.5, p.h-1.5, 18, bd, 1.5)

	a.addRegion("composer", "", p)

	empty := strings.TrimSpace(a.editText()) == ""
	if empty {
		ph := "询问 OpenCode…  例如：帮我写一个 Go 程序"
		if !a.editFocus {
			ph = "输入你的问题，按 Enter 发送…"
		}
		g.text(font(uiFamily(), 14.5, 0), ph, p.x+22, p.y+19, p.w-60, 24, colFaint, 0, false)
	}

	sess := a.currentSessionCopy()
	streaming := a.isStreamingFor(sess.ID)
	hint := "Enter 发送  ·  Shift+Enter 换行"
	hintCol := colFaint
	if streaming {
		hint = "正在生成回答…  点击右侧按钮可停止"
		hintCol = 0xFFB45309
	} else if a.anyStreaming() && sess.ID != a.sessionStreamingID() {
		hint = "另一个会话正在生成中，当前会话可继续输入"
	}
	g.text(font(uiFamily(), 11.5, 0), hint, p.x+20, p.y+81, p.w-100, 18, hintCol, 0, false)

	sr := a.sendRect()
	cx, cy := sr.x+sr.w/2, sr.y+sr.h/2
	if streaming {
		bg := colInk
		if a.hoverID == "stop" {
			bg = 0xFF374151
		}
		g.fillRound(sr.x, sr.y, sr.w, sr.h, 20, bg)
		g.fillRound(cx-6, cy-6, 12, 12, 2.5, colWhite)
		a.addRegion("stop", "", sr)
	} else {
		enabled := !empty
		bg := uint32(0xFFE5E7EB)
		arrowCol := uint32(0xFF9CA3AF)
		if enabled {
			bg = colAccent
			arrowCol = colWhite
			if a.hoverID == "send" {
				bg = 0xFF1D4ED8
			}
		}
		g.fillRound(sr.x, sr.y, sr.w, sr.h, 20, bg)
		g.line(cx, cy+6, cx, cy-6, arrowCol, 2.3)
		g.line(cx-5.5, cy-1, cx, cy-6.5, arrowCol, 2.3)
		g.line(cx+5.5, cy-1, cx, cy-6.5, arrowCol, 2.3)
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
	cx := a.sidebarW() + (float32(a.width)-a.sidebarW())/2
	y := a.composerRect().y - 48
	g.fillRound(cx-w/2, y, w, 32, 16, 0xF01F2937)
	g.text(font(uiFamily(), 12, 0), a.toast, cx-w/2+18, y+7, w-36, 18, colWhite, 1, false)
}
