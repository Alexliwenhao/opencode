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
func renderSnapshot(path string, width, height int, demo bool) error {
	setProcessDPIAware()
	gfxStart()
	cfg := LoadConfig()
	if demo {
		cfg.Model = "deepseek-v4-flash"
		cfg.BaseURL = "http://192.168.31.3:8080/v1"
		cfg.Workspace = "D:\\myProject\\opencode-win7"
	}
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

	if demo {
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
