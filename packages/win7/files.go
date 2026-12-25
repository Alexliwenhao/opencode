//go:build windows

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// The files pane is the third right-hand split pane (mutually exclusive with
// the terminal and the browser). It mirrors the upstream desktop "工作区文件"
// side panel and file viewer surfaces:
//
//   - a workspace file tree tab ("工作区文件") with expandable folders;
//   - file tabs (one per opened file, closable);
//   - a viewer with a toolbar (Markdown preview/source toggle, soft wrap,
//     copy contents) that renders Markdown with the same block renderer as the
//     chat transcript, highlights source code with line numbers, and reports
//     binary files without trying to decode them.

const (
	maxFileBytes = 512 * 1024 // read cap for the viewer
	maxFileLines = 4000       // source lines cap
	maxTreeRows  = 600        // visible tree rows cap
	fileTreeRowH = float32(26)
	fileLineH    = float32(20)
	fileToolbarH = float32(34)
)

type fileEntry struct {
	Name  string
	Rel   string
	IsDir bool
	Size  int64
}

type fileRow struct {
	Rel      string
	Name     string
	IsDir    bool
	Depth    int
	Expanded bool
}

// fileTab is one open file in the files pane (alongside the tree tab).
type fileTab struct {
	Path     string // workspace-relative path with forward slashes
	Rendered bool   // Markdown preview mode (true) vs source (false)
	Wrap     bool   // soft-wrap long lines in source mode

	Loaded    bool
	Err       string
	Binary    bool
	Truncated bool
	Size      int64
	IsMD      bool
	Lang      string
	LineCount int
	Content   string
	Code      []codeLine
	MDBlocks  []mdBlock
	MDWidth   float32
	MDHeight  float32
	Scroll    float32
	ScrollMax float32
}

// --- geometry -----------------------------------------------------------------

// filesBarRect is the viewer toolbar row under the header (only for file tabs).
func (a *App) filesBarRect() rectF {
	r := a.splitRect()
	return rectF{r.x + 1, r.y + 47, r.w - 2, fileToolbarH}
}

// filesBodyRect is the content area: below the header for the tree tab, below
// the header + toolbar for a file tab.
func (a *App) filesBodyRect() rectF {
	r := a.splitRect()
	top := r.y + 47
	if a.activeFileTab() != nil {
		top += fileToolbarH
	}
	bottom := r.y + r.h - 1
	h := bottom - top
	if h < 40 {
		h = 40
	}
	return rectF{r.x + 1, top, r.w - 2, h}
}

// --- pane open/close ----------------------------------------------------------

func (a *App) toggleFiles() {
	if a.filesOpen {
		a.closeFiles()
		return
	}
	a.termOpen = false
	a.browserOpen = false
	a.filesOpen = true
	a.panelOpen = ""
	if a.splitW < 420 {
		a.splitW = 420
	}
	a.syncEditVisibility()
	invalidate(a.hwnd)
}

func (a *App) closeFiles() {
	if !a.filesOpen {
		return
	}
	a.filesOpen = false
	a.syncEditVisibility()
	a.focusEdit()
	invalidate(a.hwnd)
}

// --- tree ---------------------------------------------------------------------

func (a *App) ensureFileMaps() {
	if a.fileTreeExpanded == nil {
		a.fileTreeExpanded = map[string]bool{}
	}
	if a.fileTreeCache == nil {
		a.fileTreeCache = map[string][]fileEntry{}
	}
	if a.fileTreeErr == nil {
		a.fileTreeErr = map[string]string{}
	}
}

func fileSkipName(name string) bool {
	switch strings.ToLower(name) {
	case "node_modules", ".git":
		return true
	}
	return false
}

// readTreeDir lists one directory of the workspace tree (cached until refresh).
func (a *App) readTreeDir(rel string) ([]fileEntry, string) {
	a.ensureFileMaps()
	if msg, bad := a.fileTreeErr[rel]; bad {
		return nil, msg
	}
	if entries, ok := a.fileTreeCache[rel]; ok {
		return entries, ""
	}
	ws := absWorkspace(a.cfg.Workspace)
	full := ws
	if rel != "" {
		full = filepath.Join(ws, filepath.FromSlash(rel))
	}
	dirents, err := os.ReadDir(full)
	if err != nil {
		a.fileTreeErr[rel] = "无法读取目录"
		return nil, a.fileTreeErr[rel]
	}
	out := make([]fileEntry, 0, len(dirents))
	for _, de := range dirents {
		name := de.Name()
		if de.IsDir() && fileSkipName(name) {
			continue
		}
		childRel := name
		if rel != "" {
			childRel = rel + "/" + name
		}
		var size int64
		if info, e := de.Info(); e == nil {
			size = info.Size()
		}
		out = append(out, fileEntry{Name: name, Rel: childRel, IsDir: de.IsDir(), Size: size})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	a.fileTreeCache[rel] = out
	return out, ""
}

// fileTreeRows flattens the expanded part of the workspace tree.
func (a *App) fileTreeRows() []fileRow {
	a.ensureFileMaps()
	var rows []fileRow
	var walk func(rel string, depth int)
	walk = func(rel string, depth int) {
		if len(rows) >= maxTreeRows {
			return
		}
		entries, _ := a.readTreeDir(rel)
		for _, e := range entries {
			if len(rows) >= maxTreeRows {
				return
			}
			exp := e.IsDir && a.fileTreeExpanded[e.Rel]
			rows = append(rows, fileRow{Rel: e.Rel, Name: e.Name, IsDir: e.IsDir, Depth: depth, Expanded: exp})
			if exp {
				walk(e.Rel, depth+1)
			}
		}
	}
	walk("", 0)
	return rows
}

// --- open files -----------------------------------------------------------------

func normalizeRelPath(rel string) string {
	rel = strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/")
	rel = strings.TrimPrefix(rel, "./")
	rel = strings.TrimLeft(rel, "/")
	return filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
}

func (a *App) fileTabIndex(path string) int {
	for i, t := range a.fileTabs {
		if t.Path == path {
			return i
		}
	}
	return -1
}

func (a *App) activeFileTab() *fileTab {
	if a.fileTabActive <= 0 || a.fileTabActive > len(a.fileTabs) {
		return nil
	}
	return a.fileTabs[a.fileTabActive-1]
}

func (a *App) fileTabByPath(path string) *fileTab {
	if idx := a.fileTabIndex(path); idx >= 0 {
		return a.fileTabs[idx]
	}
	return nil
}

// openFileInPane opens (or activates) a workspace file in the files pane.
func (a *App) openFileInPane(rel string) {
	rel = normalizeRelPath(rel)
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return
	}
	a.ensureFileMaps()
	idx := a.fileTabIndex(rel)
	if idx < 0 {
		t := &fileTab{Path: rel, Wrap: true}
		a.loadFileTab(t)
		a.fileTabs = append(a.fileTabs, t)
		idx = len(a.fileTabs) - 1
	}
	a.filesOpen = true
	a.termOpen = false
	a.browserOpen = false
	a.panelOpen = ""
	a.fileTabActive = idx + 1
	if a.splitW < 420 {
		a.splitW = 420
	}
	a.syncEditVisibility()
	invalidate(a.hwnd)
}

// openFilesTree opens the files pane on the workspace tree tab.
func (a *App) openFilesTree() {
	a.filesOpen = true
	a.termOpen = false
	a.browserOpen = false
	a.panelOpen = ""
	a.fileTabActive = 0
	if a.splitW < 420 {
		a.splitW = 420
	}
	a.syncEditVisibility()
	invalidate(a.hwnd)
}

func (a *App) switchFileTab(arg string) {
	if arg == "tree" {
		a.fileTabActive = 0
	} else if idx := a.fileTabIndex(arg); idx >= 0 {
		a.fileTabActive = idx + 1
	}
	invalidate(a.hwnd)
}

func (a *App) closeFileTab(arg string) {
	idx := a.fileTabIndex(arg)
	if idx < 0 {
		return
	}
	a.fileTabs = append(a.fileTabs[:idx], a.fileTabs[idx+1:]...)
	j := idx + 1 // 1-based position of the closed tab
	switch {
	case a.fileTabActive == j:
		if len(a.fileTabs) == 0 {
			a.fileTabActive = 0
		} else if idx >= len(a.fileTabs) {
			a.fileTabActive = len(a.fileTabs)
		} else {
			a.fileTabActive = idx + 1
		}
	case a.fileTabActive > j:
		a.fileTabActive--
	}
	invalidate(a.hwnd)
}

func (a *App) toggleFileDir(rel string) {
	a.ensureFileMaps()
	a.fileTreeExpanded[rel] = !a.fileTreeExpanded[rel]
	invalidate(a.hwnd)
}

// --- loading --------------------------------------------------------------------

func binaryLikely(data []byte) bool {
	n := len(data)
	if n > 8192 {
		n = 8192
	}
	if bytes.IndexByte(data[:n], 0) >= 0 {
		return true
	}
	if utf8.Valid(data[:n]) {
		return false
	}
	bad := 0
	for i := 0; i < n; {
		r, size := utf8.DecodeRune(data[i:n])
		if r == utf8.RuneError && size == 1 {
			bad++
		}
		i += size
	}
	return bad > n/12
}

func langFromPath(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go":
		return "go"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	case ".jsx":
		return "jsx"
	case ".ts":
		return "typescript"
	case ".tsx":
		return "tsx"
	case ".py":
		return "python"
	case ".rs":
		return "rust"
	case ".c", ".h":
		return "c"
	case ".cc", ".cpp", ".cxx", ".hpp":
		return "c++"
	case ".java":
		return "java"
	case ".lua":
		return "lua"
	case ".json":
		return "json"
	case ".md", ".markdown", ".mdx":
		return "markdown"
	case ".html", ".htm":
		return "html"
	case ".css":
		return "css"
	case ".xml":
		return "xml"
	case ".yml", ".yaml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".sql":
		return "sql"
	case ".sh", ".bash":
		return "shell"
	case ".bat", ".cmd":
		return "batch"
	case ".ps1":
		return "powershell"
	}
	if ext != "" {
		return strings.TrimPrefix(ext, ".")
	}
	return "text"
}

func isMarkdownPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdx":
		return true
	}
	return false
}

func formatFileSize(n int64) string {
	switch {
	case n < 1024:
		return itoa(int(n)) + " B"
	case n < 1024*1024:
		return itoa(int((n+512)/1024)) + " KB"
	default:
		return itoa(int((n+(512*1024))/(1024*1024))) + " MB"
	}
}

// loadFileTab reads a workspace file into the tab (text, Markdown or binary).
func (a *App) loadFileTab(t *fileTab) {
	t.Loaded = true
	t.Err = ""
	t.Binary = false
	t.Truncated = false
	t.Content = ""
	t.Code = nil
	t.MDBlocks = nil
	t.MDWidth = 0
	t.MDHeight = 0
	t.Scroll = 0
	t.ScrollMax = 0
	ws := absWorkspace(a.cfg.Workspace)
	full, err := safeJoin(ws, filepath.FromSlash(t.Path))
	if err != nil {
		t.Err = "无法打开工作区以外的文件"
		return
	}
	info, err := os.Stat(full)
	if err != nil {
		t.Err = "无法读取 " + t.Path
		return
	}
	if info.IsDir() {
		t.Err = "这是一个文件夹"
		return
	}
	t.Size = info.Size()
	f, err := os.Open(full)
	if err != nil {
		t.Err = "无法读取 " + t.Path
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil && len(data) == 0 {
		t.Err = "无法读取 " + t.Path
		return
	}
	if len(data) > maxFileBytes {
		data = data[:maxFileBytes]
		t.Truncated = true
	}
	if binaryLikely(data) {
		t.Binary = true
		return
	}
	text := string(bytesTrimBOM(data))
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > maxFileLines {
		lines = lines[:maxFileLines]
		t.Truncated = true
	}
	t.LineCount = len(lines)
	t.Content = strings.Join(lines, "\n")
	t.Lang = langFromPath(t.Path)
	t.IsMD = isMarkdownPath(t.Path)
	t.Rendered = t.IsMD
	// Expand tabs for the monospace source view so indentation renders
	// consistently with the cell-based wrapper (Content keeps the original).
	// Markdown files keep their source lines too for the 源码 toggle.
	display := make([]string, len(lines))
	for i, ln := range lines {
		display[i] = strings.ReplaceAll(ln, "\t", "    ")
	}
	t.Code = highlightCode(display)
}

// refreshFiles drops the cached tree and reloads all open file tabs from disk.
func (a *App) refreshFiles() {
	a.ensureFileMaps()
	a.fileTreeCache = map[string][]fileEntry{}
	a.fileTreeErr = map[string]string{}
	for _, t := range a.fileTabs {
		a.loadFileTab(t)
	}
	invalidate(a.hwnd)
}

// --- source wrapping ------------------------------------------------------------

// wrapCodeSpans soft-wraps one highlighted line into rows that fit maxW cells
// (CommitMono is monospace; wide runes count as two cells).
func wrapCodeSpans(cl codeLine, cell, maxW float32) [][]codeSpan {
	maxCells := int(maxW / cell)
	if maxCells < 8 {
		maxCells = 8
	}
	var out [][]codeSpan
	var cur []codeSpan
	curCells := 0
	flush := func() {
		out = append(out, cur)
		cur = nil
		curCells = 0
	}
	for _, sp := range cl.spans {
		var buf strings.Builder
		for _, r := range sp.text {
			cw := 1
			if r > 0x2E7F {
				cw = 2
			}
			if curCells+cw > maxCells {
				if buf.Len() > 0 {
					cur = append(cur, codeSpan{text: buf.String(), color: sp.color})
					buf.Reset()
				}
				flush()
			}
			buf.WriteRune(r)
			curCells += cw
		}
		if buf.Len() > 0 {
			cur = append(cur, codeSpan{text: buf.String(), color: sp.color})
		}
	}
	if len(cur) > 0 || len(out) == 0 {
		out = append(out, cur)
	}
	return out
}

type fileRowView struct {
	num   int
	spans []codeSpan
}

// --- painting -----------------------------------------------------------------

func (a *App) paintFiles(g *Graphics) {
	if !a.filesOpen {
		return
	}
	r := a.splitRect()
	g.fillRound(r.x, r.y+2, r.w, r.h, 12, 0x12000000)
	g.fillRound(r.x, r.y, r.w, r.h, 12, colSurface)
	g.strokeRound(r.x+0.5, r.y+0.5, r.w-1, r.h-1, 12, colLine, 1)

	// Header: dark document badge, title "文件", tab strip, close button.
	bx, by := r.x+16, r.y+12
	g.fillRound(bx, by, 22, 22, 5, colInk)
	g.strokeRound(bx+6.5, by+4.5, 9, 13, 2, colBgBase, 1.4)
	g.line(bx+8.5, by+9, bx+13.5, by+9, colBgBase, 1.2)
	g.line(bx+8.5, by+12.5, bx+13.5, by+12.5, colBgBase, 1.2)
	g.text(font(uiFamily(), 15, 1), "文件", r.x+46, r.y+11, 38, 24, colInk, 0, false)

	closeR := rectF{r.x + r.w - 14 - 26, r.y + 10, 26, 26}
	x := r.x + 86
	tabLimit := closeR.x - 6
	tf := font(uiFamily(), 11.5, 0)
	tfBold := font(uiFamily(), 11.5, 1)

	// Tree tab ("工作区文件"): always first, no close button.
	{
		title := "工作区文件"
		tw, _ := g.measure(tfBold, title)
		w := tw + 28
		if w < 56 {
			w = 56
		}
		if x+w <= tabLimit {
			row := rectF{x, r.y + 10, w, 26}
			active := a.fileTabActive == 0
			hoverTab := a.hoverID == "file_tab" && a.hoverArg == "tree"
			bg := uint32(0)
			if active {
				bg = colLayer2
			} else if hoverTab {
				bg = colLayer1
			}
			if bg != 0 {
				g.fillRound(row.x, row.y, row.w, row.h, 7, bg)
			}
			col := colMuted
			f := tf
			if active {
				col = colInk
				f = tfBold
			}
			g.text(f, title, row.x+12, row.y+5, row.w-16, 17, col, 0, true)
			a.addRegion("file_tab", "tree", row)
			x += w + 4
		}
	}
	// File tabs: title is the file's base name; the close button slot is
	// reserved for every tab so hover never truncates the title.
	for i, t := range a.fileTabs {
		base := filepath.Base(t.Path)
		tw, _ := g.measure(tfBold, base)
		w := tw + 46
		if w < 70 {
			w = 70
		}
		if x+w > tabLimit {
			break
		}
		row := rectF{x, r.y + 10, w, 26}
		active := a.fileTabActive == i+1
		hoverTab := a.hoverID == "file_tab" && a.hoverArg == t.Path
		bg := uint32(0)
		if active {
			bg = colLayer2
		} else if hoverTab {
			bg = colLayer1
		}
		if bg != 0 {
			g.fillRound(row.x, row.y, row.w, row.h, 7, bg)
		}
		col := colMuted
		f := tf
		if active {
			col = colInk
			f = tfBold
		}
		g.text(f, base, row.x+10, row.y+5, w-36, 17, col, 0, true)
		a.addRegion("file_tab", t.Path, rectF{row.x, row.y, row.w - 16, row.h})
		del := rectF{row.x + row.w - 22, row.y + 4, 18, 18}
		hoverDel := a.hoverID == "file_tab_close" && a.hoverArg == t.Path
		if hoverDel {
			g.fillRound(del.x, del.y, del.w, del.h, 5, colHover)
		}
		dc := colIconMuted
		if hoverDel {
			dc = colInk
		}
		g.line(del.x+6, del.y+6, del.x+12, del.y+12, dc, 1.3)
		g.line(del.x+12, del.y+6, del.x+6, del.y+12, dc, 1.3)
		a.addRegion("file_tab_close", t.Path, del)
		x += w + 4
	}
	if a.hoverID == "files_close" {
		g.fillRound(closeR.x, closeR.y, closeR.w, closeR.h, 6, colHover)
	}
	xc := colIconMuted
	if a.hoverID == "files_close" {
		xc = colInk
	}
	g.line(closeR.x+9, closeR.y+9, closeR.x+17, closeR.y+17, xc, 1.5)
	g.line(closeR.x+17, closeR.y+9, closeR.x+9, closeR.y+17, xc, 1.5)
	a.addRegion("files_close", "", closeR)
	g.fillRect(r.x+1, r.y+46, r.w-2, 1, colLineSoft)

	if t := a.activeFileTab(); t != nil {
		a.paintFileViewer(g, t)
	} else {
		a.paintFileTree(g)
	}
}

func (a *App) paintFileTree(g *Graphics) {
	r := a.splitRect()
	body := a.filesBodyRect()
	rows := a.fileTreeRows()
	total := float32(len(rows))*fileTreeRowH + 10
	a.fileTreeScrollMax = total - body.h
	if a.fileTreeScrollMax < 0 {
		a.fileTreeScrollMax = 0
	}
	if a.fileTreeScroll < 0 {
		a.fileTreeScroll = 0
	}
	if a.fileTreeScroll > a.fileTreeScrollMax {
		a.fileTreeScroll = a.fileTreeScrollMax
	}
	a.addRegion("file_tree", "", rectF{r.x, body.y, r.w, body.h})

	// Small caption row: workspace root path.
	rootPath := compactPath(absWorkspace(a.cfg.Workspace), 46)
	g.text(font("CommitMono", 10.8, 0), rootPath, body.x+14, body.y+8, body.w-28, 16, colFaint, 0, true)
	g.fillRect(body.x+1, body.y+28, body.w-2, 1, colLineSoft)

	listTop := body.y + 32
	listH := body.h - 32
	if listH < 20 {
		listH = 20
	}
	totalList := float32(len(rows))*fileTreeRowH + 10
	scrollMax := totalList - listH
	if scrollMax < 0 {
		scrollMax = 0
	}
	a.fileTreeScrollMax = scrollMax
	if a.fileTreeScroll > scrollMax {
		a.fileTreeScroll = scrollMax
	}

	clip := g.save()
	g.clipRect(body.x, listTop, body.w, listH)
	if len(rows) == 0 {
		g.text(font(uiFamily(), 12, 0), "工作区为空，或无法读取目录。", body.x+14, listTop+10, body.w-28, 18, colMuted, 0, true)
	}
	y := listTop + 4 - a.fileTreeScroll
	nameF := font(uiFamily(), 12.5, 0)
	active := a.activeFileTab()
	for _, row := range rows {
		if y+fileTreeRowH >= listTop-2 && y <= listTop+listH {
			indent := float32(row.Depth) * 14
			rx := body.x + 6
			rw := body.w - 12
			hover := a.hoverID == "file_row" && a.hoverArg == row.Rel
			isActive := active != nil && !row.IsDir && active.Path == row.Rel
			if hover || isActive {
				bg := colLayer1
				if hover {
					bg = colLayer2
				}
				g.fillRound(rx, y, rw, fileTreeRowH-2, 6, bg)
			}
			ix := body.x + 34 + indent
			tx := body.x + 48 + indent
			tw := body.x + body.w - 16 - tx
			if row.IsDir {
				cx := body.x + 15 + indent
				if row.Expanded {
					g.line(cx-4, y+11, cx, y+15, colIconMuted, 1.5)
					g.line(cx+4, y+11, cx, y+15, colIconMuted, 1.5)
				} else {
					g.line(cx-3, y+9, cx+1, y+13, colIconMuted, 1.5)
					g.line(cx+1, y+13, cx-3, y+17, colIconMuted, 1.5)
				}
				// folder glyph: tab + body
				g.fillRound(ix-7, y+7, 6, 4, 1.2, colIconFaint)
				g.fillRound(ix-7, y+9, 14, 9, 1.8, colIconFaint)
				g.text(nameF, row.Name, tx, y+4, tw, 18, colInk, 0, true)
			} else {
				g.strokeRound(ix-5, y+6, 10, 13, 1.6, colIconFaint, 1.2)
				g.line(ix-2, y+11, ix+2, y+11, colIconFaint, 1.1)
				g.line(ix-2, y+14, ix+2, y+14, colIconFaint, 1.1)
				col := colInkSoft
				if isActive {
					col = colInk
				}
				g.text(nameF, row.Name, tx, y+4, tw, 18, col, 0, true)
			}
			a.addRegion("file_row", row.Rel, rectF{rx, y, rw, fileTreeRowH - 2})
		}
		y += fileTreeRowH
	}
	g.restore(clip)

	if scrollMax > 0 {
		track := rectF{body.x + body.w - 8, listTop + 6, 4, listH - 12}
		thumbH := listH * listH / totalList
		if thumbH < 30 {
			thumbH = 30
		}
		if thumbH > track.h {
			thumbH = track.h
		}
		thumbY := track.y + (a.fileTreeScroll/scrollMax)*(track.h-thumbH)
		g.fillRound(track.x, thumbY, track.w, thumbH, 2, colScrollThumb)
	}
}

func paintFileToolBtn(g *Graphics, a *App, id, arg, label string, x, y float32, on bool) float32 {
	f := font(uiFamily(), 11.2, 1)
	tw, _ := g.measure(f, label)
	w := tw + 20
	if w < 40 {
		w = 40
	}
	btn := rectF{x - w, y, w, 24}
	hov := a.hoverID == id && (arg == "" || a.hoverArg == arg)
	bg := uint32(0)
	if on {
		bg = colLayer3
	}
	if hov {
		bg = colHover
	}
	if bg != 0 {
		g.fillRound(btn.x, btn.y, btn.w, btn.h, 6, bg)
	} else {
		g.strokeRound(btn.x+0.5, btn.y+0.5, btn.w-1, btn.h-1, 6, colLine, 1)
	}
	col := colMuted
	if on || hov {
		col = colInk
	}
	g.text(f, label, btn.x, btn.y+4, btn.w, 16, col, 1, false)
	a.addRegion(id, arg, btn)
	return btn.x
}

func (a *App) paintFileViewer(g *Graphics, t *fileTab) {
	bar := a.filesBarRect()
	body := a.filesBodyRect()

	// --- toolbar ---
	g.fillRect(bar.x, bar.y+bar.h-1, bar.w, 1, colLineSoft)
	// Right-side buttons (drawn right to left): 复制, 换行, 预览/源码.
	bx := bar.x + bar.w - 10
	by := bar.y + 5
	bx = paintFileToolBtn(g, a, "file_copy", t.Path, "复制", bx, by, false) - 6
	if !t.IsMD {
		// wrap toggle only matters for source views
		bx = paintFileToolBtn(g, a, "file_toggle_wrap", t.Path, "换行", bx, by, t.Wrap) - 6
	} else if !t.Rendered {
		bx = paintFileToolBtn(g, a, "file_toggle_wrap", t.Path, "换行", bx, by, t.Wrap) - 6
	}
	if t.IsMD && t.Err == "" && !t.Binary {
		label := "源码"
		if !t.Rendered {
			label = "预览"
		}
		bx = paintFileToolBtn(g, a, "file_toggle_render", t.Path, label, bx, by, false) - 6
	}

	// Left: language chip + size / line info.
	infoF := font(uiFamily(), 11, 0)
	info := ""
	if t.Binary {
		info = formatFileSize(t.Size)
	} else if t.Err == "" {
		info = formatFileSize(t.Size)
		if t.LineCount > 0 {
			info += " · " + itoa(t.LineCount) + " 行"
		}
		if t.Truncated {
			info += " · 已截断"
		}
	}
	infoW, _ := g.measure(infoF, info)
	infoX := bar.x + bar.w - 10 - infoW
	_ = infoX
	lang := t.Lang
	if lang == "" {
		lang = "text"
	}
	chipF := font("CommitMono", 10.8, 0)
	cw, _ := g.measure(chipF, lang)
	chipW := cw + 14
	chipX := bar.x + 12
	leftLimit := bx - 8
	if chipX+chipW <= leftLimit {
		g.fillRound(chipX, bar.y+7, chipW, 20, 5, colLayer2)
		g.text(chipF, lang, chipX, bar.y+9, chipW, 16, colMuted, 1, false)
		if chipX+chipW+10+infoW <= leftLimit {
			g.text(infoF, info, chipX+chipW+10, bar.y+8, infoW+4, 16, colFaint, 0, false)
		}
	}

	// --- body ---
	clip := g.save()
	g.clipRect(body.x, body.y, body.w, body.h)

	switch {
	case t.Err != "":
		g.fillEllipse(body.x+18, body.y+20, 8, 8, colRed)
		g.text(font(uiFamily(), 12.5, 0), t.Err, body.x+34, body.y+15, body.w-48, 20, colRed, 0, true)
		g.text(font(uiFamily(), 11.5, 0), "文件需位于配置的工作目录内，且为可读取的文本文件。", body.x+18, body.y+42, body.w-36, 18, colFaint, 0, true)
		g.restore(clip)
		return
	case t.Binary:
		hint := "二进制文件 · " + formatFileSize(t.Size)
		g.text(font(uiFamily(), 13, 1), hint, body.x+20, body.y+22, body.w-40, 22, colInk, 0, true)
		g.text(font(uiFamily(), 11.5, 0), "此文件类型无法以文本方式预览。", body.x+20, body.y+46, body.w-40, 18, colMuted, 0, true)
		g.restore(clip)
		return
	case !t.Loaded:
		g.text(font(uiFamily(), 12.5, 0), "正在加载文件…", body.x+18, body.y+16, body.w-36, 20, colMuted, 0, true)
		g.restore(clip)
		return
	case t.IsMD && t.Rendered:
		innerW := body.w - 28
		if innerW < 120 {
			innerW = 120
		}
		if t.MDBlocks == nil || t.MDWidth != innerW {
			t.MDBlocks = parseMarkdownBlocks(g, t.Content, innerW, colInk)
			t.MDWidth = innerW
			t.MDHeight = blocksHeight(t.MDBlocks)
		}
		noticeH := float32(0)
		if t.Truncated {
			noticeH = 26
		}
		total := t.MDHeight + noticeH + 24
		t.ScrollMax = total - body.h
		if t.ScrollMax < 0 {
			t.ScrollMax = 0
		}
		if t.Scroll < 0 {
			t.Scroll = 0
		}
		if t.Scroll > t.ScrollMax {
			t.Scroll = t.ScrollMax
		}
		y := body.y + 10 - t.Scroll
		regStart := len(a.regions)
		a.paintBlocks(g, t.MDBlocks, body.x+14, y, innerW, colInk)
		// Keep only code-copy buttons that are actually visible inside the
		// pane body; the rest would be invisible hit targets.
		kept := a.regions[:regStart]
		for _, reg := range a.regions[regStart:] {
			if reg.rect.y >= body.y-1 && reg.rect.y+reg.rect.h <= body.y+body.h+1 {
				kept = append(kept, reg)
			}
		}
		a.regions = kept
		if t.Truncated {
			f := font(uiFamily(), 11, 0)
			g.text(f, "… 文件较大，仅显示前面部分内容（点击工具栏「源码」查看原始文本，或刷新重新读取）", body.x+14, y+t.MDHeight+8, innerW, 18, colFaint, 0, true)
		}
		if t.MDHeight <= 0 {
			g.text(font(uiFamily(), 12.5, 0), "空文件", body.x+18, body.y+16, body.w-36, 20, colFaint, 0, true)
		}
		g.restore(clip)
		a.paintFileScrollbar(g, body, total, t.ScrollMax, t.Scroll)
		return
	}

	// Source view (non-Markdown files, or Markdown switched to 源码).
	// GDI+ MeasureString includes a layout padding in its width and treats
	// trailing whitespace inconsistently across GDI+ versions. Measuring with
	// a trailing sentinel glyph and subtracting the sentinel's own width
	// cancels both, giving the exact advance DrawString uses; adjacent styled
	// spans are then positioned without gaps and the cell-based wrapper
	// matches the drawn grid.
	f := codeFont(12.4, false)
	barW, _ := g.measure(f, "|")
	advance := func(s string) float32 {
		if s == "" {
			return 0
		}
		w, _ := g.measure(f, s+"|")
		w -= barW
		if w < 0 {
			w = 0
		}
		return w
	}
	cell := advance("M")
	if cell <= 0 {
		cell = 7.4
	}
	digits := len(itoa(maxInt(t.LineCount, 1)))
	gutterW := float32(14 + digits*8)
	textX := body.x + 4 + gutterW
	textW := body.w - (textX - body.x) - 14
	if textW < 60 {
		textW = 60
	}

	var rows []fileRowView
	if t.Wrap {
		for i, cl := range t.Code {
			wrapped := wrapCodeSpans(cl, cell, textW)
			for j, spans := range wrapped {
				num := 0
				if j == 0 {
					num = i + 1
				}
				rows = append(rows, fileRowView{num: num, spans: spans})
			}
		}
	} else {
		rows = make([]fileRowView, 0, len(t.Code))
		for i, cl := range t.Code {
			rows = append(rows, fileRowView{num: i + 1, spans: cl.spans})
		}
	}
	total := float32(len(rows))*fileLineH + 16
	t.ScrollMax = total - body.h
	if t.ScrollMax < 0 {
		t.ScrollMax = 0
	}
	if t.Scroll < 0 {
		t.Scroll = 0
	}
	if t.Scroll > t.ScrollMax {
		t.Scroll = t.ScrollMax
	}
	if len(rows) == 0 {
		g.text(font(uiFamily(), 12.5, 0), "空文件", body.x+18, body.y+16, body.w-36, 20, colFaint, 0, true)
		g.restore(clip)
		return
	}
	// Gutter separator.
	g.fillRect(body.x+gutterW+2, body.y, 1, body.h, colLineSoft)
	gutterF := font("CommitMono", 10.8, 0)
	first := int(t.Scroll / fileLineH)
	if first < 0 {
		first = 0
	}
	last := int((t.Scroll+body.h)/fileLineH) + 2
	if last > len(rows) {
		last = len(rows)
	}
	y0 := body.y + 8 - t.Scroll
	for i := first; i < last; i++ {
		row := rows[i]
		ly := y0 + float32(i)*fileLineH
		if row.num > 0 {
			g.text(gutterF, itoa(row.num), body.x+4, ly+3, gutterW-8, 16, colFaint, 2, false)
		}
		sx := textX
		for _, sp := range row.spans {
			g.text(f, sp.text, sx, ly+2, textW+120, fileLineH, sp.color, 0, false)
			sx += advance(sp.text)
		}
	}
	if t.Truncated {
		f := font(uiFamily(), 11, 0)
		ty := y0 + float32(len(rows))*fileLineH + 4
		if ty >= body.y-2 && ty <= body.y+body.h {
			g.text(f, "… 文件较大，仅显示前 "+itoa(maxFileLines)+" 行 / "+formatFileSize(maxFileBytes), textX, ty, textW, 18, colFaint, 0, true)
		}
	}
	g.restore(clip)
	a.paintFileScrollbar(g, body, total, t.ScrollMax, t.Scroll)
}

func (a *App) paintFileScrollbar(g *Graphics, body rectF, total, scrollMax, scroll float32) {
	if scrollMax <= 0 || total <= 0 {
		return
	}
	track := rectF{body.x + body.w - 8, body.y + 6, 4, body.h - 12}
	thumbH := body.h * body.h / total
	if thumbH < 30 {
		thumbH = 30
	}
	if thumbH > track.h {
		thumbH = track.h
	}
	thumbY := track.y
	if scrollMax > 0 {
		thumbY = track.y + (scroll/scrollMax)*(track.h-thumbH)
	}
	g.fillRound(track.x, thumbY, track.w, thumbH, 2, colScrollThumb)
}

func blocksHeight(blocks []mdBlock) float32 {
	var h float32
	for _, b := range blocks {
		h += b.marginTop + b.height + b.marginBottom
	}
	return h
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
