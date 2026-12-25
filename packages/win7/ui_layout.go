//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

type rectF struct {
	x, y, w, h float32
}

func (r rectF) contains(px, py int) bool {
	return float32(px) >= r.x && float32(px) <= r.x+r.w && float32(py) >= r.y && float32(py) <= r.y+r.h
}

func (r rectF) inset(d float32) rectF {
	return rectF{r.x + d, r.y + d, r.w - 2*d, r.h - 2*d}
}

type toolInfo struct {
	display string
	summary string
	lines   []string
	pending bool
	isError bool
	height  float32
}

func toolDisplayName(name string) string {
	switch name {
	case "list_directory":
		return "查看目录"
	case "read_file":
		return "读取文件"
	case "write_file":
		return "写入文件"
	case "run_command":
		return "执行命令"
	}
	return name
}

func describeTool(g *Graphics, call ToolCall, res *ToolResult, width float32) toolInfo {
	info := toolInfo{display: toolDisplayName(call.Name), pending: res == nil}
	var args map[string]interface{}
	_ = json.Unmarshal([]byte(call.Arguments), &args)
	if args != nil {
		if v, ok := args["path"].(string); ok && v != "" {
			info.summary = v
		} else if v, ok := args["command"].(string); ok && v != "" {
			info.summary = v
		}
	}
	if info.summary == "" && call.Arguments != "" {
		info.summary = call.Arguments
	}
	info.summary = strings.Join(strings.Fields(info.summary), " ")
	if utf8.RuneCountInString(info.summary) > 72 {
		info.summary = string([]rune(info.summary)[:72]) + "…"
	}
	if res == nil {
		info.lines = []string{"正在执行…"}
		info.height = 12 + 24 + 6 + 17 + 8
		return info
	}
	info.isError = res.Error
	text := strings.ReplaceAll(res.Content, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimRight(text, "\n")
	all := strings.Split(text, "\n")
	maxLines := 6
	if len(all) > maxLines {
		all = all[:maxLines]
		all = append(all, fmt.Sprintf("… 还有 %d 行输出", len(strings.Split(text, "\n"))-maxLines))
	}
	info.lines = all
	if len(info.lines) == 0 {
		info.lines = []string{"(no output)"}
	}
	info.height = 12 + 24 + 6 + float32(len(info.lines))*17 + 8
	return info
}

func (a *App) sidebarW() float32 {
	if a.width < 1000 {
		return 236
	}
	return 272
}

func (a *App) headerH() float32 { return 68 }

func (a *App) composerRect() rectF {
	m := float32(24)
	if a.width < 1000 {
		m = 18
	}
	sw := a.sidebarW()
	h := float32(116)
	y := float32(a.height) - h - 16
	return rectF{sw + m, y, float32(a.width) - sw - 2*m, h}
}

func (a *App) editRect() rectF {
	p := a.composerRect()
	return rectF{p.x + 18, p.y + 10, p.w - 36, 48}
}

func (a *App) sendRect() rectF {
	p := a.composerRect()
	s := float32(40)
	return rectF{p.x + p.w - 14 - s, p.y + p.h - 11 - s, s, s}
}

func (a *App) chatRect() rectF {
	sw := a.sidebarW()
	top := a.headerH()
	bottom := a.composerRect().y - 4
	return rectF{sw, top, float32(a.width) - sw, bottom - top}
}

func (a *App) column() (float32, float32) {
	c := a.chatRect()
	x := c.x + 30
	w := c.w - 30 - 30 - 12
	if w > 900 {
		// Keep the column readable on very wide displays while staying left aligned with the header.
		w = 900
	}
	if w < 100 {
		w = 100
	}
	return x, w
}

func (a *App) addRegion(id, arg string, r rectF) {
	a.regions = append(a.regions, hitRegion{id: id, arg: arg, rect: r})
}

func (a *App) hitTest(px, py int) (hitRegion, bool) {
	for i := len(a.regions) - 1; i >= 0; i-- {
		if a.regions[i].rect.contains(px, py) {
			return a.regions[i], true
		}
	}
	return hitRegion{}, false
}

func (a *App) scrollToBottom() {
	a.scrollTarget = a.scrollMax
	a.scrollY = a.scrollMax
	a.autoScroll = true
}

func (a *App) currentSessionCopy() Session {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.ensureActiveLocked()
	cp := *s
	cp.Messages = append([]Message(nil), s.Messages...)
	return cp
}

// assistantMessageLayout computes the full vertical layout of one assistant
// message. Results are cached per (message revision, width, reasoning state).
func (a *App) assistantMessageLayout(g *Graphics, m Message, colWidth float32, streaming bool) *msgLayout {
	open := a.reasoningOpen[m.ID]
	key := m.ID + "|" + itoa(m.Rev) + "|" + itoa(int(colWidth*2)) + "|" + boolBit(open) + "|" + boolBit(streaming) + "|" + boolBit(m.Error)
	if l, ok := a.layoutCache[key]; ok {
		return l
	}
	width := colWidth - 32 - 12
	if width < 160 {
		width = 160
	}
	l := &msgLayout{key: key, width: colWidth, hasVisible: true}
	if m.Reasoning != "" {
		l.reasoningExpanded = open
		l.reasonH = 28
		if open {
			lines := wrapPlainStyled(g, m.Reasoning, width-28, reasonSpec, styleNormal, styleBold)
			l.reasonLines = lines
			l.reasonBoxH = float32(len(lines))*reasonSpec.lineH + 20
			l.reasonH += l.reasonBoxH + 8
		} else {
			l.reasonH += 4
		}
	}
	if m.Error {
		l.isError = true
		lines := wrapSpans(g, []inlineSpan{{text: m.Content, style: styleNormal}}, width-24, bodySpec)
		l.errorLines = lines
		l.bodyH = float32(len(lines))*26 + 24
	} else {
		if strings.TrimSpace(m.Content) != "" {
			l.blocks = parseMarkdownBlocks(g, m.Content, width, colInk)
		}
		if len(m.ToolCalls) > 0 {
			for _, call := range m.ToolCalls {
				var res *ToolResult
				for i := range m.ToolResults {
					if m.ToolResults[i].CallID == call.ID {
						res = &m.ToolResults[i]
						break
					}
				}
				info := describeTool(g, call, res, width)
				l.blocks = append(l.blocks, mdBlock{
					kind: blkTool, height: info.height, marginTop: 10, marginBottom: 4,
					toolCall: call, toolResult: res,
				})
			}
		}
		for _, b := range l.blocks {
			l.bodyH += b.height + b.marginTop + b.marginBottom
		}
		if strings.TrimSpace(m.Content) == "" && len(m.ToolCalls) == 0 {
			if streaming {
				l.bodyH += 34
			} else if m.Reasoning == "" {
				l.bodyH += 30
			} else if !open {
				l.bodyH += 4
			}
		}
		if streaming && strings.TrimSpace(m.Content) != "" {
			// room for the cursor on the last line is inline; no extra height
			l.bodyH += 4
		}
		if m.Stopped {
			l.stoppedH = 24
		}
	}
	l.totalH = l.reasonH + l.bodyH + l.stoppedH
	// Bound cache size while streaming.
	if len(a.layoutCache) > 160 {
		a.layoutCache = map[string]*msgLayout{}
	}
	a.layoutCache[key] = l
	return l
}

func wrapPlainStyled(g *Graphics, text string, maxW float32, base fontSpec, normal, bold spanStyle) []textLine {
	var spans []inlineSpan
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if len(spans) > 0 {
			spans = append(spans, inlineSpan{text: "\n", style: normal})
		}
		spans = append(spans, inlineSpan{text: line, style: normal})
	}
	return wrapSpans(g, spans, maxW, base)
}

func boolBit(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func (a *App) userBubble(g *Graphics, text string, colWidth float32) (lines []textLine, bubbleW, bubbleH float32) {
	maxW := colWidth * 0.72
	if maxW > 600 {
		maxW = 600
	}
	if maxW < 200 {
		maxW = 200
	}
	spans := []inlineSpan{{text: text, style: styleNormal}}
	lines = wrapSpans(g, spans, maxW-28, bodySpec)
	w := float32(0)
	for _, l := range lines {
		if l.width > w {
			w = l.width
		}
	}
	if w < 24 {
		w = 24
	}
	bubbleW = w + 28
	bubbleH = float32(len(lines))*24 + 22
	return
}

func (a *App) hasMessages(s Session) bool {
	for _, m := range s.Messages {
		if m.Role == "user" || (m.Role == "assistant" && (m.Content != "" || m.Reasoning != "" || len(m.ToolCalls) > 0)) {
			return true
		}
	}
	return false
}

func formatClock(ms int64) string {
	if ms == 0 {
		return ""
	}
	return time.UnixMilli(ms).Format("15:04")
}

func formatSessionStamp(ms int64) string {
	if ms == 0 {
		return ""
	}
	t := time.UnixMilli(ms)
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return "今天 " + t.Format("15:04")
	}
	if t.Year() == now.Year() {
		return t.Format("01-02 15:04")
	}
	return t.Format("2006-01-02")
}

func sessionPreview(s *Session) string {
	for i := len(s.Messages) - 1; i >= 0; i-- {
		m := s.Messages[i]
		if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
			return "你: " + oneLine(m.Content, 22)
		}
	}
	return "开始新的对话"
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}
