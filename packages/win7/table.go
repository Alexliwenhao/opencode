//go:build windows

package main

import (
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// The files pane's CSV / TSV table view mirrors the upstream desktop table
// surface (features/files/src/table_view.rs + crates/opencode-code-view/src/
// data/delimited.rs):
//
//   - CSV (`,`) and TSV (tab) files are decoded into a table whose first
//     retained row is the header; empty lines are omitted while a row of empty
//     fields separated by the delimiter is real; quoted fields may contain
//     delimiters, escaped quotes ("") and embedded line breaks;
//   - up to 1000 rows (including the header) and 128 columns are retained;
//     further rows are counted for the "显示前 N 行，共 M 行。" note;
//   - each column is 48 + 7.5 * chars pixels wide (chars = the widest display
//     line of the column capped at 40 characters, at least 1);
//   - rows are 28px tall with a bold header row, hairline grid lines, and a
//     24x24 copy button on the hovered cell that copies the full cell value
//     (toast "已复制单元格" / failure "无法复制此单元格").

const (
	tableRowH    = float32(28)
	tableMaxRows = 1000 // includes the header, as upstream ROW_LIMIT
	tableMaxCols = 128  // COLUMN_LIMIT: wider sheets fall back to the source view
)

// fileTable is one decoded CSV/TSV document.
type fileTable struct {
	Rows      [][]string // retained rows; row 0 is the header
	Chars     []int      // intrinsic column widths in characters (1..40)
	Columns   int        // widest retained row
	TotalRows int        // total decoded rows including the header (and rows past the cap)
	Delim     byte       // ',' for CSV, '\t' for TSV
}

func (tb *fileTable) truncated() bool {
	return tb != nil && tb.TotalRows > len(tb.Rows)
}

func (tb *fileTable) cell(row, col int) string {
	if tb == nil || row < 0 || row >= len(tb.Rows) || col < 0 {
		return ""
	}
	rowCells := tb.Rows[row]
	if col >= len(rowCells) {
		return ""
	}
	return rowCells[col]
}

// tableDisplayCell flattens embedded line breaks to single spaces for
// single-line cell rendering (the copied value stays untouched).
func tableDisplayCell(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	r := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")
	return r.Replace(s)
}

func tableColumnW(chars int) float32 {
	if chars < 1 {
		chars = 1
	}
	return 48 + 7.5*float32(chars)
}

// tableCellChars returns the widest display line of a decoded cell, in
// characters capped at 40 (at least 1).
func tableCellChars(val string) int {
	best := 0
	for _, line := range strings.Split(val, "\n") {
		line = strings.TrimSuffix(line, "\r")
		n := utf8.RuneCountInString(line)
		if n > 40 {
			n = 40
		}
		if n > best {
			best = n
		}
	}
	if best < 1 {
		best = 1
	}
	return best
}

// parseDelimitedTable decodes a CSV or TSV source string exactly like the
// upstream Rust parser: quote-aware fields ("" is a literal quote), CRLF /
// CR / LF row ends, omitted empty lines, and retained-row / column caps.
// It returns nil for other extensions, over-wide sheets, or invalid text.
func parseDelimitedTable(path, src string) *fileTable {
	ext := strings.ToLower(filepath.Ext(path))
	var delim rune
	switch ext {
	case ".csv":
		delim = ','
	case ".tsv":
		delim = '\t'
	default:
		return nil
	}
	var text strings.Builder
	cellEnds := make([]int, 0, 64)
	rowEnds := make([]int, 0, 16)
	columns := 0
	totalRows := 0
	rowStart := 0 // first cell index of the row being parsed
	finishRow := func() {
		if totalRows < tableMaxRows {
			cellEnds = append(cellEnds, text.Len())
			end := len(cellEnds)
			if end-rowStart > columns {
				columns = end - rowStart
			}
			rowEnds = append(rowEnds, end)
		}
		totalRows++
	}
	quoted := false
	fieldHasText := false
	separated := false
	runes := []rune(src)
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if quoted {
			if ch == '"' {
				if i+1 < len(runes) && runes[i+1] == '"' {
					i++ // escaped quote: consume the pair, store one quote below
				} else {
					quoted = false
					continue
				}
			}
			if totalRows < tableMaxRows {
				text.WriteRune(ch)
			}
			continue
		}
		if ch == '"' && !fieldHasText {
			quoted = true
			fieldHasText = true
			continue
		}
		if ch == delim {
			if totalRows < tableMaxRows {
				cellEnds = append(cellEnds, text.Len())
				if len(cellEnds)-rowStart >= tableMaxCols {
					return nil
				}
			}
			separated = true
			fieldHasText = false
			continue
		}
		if ch == '\r' || ch == '\n' {
			if ch == '\r' && i+1 < len(runes) && runes[i+1] == '\n' {
				i++
			}
			if separated || fieldHasText {
				finishRow()
			}
			rowStart = len(cellEnds)
			separated = false
			fieldHasText = false
			continue
		}
		if totalRows < tableMaxRows {
			text.WriteRune(ch)
		}
		fieldHasText = true
	}
	if separated || fieldHasText {
		finishRow()
	}
	// Rebuild cells from the contiguous decoded text buffer.
	textStr := text.String()
	rows := make([][]string, len(rowEnds))
	prevRowEnd := 0
	prevCellEnd := 0
	for r, re := range rowEnds {
		cells := make([]string, 0, re-prevRowEnd)
		for at := prevRowEnd; at < re; at++ {
			ce := cellEnds[at]
			cells = append(cells, textStr[prevCellEnd:ce])
			prevCellEnd = ce
		}
		rows[r] = cells
		prevRowEnd = re
	}
	tb := &fileTable{Rows: rows, Columns: columns, TotalRows: totalRows, Delim: byte(delim)}
	if len(rows) > 0 && columns > 0 {
		chars := make([]int, columns)
		for i := range chars {
			chars[i] = 1
		}
		for _, row := range rows {
			for c, val := range row {
				if c >= columns {
					continue
				}
				if n := tableCellChars(val); n > chars[c] {
					chars[c] = n
				}
			}
		}
		tb.Chars = chars
	}
	return tb
}

// tableHScrollGeometry returns the horizontal scrollbar track and thumb for a
// table tab whose columns overflow the body width.
func (a *App) tableHScrollGeometry(t *fileTab, body rectF) (track rectF, thumb rectF, ok bool) {
	if t == nil || !t.IsTable || !t.Rendered || t.Table == nil || t.ScrollXMax <= 0 || len(t.Table.Chars) == 0 {
		return rectF{}, rectF{}, false
	}
	track = rectF{body.x + 8, body.y + body.h - 9, body.w - 16, 4}
	if track.w < 40 {
		return rectF{}, rectF{}, false
	}
	totalW := float32(0)
	for _, ch := range t.Table.Chars {
		totalW += tableColumnW(ch)
	}
	if totalW <= 0 {
		return rectF{}, rectF{}, false
	}
	thumbW := track.w * body.w / totalW
	if thumbW < 30 {
		thumbW = 30
	}
	if thumbW > track.w {
		thumbW = track.w
	}
	tx := track.x
	if t.ScrollXMax > 0 && track.w > thumbW {
		tx = track.x + (t.ScrollX/t.ScrollXMax)*(track.w-thumbW)
	}
	return track, rectF{tx, track.y, thumbW, track.h}, true
}

// tableHScrollHit reports whether (x, y) hits the table horizontal scrollbar
// track and, if so, whether it lands on the thumb.
func (a *App) tableHScrollHit(x, y int) (onTrack, onThumb bool) {
	t := a.activeFileTab()
	if t == nil || !a.filesOpen {
		return false, false
	}
	body := a.filesBodyRect()
	track, thumb, ok := a.tableHScrollGeometry(t, body)
	if !ok {
		return false, false
	}
	if float32(x) < track.x-4 || float32(x) > track.x+track.w+4 || float32(y) < track.y-6 || float32(y) > track.y+track.h+6 {
		return false, false
	}
	return true, float32(x) >= thumb.x-2 && float32(x) <= thumb.x+thumb.w+2
}

// intersectRect returns the overlap of two rectangles (zero-size when disjoint).
func intersectRect(a, b rectF) rectF {
	x0 := a.x
	if b.x > x0 {
		x0 = b.x
	}
	y0 := a.y
	if b.y > y0 {
		y0 = b.y
	}
	x1 := a.x + a.w
	if b.x+b.w < x1 {
		x1 = b.x + b.w
	}
	y1 := a.y + a.h
	if b.y+b.h < y1 {
		y1 = b.y + b.h
	}
	if x1 <= x0 || y1 <= y0 {
		return rectF{}
	}
	return rectF{x0, y0, x1 - x0, y1 - y0}
}

func tableTotalH(t *fileTab) float32 {
	if t == nil || t.Table == nil {
		return 0
	}
	rows := len(t.Table.Rows)
	if t.Table.truncated() {
		rows++
	}
	return float32(rows)*tableRowH + 16
}

// paintFileTable draws the decoded CSV/TSV grid inside body (already clipped
// to body by the caller): rows, bold header row, hairline grid, hovered-cell
// copy button, truncated note row, and registers the cell regions.
func (a *App) paintFileTable(g *Graphics, t *fileTab, body rectF) {
	tb := t.Table
	if tb == nil || len(tb.Rows) == 0 || tb.Columns == 0 {
		g.text(font(uiFamily(), 12.5, 0), "空文件", body.x+18, body.y+16, body.w-36, 20, colFaint, 0, true)
		t.ScrollMax = 0
		t.Scroll = 0
		t.ScrollXMax = 0
		t.ScrollX = 0
		return
	}
	// Column layout: 48 + 7.5 * chars px each (upstream column_width).
	nCols := len(tb.Chars)
	colX := make([]float32, nCols+1)
	for i, ch := range tb.Chars {
		colX[i+1] = colX[i] + tableColumnW(ch)
	}
	totalW := colX[nCols]
	rowsShown := len(tb.Rows)
	rowCount := rowsShown
	if tb.truncated() {
		rowCount++
	}
	totalH := float32(rowCount)*tableRowH + 16
	t.ScrollMax = totalH - body.h
	if t.ScrollMax < 0 {
		t.ScrollMax = 0
	}
	if t.Scroll < 0 {
		t.Scroll = 0
	}
	if t.Scroll > t.ScrollMax {
		t.Scroll = t.ScrollMax
	}
	t.ScrollXMax = totalW - body.w + 8
	if t.ScrollXMax < 0 {
		t.ScrollXMax = 0
	}
	if t.ScrollX < 0 {
		t.ScrollX = 0
	}
	if t.ScrollX > t.ScrollXMax {
		t.ScrollX = t.ScrollXMax
	}

	headF := font(uiFamily(), 12.5, 1)
	cellF := font(uiFamily(), 12.5, 0)
	noteF := font(uiFamily(), 11, 0)

	// Find jump: bring the active table match into view when the query, the
	// step buttons or Enter asked for it (vertical centre like the source
	// view; horizontal only when the match cell is off-screen).
	if fileFindShown(t) && t.FindJump {
		t.FindJump = false
		if t.FindIdx >= 0 && t.FindIdx < len(t.TableFind) {
			m := t.TableFind[t.FindIdx]
			if m.Row >= 0 && m.Row < rowsShown {
				sc := float32(m.Row)*tableRowH - body.h/2 + tableRowH/2
				if sc < 0 {
					sc = 0
				}
				if sc > t.ScrollMax {
					sc = t.ScrollMax
				}
				t.Scroll = sc
				if m.Col >= 0 && m.Col < nCols {
					cellX := colX[m.Col]
					cw := colX[m.Col+1] - colX[m.Col]
					matchX := cellX + 12
					rowF := cellF
					if m.Row == 0 {
						rowF = headF
					}
					if m.Start > 0 {
						runes := []rune(tableDisplayCell(tb.cell(m.Row, m.Col)))
						if m.Start < len(runes) {
							matchX += g.advance(rowF, string(runes[:m.Start]))
						}
					}
					vis0, vis1 := t.ScrollX, t.ScrollX+body.w
					if matchX < vis0+16 || matchX+cw > vis1-16 {
						sx := matchX - body.w*0.25
						if sx > cellX {
							sx = cellX
						}
						if sx < 0 {
							sx = 0
						}
						if sx > t.ScrollXMax {
							sx = t.ScrollXMax
						}
						t.ScrollX = sx
					}
				}
			}
		}
	}

	y0 := body.y - t.Scroll
	first := int(t.Scroll / tableRowH)
	if first < 0 {
		first = 0
	}
	last := int((t.Scroll+body.h)/tableRowH) + 2
	if last > rowCount {
		last = rowCount
	}

	// Find highlights: group table matches by cell for the visible rows.
	var tmarks map[[2]int][]int
	if fileFindShown(t) && len(t.TableFind) > 0 {
		tmarks = make(map[[2]int][]int, 16)
		for mi, m := range t.TableFind {
			if m.Row >= first-1 && m.Row <= last {
				key := [2]int{m.Row, m.Col}
				tmarks[key] = append(tmarks[key], mi)
			}
		}
	}
	// Cell hit regions under the floating find bar are suppressed so clicks
	// on the bar never reach a cell copy button hidden beneath it.
	var fbar rectF
	if fileFindShown(t) {
		fbar = a.fileFindBarRect()
	}

	for r := first; r < last; r++ {
		ly := y0 + float32(r)*tableRowH
		if r == rowsShown {
			// Truncated note row: "显示前 N 行，共 M 行。" (data rows only).
			note := "显示前 " + itoa(rowsShown-1) + " 行，共 " + itoa(tb.TotalRows-1) + " 行。"
			g.text(noteF, note, body.x+16, ly+7, body.w-32, 18, colMuted, 0, true)
			continue
		}
		isHead := r == 0
		rowF := cellF
		if isHead {
			rowF = headF
			g.fillRect(body.x, ly, body.w, tableRowH, colLayer2)
		}
		// Horizontal hairline under the row.
		g.fillRect(body.x, ly+tableRowH-1, body.w, 1, colLineSoft)
		for c := 0; c < nCols; c++ {
			cx := body.x + colX[c] - t.ScrollX
			cw := colX[c+1] - colX[c]
			if cx+cw <= body.x || cx >= body.x+body.w {
				continue
			}
			arg := itoa(r) + "," + itoa(c)
			hov := (a.hoverID == "file_tcell" || a.hoverID == "file_tcell_copy") && a.hoverArg == arg
			// Vertical hairline at the column's right edge.
			if cx+cw-1 >= body.x && cx+cw-1 <= body.x+body.w {
				g.fillRect(cx+cw-1, ly, 1, tableRowH, colLineSoft)
			}
			val := tableDisplayCell(tb.cell(r, c))
			padL, padR := float32(12), float32(6)
			textW := cw - padL - padR
			if hov {
				textW -= 26 // leave room for the hovered copy button
			}
			// Clip each cell's text to the cell so long values never bleed
			// into the neighbouring column.
			st := g.save()
			g.clipRect(cx, ly, cw, tableRowH)
			// Find highlights behind the text: soft amber for all matches,
			// stronger fill + outline for the active one (same palette as the
			// source view). Widths come from measured prefixes so proportional
			// Inter text stays aligned.
			if ms := tmarks[[2]int{r, c}]; len(ms) > 0 {
				runes := []rune(val)
				for _, mi := range ms {
					m := t.TableFind[mi]
					s, e := m.Start, m.End
					if s < 0 {
						s = 0
					}
					if e > len(runes) {
						e = len(runes)
					}
					if e <= s {
						continue
					}
					w0 := g.advance(rowF, string(runes[:s]))
					w1 := g.advance(rowF, string(runes[:e]))
					hx := padL + w0 - 1
					hw := w1 - w0 + 2
					if hx+hw > padL+textW {
						hw = padL + textW - hx
					}
					if hw < 2 {
						continue
					}
					if mi == t.FindIdx {
						g.fillRect(cx+hx, ly+3, hw, tableRowH-6, withAlpha(colAmber, 0x66))
						g.strokeRect(cx+hx, ly+3, hw, tableRowH-6, colAmber, 1.4)
					} else {
						g.fillRect(cx+hx, ly+3, hw, tableRowH-6, withAlpha(colAmber, 0x44))
					}
				}
			}
			g.text(rowF, val, cx+padL, ly+5, textW, 18, colInk, 0, true)
			g.restore(st)
			// Cell hit region (clipped to the visible body width; skipped when
			// it overlaps the floating find bar).
			if tcell := intersectRect(rectF{cx, ly, cw, tableRowH}, body); tcell.w > 1 {
				underBar := fbar.w > 0 && intersectRect(tcell, fbar).w > 0
				if !underBar {
					a.addRegion("file_tcell", arg, tcell)
				}
				if hov {
					// 24x24 copy button at the cell's right edge (upstream cell copy).
					btn := rectF{cx + cw - padR - 24, ly + 2, 24, 24}
					g.fillRound(btn.x, btn.y, btn.w, btn.h, 4, colHover)
					gx, gy := btn.x+12, btn.y+12
					bg := colHover
					g.strokeRound(gx-5.2, gy-4.8, 7.2, 8.4, 1.5, colIconMuted, 1.2)
					g.fillRound(gx-1.6+1.1, gy-2.8+1.1, 7.2-2.2, 8.4-2.2, 0.9, bg)
					g.strokeRound(gx-1.6, gy-2.8, 7.2, 8.4, 1.5, colIconMuted, 1.2)
					if !underBar {
						if bclip := intersectRect(btn, body); bclip.w > 1 && bclip.h > 1 {
							a.addRegion("file_tcell_copy", arg, bclip)
						}
					}
				}
			}
		}
	}
}

func (a *App) paintFileTableHScrollbar(g *Graphics, t *fileTab, body rectF) {
	track, thumb, ok := a.tableHScrollGeometry(t, body)
	if !ok {
		return
	}
	g.fillRound(track.x, track.y, track.w, track.h, 2, withAlpha(colScrollThumb, 0x44))
	g.fillRound(thumb.x, thumb.y, thumb.w, thumb.h, 2, colScrollThumb)
}

// --- snapshot demo tables -------------------------------------------------------

const demoCSV = "name,role,team,joined\n" +
	"Ada,Engineer,\"Core, Infra\",2024-03-11\n" +
	"Grace,Research,\"New York, NY\",2023-09-02\n" +
	"Linus,Maintainer,Portland,2022-06-15\n" +
	"Margaret,Architect,\"Arlington,\nVA\",2021-11-08\n"

// demoTabFromCSV builds a file tab from CSV text without touching the disk (used
// by the -snapshot-view files-table previews).
func demoTabFromCSV(path, src string) *fileTab {
	t := &fileTab{Path: path, Loaded: true, Lang: langFromPath(path), Size: int64(len(src)), Content: strings.TrimRight(src, "\n")}
	lines := strings.Split(strings.TrimRight(src, "\n"), "\n")
	t.LineCount = len(lines)
	t.Code = highlightCode(lines)
	if tb := parseDelimitedTable(path, src); tb != nil {
		t.IsTable = true
		t.Table = tb
		t.Rendered = true
	}
	return t
}

// demoTableTab returns the 4-column demo sheet used by -snapshot-view files-table.
func demoTableTab() *fileTab { return demoTabFromCSV("team.csv", demoCSV) }

// demoTableTruncTab returns a 1004-row sheet whose parse keeps the first 999
// data rows plus the header, demonstrating the truncated note row.
func demoTableTruncTab() *fileTab {
	var b strings.Builder
	b.WriteString("id,name,status\n")
	for i := 1; i <= 1004; i++ {
		b.WriteString(itoa(i))
		b.WriteString(",User ")
		b.WriteString(itoa(i))
		if i%7 == 0 {
			b.WriteString(",paused\n")
		} else {
			b.WriteString(",active\n")
		}
	}
	return demoTabFromCSV("users.csv", b.String())
}
