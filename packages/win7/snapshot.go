//go:build windows

package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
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
		s.Messages = []Message{user, asst}
		s.UpdatedAt = now + 1200
		older := &Session{ID: "demo_old1", Title: "解释一下这个项目的结构", UpdatedAt: now - 3600_000, CreatedAt: now - 3600_000,
			Messages: []Message{{ID: "x", Role: "user", Content: "解释一下这个项目的结构"}}}
		older2 := &Session{ID: "demo_old2", Title: "Windows 7 兼容性检查清单", UpdatedAt: now - 86400_000, CreatedAt: now - 86400_000,
			Messages: []Message{{ID: "y", Role: "user", Content: "Windows 7 兼容性检查清单"}}}
		app.mu.Lock()
		app.store.Sessions = append(app.store.Sessions, older, older2)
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
			app.termFollow = true
			app.snapshotTermInput = "go version"
			app.termDir = "C:\\OpenCode\\workspace\\src"
			app.termLines = []termLine{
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
			toolSess := &Session{ID: "demo_run", Title: "探索工作区并说明项目结构", UpdatedAt: now + 5000, CreatedAt: now + 3000,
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

var _ = image.Rect
