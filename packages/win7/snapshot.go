//go:build windows

package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// renderSnapshot draws the real UI off-screen and saves it as a PNG. It is used
// for visual regression checks in CI and for previewing without a display.
func renderSnapshot(path string, width, height int, demo bool, view, theme string, dark bool) error {
	setProcessDPIAware()
	gfxStart()
	cfg := LoadConfig()
	if demo {
		cfg.Model = "deepseek-v4-flash"
		cfg.BaseURL = "http://192.168.31.3:8080/v1"
		cfg.Workspace = "D:\\myProject\\opencode-win7"
	}
	if theme == "" {
		theme = cfg.Theme
		if cfg.DarkMode {
			dark = true
		}
	}
	applyDesktopTheme(theme, dark)
	if width < 920 {
		width = 920
	}
	if height < 620 {
		height = 620
	}
	app := newApp(cfg)
	app.width, app.height = width, height
	app.autoScroll = true
	app.toast = ""
	app.blinkOn = true
	app.spinTick = 2
	now := time.Now().UnixMilli()

	if demo && view == "welcome" {
		app.reasoningOpen = map[string]bool{}
		app.editFocus = false
	} else if demo {
		user := Message{ID: "demo_u1", Role: "user", Content: "请用 Go 写一个 Hello World 程序，并解释每一行代码。", CreatedAt: now}
		answer := "好的，下面是一个最简的 Go 程序：\n\n```go\npackage main\n\nimport \"fmt\"\n\nfunc main() {\n    fmt.Println(\"Hello, Windows 7!\")\n}\n```\n\n**逐行解释：**\n\n- `package main`：声明主包，Go 程序从 `main` 包启动。\n- `import \"fmt\"`：导入格式化输入输出包。\n- `func main()`：程序入口函数。\n- `fmt.Println(...)`：把一行文本输出到控制台。\n\n> 在 Windows 7 上安装 Go 1.20.14 后，保存为 `main.go`，执行 `go run main.go` 即可看到输出。"
		asst := Message{ID: "demo_a1", Role: "assistant", Content: answer, Reasoning: "用户想要一个 Go 版本的 Hello World 并附带逐行解释。先给出标准的最小程序，再说明每个关键字的作用，最后补充 Windows 7 下的运行方式。", CreatedAt: now + 1200, Rev: 3}
		s := app.activeSession()
		s.Title = "用 Go 写 Hello World"
		s.Workspace = "D:\\myProject\\opencode-win7"
		s.Messages = []Message{user, asst}
		s.UpdatedAt = now + 1200
		older := &Session{ID: "demo_old1", Title: "解释一下这个项目的结构", Workspace: "C:\\OpenCode\\workspace", UpdatedAt: now - 3600_000, CreatedAt: now - 3600_000,
			Messages: []Message{{ID: "x", Role: "user", Content: "解释一下这个项目的结构"}}}
		older2 := &Session{ID: "demo_old2", Title: "Windows 7 兼容性检查清单", Workspace: "D:\\myProject\\opencode-win7\\packages\\win7", UpdatedAt: now - 86400_000, CreatedAt: now - 86400_000,
			Messages: []Message{{ID: "y", Role: "user", Content: "Windows 7 兼容性检查清单"}}}
		app.mu.Lock()
		app.store.Sessions = append(app.store.Sessions, older, older2)
		app.store.RecentWorkspaces = []string{s.Workspace, older.Workspace, older2.Workspace}
		app.mu.Unlock()
		app.reasoningOpen = map[string]bool{}
		switch view {
		case "sessions":
			app.panelOpen = "sessions"
			app.editFocus = false
		case "workspace":
			app.panelOpen = "workspace"
			app.editFocus = false
		case "terminal":
			app.termOpen = true
			app.splitW = 420
			app.editFocus = false
			app.snapshotTermInput = "go version"
			t := app.ensureTermTab()
			t.follow = true
			t.dir = "C:\\OpenCode\\workspace\\src"
			t.lines = []termLine{
				{kind: termKindCmd, text: "go version"},
				{kind: termKindOut, text: "go version go1.20.14 windows/amd64"},
				{kind: termKindMeta, text: "退出码 0 · 0.09s"},
				{kind: termKindCmd, text: "dir /b"},
				{kind: termKindOut, text: "README.md"},
				{kind: termKindOut, text: "hello.go"},
				{kind: termKindOut, text: "notes.txt"},
				{kind: termKindOut, text: "src"},
				{kind: termKindMeta, text: "退出码 0 · 0.05s"},
				{kind: termKindCmd, text: "go run hello.go"},
				{kind: termKindOut, text: "Hello from the Windows 7 workspace!"},
				{kind: termKindMeta, text: "退出码 0 · 1.21s"},
				{kind: termKindCmd, text: "cd src"},
				{kind: termKindInfo, text: "当前目录: C:\\OpenCode\\workspace\\src"},
				{kind: termKindCmd, text: "dir /b"},
				{kind: termKindOut, text: "util.go"},
				{kind: termKindMeta, text: "退出码 0 · 0.04s"},
			}
			// A second terminal tab showcases the multi-tab strip.
			t2 := app.newTermTab()
			t2.follow = true
			t2.dir = "C:\\OpenCode\\workspace"
			t2.lines = []termLine{
				{kind: termKindCmd, text: "dir /b"},
				{kind: termKindOut, text: "README.md"},
				{kind: termKindOut, text: "hello.go"},
				{kind: termKindOut, text: "notes.txt"},
				{kind: termKindOut, text: "src"},
				{kind: termKindMeta, text: "退出码 0 · 0.05s"},
				{kind: termKindCmd, text: "echo hello terminal"},
				{kind: termKindOut, text: "hello terminal"},
				{kind: termKindMeta, text: "退出码 0 · 0.06s"},
			}
			app.termActive = 0
		case "automations":
			app.panelOpen = "automations"
			app.editFocus = false
			nowT := time.Now()
			app.automations = []*Automation{
				{ID: "auto_demo1", Name: "每日项目巡检", Prompt: "请汇总工作区中的改动并运行测试。", DailyAt: "09:30", Enabled: true,
					NextRun: autoComputeNext(&Automation{DailyAt: "09:30"}, nowT), LastRun: nowT.Add(-20 * time.Hour).UnixMilli(), RunCount: 12, LastNote: "已发送提示"},
				{ID: "auto_demo2", Name: "每 30 分钟检查构建", Prompt: "运行 go vet ./... 并汇报错误。", EveryMin: 30, Enabled: true,
					NextRun: nowT.Add(17 * time.Minute).UnixMilli(), LastRun: nowT.Add(-13 * time.Minute).UnixMilli(), RunCount: 4, LastNote: "已发送提示"},
				{ID: "auto_demo3", Name: "每周依赖审计", Prompt: "检查依赖清单并总结过期的依赖。", DailyAt: "18:00", Enabled: false},
			}
		case "extensions":
			app.panelOpen = "extensions"
			app.editFocus = false
			app.refreshExtensions()
		case "files":
			app.filesOpen = true
			app.splitW = 440
			app.editFocus = false
			app.fileTabActive = 0
		case "files-md":
			app.filesOpen = true
			app.splitW = 460
			app.editFocus = false
			app.fileTabs = []*fileTab{demoMarkdownTab()}
			app.fileTabActive = 1
		case "files-code":
			app.filesOpen = true
			app.splitW = 460
			app.editFocus = false
			app.fileTabs = []*fileTab{demoCodeTab()}
			app.fileTabActive = 1
		case "files-find":
			app.filesOpen = true
			app.splitW = 460
			app.editFocus = false
			t := demoCodeTab()
			t.FindOpen = true
			t.FindQuery = "name"
			t.FindIdx = 1
			app.fileTabs = []*fileTab{t}
			app.fileTabActive = 1
		case "files-image":
			app.filesOpen = true
			app.splitW = 460
			app.editFocus = false
			t := &fileTab{Path: "packages/win7/assets/desktop/icon.png", Wrap: true}
			app.loadFileTab(t)
			app.fileTabs = []*fileTab{t}
			app.fileTabActive = 1
		case "files-table":
			app.filesOpen = true
			app.splitW = 500
			app.editFocus = false
			app.fileTabs = []*fileTab{demoTableTab()}
			app.fileTabActive = 1
			// Show the hovered-cell copy button on the "Research" cell (row 2, col 1).
			app.hoverID, app.hoverArg = "file_tcell", "2,1"
		case "files-table-trunc":
			app.filesOpen = true
			app.splitW = 460
			app.editFocus = false
			t := demoTableTruncTab()
			t.Scroll = 1e9 // clamped to the bottom in paint: last rows + truncated note
			app.fileTabs = []*fileTab{t}
			app.fileTabActive = 1
		case "files-table-find":
			app.filesOpen = true
			app.splitW = 500
			app.editFocus = false
			t := demoTableTab()
			t.FindOpen = true
			t.FindQuery = "er" // Engineer (row 1, col 1) and Maintainer (row 3, col 1)
			t.FindIdx = 0
			t.FindJump = true
			app.fileTabs = []*fileTab{t}
			app.fileTabActive = 1
		case "browser":
			app.browserOpen = true
			app.splitW = 480
			app.editFocus = false
			app.navigateBrowser("preview.html")
		case "reasoning":
			app.reasoningOpen["demo_a1"] = true
		case "streaming":
			app.reasoningOpen["demo_a1"] = true
			toolCall := ToolCall{ID: "call_demo", Name: "list_directory", Arguments: `{"path":"."}`}
			toolRes := &ToolResult{CallID: "call_demo", Name: "list_directory", Content: "README.md\ncmd/\ninternal/\npackage.json\npackages/\nscripts/\n"}
			toolSess := &Session{ID: "demo_run", Title: "探索工作区并说明项目结构", Workspace: "D:\\myProject\\opencode-win7", UpdatedAt: now + 5000, CreatedAt: now + 3000,
				Messages: []Message{
					{ID: "demo_ru", Role: "user", Content: "请使用 list_directory 工具列出当前工作区的文件，并简要说明这个项目的目录结构。", CreatedAt: now + 3000},
					{ID: "demo_ra", Role: "assistant", Content: "", Reasoning: "先调用 list_directory 查看根目录结构，再根据结果总结。", CreatedAt: now + 4000, Rev: 1,
						ToolCalls: []ToolCall{toolCall}, ToolResults: []ToolResult{*toolRes}},
					{ID: "demo_ra2", Role: "assistant", Content: "根目录包含以下内容：", CreatedAt: now + 5000, Rev: 1},
				}}
			app.mu.Lock()
			app.store.Sessions = append(app.store.Sessions, toolSess)
			app.store.ActiveID = "demo_run"
			app.streaming = true
			app.streamSession = "demo_run"
			app.streamMsg = "demo_ra2"
			app.mu.Unlock()
		}
	}

	dib := newDIB(width, height)
	defer dib.free()
	g := newGraphics(dib.hdc, false)
	if g == nil {
		return fmt.Errorf("GDI+ graphics creation failed")
	}
	app.paintAll(g)
	g.free()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, dib.image())
}

// demoMarkdownTab / demoCodeTab provide deterministic file-viewer content for
// the -snapshot-view files-md / files-code previews (they don't touch the host
// workspace's files, so the screenshots are reproducible).
func demoMarkdownTab() *fileTab {
	content := "# OpenCode Win7 文件预览\n\n" +
		"这是工作区文件的 **Markdown 渲染预览**，与对话中的 Markdown 使用同一套块级渲染器。\n\n" +
		"## 支持的内容\n\n" +
		"- 标题、段落、**粗体**、*斜体* 与 `行内代码`\n" +
		"- 无序列表、有序列表与引用\n" +
		"- 带语法高亮的围栏代码块（右上角可复制）\n\n" +
		"```go\nfunc main() {\n    fmt.Println(\"Hello, Windows 7!\")\n}\n```\n\n" +
		"> 点击工具栏「源码」可在预览与原始 Markdown 之间切换。\n\n" +
		"1. 在左侧文件树中选择文件\n" +
		"2. 打开的文件以标签页形式保留在标题栏\n" +
		"3. 工具栏提供源码/预览、换行与复制按钮\n"
	lines := strings.Split(content, "\n")
	return &fileTab{Path: "README.md", Loaded: true, IsMD: true, Rendered: true, Wrap: true,
		Lang: "markdown", Content: content, Size: int64(len(content)), LineCount: len(lines)}
}

func demoCodeTab() *fileTab {
	content := "package main\n\n" +
		"import (\n\t\"fmt\"\n\t\"os\"\n)\n\n" +
		"// main prints a greeting for the Windows 7 workspace.\n" +
		"func main() {\n" +
		"\tname := \"Windows 7\"\n" +
		"\tif len(os.Args) > 1 {\n" +
		"\t\tname = os.Args[1]\n" +
		"\t}\n" +
		"\tfmt.Printf(\"Hello, %s!\\n\", name)\n" +
		"}\n"
	lines := strings.Split(content, "\n")
	display := make([]string, len(lines))
	for i, ln := range lines {
		display[i] = strings.ReplaceAll(ln, "\t", "    ")
	}
	return &fileTab{Path: "hello.go", Loaded: true, IsMD: false, Wrap: true,
		Lang: "go", Content: content, Code: highlightCode(display), Size: int64(len(content)), LineCount: len(lines)}
}

var _ = image.Rect
