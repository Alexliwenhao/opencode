//go:build windows

package main

import (
	"regexp"
	"strings"
	"unicode"
)

type spanStyle int

const (
	styleNormal spanStyle = iota
	styleBold
	styleItalic
	styleCode
	styleBoldCode
)

type inlineSpan struct {
	text  string
	style spanStyle
}

type lineSpan struct {
	text  string
	style spanStyle
	x     float32
	w     float32
}

type textLine struct {
	spans []lineSpan
	width float32
}

type codeSpan struct {
	text  string
	color uint32
}

type codeLine struct {
	spans []codeSpan
}

type blockKind int

const (
	blkParagraph blockKind = iota
	blkHeading
	blkCode
	blkBullet
	blkNumber
	blkQuote
	blkDivider
	blkTool
)

type mdBlock struct {
	kind         blockKind
	lines        []textLine
	code         []codeLine
	lang         string
	raw          string
	level        int
	marker       string
	indent       float32
	height       float32
	marginTop    float32
	marginBottom float32
	toolCall     ToolCall
	toolResult   *ToolResult
}

type fontSpec struct {
	size   float32
	lineH  float32
	family string
	bold   bool
	italic bool
}

type msgLayout struct {
	key               string
	width             float32
	blocks            []mdBlock
	totalH            float32
	hasVisible        bool
	reasonH           float32
	reasoningExpanded bool
	reasonLines       []textLine
	reasonBoxH        float32
	errorLines        []textLine
	isError           bool
	bodyH             float32
	stoppedH          float32
}

var (
	bodySpec   = fontSpec{size: 14.5, lineH: 25, family: "Inter"}
	reasonSpec = fontSpec{size: 13, lineH: 21, family: "Inter"}
)

// uiFamily is the UI typeface of OpenCode's native desktop client (embedded
// from packages/desktop/apps/desktop/assets/fonts/InterVariable.ttf).
func uiFamily() string {
	return "Inter"
}

// codeFont uses CommitMono, the monospace font shipped with OpenCode Desktop
// (packages/desktop/apps/desktop/assets/fonts/CommitMono-*.otf).
func codeFont(px float32, bold bool) *Font {
	st := 0
	if bold {
		st = 1
	}
	return font("CommitMono", px, st)
}

func fontForStyle(style spanStyle, base fontSpec) *Font {
	family := base.family
	if family == "" {
		family = uiFamily()
	}
	switch style {
	case styleBold, styleBoldCode:
		if style == styleBoldCode {
			return codeFont(base.size*0.88, true)
		}
		return font(family, base.size, 1)
	case styleItalic:
		return font(family, base.size, 2)
	case styleCode:
		return codeFont(base.size*0.88, false)
	}
	st := 0
	if base.bold {
		st = 1
	}
	return font(family, base.size, st)
}

func spanColor(style spanStyle, base fontSpec, normalColor uint32) uint32 {
	switch style {
	case styleCode, styleBoldCode:
		return colAccent
	}
	return normalColor
}

func measureUnits(g *Graphics, text string, base fontSpec) float32 {
	// Used only by tests/debugging.
	f := fontForStyle(styleNormal, base)
	w, _ := g.measure(f, text)
	return w
}

// parseInline turns a line of Markdown into styled spans. It intentionally
// supports the common subset models actually emit, keeping the visual result
// predictable on the Windows 7 GDI+ text stack.
func parseInline(s string) []inlineSpan {
	var out []inlineSpan
	var buf strings.Builder
	flush := func(style spanStyle) {
		if buf.Len() > 0 {
			out = append(out, inlineSpan{text: buf.String(), style: style})
			buf.Reset()
		}
	}
	runes := []rune(s)
	for i := 0; i < len(runes); {
		r := runes[i]
		if r == '\\' && i+1 < len(runes) {
			buf.WriteRune(runes[i+1])
			i += 2
			continue
		}
		if r == '`' {
			// inline code
			j := i + 1
			for j < len(runes) && runes[j] != '`' {
				j++
			}
			if j < len(runes) && j > i+1 {
				flush(styleNormal)
				out = append(out, inlineSpan{text: string(runes[i+1 : j]), style: styleCode})
				i = j + 1
				continue
			}
		}
		if r == '*' && i+1 < len(runes) {
			// bold **text** or italic *text*
			if runes[i+1] == '*' {
				j := i + 2
				for j+1 < len(runes) && !(runes[j] == '*' && runes[j+1] == '*') {
					j++
				}
				if j+1 < len(runes) && j > i+2 {
					flush(styleNormal)
					inner := parseInline(string(runes[i+2 : j]))
					for _, sp := range inner {
						if sp.style == styleCode {
							sp.style = styleBoldCode
						} else {
							sp.style = styleBold
						}
						out = append(out, sp)
					}
					i = j + 2
					continue
				}
			} else {
				j := i + 1
				for j < len(runes) && runes[j] != '*' && runes[j] != '\n' {
					j++
				}
				if j < len(runes) && runes[j] == '*' && j > i+1 {
					flush(styleNormal)
					for _, sp := range parseInline(string(runes[i+1 : j])) {
						if sp.style == styleNormal {
							sp.style = styleItalic
						}
						out = append(out, sp)
					}
					i = j + 1
					continue
				}
			}
		}
		if r == '_' && i+1 < len(runes) {
			if runes[i+1] == '_' {
				j := i + 2
				for j+1 < len(runes) && !(runes[j] == '_' && runes[j+1] == '_') {
					j++
				}
				if j+1 < len(runes) && j > i+2 {
					flush(styleNormal)
					for _, sp := range parseInline(string(runes[i+2 : j])) {
						if sp.style == styleCode {
							sp.style = styleBoldCode
						} else {
							sp.style = styleBold
						}
						out = append(out, sp)
					}
					i = j + 2
					continue
				}
			} else if i == 0 || unicode.IsSpace(runes[i-1]) {
				j := i + 1
				for j < len(runes) && runes[j] != '_' && runes[j] != '\n' {
					j++
				}
				if j < len(runes) && runes[j] == '_' && j > i+1 && (j+1 >= len(runes) || !isWordRune(runes[j+1])) {
					flush(styleNormal)
					for _, sp := range parseInline(string(runes[i+1 : j])) {
						if sp.style == styleNormal {
							sp.style = styleItalic
						}
						out = append(out, sp)
					}
					i = j + 1
					continue
				}
			}
		}
		if r == '[' {
			// [label](url) -> label (keep the link target visible as muted text is overkill; show label only)
			j := i + 1
			for j < len(runes) && runes[j] != ']' && runes[j] != '\n' {
				j++
			}
			if j+1 < len(runes) && runes[j] == ']' && runes[j+1] == '(' {
				k := j + 2
				for k < len(runes) && runes[k] != ')' && runes[k] != '\n' {
					k++
				}
				if k < len(runes) && runes[k] == ')' {
					flush(styleNormal)
					for _, sp := range parseInline(string(runes[i+1 : j])) {
						if sp.style == styleNormal {
							sp.style = styleBold
						}
						out = append(out, sp)
					}
					i = k + 1
					continue
				}
			}
		}
		buf.WriteRune(r)
		i++
	}
	flush(styleNormal)
	return out
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isWideRune(r rune) bool {
	return (r >= 0x1100 && r <= 0x115F) || (r >= 0x2E80 && r <= 0xA4CF) || (r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) || (r >= 0xFE30 && r <= 0xFE4F) || (r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) || (r >= 0x20000 && r <= 0x3FFFD)
}

type wrapUnit struct {
	text  string
	style spanStyle
	br    bool
}

func tokenizeSpans(spans []inlineSpan) []wrapUnit {
	var units []wrapUnit
	for _, sp := range spans {
		runes := []rune(sp.text)
		var word strings.Builder
		flush := func() {
			if word.Len() > 0 {
				units = append(units, wrapUnit{text: word.String(), style: sp.style})
				word.Reset()
			}
		}
		for i := 0; i < len(runes); i++ {
			r := runes[i]
			switch {
			case r == '\n':
				flush()
				units = append(units, wrapUnit{br: true})
			case r == '\t':
				flush()
				units = append(units, wrapUnit{text: "    ", style: sp.style})
			case r == ' ' || r == '\u00a0':
				flush()
				// combine consecutive spaces to keep measurement simple
				j := i
				var sb strings.Builder
				for j < len(runes) && (runes[j] == ' ' || runes[j] == '\u00a0') {
					sb.WriteRune(' ')
					j++
				}
				units = append(units, wrapUnit{text: sb.String(), style: sp.style})
				i = j - 1
			case isWideRune(r):
				flush()
				units = append(units, wrapUnit{text: string(r), style: sp.style})
			default:
				word.WriteRune(r)
			}
		}
		flush()
	}
	return units
}

// wrapSpans greedily wraps styled spans to maxW pixels.
func wrapSpans(g *Graphics, spans []inlineSpan, maxW float32, base fontSpec) []textLine {
	if maxW < 20 {
		maxW = 20
	}
	units := tokenizeSpans(spans)
	if len(units) == 0 {
		return []textLine{{}}
	}
	var lines []textLine
	cur := textLine{}
	curW := float32(0)
	pushLine := func() {
		// trim trailing spaces when wrapping
		for len(cur.spans) > 0 && strings.TrimSpace(cur.spans[len(cur.spans)-1].text) == "" {
			curW -= cur.spans[len(cur.spans)-1].w
			cur.spans = cur.spans[:len(cur.spans)-1]
		}
		if curW < 0 {
			curW = 0
		}
		cur.width = curW
		lines = append(lines, cur)
		cur = textLine{}
		curW = 0
	}
	appendText := func(style spanStyle, text string, w float32) {
		if len(cur.spans) > 0 && cur.spans[len(cur.spans)-1].style == style {
			cur.spans[len(cur.spans)-1].text += text
			cur.spans[len(cur.spans)-1].w += w
		} else {
			cur.spans = append(cur.spans, lineSpan{text: text, style: style, x: curW, w: w})
		}
		curW += w
	}
	atLineStart := true
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u.br {
			pushLine()
			if i == len(units)-1 {
				lines = append(lines, textLine{})
			}
			atLineStart = true
			continue
		}
		isSpace := strings.TrimSpace(u.text) == ""
		if atLineStart && isSpace {
			continue
		}
		f := fontForStyle(u.style, base)
		w, _ := g.measure(f, u.text)
		if isSpace && w <= 0 {
			w = float32(len(u.text)) * base.size * 0.3
		}
		if !isSpace && w == 0 {
			w = float32(len([]rune(u.text))) * base.size * 0.5
		}
		if curW+w > maxW && curW > 0 {
			if isSpace {
				// A space at a wrap boundary disappears.
				pushLine()
				atLineStart = true
				continue
			}
			pushLine()
			atLineStart = true
		}
		if w > maxW {
			// Hard-break an overlong token (URL, long identifier) by rune.
			var piece strings.Builder
			pieceW := float32(0)
			for _, r := range []rune(u.text) {
				rw, _ := g.measure(f, string(r))
				if rw == 0 {
					rw = base.size * 0.5
				}
				if pieceW+rw > maxW && piece.Len() > 0 {
					appendText(u.style, piece.String(), pieceW)
					pushLine()
					atLineStart = true
					piece.Reset()
					pieceW = 0
				}
				piece.WriteRune(r)
				pieceW += rw
			}
			if piece.Len() > 0 {
				appendText(u.style, piece.String(), pieceW)
				atLineStart = false
			}
			continue
		}
		appendText(u.style, u.text, w)
		atLineStart = false
	}
	if len(cur.spans) > 0 || len(lines) == 0 {
		pushLine()
	}
	return lines
}

var (
	reBullet = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	reNumber = regexp.MustCompile(`^(\s*)(\d+)[.)]\s+(.*)$`)
	reHead   = regexp.MustCompile(`^(#{1,4})\s+(.*)$`)
)

func stripInlineMarkersForPlain(s string) string {
	return s
}

// parseMarkdownBlocks returns drawable blocks for an assistant message.
func parseMarkdownBlocks(g *Graphics, raw string, maxW float32, normalColor uint32) []mdBlock {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	lines := strings.Split(raw, "\n")
	var blocks []mdBlock
	addTextBlock := func(kind blockKind, text string, base fontSpec, marker string, indent float32, level int) {
		if strings.TrimSpace(text) == "" {
			return
		}
		spans := parseInline(text)
		wrapped := wrapSpans(g, spans, maxW-indent, base)
		b := mdBlock{kind: kind, lines: wrapped, marker: marker, indent: indent, level: level}
		b.height = float32(len(wrapped)) * base.lineH
		switch kind {
		case blkParagraph:
			b.marginBottom = 10
		case blkBullet, blkNumber:
			b.marginBottom = 4
		case blkQuote:
			b.marginBottom = 10
		}
		blocks = append(blocks, b)
	}

	i := 0
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			i++
			continue
		}
		// fenced code block
		if strings.HasPrefix(trimLeftSpaces(line), "```") || strings.HasPrefix(trimLeftSpaces(line), "~~~") {
			marker := trimLeftSpaces(line)[:3]
			lang := strings.TrimSpace(trimLeftSpaces(line)[3:])
			if idx := strings.IndexAny(lang, " \t"); idx >= 0 {
				lang = lang[:idx]
			}
			lang = strings.Trim(lang, "{}")
			i++
			var codeLines []string
			for i < len(lines) {
				t := trimLeftSpaces(lines[i])
				if strings.HasPrefix(t, marker) {
					i++
					break
				}
				codeLines = append(codeLines, lines[i])
				i++
			}
			// trim trailing blank lines inside the fence
			for len(codeLines) > 0 && strings.TrimSpace(codeLines[len(codeLines)-1]) == "" {
				codeLines = codeLines[:len(codeLines)-1]
			}
			if len(codeLines) == 0 {
				codeLines = []string{""}
			}
			b := mdBlock{kind: blkCode, lang: lang, raw: strings.Join(codeLines, "\n"), height: float32(26 + 20 + len(codeLines)*20), marginBottom: 12}
			b.code = highlightCode(codeLines)
			blocks = append(blocks, b)
			continue
		}
		if m := reHead.FindStringSubmatch(line); m != nil && len(trimLeftSpaces(line)) == len(line) {
			level := len(m[1])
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
			spec := fontSpec{size: size, lineH: size*1.45 + 4, family: uiFamily(), bold: true}
			spans := parseInline(m[2])
			wrapped := wrapSpans(g, spans, maxW, spec)
			b := mdBlock{kind: blkHeading, lines: wrapped, level: level, marginTop: 8, marginBottom: 8}
			b.height = float32(len(wrapped))*spec.lineH + 2
			blocks = append(blocks, b)
			i++
			continue
		}
		if len(trimmed) >= 3 && (allSameRune(trimmed, '-') || allSameRune(trimmed, '*') || allSameRune(trimmed, '_')) && !reBullet.MatchString(line) {
			blocks = append(blocks, mdBlock{kind: blkDivider, height: 1, marginTop: 8, marginBottom: 14})
			i++
			continue
		}
		if strings.HasPrefix(trimLeftSpaces(trimmed), ">") {
			text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(trimmed), ">"))
			// join consecutive quote lines
			j := i + 1
			for j < len(lines) {
				t := strings.TrimSpace(lines[j])
				if !strings.HasPrefix(t, ">") {
					break
				}
				text += "\n" + strings.TrimSpace(strings.TrimPrefix(t, ">"))
				j++
			}
			spec := bodySpec
			wrapped := wrapSpans(g, parseInline(text), maxW-16, spec)
			b := mdBlock{kind: blkQuote, lines: wrapped, marker: "", indent: 14, marginBottom: 10}
			b.height = float32(len(wrapped)) * spec.lineH
			blocks = append(blocks, b)
			i = j
			continue
		}
		if m := reBullet.FindStringSubmatch(line); m != nil {
			spaces := len(strings.ReplaceAll(m[1], "\t", "  "))
			indent := float32((spaces/2)*20 + 18)
			text := m[2]
			j := i + 1
			// continuation lines that are indented and not a new list/heading/code
			for j < len(lines) {
				nt := lines[j]
				if strings.TrimSpace(nt) == "" {
					break
				}
				if reBullet.MatchString(nt) || reNumber.MatchString(nt) || reHead.MatchString(strings.TrimLeft(nt, " ")) || strings.HasPrefix(trimLeftSpaces(nt), "```") {
					break
				}
				if len(nt) > 0 && (nt[0] == ' ' || nt[0] == '\t') {
					text += "\n" + strings.TrimSpace(nt)
					j++
					continue
				}
				break
			}
			addTextBlock(blkBullet, text, bodySpec, "•", indent, 0)
			i = j
			continue
		}
		if m := reNumber.FindStringSubmatch(line); m != nil {
			spaces := len(strings.ReplaceAll(m[1], "\t", "  "))
			indent := float32((spaces/2)*20 + 26)
			text := m[3]
			j := i + 1
			for j < len(lines) {
				nt := lines[j]
				if strings.TrimSpace(nt) == "" || reBullet.MatchString(nt) || reNumber.MatchString(nt) || reHead.MatchString(strings.TrimLeft(nt, " ")) {
					break
				}
				if len(nt) > 0 && (nt[0] == ' ' || nt[0] == '\t') {
					text += "\n" + strings.TrimSpace(nt)
					j++
					continue
				}
				break
			}
			addTextBlock(blkNumber, text, bodySpec, m[2]+".", indent, 0)
			i = j
			continue
		}
		// paragraph: gather until blank or structural line
		var parts []string
		parts = append(parts, trimmed)
		j := i + 1
		for j < len(lines) {
			nt := lines[j]
			ntrim := strings.TrimSpace(nt)
			if ntrim == "" {
				break
			}
			if strings.HasPrefix(trimLeftSpaces(nt), "```") || reHead.MatchString(nt) || reBullet.MatchString(nt) || reNumber.MatchString(nt) || strings.HasPrefix(ntrim, ">") {
				break
			}
			if len(ntrim) >= 3 && (allSameRune(ntrim, '-') || allSameRune(ntrim, '*') || allSameRune(ntrim, '_')) {
				break
			}
			// If the previous line is clearly an indented continuation of something, keep it in paragraph.
			parts = append(parts, ntrim)
			j++
		}
		// join soft-wrapped lines: no extra space between CJK characters, space otherwise
		text := ""
		for k, p := range parts {
			if k == 0 {
				text = p
				continue
			}
			prev := []rune(parts[k-1])
			cur := []rune(p)
			if len(prev) > 0 && len(cur) > 0 && isWideRune(prev[len(prev)-1]) && isWideRune(cur[0]) {
				text += p
			} else {
				text += " " + p
			}
		}
		addTextBlock(blkParagraph, text, bodySpec, "", 0, 0)
		i = j
	}
	return blocks
}

func trimLeftSpaces(s string) string {
	return strings.TrimLeft(s, " \t")
}

func allSameRune(s string, r rune) bool {
	for _, c := range s {
		if c != r {
			return false
		}
	}
	return true
}

var codeKeywords = map[string]bool{
	"func": true, "package": true, "import": true, "return": true, "if": true, "else": true, "for": true, "range": true,
	"var": true, "const": true, "type": true, "struct": true, "interface": true, "map": true, "chan": true, "go": true,
	"defer": true, "select": true, "case": true, "default": true, "switch": true, "break": true, "continue": true,
	"nil": true, "true": true, "false": true, "error": true, "string": true, "int": true, "bool": true,
	"function": true, "let": true, "async": true, "await": true, "export": true, "from": true, "class": true, "extends": true,
	"new": true, "this": true, "try": true, "catch": true, "finally": true, "throw": true, "typeof": true, "instanceof": true,
	"def": true, "elif": true, "lambda": true, "pass": true, "with": true, "as": true, "yield": true, "None": true, "True": true, "False": true,
	"public": true, "private": true, "static": true, "void": true, "final": true, "using": true, "namespace": true,
	"std": true, "include": true, "printf": true, "fmt": true, "echo": true, "where": true, "insert": true, "update": true,
	"Set": true, "Get": true, "set": true, "goto": true, "call": true, "exit": true, "rem": true,
}

func highlightCode(lines []string) []codeLine {
	out := make([]codeLine, 0, len(lines))
	for _, line := range lines {
		out = append(out, highlightCodeLine(line))
	}
	return out
}

func highlightCodeLine(line string) codeLine {
	// Generic highlighter: comments, strings, numbers, keywords.
	var spans []codeSpan
	runes := []rune(line)
	i := 0
	add := func(text string, color uint32) {
		if text == "" {
			return
		}
		if len(spans) > 0 && spans[len(spans)-1].color == color {
			spans[len(spans)-1].text += text
			return
		}
		spans = append(spans, codeSpan{text: text, color: color})
	}
	textColor := colCodeText
	for i < len(runes) {
		r := runes[i]
		if r == '#' || (r == '/' && i+1 < len(runes) && runes[i+1] == '/') || (r == '-' && i+1 < len(runes) && runes[i+1] == '-') {
			add(string(runes[i:]), synComment)
			break
		}
		if r == '"' || r == '\'' || r == '`' {
			q := r
			j := i + 1
			for j < len(runes) {
				if runes[j] == '\\' {
					j += 2
					continue
				}
				if runes[j] == q {
					j++
					break
				}
				j++
			}
			if j > len(runes) {
				j = len(runes)
			}
			add(string(runes[i:j]), synString)
			i = j
			continue
		}
		if unicode.IsDigit(r) && (i == 0 || !isIdentRune(runes[i-1])) {
			j := i + 1
			for j < len(runes) && (unicode.IsDigit(runes[j]) || runes[j] == '.' || runes[j] == 'x' || (runes[j] >= 'a' && runes[j] <= 'f') || (runes[j] >= 'A' && runes[j] <= 'F')) {
				j++
			}
			add(string(runes[i:j]), synConstant)
			i = j
			continue
		}
		if isIdentStart(r) {
			j := i + 1
			for j < len(runes) && isIdentRune(runes[j]) {
				j++
			}
			word := string(runes[i:j])
			if codeKeywords[word] {
				add(word, synKeyword)
			} else if j < len(runes) && runes[j] == '(' {
				add(word, synProperty)
			} else {
				add(word, textColor)
			}
			i = j
			continue
		}
		add(string(r), textColor)
		i++
	}
	if len(spans) == 0 {
		spans = []codeSpan{{text: "", color: textColor}}
	}
	return codeLine{spans: spans}
}

func isIdentStart(r rune) bool {
	return unicode.IsLetter(r) || r == '_' || r == '$'
}

func isIdentRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'
}
