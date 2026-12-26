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
//   - a viewer with a toolbar (Markdown/table preview/source toggle, soft
//     wrap, copy contents, copy path, find in file) that renders Markdown with
//     the same block renderer as the chat transcript, shows CSV/TSV files as a
//     decoded table (table.go), shows image files through GDI+ codecs,
//     highlights source code with line numbers, and reports binary files
//     without trying to decode them;
//   - an upstream-style floating find bar (240x28, top-right over the content)
//     with a native EDIT field, "1/3" match counter, prev/next and close.

const (
	maxFileBytes   = 512 * 1024 // read cap for the viewer
	maxFileLines   = 4000       // source lines cap
	maxTreeRows    = 600        // visible tree rows cap
	maxFileMatches = 1000       // find matches cap per file
	fileTreeRowH   = float32(26)
	fileLineH      = float32(20)
	fileToolbarH   = float32(34)
	fileFindBarW   = float32(240) // upstream find bar chrome: 240 x 28 pt
	fileFindBarH   = float32(28)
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

// fileMatch is one case-insensitive find result in the source view: a cell
// range [Start, End) on display line Line (tabs expanded, wide runes = 2 cells).
type fileMatch struct {
	Line  int
	Start int
	End   int
}

// tableMatch is one case-insensitive find result inside the decoded table
// view (upstream table_view.rs marks in decoded cell bytes): a rune range
// [Start, End) on row Row, column Col of the flattened display text
// (tableDisplayCell); the copied value stays the untouched cell text.
type tableMatch struct {
	Row   int
	Col   int
	Start int
	End   int
}

// fileTab is one open file in the files pane (alongside the tree tab).
type fileTab struct {
	Path     string // workspace-relative path with forward slashes
	Rendered bool   // rendered preview mode (Markdown preview or CSV/TSV table) vs source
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

	// Image preview (PNG/JPEG/GIF/BMP/TIFF/ICO through the GDI+ codecs).
	IsImg  bool
	Img    *gpImage
	ImgErr bool

	// CSV/TSV table view (decoded table; upstream delimited::Table / table_view).
	IsTable    bool
	Table      *fileTable
	ScrollX    float32
	ScrollXMax float32

	// In-file find bar (floating over the viewer, upstream "查找" chrome).
	FindOpen    bool
	FindQuery   string
	FindIdx     int
	FindMatches []fileMatch
	FindCalcOK  bool
	FindCalcQ   string
	FindCalcN   int
	FindJump    bool

	// Table-view find (upstream table_view.rs text_highlights on decoded cells).
	TableFind   []tableMatch
	TableFindOK bool
	TableFindQ  string
	TableFindN  int

	// File watching (upstream files/watch.rs: filesystem change → reload the
	// file keeping view/scroll/find state). ModTime is the mtime seen at load.
	ModTime int64
}

// inTableView reports whether the tab currently shows the CSV/TSV table view.
func (t *fileTab) inTableView() bool {
	return t != nil && t.IsTable && t.Table != nil && t.Rendered
}

// findCount is the number of matches in the active view: decoded table cells
// in table view, source display lines otherwise.
func (t *fileTab) findCount() int {
	if t.inTableView() {
		return len(t.TableFind)
	}
	return len(t.FindMatches)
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

// fileFindBarRect is the floating find bar pinned 8pt from the top-right of
// the viewer body (mirrors upstream opencode-ui find_bar chrome: 240 x 28).
func (a *App) fileFindBarRect() rectF {
	body := a.filesBodyRect()
	x := body.x + body.w - 8 - fileFindBarW
	if x < body.x+4 {
		x = body.x + 4
	}
	return rectF{x, body.y + 8, fileFindBarW, fileFindBarH}
}

// fileFindEditRect is where the native find-field EDIT child sits inside the
// floating find bar (after the 16px magnifier icon, before the count slot).
func (a *App) fileFindEditRect() rectF {
	bar := a.fileFindBarRect()
	return rectF{bar.x + 30, bar.y + 3, 94, 22}
}

// fileFindShown reports whether the active tab currently shows the find bar:
// text-like, loaded and in the source view or the CSV/TSV table view (rendered
// Markdown previews search their source view instead, like the upstream
// FindBar switches to a findable surface).
func fileFindShown(t *fileTab) bool {
	return t != nil && t.FindOpen && t.Loaded && t.Err == "" && !t.Binary && !t.IsImg && !(t.Rendered && t.IsMD)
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
	ws := a.activeWorkspace()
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
	a.bindFindEdit(a.activeFileTab())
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

// openFileInBrowser hands an HTML workspace file over to the embedded
// browser pane (upstream files viewer "在浏览器中打开" /
// plugin.file.view.openInBrowser, files-open-browser-btn → open_workspace_preview).
// The browser pane is mutually exclusive with the files pane, so opening it
// closes the files split; the file stays open in its tab for switching back.
func (a *App) openFileInBrowser(t *fileTab) {
	if t == nil || !isHTMLPath(t.Path) {
		return
	}
	full, err := safeJoin(a.activeWorkspace(), filepath.FromSlash(t.Path))
	if err != nil {
		a.showToast("无法打开工作区以外的文件")
		return
	}
	if info, err := os.Stat(full); err != nil || info.IsDir() {
		a.showToast("无法打开 " + t.Path)
		return
	}
	a.termOpen = false
	a.filesOpen = false
	a.browserOpen = true
	a.panelOpen = ""
	if a.splitW < 420 {
		a.splitW = 460
	}
	a.syncEditVisibility()
	a.navigateBrowser(escapeFileURL(full))
	a.syncEditVisibility()
	if a.browserHwnd != 0 {
		setFocus(a.browserHwnd)
	}
	a.showToast("已在浏览器中打开：" + filepath.Base(t.Path))
	invalidate(a.hwnd)
}

func (a *App) switchFileTab(arg string) {
	if arg == "tree" {
		a.fileTabActive = 0
	} else if idx := a.fileTabIndex(arg); idx >= 0 {
		a.fileTabActive = idx + 1
	}
	a.bindFindEdit(a.activeFileTab())
	a.syncEditVisibility()
	invalidate(a.hwnd)
}

func (a *App) closeFileTab(arg string) {
	idx := a.fileTabIndex(arg)
	if idx < 0 {
		return
	}
	if t := a.fileTabs[idx]; t.Img != nil {
		t.Img.free()
		t.Img = nil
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
	a.bindFindEdit(a.activeFileTab())
	a.syncEditVisibility()
	invalidate(a.hwnd)
}

// --- in-file find -------------------------------------------------------------

// bindFindEdit syncs the native find EDIT with the tab's stored query (when
// switching tabs or reopening a tab with an active find bar).
func (a *App) bindFindEdit(t *fileTab) {
	if a.findEditHwnd == 0 || t == nil {
		return
	}
	if getWindowText(a.findEditHwnd) != t.FindQuery {
		setWindowText(a.findEditHwnd, t.FindQuery)
	}
	if t.FindQuery != "" {
		t.FindJump = true
	}
}

// toggleFileFind toggles the floating find bar for the active file tab. In a
// rendered Markdown preview it switches to the source view first so matches
// can be highlighted on the monospace grid; the CSV/TSV table view keeps its
// decoded grid and highlights matches inside the cells (upstream table_view).
func (a *App) toggleFileFind() {
	if !a.filesOpen {
		return
	}
	t := a.activeFileTab()
	if t == nil || !t.Loaded || t.Err != "" || t.Binary || t.IsImg {
		return
	}
	if t.FindOpen {
		t.FindOpen = false
		a.syncEditVisibility()
		a.focusEdit()
		invalidate(a.hwnd)
		return
	}
	if t.Rendered && t.IsMD {
		// Rendered Markdown previews search their raw source view (matches
		// highlight on the monospace cell grid).
		t.Rendered = false
		t.Scroll = 0
	}
	t.FindOpen = true
	a.bindFindEdit(t)
	a.syncEditVisibility()
	if a.findEditHwnd != 0 {
		setFocus(a.findEditHwnd)
	}
	invalidate(a.hwnd)
}

func (a *App) closeFileFind() {
	if t := a.activeFileTab(); t != nil {
		t.FindOpen = false
	}
	a.syncEditVisibility()
	a.focusEdit()
	invalidate(a.hwnd)
}

// fileFindChanged runs whenever the find field's text changes: the query is
// searched live and the viewer jumps to the first match.
func (a *App) fileFindChanged() {
	t := a.activeFileTab()
	if t == nil || !t.FindOpen {
		return
	}
	q := ""
	if a.findEditHwnd != 0 {
		q = getWindowText(a.findEditHwnd)
	}
	if q != t.FindQuery {
		t.FindQuery = q
		t.FindIdx = 0
	}
	t.FindCalcOK = false
	t.TableFindOK = false
	t.ensureFileMatches()
	if n := t.findCount(); n > 0 && t.FindIdx >= n {
		t.FindIdx = 0
	}
	t.FindJump = true
	invalidate(a.hwnd)
}

// fileFindStep moves the active match forward (+1) or backward (-1), wrapping.
func (a *App) fileFindStep(dir int) {
	t := a.activeFileTab()
	if t == nil || !t.FindOpen {
		return
	}
	t.ensureFileMatches()
	n := t.findCount()
	if n == 0 {
		return
	}
	t.FindIdx = ((t.FindIdx+dir)%n + n) % n
	t.FindJump = true
	invalidate(a.hwnd)
}

func runeCells(r rune) int {
	if r > 0x2E7F {
		return 2
	}
	return 1
}

// cellAtByte maps a byte offset in s to a monospace cell offset.
func cellAtByte(s string, byteIdx int) int {
	cells := 0
	for i, r := range s {
		if i >= byteIdx {
			break
		}
		cells += runeCells(r)
	}
	return cells
}

// spanCells counts the monospace cells covered by a row's spans.
func spanCells(spans []codeSpan) int {
	n := 0
	for _, sp := range spans {
		for _, r := range sp.text {
			n += runeCells(r)
		}
	}
	return n
}

// ensureFileMatches recomputes the case-insensitive find matches over the
// active view: the decoded table cells in table view, otherwise the display
// lines (tabs expanded), when the query or the content changed.
func (t *fileTab) ensureFileMatches() {
	if t.inTableView() {
		t.ensureTableMatches()
		return
	}
	if t.FindCalcOK && t.FindCalcQ == t.FindQuery && t.FindCalcN == len(t.Code) {
		return
	}
	t.FindCalcOK = true
	t.FindCalcQ = t.FindQuery
	t.FindCalcN = len(t.Code)
	t.FindMatches = nil
	q := strings.ToLower(t.FindQuery)
	if q == "" {
		t.FindIdx = 0
		return
	}
	for i, cl := range t.Code {
		if len(t.FindMatches) >= maxFileMatches {
			break
		}
		var b strings.Builder
		for _, sp := range cl.spans {
			b.WriteString(sp.text)
		}
		text := b.String()
		low := strings.ToLower(text)
		off := 0
		for len(t.FindMatches) < maxFileMatches {
			k := strings.Index(low[off:], q)
			if k < 0 {
				break
			}
			b0 := off + k
			b1 := b0 + len(q)
			if b1 > len(text) {
				b1 = len(text)
			}
			t.FindMatches = append(t.FindMatches, fileMatch{Line: i, Start: cellAtByte(text, b0), End: cellAtByte(text, b1)})
			if b1 <= off {
				break
			}
			off = b1
		}
	}
	if t.FindIdx < 0 || t.FindIdx >= len(t.FindMatches) {
		t.FindIdx = 0
	}
}

// ensureTableMatches recomputes case-insensitive find matches over the decoded
// table cells (row by row, column by column) when the query or the table
// changed. Matches live in flattened display text as rune ranges.
func (t *fileTab) ensureTableMatches() {
	tb := t.Table
	if t.TableFindOK && t.TableFindQ == t.FindQuery && t.TableFindN == len(tb.Rows) {
		return
	}
	t.TableFindOK = true
	t.TableFindQ = t.FindQuery
	t.TableFindN = len(tb.Rows)
	t.TableFind = nil
	q := strings.ToLower(t.FindQuery)
	if q == "" {
		t.FindIdx = 0
		return
	}
	for r := 0; r < len(tb.Rows) && len(t.TableFind) < maxFileMatches; r++ {
		for c := 0; c < len(tb.Chars) && len(t.TableFind) < maxFileMatches; c++ {
			text := tableDisplayCell(tb.cell(r, c))
			low := strings.ToLower(text)
			off := 0
			for len(t.TableFind) < maxFileMatches {
				k := strings.Index(low[off:], q)
				if k < 0 {
					break
				}
				b0 := off + k
				b1 := b0 + len(q)
				if b1 > len(text) {
					b1 = len(text)
				}
				t.TableFind = append(t.TableFind, tableMatch{Row: r, Col: c, Start: utf8.RuneCountInString(text[:b0]), End: utf8.RuneCountInString(text[:b1])})
				if b1 <= off {
					break
				}
				off = b1
			}
		}
	}
	if t.FindIdx < 0 || t.FindIdx >= len(t.TableFind) {
		t.FindIdx = 0
	}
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

// isDelimitedPath reports the table-capable file types (upstream delimited).
func isDelimitedPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv", ".tsv":
		return true
	}
	return false
}

// isHTMLPath reports the page types upstream offers the viewer's
// "在浏览器中打开" action for (plugin.file.view.openInBrowser / is_html_path,
// opens_as_page: .html and .htm).
func isHTMLPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".html", ".htm":
		return true
	}
	return false
}

// isImagePath reports the image types the GDI+ built-in codecs decode (static
// first frame for animated GIF/TIFF).
func isImagePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".bmp", ".tif", ".tiff", ".ico":
		return true
	}
	return false
}

// maxImagePixels guards against decoding absurdly large images into memory.
const maxImagePixels = 64 * 1024 * 1024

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

// loadFileTab reads a workspace file into the tab (text, Markdown, image or binary).
func (a *App) loadFileTab(t *fileTab) {
	if t.Img != nil {
		t.Img.free()
		t.Img = nil
	}
	t.Loaded = true
	t.Err = ""
	t.Binary = false
	t.Truncated = false
	t.IsImg = false
	t.ImgErr = false
	t.IsTable = false
	t.Table = nil
	t.ScrollX = 0
	t.ScrollXMax = 0
	t.Content = ""
	t.Code = nil
	t.MDBlocks = nil
	t.MDWidth = 0
	t.MDHeight = 0
	t.Scroll = 0
	t.ScrollMax = 0
	t.ModTime = 0
	t.FindOpen = false
	t.FindMatches = nil
	t.TableFind = nil
	t.FindIdx = 0
	t.FindCalcOK = false
	t.TableFindOK = false
	t.FindJump = false
	ws := a.activeWorkspace()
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
	t.ModTime = info.ModTime().UnixNano()
	t.Lang = langFromPath(t.Path)
	if isImagePath(t.Path) {
		t.IsImg = true
		t.IsMD = false
		t.Rendered = false
		t.LineCount = 0
		img := openGPImage(full)
		if img == nil || img.w*img.h > maxImagePixels {
			if img != nil {
				img.free()
			}
			t.ImgErr = true
			return
		}
		t.Img = img
		return
	}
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
	// CSV/TSV files open as the decoded table view when the whole read parsed
	// (upstream payload order: table before text; wider sheets or truncated
	// reads fall back to the source view).
	if !t.IsMD && isDelimitedPath(t.Path) && !t.Truncated {
		if tb := parseDelimitedTable(t.Path, text); tb != nil {
			t.IsTable = true
			t.Table = tb
			t.Rendered = true
		}
	}
	// Expand tabs for the monospace source view so indentation renders
	// consistently with the cell-based wrapper (Content keeps the original).
	// Markdown files keep their source lines too for the 源码 toggle.
	display := make([]string, len(lines))
	for i, ln := range lines {
		display[i] = strings.ReplaceAll(ln, "\t", "    ")
	}
	t.Code = highlightCode(display)
}

// watchFiles polls the open file tabs (and the workspace tree) for changes on
// disk and reloads changed files in place, keeping scroll, view mode and the
// find query (upstream files/watch.rs: filesystem.changed → reload). It is
// called once per second from the UI timer while the files pane is open, so
// edits made by the agent's write_file tool or an external editor show up
// without clicking refresh.
func (a *App) watchFiles() {
	a.ensureFileMaps()
	ws := a.activeWorkspace()
	reloaded := false
	// 1. Files: compare mtime + size against the values captured at load.
	for _, t := range a.fileTabs {
		if t == nil || !t.Loaded {
			continue
		}
		full, err := safeJoin(ws, filepath.FromSlash(t.Path))
		if err != nil {
			continue
		}
		info, err := os.Stat(full)
		if err != nil || info.IsDir() {
			continue
		}
		if info.ModTime().UnixNano() == t.ModTime && info.Size() == t.Size {
			continue
		}
		wasRendered := t.Rendered
		wasFind, query := t.FindOpen, t.FindQuery
		scroll, scrollX := t.Scroll, t.ScrollX
		active := t == a.activeFileTab()
		reloaded = true
		a.loadFileTab(t)
		t.Scroll = scroll
		t.ScrollX = scrollX
		if wasFind && t.Loaded && t.Err == "" && !t.Binary && !t.IsImg {
			t.FindOpen = true
			t.FindQuery = query
			t.FindCalcOK = false
			t.TableFindOK = false
		}
		if t.IsMD || t.IsTable {
			t.Rendered = wasRendered
			if t.Rendered && t.IsMD {
				t.FindOpen = false
			}
		}
		if active {
			a.bindFindEdit(t)
			a.showToast("文件已更新，已自动刷新：" + filepath.Base(t.Path))
		}
	}
	// 2. Tree: re-read the root and expanded directories whose mtime changed.
	var changed []string
	if a.fileTreeDirMod == nil {
		a.fileTreeDirMod = map[string]int64{}
	}
	checkDir := func(rel string) {
		full := ws
		if rel != "" {
			full = filepath.Join(ws, filepath.FromSlash(rel))
		}
		if info, err := os.Stat(full); err == nil {
			mt := info.ModTime().UnixNano()
			if prev, ok := a.fileTreeDirMod[rel]; ok && prev != mt {
				changed = append(changed, rel)
			} else if !ok {
				a.fileTreeDirMod[rel] = mt
			}
		}
	}
	checkDir("")
	for rel := range a.fileTreeExpanded {
		checkDir(rel)
	}
	for _, rel := range changed {
		if info, err := os.Stat(func() string {
			if rel == "" {
				return ws
			}
			return filepath.Join(ws, filepath.FromSlash(rel))
		}()); err == nil {
			a.fileTreeDirMod[rel] = info.ModTime().UnixNano()
		}
		delete(a.fileTreeCache, rel)
		delete(a.fileTreeErr, rel)
	}
	a.syncEditVisibility()
	if reloaded || len(changed) > 0 {
		invalidate(a.hwnd)
	}
}

// refreshFiles drops the cached tree and reloads all open file tabs from disk.
func (a *App) refreshFiles() {
	a.ensureFileMaps()
	a.fileTreeCache = map[string][]fileEntry{}
	a.fileTreeErr = map[string]string{}
	a.fileTreeDirMod = map[string]int64{}
	for _, t := range a.fileTabs {
		wasFind := t.FindOpen
		query := t.FindQuery
		a.loadFileTab(t)
		if wasFind {
			t.FindOpen = true
			t.FindQuery = query
			t.FindCalcOK = false
			t.TableFindOK = false
		}
	}
	a.bindFindEdit(a.activeFileTab())
	a.syncEditVisibility()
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
	line  int // 0-based source line index
	start int // starting cell within the wrapped line
	cells int // cells covered by this row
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
	rootPath := compactPath(a.activeWorkspace(), 46)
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

// paintFileIconBtn draws a compact 26x24 toolbar icon button (used for the
// upstream icon-only toolbar actions: find in file and copy path).
func paintFileIconBtn(g *Graphics, a *App, id, arg, icon string, x, y float32, on bool) float32 {
	const w = float32(26)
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
	c := colMuted
	if on || hov {
		c = colInk
	}
	cx, cy := btn.x+btn.w/2, btn.y+btn.h/2
	switch icon {
	case "find":
		// Magnifying glass: lens ring + diagonal handle (upstream MAGNIFYING_GLASS).
		g.strokeEllipse(cx-4.6, cy-5.2, 7.6, 7.6, c, 1.5)
		g.line(cx+1.4, cy+1.8, cx+4.8, cy+4.8, c, 1.8)
	case "copy-path":
		// Two overlapping rounded sheets (copy glyph), front sheet knocks out
		// the back sheet's lines with the button fill so the icon stays clean.
		fill := colSurface
		if bg != 0 {
			fill = bg
		}
		back := rectF{cx - 5.6, cy - 5.2, 7.6, 8.8}
		front := rectF{cx - 1.8, cy - 3.2, 7.6, 8.8}
		g.strokeRound(back.x, back.y, back.w, back.h, 1.6, c, 1.3)
		g.fillRound(front.x+1.2, front.y+1.2, front.w-2.4, front.h-2.4, 1.0, fill)
		g.strokeRound(front.x, front.y, front.w, front.h, 1.6, c, 1.3)
	}
	a.addRegion(id, arg, btn)
	return btn.x
}

// paintFileIconGlyph draws a 16px glyph used inside the floating find bar
// (magnifier / chevrons / close) in the given colour.
func paintFileIconGlyph(g *Graphics, glyph string, cx, cy float32, c uint32, sw float32) {
	switch glyph {
	case "magnifier":
		g.strokeEllipse(cx-4.9, cy-5.2, 7.6, 7.6, c, sw)
		g.line(cx+1.2, cy+1.5, cx+4.6, cy+4.6, c, sw+0.3)
	case "chevron-up":
		g.line(cx-3.6, cy+1.6, cx, cy-2.2, c, sw)
		g.line(cx, cy-2.2, cx+3.6, cy+1.6, c, sw)
	case "chevron-down":
		g.line(cx-3.6, cy-1.6, cx, cy+2.2, c, sw)
		g.line(cx, cy+2.2, cx+3.6, cy-1.6, c, sw)
	case "close":
		g.line(cx-3.2, cy-3.2, cx+3.2, cy+3.2, c, sw)
		g.line(cx+3.2, cy-3.2, cx-3.2, cy+3.2, c, sw)
	}
}

func (a *App) paintFileViewer(g *Graphics, t *fileTab) {
	bar := a.filesBarRect()
	body := a.filesBodyRect()

	// --- toolbar ---
	g.fillRect(bar.x, bar.y+bar.h-1, bar.w, 1, colLineSoft)
	// Right-side buttons (drawn right to left): 复制路径(icon), 复制, 换行,
	// 查找(icon), 预览/源码, 在浏览器中打开 (HTML only; upstream
	// files-open-browser-btn sits left of the other actions). 复制/换行/查找
	// only apply to text-like tabs; image files keep 复制路径. Rendered
	// Markdown / CSV tables hide 换行 (upstream hides wrap while a rendered
	// preview is showing).
	textLike := t.Err == "" && t.Loaded && !t.Binary && !t.IsImg
	bx := bar.x + bar.w - 10
	by := bar.y + 5
	bx = paintFileIconBtn(g, a, "file_copy_path", t.Path, "copy-path", bx, by, false) - 6
	if textLike {
		bx = paintFileToolBtn(g, a, "file_copy", t.Path, "复制", bx, by, false) - 6
		if !t.Rendered {
			bx = paintFileToolBtn(g, a, "file_toggle_wrap", t.Path, "换行", bx, by, t.Wrap) - 6
		}
		bx = paintFileIconBtn(g, a, "file_find", t.Path, "find", bx, by, t.FindOpen) - 6
	}
	if (t.IsMD || t.IsTable) && t.Err == "" && !t.Binary && !t.IsImg {
		label := "源码"
		if !t.Rendered {
			label = "预览"
		}
		bx = paintFileToolBtn(g, a, "file_toggle_render", t.Path, label, bx, by, false) - 6
	}
	if t.Loaded && t.Err == "" && isHTMLPath(t.Path) {
		bx = paintFileToolBtn(g, a, "file_open_browser", t.Path, "在浏览器中打开", bx, by, false) - 6
	}

	// Left: language chip + size / line info.
	infoF := font(uiFamily(), 11, 0)
	info := ""
	switch {
	case t.Err != "":
	case t.IsImg:
		info = formatFileSize(t.Size)
		if t.Img != nil {
			info += " · " + itoa(t.Img.w) + "×" + itoa(t.Img.h)
		}
	case t.Binary:
		info = formatFileSize(t.Size)
	case t.IsTable && t.Table != nil:
		// Decoded table metadata (upstream: columns / rows strings).
		dataRows := t.Table.TotalRows - 1
		if dataRows < 0 {
			dataRows = 0
		}
		info = formatFileSize(t.Size) + " · " + itoa(dataRows) + " 行 · " + itoa(t.Table.Columns) + " 列"
	default:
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
	case t.IsImg:
		if t.Img == nil || t.ImgErr {
			g.text(font(uiFamily(), 13, 1), "无法预览此图片", body.x+20, body.y+22, body.w-40, 22, colInk, 0, true)
			g.text(font(uiFamily(), 11.5, 0), "文件已损坏或格式不受支持（支持 PNG、JPEG、GIF、BMP、TIFF、ICO）。", body.x+20, body.y+46, body.w-40, 18, colMuted, 0, true)
			g.restore(clip)
			return
		}
		// Fit the image inside the body (never upscaling past 1:1), centred,
		// with a hairline outline so light images stay visible on light themes.
		pad := float32(16)
		availW := body.w - pad*2
		availH := body.h - pad*2
		if availW < 40 {
			availW = 40
		}
		if availH < 40 {
			availH = 40
		}
		iw, ih := float32(t.Img.w), float32(t.Img.h)
		scale := availW / iw
		if s := availH / ih; s < scale {
			scale = s
		}
		if scale > 1 {
			scale = 1
		}
		dw, dh := iw*scale, ih*scale
		dx := body.x + (body.w-dw)/2
		dy := body.y + (body.h-dh)/2
		t.ScrollMax = 0
		t.Scroll = 0
		g.strokeRound(dx-1, dy-1, dw+2, dh+2, 2, colLine, 1)
		g.drawGPImage(t.Img, dx, dy, dw, dh)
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
	case t.IsTable && t.Table != nil && t.Rendered:
		// CSV/TSV decoded table view (upstream table_view.rs). Find runs over
		// the decoded cells and stays in the table view.
		if fileFindShown(t) {
			t.ensureFileMatches()
		}
		a.paintFileTable(g, t, body)
		g.restore(clip)
		if t.ScrollMax > 0 {
			a.paintFileScrollbar(g, body, tableTotalH(t), t.ScrollMax, t.Scroll)
		}
		a.paintFileTableHScrollbar(g, t, body)
		if fileFindShown(t) {
			a.paintFileFindBar(g, t)
		}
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
			cellOff := 0
			for j, spans := range wrapped {
				num := 0
				if j == 0 {
					num = i + 1
				}
				rc := spanCells(spans)
				rows = append(rows, fileRowView{num: num, spans: spans, line: i, start: cellOff, cells: rc})
				cellOff += rc
			}
		}
	} else {
		rows = make([]fileRowView, 0, len(t.Code))
		for i, cl := range t.Code {
			rows = append(rows, fileRowView{num: i + 1, spans: cl.spans, line: i, cells: spanCells(cl.spans)})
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
		if fileFindShown(t) {
			a.paintFileFindBar(g, t)
		}
		return
	}
	if fileFindShown(t) {
		t.ensureFileMatches()
		// Jump the active match into view (vertically centred) when the query,
		// step buttons or Enter asked for it.
		if t.FindJump {
			t.FindJump = false
			if len(t.FindMatches) > 0 && t.FindIdx >= 0 && t.FindIdx < len(t.FindMatches) {
				m := t.FindMatches[t.FindIdx]
				targetRow := -1
				for ri := range rows {
					row := rows[ri]
					if row.line != m.Line {
						continue
					}
					targetRow = ri
					if m.Start >= row.start && m.Start < row.start+maxInt(row.cells, 1) {
						break
					}
				}
				if targetRow >= 0 {
					sc := float32(8 + targetRow*int(fileLineH) - int(body.h)/2 + int(fileLineH)/2)
					if sc < 0 {
						sc = 0
					}
					if sc > t.ScrollMax {
						sc = t.ScrollMax
					}
					t.Scroll = sc
				}
			}
		}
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
	// Find highlights: map visible line -> match indices.
	var byLine map[int][]int
	if fileFindShown(t) && len(t.FindMatches) > 0 {
		byLine = make(map[int][]int, 16)
		for mi, m := range t.FindMatches {
			if m.Line >= first-1 && m.Line <= last {
				byLine[m.Line] = append(byLine[m.Line], mi)
			}
		}
	}
	y0 := body.y + 8 - t.Scroll
	for i := first; i < last; i++ {
		row := rows[i]
		ly := y0 + float32(i)*fileLineH
		if row.num > 0 {
			g.text(gutterF, itoa(row.num), body.x+4, ly+3, gutterW-8, 16, colFaint, 2, false)
		}
		// Highlight match cells behind the text: soft amber for all matches,
		// stronger fill + outline for the active match.
		if ms := byLine[row.line]; len(ms) > 0 {
			rowEnd := row.start + row.cells
			for _, mi := range ms {
				m := t.FindMatches[mi]
				s, e := m.Start, m.End
				if s < row.start {
					s = row.start
				}
				if e > rowEnd {
					e = rowEnd
				}
				if e <= s {
					continue
				}
				hx := textX + float32(s-row.start)*cell
				hw := float32(e-s) * cell
				if mi == t.FindIdx {
					g.fillRect(hx, ly+1, hw, fileLineH-2, withAlpha(colAmber, 0x66))
					g.strokeRect(hx, ly+1, hw, fileLineH-2, colAmber, 1.4)
				} else {
					g.fillRect(hx, ly+1, hw, fileLineH-2, withAlpha(colAmber, 0x44))
				}
			}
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
	if fileFindShown(t) {
		a.paintFileFindBar(g, t)
	}
}

// paintFileFindBar draws the upstream-style floating find bar (240x28 rounded
// surface pinned 8pt from the viewer's top-right): magnifier glyph, the native
// EDIT overlays the field area, "1/3" match counter, prev/next chevrons and a
// close button.
func (a *App) paintFileFindBar(g *Graphics, t *fileTab) {
	bar := a.fileFindBarRect()
	g.fillRound(bar.x+1, bar.y+2, bar.w-2, bar.h, 7, 0x16000000)
	g.fillRound(bar.x, bar.y, bar.w, bar.h, 6, colSurface)
	ring := colLine
	if a.findEditFocus {
		ring = colFocus
	}
	g.strokeRound(bar.x+0.5, bar.y+0.5, bar.w-1, bar.h-1, 6, ring, 1)
	// Magnifier (16px) at the left.
	paintFileIconGlyph(g, "magnifier", bar.x+16, bar.y+14, colIconMuted, 1.4)
	if a.hwnd == 0 {
		// Off-screen snapshot: no native EDIT child exists, draw its text.
		er := a.fileFindEditRect()
		if t.FindQuery != "" {
			g.text(font(uiFamily(), 12, 0), t.FindQuery, er.x+2, er.y+3, er.w-4, 18, colInk, 0, true)
		} else {
			g.text(font(uiFamily(), 12, 0), "查找", er.x+2, er.y+3, er.w-4, 18, colFaint, 0, true)
		}
	}
	// Match counter (hidden while the field is empty, upstream chrome rule).
	total := t.findCount()
	if t.FindQuery != "" {
		shown := 0
		if total > 0 {
			shown = t.FindIdx + 1
		}
		cnt := itoa(shown) + "/" + itoa(total)
		g.text(font(uiFamily(), 11, 0), cnt, bar.x+128, bar.y+6, 42, 16, colMuted, 2, false)
	}
	enabled := total > 0
	ink := colIconMuted
	if !enabled {
		ink = withAlpha(colIconMuted, 0x66)
	}
	// Prev / next / close: 20x20 buttons, 4pt right padding (bar 240 wide:
	// prev at +176, next at +196, close at +216).
	btnBg := func(r rectF, id string) uint32 {
		if a.hoverID == id {
			return colHover
		}
		return 0
	}
	prevR := rectF{bar.x + 176, bar.y + 4, 20, 20}
	nextR := rectF{bar.x + 196, bar.y + 4, 20, 20}
	closeR := rectF{bar.x + 216, bar.y + 4, 20, 20}
	if bg := btnBg(prevR, "file_find_prev"); bg != 0 && enabled {
		g.fillRound(prevR.x, prevR.y, prevR.w, prevR.h, 4, bg)
	}
	if bg := btnBg(nextR, "file_find_next"); bg != 0 && enabled {
		g.fillRound(nextR.x, nextR.y, nextR.w, nextR.h, 4, bg)
	}
	if bg := btnBg(closeR, "file_find_close"); bg != 0 {
		g.fillRound(closeR.x, closeR.y, closeR.w, closeR.h, 4, bg)
	}
	paintFileIconGlyph(g, "chevron-up", prevR.x+10, prevR.y+10, ink, 1.5)
	paintFileIconGlyph(g, "chevron-down", nextR.x+10, nextR.y+10, ink, 1.5)
	closeInk := colIconMuted
	if a.hoverID == "file_find_close" {
		closeInk = colInk
	}
	paintFileIconGlyph(g, "close", closeR.x+10, closeR.y+10, closeInk, 1.5)
	if enabled {
		a.addRegion("file_find_prev", "", prevR)
		a.addRegion("file_find_next", "", nextR)
	}
	a.addRegion("file_find_close", "", closeR)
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
