//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The Extensions panel surfaces three upstream desktop concepts in one
// Rune-style popover:
//
//   - Skills: SKILL.md files discovered in the same places upstream scans
//     (.opencode/skills, .claude/skills, .agents/skills in the workspace and in
//     the user's home). The agent can load any discovered skill through the
//     load_skill tool.
//   - Plugins: entries of the "plugin" array in opencode.json(c) plus local
//     plugin files in .opencode/plugin. JS/TS plugins need the Bun runtime and
//     are listed (not executed) by this native port.
//   - LSP: language servers relevant to the workspace's source files, checked
//     against PATH (installed / not installed).

type skillInfo struct {
	Name        string
	Description string
	Scope       string // "工作区" or "全局"
	Path        string
}

type pluginInfo struct {
	Name   string
	Source string
	Detail string
}

type lspInfo struct {
	Language  string
	Files     int
	Server    string
	Installed bool
	Detail    string
}

func parseSkillFrontmatter(raw string) (name, desc string) {
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(strings.TrimSpace(s), "---") {
		return "", ""
	}
	lines := strings.Split(s, "\n")
	started := false
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "---" {
			if started {
				break
			}
			started = true
			continue
		}
		if !started {
			continue
		}
		if strings.HasPrefix(t, "name:") {
			name = strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "name:")), "\"'")
		} else if strings.HasPrefix(t, "description:") {
			desc = strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "description:")), "\"'")
		}
	}
	return name, desc
}

func readSkillInfo(path, scope string) (skillInfo, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return skillInfo{}, false
	}
	if len(raw) > 128*1024 {
		raw = raw[:128*1024]
	}
	base := filepath.Base(filepath.Dir(path))
	if strings.EqualFold(filepath.Base(path), "SKILL.md") == false {
		base = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	name, desc := parseSkillFrontmatter(string(raw))
	if strings.TrimSpace(name) == "" {
		name = base
	}
	if strings.TrimSpace(desc) == "" {
		// First non-empty markdown line as a fallback description.
		body := string(raw)
		if i := strings.Index(body, "---"); i >= 0 {
			if j := strings.Index(body[i+3:], "---"); j >= 0 {
				body = body[i+3+j+3:]
			}
		}
		for _, ln := range strings.Split(body, "\n") {
			t := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(ln), "#"))
			if t != "" {
				desc = t
				break
			}
		}
	}
	if len([]rune(desc)) > 90 {
		desc = string([]rune(desc)[:90]) + "…"
	}
	return skillInfo{Name: name, Description: desc, Scope: scope, Path: path}, true
}

// discoverSkills scans the upstream skill roots for SKILL.md files (and loose
// *.md files at a root, matching upstream's scan).
func discoverSkills(ws string) []skillInfo {
	type root struct{ dir, scope string }
	roots := []root{
		{filepath.Join(ws, ".opencode", "skills"), "工作区"},
		{filepath.Join(ws, ".claude", "skills"), "工作区"},
		{filepath.Join(ws, ".agents", "skills"), "工作区"},
	}
	home := os.Getenv("USERPROFILE")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home != "" {
		roots = append(roots,
			root{filepath.Join(home, ".config", "opencode", "skills"), "全局"},
			root{filepath.Join(home, ".claude", "skills"), "全局"},
			root{filepath.Join(home, ".agents", "skills"), "全局"},
		)
	}
	var out []skillInfo
	seen := map[string]bool{}
	add := func(path, scope string) {
		info, ok := readSkillInfo(path, scope)
		if !ok {
			return
		}
		key := strings.ToLower(info.Name)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, info)
	}
	for _, r := range roots {
		entries, err := os.ReadDir(r.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if e.IsDir() {
				p := filepath.Join(r.dir, e.Name(), "SKILL.md")
				if _, err := os.Stat(p); err == nil {
					add(p, r.scope)
				}
			} else if strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
				add(filepath.Join(r.dir, e.Name()), r.scope)
			}
		}
	}
	return out
}

func findSkill(ws, name string) (skillInfo, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	for _, s := range discoverSkills(ws) {
		if strings.ToLower(s.Name) == key {
			return s, true
		}
	}
	return skillInfo{}, false
}

var pluginArrayRe = regexp.MustCompile(`(?s)"plugin"\s*:\s*\[(.*?)\]`)
var jsonStringRe = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)

func stripJSONC(raw string) string {
	var b strings.Builder
	inStr := false
	esc := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if inStr {
			b.WriteByte(c)
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			b.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(raw) && raw[i+1] == '/' {
			for i < len(raw) && raw[i] != '\n' {
				i++
			}
			if i < len(raw) {
				b.WriteByte('\n')
			}
			continue
		}
		if c == '/' && i+1 < len(raw) && raw[i+1] == '*' {
			i += 2
			for i+1 < len(raw) && !(raw[i] == '*' && raw[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func scanPluginConfig(path, label string) []pluginInfo {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	src := stripJSONC(string(raw))
	m := pluginArrayRe.FindStringSubmatch(src)
	if len(m) < 2 {
		return nil
	}
	var out []pluginInfo
	for _, sm := range jsonStringRe.FindAllStringSubmatch(m[1], -1) {
		spec := strings.TrimSpace(sm[1])
		if spec == "" {
			continue
		}
		out = append(out, pluginInfo{Name: spec, Source: label, Detail: "已配置 · JS 插件需 Bun 运行时，本移植版仅列出不执行"})
	}
	return out
}

func scanPluginDir(dir, label string) []pluginInfo {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []pluginInfo
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".js" && ext != ".ts" && ext != ".mjs" && ext != ".cjs" {
			continue
		}
		out = append(out, pluginInfo{Name: strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())), Source: label + " plugin 目录", Detail: "本地插件文件 · 需 Bun 运行时，本移植版仅列出不执行"})
	}
	return out
}

// discoverPlugins lists configured plugins from project/global opencode.json(c)
// and local plugin files under .opencode/plugin.
func discoverPlugins(ws string) []pluginInfo {
	var out []pluginInfo
	for _, f := range []string{"opencode.json", "opencode.jsonc"} {
		out = append(out, scanPluginConfig(filepath.Join(ws, f), "工作区 "+f)...)
	}
	home := os.Getenv("USERPROFILE")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home != "" {
		for _, f := range []string{"opencode.json", "opencode.jsonc"} {
			out = append(out, scanPluginConfig(filepath.Join(home, ".config", "opencode", f), "全局 "+f)...)
		}
	}
	out = append(out, scanPluginDir(filepath.Join(ws, ".opencode", "plugin"), "工作区")...)
	if home != "" {
		out = append(out, scanPluginDir(filepath.Join(home, ".config", "opencode", "plugin"), "全局")...)
	}
	return out
}

var lspLanguages = []struct {
	Lang   string
	Exts   []string
	Server string
	Alt    string
}{
	{"Go", []string{".go"}, "gopls", ""},
	{"TypeScript / JavaScript", []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"}, "typescript-language-server", "vtsls"},
	{"Python", []string{".py", ".pyi"}, "pyright-langserver", "pylsp"},
	{"Rust", []string{".rs"}, "rust-analyzer", ""},
	{"C / C++", []string{".c", ".h", ".cc", ".cpp", ".hpp", ".cxx"}, "clangd", ""},
	{"Java", []string{".java"}, "jdtls", ""},
	{"Lua", []string{".lua"}, "lua-language-server", ""},
}

func countExts(ws string, exts []string) int {
	want := map[string]bool{}
	for _, e := range exts {
		want[e] = true
	}
	skip := map[string]bool{"node_modules": true, ".git": true, "vendor": true, "dist": true, "build": true, "target": true, ".opencode": true, ".claude": true, ".agents": true, "coverage": true, "out": true, "tmp": true}
	type item struct {
		dir   string
		depth int
	}
	queue := []item{{ws, 0}}
	count := 0
	visited := 0
	for len(queue) > 0 && visited < 6000 {
		cur := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(cur.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			visited++
			if visited >= 6000 {
				break
			}
			name := e.Name()
			if e.IsDir() {
				if skip[name] || strings.HasPrefix(name, ".") || cur.depth >= 3 {
					continue
				}
				queue = append(queue, item{filepath.Join(cur.dir, name), cur.depth + 1})
				continue
			}
			if want[strings.ToLower(filepath.Ext(name))] {
				count++
			}
		}
	}
	return count
}

// discoverLSP reports which language servers are relevant to the workspace's
// source files and whether each server binary is available in PATH.
func discoverLSP(ws string) []lspInfo {
	var out []lspInfo
	for _, l := range lspLanguages {
		n := countExts(ws, l.Exts)
		if n == 0 {
			continue
		}
		info := lspInfo{Language: l.Lang, Files: n, Server: l.Server, Detail: "未安装（PATH 中未找到 " + l.Server + "）"}
		if p, err := exec.LookPath(l.Server); err == nil {
			info.Installed = true
			info.Detail = "已安装 · " + p
		} else if l.Alt != "" {
			if p, err := exec.LookPath(l.Alt); err == nil {
				info.Server = l.Alt
				info.Installed = true
				info.Detail = "已安装 · " + p
			}
		}
		out = append(out, info)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Files > out[j].Files })
	return out
}

func (a *App) refreshExtensions() {
	ws := absWorkspace(a.cfg.Workspace)
	a.extSkills = discoverSkills(ws)
	a.extPlugins = discoverPlugins(ws)
	a.extLSP = discoverLSP(ws)
	a.extScanned = true
}

// --- painting -----------------------------------------------------------------

func (a *App) paintExtensionsPanel(g *Graphics) {
	if !a.extScanned {
		a.refreshExtensions()
	}
	pw := float32(400)
	px := rectF{float32(a.width) - 332, 48, 320, 400}
	_ = px
	x := float32(176)
	if x+pw > float32(a.width)-12 {
		pw = float32(a.width) - 24
		x = 12
	}
	// Measure the content height first so the popover hugs its rows. Each
	// section is capped so skills, plugins and LSP status always stay visible;
	// overflow is summarised in a "+N" line.
	skillRowH := float32(40)
	pluginRowH := float32(38)
	lspRowH := float32(36)
	skillCap, pluginCap, lspCap := 6, 2, 4
	nSkills := len(a.extSkills)
	if nSkills > skillCap {
		nSkills = skillCap
	}
	nPlugins := len(a.extPlugins)
	if nPlugins > pluginCap {
		nPlugins = pluginCap
	}
	nLSP := len(a.extLSP)
	if nLSP > lspCap {
		nLSP = lspCap
	}
	h := float32(64) // header
	h += 24 + float32(nSkills)*skillRowH
	if len(a.extSkills) == 0 {
		h += 34
	} else if len(a.extSkills) > nSkills {
		h += 22
	}
	h += 24 + float32(nPlugins)*pluginRowH
	if len(a.extPlugins) == 0 {
		h += 26
	} else if len(a.extPlugins) > nPlugins {
		h += 22
	}
	h += 24 + float32(nLSP)*lspRowH
	if len(a.extLSP) == 0 {
		h += 34
	} else if len(a.extLSP) > nLSP {
		h += 22
	}
	h += 40 // footer
	maxH := float32(a.height) - 72
	if h > maxH {
		h = maxH
	}
	if h < 240 {
		h = 240
	}
	p := rectF{x, 48, pw, h}
	g.fillRound(p.x, p.y+2, p.w, p.h, 12, 0x1A000000)
	g.fillRound(p.x, p.y, p.w, p.h, 12, colSurface)
	g.strokeRound(p.x+0.5, p.y+0.5, p.w-1, p.h-1, 12, colLine, 1)
	a.addRegion("panel_bg", "", p)

	g.text(font(uiFamily(), 12, 1), "扩展", p.x+16, p.y+12, 100, 18, colMuted, 0, false)
	g.text(font(uiFamily(), 11, 0), "技能 · 插件 · 语言服务器", p.x+56, p.y+13, 180, 16, colFaint, 0, false)
	// Refresh button on the right side of the header.
	refR := rectF{p.x + p.w - 70, p.y + 8, 58, 24}
	if a.hoverID == "ext_refresh" {
		g.fillRound(refR.x, refR.y, refR.w, refR.h, 6, colLayer2)
	}
	g.text(font(uiFamily(), 11, 0), "刷新", refR.x, refR.y+4, refR.w, 16, colMuted, 1, false)
	a.addRegion("ext_refresh", "", refR)
	g.fillRect(p.x+1, p.y+38, p.w-2, 1, colLineSoft)

	clip := g.save()
	g.clipRect(p.x, p.y+39, p.w, p.h-39)
	y := p.y + 46
	bottom := p.y + p.h - 6
	mut := font(uiFamily(), 11, 0)
	faint := font(uiFamily(), 11, 0)

	// Skills
	g.text(font(uiFamily(), 11, 1), "技能  ("+itoa(len(a.extSkills))+")", p.x+16, y, 200, 16, colFaint, 0, false)
	y += 20
	if len(a.extSkills) == 0 {
		g.text(mut, "未发现技能。在 .opencode\\skills\\<名称>\\SKILL.md 中放置技能后会自动出现在这里。", p.x+16, y, p.w-32, 30, colFaint, 0, true)
		y += 34
	}
	for si, s := range a.extSkills {
		if si >= skillCap || y+skillRowH > bottom {
			break
		}
		row := rectF{p.x + 8, y, p.w - 16, skillRowH - 4}
		hover := a.hoverID == "ext_skill" && a.hoverArg == s.Name
		if hover {
			g.fillRound(row.x, row.y, row.w, row.h, 7, colLayer1)
		}
		g.fillRound(row.x+6, row.y+8, 18, 18, 5, colInk)
		g.text(font("CommitMono", 10.5, 1), "S", row.x+6, row.y+9, 18, 16, colBgBase, 1, false)
		// Scope pill on the right.
		sw, _ := g.measure(mut, s.Scope)
		pill := rectF{row.x + row.w - sw - 18, row.y + 7, sw + 12, 17}
		g.fillRound(pill.x, pill.y, pill.w, pill.h, 8, colLayer2)
		g.text(mut, s.Scope, pill.x, pill.y+1, pill.w, 15, colMuted, 1, false)
		g.text(font(uiFamily(), 12.5, 1), s.Name, row.x+32, row.y+4, row.w-42-(sw+20), 18, colInk, 0, true)
		g.text(mut, s.Description, row.x+32, row.y+20, row.w-42, 15, colMuted, 0, true)
		a.addRegion("ext_skill", s.Name, row)
		y += skillRowH
	}
	if len(a.extSkills) > skillCap {
		g.text(mut, "… 还有 "+itoa(len(a.extSkills)-skillCap)+" 个技能（更多技能位于 .opencode\\skills 或全局 skills 目录）", p.x+16, y, p.w-32, 16, colFaint, 0, true)
		y += 22
	}
	y += 4

	// Plugins
	g.text(font(uiFamily(), 11, 1), "插件  ("+itoa(len(a.extPlugins))+")", p.x+16, y, 200, 16, colFaint, 0, false)
	y += 20
	if len(a.extPlugins) == 0 {
		g.text(mut, "未配置插件。可在 opencode.json 的 \"plugin\" 数组或 .opencode\\plugin 目录中配置。", p.x+16, y, p.w-32, 18, colFaint, 0, true)
		y += 26
	}
	for pi, pl := range a.extPlugins {
		if pi >= pluginCap || y+pluginRowH > bottom {
			break
		}
		row := rectF{p.x + 8, y, p.w - 16, pluginRowH - 4}
		g.fillRound(row.x+6, row.y+8, 18, 18, 5, colLayer2)
		g.strokeEllipse(row.x+11, row.y+13, 8, 8, colInkSoft, 1.3)
		g.fillEllipse(row.x+14, row.y+16, 2, 2, colInkSoft)
		g.text(font("CommitMono", 11.4, 0), pl.Name, row.x+32, row.y+3, row.w-40, 17, colInk, 0, true)
		g.text(faint, pl.Source+" · "+pl.Detail, row.x+32, row.y+19, row.w-40, 15, colMuted, 0, true)
		a.addRegion("ext_plugin", pl.Name, row)
		y += pluginRowH
	}
	if len(a.extPlugins) > pluginCap {
		g.text(mut, "… 还有 "+itoa(len(a.extPlugins)-pluginCap)+" 个插件", p.x+16, y, p.w-32, 16, colFaint, 0, true)
		y += 22
	}
	y += 4

	// Language servers
	g.text(font(uiFamily(), 11, 1), "LSP 语言服务器（按工作区文件检测）", p.x+16, y, p.w-32, 16, colFaint, 0, false)
	y += 20
	if len(a.extLSP) == 0 {
		g.text(mut, "工作区中没有检测到受支持语言的源文件（Go / TS / JS / Python / Rust / C / C++ / Java / Lua）。", p.x+16, y, p.w-32, 30, colFaint, 0, true)
		y += 34
	}
	for li, l := range a.extLSP {
		if li >= lspCap || y+lspRowH > bottom {
			break
		}
		row := rectF{p.x + 8, y, p.w - 16, lspRowH - 4}
		dot := colYellowIcon
		status := "未安装"
		if l.Installed {
			dot = colGreen
			status = "已安装"
		}
		g.fillEllipse(row.x+10, row.y+12, 7, 7, dot)
		g.text(font(uiFamily(), 12, 0), l.Language, row.x+26, row.y+4, 150, 17, colInk, 0, true)
		sw, _ := g.measure(mut, status)
		g.text(mut, status, row.x+row.w-sw-6, row.y+5, sw+4, 15, colMuted, 0, false)
		g.text(font("CommitMono", 10.8, 0), itoa(l.Files)+" 个文件 · "+l.Server+" · "+l.Detail, row.x+26, row.y+20, row.w-36, 14, colFaint, 0, true)
		a.addRegion("ext_lsp", l.Server, row)
		y += lspRowH
	}
	if len(a.extLSP) > lspCap {
		g.text(mut, "… 还有 "+itoa(len(a.extLSP)-lspCap)+" 种语言", p.x+16, y, p.w-32, 16, colFaint, 0, true)
		y += 22
	}
	g.restore(clip)

	// Footer hint
	g.fillRect(p.x+1, p.y+p.h-30, p.w-2, 1, colLineSoft)
	g.text(font(uiFamily(), 10.8, 0), "技能来自 .opencode\\skills，插件来自 opencode.json，LSP 按 PATH 检测；点击技能可填入提示", p.x+16, p.y+p.h-22, p.w-32, 16, colFaint, 0, true)
}
