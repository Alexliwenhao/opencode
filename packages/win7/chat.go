//go:build windows

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

const appName = "OpenCodeWin7"
const appVersion = "2.6.7-win7.1"

// Config is the persisted user configuration. It deliberately mirrors the
// OpenAI-compatible providers that OpenCode itself uses.
type Config struct {
	BaseURL      string  `json:"baseUrl"`
	APIKey       string  `json:"apiKey"`
	Model        string  `json:"model"`
	Proxy        string  `json:"proxy"`
	Workspace    string  `json:"workspace"`
	SystemPrompt string  `json:"systemPrompt"`
	Temperature  float64 `json:"temperature"`
	MaxTokens    int     `json:"maxTokens"`
	AutoApprove  bool    `json:"autoApproveTools"`
	Theme        string  `json:"theme"`    // bundled themes.json id, e.g. "oc-2"
	DarkMode     bool    `json:"darkMode"` // OpenCode desktop light/dark appearance
}

type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type ToolResult struct {
	CallID  string `json:"callId"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Error   bool   `json:"error,omitempty"`
}

type Message struct {
	ID          string       `json:"id"`
	Role        string       `json:"role"` // user | assistant
	Content     string       `json:"content"`
	Reasoning   string       `json:"reasoning,omitempty"`
	Error       bool         `json:"error,omitempty"`
	Stopped     bool         `json:"stopped,omitempty"`
	ToolCalls   []ToolCall   `json:"toolCalls,omitempty"`
	ToolResults []ToolResult `json:"toolResults,omitempty"`
	CreatedAt   int64        `json:"createdAt"`
	Rev         int          `json:"-"`
}

type Session struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Workspace string    `json:"workspace,omitempty"` // session-scoped project directory
	CreatedAt int64     `json:"createdAt"`
	UpdatedAt int64     `json:"updatedAt"`
	Messages  []Message `json:"messages"`
}

type sessionStore struct {
	Sessions []*Session `json:"sessions"`
	ActiveID string     `json:"activeId"`
	// RecentWorkspaces lists project directories this client opened, most
	// recent first (upstream Home's "Projects" column / project picker).
	RecentWorkspaces []string `json:"recentWorkspaces,omitempty"`
	Rev              int      `json:"-"`
}

var idCounter int64 = 1000

func nextID(prefix string) string {
	n := atomic.AddInt64(&idCounter, 1)
	return fmt.Sprintf("%s_%x_%x", prefix, time.Now().UnixNano()&0xffffffffff, n)
}

func dataDir() string {
	if v := strings.TrimSpace(os.Getenv("OPENCODE_WIN7_HOME")); v != "" {
		_ = os.MkdirAll(v, 0o755)
		return v
	}
	base := os.Getenv("APPDATA")
	if base == "" {
		if d, err := os.UserConfigDir(); err == nil {
			base = d
		}
	}
	if base == "" {
		base = "."
	}
	dir := filepath.Join(base, appName)
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func configPath() string { return filepath.Join(dataDir(), "config.json") }
func storePath() string  { return filepath.Join(dataDir(), "sessions.json") }

func defaultSystemPrompt() string {
	return "You are OpenCode, an AI coding agent running inside OpenCode Win7 Edition, a native desktop app on Windows 7.\n" +
		"Be concise, accurate and practical. Reply in the same language as the user (use Chinese when the user writes Chinese).\n" +
		"Use Markdown. For code, always use fenced code blocks with a language tag.\n" +
		"When the user asks about code in the workspace, prefer using the provided tools (list_directory, read_file, write_file, run_command, load_skill) instead of guessing. " +
		"If the user refers to a skill by name, call load_skill to read its SKILL.md instructions before answering. " +
		"All file paths are relative to the workspace directory. Never claim a command or file edit succeeded without a tool result."
}

func defaultConfig() Config {
	return Config{
		BaseURL:      "https://api.openai.com/v1",
		Model:        "gpt-4o-mini",
		Workspace:    ".",
		SystemPrompt: defaultSystemPrompt(),
		Temperature:  0.3,
		MaxTokens:    0,
		AutoApprove:  false,
		Theme:        "oc-2",
		DarkMode:     false,
	}
}

func LoadConfig() Config {
	cfg := defaultConfig()
	cfg.Proxy = os.Getenv("HTTPS_PROXY")
	if cfg.Proxy == "" {
		cfg.Proxy = os.Getenv("HTTP_PROXY")
	}
	if raw, err := os.ReadFile(configPath()); err == nil {
		raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		_ = json.Unmarshal(raw, &cfg)
		fillConfigDefaults(&cfg)
		return cfg
	}
	if v := os.Getenv("OPENCODE_WIN7_BASE_URL"); v != "" {
		cfg.BaseURL = v
		cfg.APIKey = os.Getenv("OPENCODE_WIN7_API_KEY")
		cfg.Model = os.Getenv("OPENCODE_WIN7_MODEL")
		cfg.Proxy = firstNonEmpty(os.Getenv("OPENCODE_WIN7_PROXY"), cfg.Proxy)
	} else if imported, ok := importOpenCodeConfig(); ok {
		cfg = imported
	}
	fillConfigDefaults(&cfg)
	return cfg
}

func fillConfigDefaults(cfg *Config) {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		cfg.BaseURL = "https://api.openai.com/v1"
	}
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = "gpt-4o-mini"
	}
	if strings.TrimSpace(cfg.Workspace) == "" {
		cfg.Workspace = "."
	}
	if strings.TrimSpace(cfg.SystemPrompt) == "" {
		cfg.SystemPrompt = defaultSystemPrompt()
	}
	if strings.TrimSpace(cfg.Theme) == "" || desktopThemeIndex(cfg.Theme) == 0 && cfg.Theme != desktopThemeDefs[0].ID {
		cfg.Theme = desktopThemeDefs[0].ID
	}
}

func SaveConfig(cfg Config) error {
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(configPath(), raw)
}

func writeFileAtomic(path string, raw []byte) error {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		// Windows can refuse an overwrite rename while another process holds the target.
		_ = os.Remove(path)
		return os.Rename(tmp, path)
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// importOpenCodeConfig best-effort migrates the first OpenAI-compatible
// provider from a local OpenCode configuration (~/.config/opencode/opencode.jsonc).
func importOpenCodeConfig() (Config, bool) {
	home := os.Getenv("USERPROFILE")
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	candidates := []string{
		filepath.Join(home, ".config", "opencode", "opencode.jsonc"),
		filepath.Join(home, ".config", "opencode", "opencode.json"),
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		text := string(raw)
		re := regexp.MustCompile(`(?s)"providers"\s*:\s*\{(.*)`)
		m := re.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		body := m[1]
		cre := regexp.MustCompile(`"settings"\s*:\s*\{\s*"baseURL"\s*:\s*"([^"]+)"\s*,\s*"apiKey"\s*:\s*"([^"]+)"\s*\}`)
		cm := cre.FindStringSubmatch(body)
		if cm == nil {
			continue
		}
		rest := body[cre.FindStringIndex(body)[1]:]
		mre := regexp.MustCompile(`(?s)"models"\s*:\s*\{\s*"([^"]+)"\s*:`)
		mm := mre.FindStringSubmatch(rest)
		if mm == nil {
			continue
		}
		cfg := defaultConfig()
		cfg.BaseURL = cm[1]
		cfg.APIKey = cm[2]
		cfg.Model = mm[1]
		return cfg, true
	}
	return Config{}, false
}

// ---------- OpenAI-compatible wire protocol ----------

type wireMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type wireToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function wireFunction `json:"function"`
}

type wireFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type wireTool struct {
	Type     string         `json:"type"`
	Function wireToolSchema `json:"function"`
}

type wireToolSchema struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Parameters  interface{} `json:"parameters"`
}

func agentTools() []wireTool {
	obj := func(props map[string]interface{}, required []string) interface{} {
		return map[string]interface{}{
			"type":       "object",
			"properties": props,
			"required":   required,
		}
	}
	str := func(desc string) interface{} {
		return map[string]interface{}{"type": "string", "description": desc}
	}
	return []wireTool{
		{Type: "function", Function: wireToolSchema{
			Name:        "list_directory",
			Description: "List files and directories inside the workspace. Use this before reading files when you do not know the layout.",
			Parameters:  obj(map[string]interface{}{"path": str("Relative directory path, use . for the workspace root")}, []string{"path"}),
		}},
		{Type: "function", Function: wireToolSchema{
			Name:        "read_file",
			Description: "Read a UTF-8 text file from the workspace.",
			Parameters:  obj(map[string]interface{}{"path": str("Relative file path")}, []string{"path"}),
		}},
		{Type: "function", Function: wireToolSchema{
			Name:        "write_file",
			Description: "Create or overwrite a text file in the workspace. The user may be asked to approve the write.",
			Parameters:  obj(map[string]interface{}{"path": str("Relative file path"), "content": str("Full file content")}, []string{"path", "content"}),
		}},
		{Type: "function", Function: wireToolSchema{
			Name:        "run_command",
			Description: "Run a shell command with cmd.exe in the workspace and return its output. The user may be asked to approve the command.",
			Parameters:  obj(map[string]interface{}{"command": str("Command line executed with cmd.exe /C, Windows 7 compatible syntax")}, []string{"command"}),
		}},
		{Type: "function", Function: wireToolSchema{
			Name:        "load_skill",
			Description: "Load the full instructions (SKILL.md) of a skill discovered in the workspace or user skills folders (.opencode/skills, .claude/skills, .agents/skills). Call this when a user mentions a skill by name.",
			Parameters:  obj(map[string]interface{}{"name": str("Skill name shown in the Extensions panel")}, []string{"name"}),
		}},
	}
}

type wireUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type streamHandlers struct {
	OnContent   func(delta string)
	OnReasoning func(delta string)
	OnToolCall  func(id, name, argsDelta string, index int)
	OnUsage     func(u wireUsage)
}

type chatStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *wireUsage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func chatHTTPClient(cfg Config) *http.Client {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ResponseHeaderTimeout: 90 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          10,
		MaxIdleConnsPerHost:   10,
	}
	if p := strings.TrimSpace(cfg.Proxy); p != "" {
		if pu, err := url.Parse(p); err == nil && pu.Scheme != "" && pu.Host != "" {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{Transport: transport}
}

func chatURL(cfg Config, path string) string {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	return base + path
}

func buildWireMessages(cfg Config, msgs []Message) []wireMessage {
	out := make([]wireMessage, 0, len(msgs)+1)
	sys := cfg.SystemPrompt
	if strings.TrimSpace(sys) != "" {
		ws, _ := filepath.Abs(cfg.Workspace)
		out = append(out, wireMessage{Role: "system", Content: sys + "\n\nWorkspace: " + ws})
	}
	for _, m := range msgs {
		if m.Role == "user" {
			if strings.TrimSpace(m.Content) != "" {
				out = append(out, wireMessage{Role: "user", Content: m.Content})
			}
			continue
		}
		if m.Role != "assistant" {
			continue
		}
		if len(m.ToolCalls) == 0 {
			if strings.TrimSpace(m.Content) != "" {
				out = append(out, wireMessage{Role: "assistant", Content: m.Content})
			}
			continue
		}
		wm := wireMessage{Role: "assistant", Content: m.Content}
		for _, tc := range m.ToolCalls {
			wm.ToolCalls = append(wm.ToolCalls, wireToolCall{
				ID: tc.ID, Type: "function", Function: wireFunction{Name: tc.Name, Arguments: tc.Arguments},
			})
		}
		out = append(out, wm)
		for _, tr := range m.ToolResults {
			out = append(out, wireMessage{Role: "tool", Content: tr.Content, ToolCallID: tr.CallID})
		}
	}
	return out
}

// streamChat performs one streaming chat completion. It returns the finish
// reason reported by the provider ("stop", "tool_calls", "length", ...).
func streamChat(ctx context.Context, cfg Config, msgs []wireMessage, withTools bool, h streamHandlers) (string, *wireUsage, error) {
	reqBody := map[string]interface{}{
		"model":    cfg.Model,
		"messages": msgs,
		"stream":   true,
	}
	if cfg.Temperature > 0 {
		reqBody["temperature"] = cfg.Temperature
	}
	if cfg.MaxTokens > 0 {
		reqBody["max_tokens"] = cfg.MaxTokens
	}
	if withTools {
		reqBody["tools"] = agentTools()
		reqBody["tool_choice"] = "auto"
	}
	raw, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, chatURL(cfg, "/chat/completions"), bytes.NewReader(raw))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "OpenCode-Win7/"+appVersion)
	if strings.TrimSpace(cfg.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))
	}
	resp, err := chatHTTPClient(cfg).Do(req)
	if err != nil {
		return "", nil, friendlyHTTPError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		return "", nil, providerHTTPError(resp.StatusCode, body)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	// Some gateways ignore stream=true and answer with a single JSON document.
	if strings.Contains(ct, "application/json") {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		var full struct {
			Choices []struct {
				Message struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
					ToolCalls        []struct {
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"message"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage *wireUsage `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &full); err != nil {
			return "", nil, fmt.Errorf("无法解析模型响应: %v", err)
		}
		if full.Error != nil {
			return "", nil, errors.New(full.Error.Message)
		}
		if len(full.Choices) == 0 {
			return "", full.Usage, errors.New("模型返回了空响应")
		}
		c := full.Choices[0]
		if c.Message.ReasoningContent != "" && h.OnReasoning != nil {
			h.OnReasoning(c.Message.ReasoningContent)
		} else if c.Message.Reasoning != "" && h.OnReasoning != nil {
			h.OnReasoning(c.Message.Reasoning)
		}
		if c.Message.Content != "" && h.OnContent != nil {
			h.OnContent(c.Message.Content)
		}
		for i, tc := range c.Message.ToolCalls {
			if h.OnToolCall != nil {
				h.OnToolCall(tc.ID, tc.Function.Name, tc.Function.Arguments, i)
			}
		}
		if full.Usage != nil && h.OnUsage != nil {
			h.OnUsage(*full.Usage)
		}
		return c.FinishReason, full.Usage, nil
	}

	reader := bufio.NewReaderSize(resp.Body, 64*1024)
	sawData := false
	var finish string
	var usage *wireUsage
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			if strings.HasPrefix(line, "data:") {
				data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if data == "[DONE]" {
					break
				}
				if data != "" {
					sawData = true
					var ch chatStreamChunk
					if jerr := json.Unmarshal([]byte(data), &ch); jerr == nil {
						if ch.Error != nil && ch.Error.Message != "" {
							return "", nil, errors.New(ch.Error.Message)
						}
						if ch.Usage != nil {
							usage = ch.Usage
							if h.OnUsage != nil {
								h.OnUsage(*ch.Usage)
							}
						}
						for _, c := range ch.Choices {
							if c.FinishReason != nil && *c.FinishReason != "" {
								finish = *c.FinishReason
							}
							reason := c.Delta.ReasoningContent
							if reason == "" {
								reason = c.Delta.Reasoning
							}
							if reason != "" && h.OnReasoning != nil {
								h.OnReasoning(reason)
							}
							if c.Delta.Content != "" && h.OnContent != nil {
								h.OnContent(c.Delta.Content)
							}
							for _, tc := range c.Delta.ToolCalls {
								if h.OnToolCall != nil {
									h.OnToolCall(tc.ID, tc.Function.Name, tc.Function.Arguments, tc.Index)
								}
							}
						}
					}
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			if ctx.Err() != nil {
				return finish, usage, ctx.Err()
			}
			return finish, usage, err
		}
	}
	if !sawData {
		if ctx.Err() != nil {
			return finish, usage, ctx.Err()
		}
		return finish, usage, errors.New("模型响应中没有收到有效数据，请检查 API 地址与模型名称")
	}
	return finish, usage, nil
}

func friendlyHTTPError(err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "connection refused"):
		return fmt.Errorf("无法连接到模型服务（连接被拒绝）。请确认 API 地址正确，且本机网络可以访问该服务: %v", err)
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded"):
		return fmt.Errorf("连接模型服务超时，请检查网络或代理设置: %v", err)
	case strings.Contains(lower, "certificate") || strings.Contains(lower, "x509"):
		return fmt.Errorf("TLS 证书校验失败（Windows 7 请确认系统时间正确）: %v", err)
	}
	return fmt.Errorf("请求模型服务失败: %v", err)
}

func providerHTTPError(status int, body []byte) error {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
		Message string `json:"message"`
		Code    string `json:"code"`
	}
	_ = json.Unmarshal(body, &parsed)
	detail := strings.TrimSpace(parsed.Error.Message)
	if detail == "" {
		detail = strings.TrimSpace(parsed.Message)
	}
	if detail == "" {
		detail = strings.TrimSpace(string(body))
	}
	if len(detail) > 600 {
		detail = detail[:600] + "..."
	}
	switch status {
	case 401:
		return fmt.Errorf("认证失败 (401)：API Key 无效或已过期。%s", detail)
	case 403:
		return fmt.Errorf("访问被拒绝 (403)：当前 API Key 没有访问该模型的权限。%s", detail)
	case 404:
		return fmt.Errorf("接口或模型不存在 (404)：请检查 API 地址（通常以 /v1 结尾）和模型名称。%s", detail)
	case 429:
		return fmt.Errorf("请求过于频繁或额度不足 (429)，请稍后重试。%s", detail)
	}
	if detail == "" {
		return fmt.Errorf("模型服务返回错误 HTTP %d", status)
	}
	return fmt.Errorf("模型服务返回错误 HTTP %d：%s", status, detail)
}

func listModels(ctx context.Context, cfg Config) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, chatURL(cfg, "/models"), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "OpenCode-Win7/"+appVersion)
	if strings.TrimSpace(cfg.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))
	}
	client := chatHTTPClient(cfg)
	client.Timeout = 20 * time.Second
	resp, err := client.Do(req)
	if err != nil {
		return nil, friendlyHTTPError(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, providerHTTPError(resp.StatusCode, body)
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, nil // endpoint reachable but not an OpenAI model listing
	}
	out := make([]string, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		if m.ID != "" {
			out = append(out, m.ID)
		}
	}
	return out, nil
}
