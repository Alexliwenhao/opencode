//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const maxToolOutput = 32 * 1024

// executeTool runs one agent tool inside ws: the workspace directory of the
// session that issued the call.
func executeTool(ctx context.Context, app *App, call ToolCall, ws string) ToolResult {
	res := ToolResult{CallID: call.ID, Name: call.Name}
	if strings.TrimSpace(ws) == "" {
		ws = app.activeWorkspace()
	}
	if abs, err := filepath.Abs(ws); err == nil {
		ws = abs
	}
	switch call.Name {
	case "list_directory":
		var args struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
			res.Error, res.Content = true, "参数不是有效的 JSON: "+err.Error()
			return res
		}
		full, err := safeJoin(ws, firstNonEmpty(args.Path, "."))
		if err != nil {
			res.Error, res.Content = true, err.Error()
			return res
		}
		entries, err := os.ReadDir(full)
		if err != nil {
			res.Error, res.Content = true, "无法读取目录: "+err.Error()
			return res
		}
		var b strings.Builder
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			n := e.Name()
			if e.IsDir() {
				n += "/"
			}
			names = append(names, n)
		}
		sort.Strings(names)
		limit := len(names)
		if limit > 400 {
			limit = 400
		}
		for i := 0; i < limit; i++ {
			b.WriteString(names[i])
			b.WriteByte('\n')
		}
		if len(names) > limit {
			fmt.Fprintf(&b, "... (%d more entries)\n", len(names)-limit)
		}
		if b.Len() == 0 {
			b.WriteString("(empty directory)")
		}
		res.Content = b.String()
		return res
	case "read_file":
		var args struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
			res.Error, res.Content = true, "参数不是有效的 JSON: "+err.Error()
			return res
		}
		full, err := safeJoin(ws, args.Path)
		if err != nil {
			res.Error, res.Content = true, err.Error()
			return res
		}
		info, err := os.Stat(full)
		if err != nil {
			res.Error, res.Content = true, "无法读取文件: "+err.Error()
			return res
		}
		if info.IsDir() {
			res.Error, res.Content = true, "这是一个目录，不是文件。请使用 list_directory。"
			return res
		}
		f, err := os.Open(full)
		if err != nil {
			res.Error, res.Content = true, "无法打开文件: "+err.Error()
			return res
		}
		defer f.Close()
		buf := make([]byte, 96*1024+1)
		n, _ := f.Read(buf)
		truncated := false
		if n > 96*1024 {
			n = 96 * 1024
			truncated = true
		}
		data := buf[:n]
		if bytes.IndexByte(data, 0) >= 0 {
			res.Content = fmt.Sprintf("(binary file, %d bytes)", info.Size())
			return res
		}
		res.Content = string(data)
		if truncated || info.Size() > int64(n) {
			res.Content += fmt.Sprintf("\n... (truncated, total %d bytes)", info.Size())
		}
		return res
	case "write_file":
		var args struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
			res.Error, res.Content = true, "参数不是有效的 JSON: "+err.Error()
			return res
		}
		full, err := safeJoin(ws, args.Path)
		if err != nil {
			res.Error, res.Content = true, err.Error()
			return res
		}
		if !app.cfg.AutoApprove {
			rel, _ := filepath.Rel(ws, full)
			ans := messageBox(app.hwnd, "模型请求写入文件：\n"+rel+"\n\n是否允许？", "OpenCode - 工具授权", mbYesNo|mbIconQuestion)
			if ans != idYes {
				res.Error, res.Content = true, "用户拒绝了写入操作。"
				return res
			}
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			res.Error, res.Content = true, "无法创建目录: "+err.Error()
			return res
		}
		if err := os.WriteFile(full, []byte(args.Content), 0o644); err != nil {
			res.Error, res.Content = true, "写入失败: "+err.Error()
			return res
		}
		rel, _ := filepath.Rel(ws, full)
		res.Content = fmt.Sprintf("OK: wrote %d bytes to %s", len(args.Content), filepath.ToSlash(rel))
		return res
	case "run_command":
		var args struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
			res.Error, res.Content = true, "参数不是有效的 JSON: "+err.Error()
			return res
		}
		if strings.TrimSpace(args.Command) == "" {
			res.Error, res.Content = true, "命令为空。"
			return res
		}
		if !app.cfg.AutoApprove {
			preview := args.Command
			if len(preview) > 400 {
				preview = preview[:400] + "..."
			}
			ans := messageBox(app.hwnd, "模型请求在 cmd.exe 中执行命令：\n\n"+preview+"\n\n是否允许执行？", "OpenCode - 工具授权", mbYesNo|mbIconQuestion)
			if ans != idYes {
				res.Error, res.Content = true, "用户拒绝了执行命令。"
				return res
			}
		}
		cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
		defer cancel()
		cmd := exec.CommandContext(cctx, "cmd.exe", "/C", args.Command)
		cmd.Dir = ws
		out, err := cmd.CombinedOutput()
		exitCode := 0
		if err != nil {
			res.Error = true
			if ee, ok := err.(*exec.ExitError); ok {
				exitCode = ee.ExitCode()
			} else if cctx.Err() == context.DeadlineExceeded {
				exitCode = -1
				out = append(out, []byte("\n[timeout after 120s]\n")...)
			} else {
				exitCode = -1
				out = append(out, []byte("\n["+err.Error()+"]\n")...)
			}
		}
		text := string(out)
		if len(text) > maxToolOutput {
			text = text[:maxToolOutput] + "\n... (output truncated)"
		}
		res.Content = fmt.Sprintf("exit_code: %d\n%s", exitCode, text)
		if len(strings.TrimSpace(text)) == 0 {
			res.Content = fmt.Sprintf("exit_code: %d\n(no output)", exitCode)
		}
		return res
	case "load_skill":
		var args struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
			res.Error, res.Content = true, "参数不是有效的 JSON: "+err.Error()
			return res
		}
		sk, ok := findSkill(ws, args.Name)
		if !ok {
			var names []string
			for _, s := range discoverSkills(ws) {
				names = append(names, s.Name)
			}
			msg := "未找到技能: " + args.Name
			if len(names) > 0 {
				msg += "。可用技能: " + strings.Join(names, ", ")
			} else {
				msg += "。工作区和用户目录中都没有发现技能（.opencode/skills/<名称>/SKILL.md）。"
			}
			res.Error, res.Content = true, msg
			return res
		}
		raw, err := os.ReadFile(sk.Path)
		if err != nil {
			res.Error, res.Content = true, "无法读取技能文件: "+err.Error()
			return res
		}
		text := string(raw)
		if len(text) > maxToolOutput {
			text = text[:maxToolOutput] + "\n... (truncated)"
		}
		res.Content = text
		return res
	default:
		res.Error, res.Content = true, "未知工具: "+call.Name
		return res
	}
}

func safeJoin(ws, p string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return "", fmt.Errorf("路径为空")
	}
	p = strings.ReplaceAll(p, "/", string(filepath.Separator))
	var full string
	if filepath.IsAbs(p) {
		full = filepath.Clean(p)
	} else {
		full = filepath.Join(ws, p)
	}
	rel, err := filepath.Rel(ws, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("路径超出工作目录范围: %s", p)
	}
	return full, nil
}
