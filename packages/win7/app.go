//go:build windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const wmUserRefresh = wmUser + 1

type hitRegion struct {
	id   string
	arg  string
	rect rectF
}

type App struct {
	cfg Config

	// Windows handles.
	hwnd     uintptr
	editHwnd uintptr
	dib      *DIB
	width    int
	height   int

	// Shared state (guarded by mu).
	mu            sync.Mutex
	store         sessionStore
	streaming     bool
	streamSession string
	streamMsg     string
	cancel        context.CancelFunc
	lastUsage     wireUsage
	statusNote    string

	// UI state (UI thread only).
	scrollY       float32
	scrollTarget  float32
	scrollMax     float32
	contentH      float32
	autoScroll    bool
	regions       []hitRegion
	hoverID       string
	hoverArg      string
	reasoningOpen map[string]bool
	editFocus     bool
	placeholder   bool
	snapshotInput string
	layoutCache   map[string]*msgLayout
	spinner       int
	blinkOn       bool
	spinTick      int
	animTick      int
	asyncTick     int
	dragScroll    bool
	dragStartY    int
	dragStartScr  float32
	toast         string
	toastUntil    time.Time
	panelOpen     string // "", "sessions" or "workspace" (Rune-style popover panels)

	// Terminal split pane (right-hand side panel, resizable, multi-tab).
	termOpen          bool
	splitW            float32
	dragSplit         bool
	dragStartX        int
	dragStartSplitW   float32
	mouseX, mouseY    int
	termEditHwnd      uintptr
	termEditFocus     bool
	termMu            sync.Mutex
	terms             []*termTab
	termActive        int
	termSeq           int
	snapshotTermInput string

	// Embedded browser pane (right-hand split pane hosting the system IE/ATL
	// WebBrowser control, i.e. Shell.Explorer.2, via atl.dll).
	browserOpen          bool
	browserHwnd          uintptr
	browserWB            uintptr
	browserEditHwnd      uintptr
	browserEditFocus     bool
	browserURL           string
	browserBusy          bool
	browserErr           string
	browserInitFailed    bool
	browserShown         bool
	browserPlacedRect    rectF
	browserPoll          int
	snapshotBrowserInput string

	// Automations (scheduled prompts) and the extensions/skills/LSP inventory.
	automations    []*Automation
	automationTick int
	extSkills      []skillInfo
	extPlugins     []pluginInfo
	extLSP         []lspInfo
	extScanned     bool

	// Files pane (workspace file tree + viewer; right-hand split pane, mutually
	// exclusive with terminal/browser).
	filesOpen         bool
	fileTabs          []*fileTab
	fileTabActive     int // 0 = "工作区文件" tree tab; i>0 = fileTabs[i-1]
	fileTreeExpanded  map[string]bool
	fileTreeCache     map[string][]fileEntry
	fileTreeErr       map[string]string
	fileTreeDirMod    map[string]int64 // directory mtime seen by the file watcher
	watchTick         int
	fileTreeScroll    float32
	fileTreeScrollMax float32
	findEditHwnd      uintptr
	findEditFocus     bool
	dragFileH         bool // dragging the CSV/TSV table horizontal scrollbar thumb
	dragFileStartX    int
	dragFileStartScr  float32
}

func newApp(cfg Config) *App {
	a := &App{
		cfg:              cfg,
		reasoningOpen:    map[string]bool{},
		layoutCache:      map[string]*msgLayout{},
		fileTreeExpanded: map[string]bool{},
		fileTreeCache:    map[string][]fileEntry{},
		fileTreeErr:      map[string]string{},
	}
	a.loadStore()
	a.loadAutomations()
	a.ensureActiveLocked()
	return a
}

func (a *App) loadStore() {
	raw, err := os.ReadFile(storePath())
	if err != nil {
		return
	}
	var st sessionStore
	raw = bytesTrimBOM(raw)
	if json.Unmarshal(raw, &st) != nil {
		return
	}
	cleaned := st.Sessions[:0]
	for _, s := range st.Sessions {
		if s == nil {
			continue
		}
		if s.Title == "" {
			s.Title = "新对话"
		}
		// Sessions saved before workspaces were session-scoped are pinned to
		// the configured default workspace.
		if strings.TrimSpace(s.Workspace) == "" {
			s.Workspace = absWorkspace(a.cfg.Workspace)
		}
		// Drop stale empty drafts (only the active draft is kept): older builds
		// created a fresh empty "新对话" row on every visit to the welcome page.
		if len(s.Messages) == 0 && s.Title == "新对话" && s.ID != st.ActiveID {
			continue
		}
		cleaned = append(cleaned, s)
	}
	st.Sessions = cleaned
	if len(st.RecentWorkspaces) == 0 {
		// Derive recent workspaces from saved sessions (most recent first).
		order := make([]*Session, 0, len(st.Sessions))
		for _, s := range st.Sessions {
			if s != nil {
				order = append(order, s)
			}
		}
		sort.SliceStable(order, func(i, j int) bool { return order[i].UpdatedAt > order[j].UpdatedAt })
		for _, s := range order {
			ws := absWorkspace(s.Workspace)
			dup := false
			for _, p := range st.RecentWorkspaces {
				if sameWorkspace(p, ws) {
					dup = true
					break
				}
			}
			if !dup {
				st.RecentWorkspaces = append(st.RecentWorkspaces, ws)
				if len(st.RecentWorkspaces) >= maxRecentWorkspaces {
					break
				}
			}
		}
	}
	a.store = st
}

func (a *App) saveStoreLocked() {
	raw, err := json.MarshalIndent(a.store, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(storePath(), raw)
}

func (a *App) ensureActiveLocked() *Session {
	for _, s := range a.store.Sessions {
		if s.ID == a.store.ActiveID {
			return s
		}
	}
	now := time.Now().UnixMilli()
	s := &Session{ID: nextID("ses"), Title: "新对话", Workspace: absWorkspace(a.cfg.Workspace), CreatedAt: now, UpdatedAt: now}
	a.store.Sessions = append([]*Session{s}, a.store.Sessions...)
	a.store.ActiveID = s.ID
	a.rememberWorkspaceLocked(s.Workspace)
	return s
}

func (a *App) activeSessionLocked() *Session {
	return a.ensureActiveLocked()
}

func (a *App) findSessionLocked(id string) *Session {
	for _, s := range a.store.Sessions {
		if s.ID == id {
			return s
		}
	}
	return nil
}

func (a *App) findMessageLocked(sessID, msgID string) (*Session, int) {
	s := a.findSessionLocked(sessID)
	if s == nil {
		return nil, -1
	}
	for i := range s.Messages {
		if s.Messages[i].ID == msgID {
			return s, i
		}
	}
	return s, -1
}

func (a *App) activeSession() *Session {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ensureActiveLocked()
}

func (a *App) activeSessionID() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ensureActiveLocked().ID
}

func (a *App) isStreamingFor(sessID string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.streaming && a.streamSession == sessID
}

func (a *App) anyStreaming() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.streaming
}

func (a *App) postRefresh() {
	if a.hwnd != 0 {
		postMessage(a.hwnd, wmUserRefresh, 0, 0)
	}
}

func (a *App) setStatusNote(note string) {
	a.mu.Lock()
	a.statusNote = note
	a.mu.Unlock()
}

func (a *App) snapshotConfig() Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

func (a *App) applyConfig(cfg Config) {
	fillConfigDefaults(&cfg)
	a.mu.Lock()
	oldActive := sessionWorkspaceDir(a.findSessionLocked(a.store.ActiveID), a.cfg.Workspace)
	a.cfg = cfg
	newDefault := absWorkspace(cfg.Workspace)
	// A pristine draft session follows the newly configured default directory;
	// sessions with history keep the workspace they were started in.
	if cur := a.findSessionLocked(a.store.ActiveID); cur == nil || (len(cur.Messages) == 0 && (cur.Title == "" || cur.Title == "新对话")) {
		if cur == nil {
			cur = a.ensureActiveLocked()
		}
		cur.Workspace = newDefault
		a.rememberWorkspaceLocked(newDefault)
		a.saveStoreLocked()
	}
	newActive := sessionWorkspaceDir(a.findSessionLocked(a.store.ActiveID), a.cfg.Workspace)
	a.mu.Unlock()
	_ = SaveConfig(cfg)
	if !sameWorkspace(oldActive, newActive) {
		a.onWorkspaceChanged(oldActive, newActive)
	}
	a.invalidateCache()
	a.postRefresh()
}

func (a *App) invalidateCache() {
	a.layoutCache = map[string]*msgLayout{}
	a.scrollMax = 0
}

// newSession switches to a fresh draft session in the active session's
// workspace (upstream: a new session starts in the current project's
// directory). An existing empty draft in that workspace is reused so blank
// sessions do not pile up.
func (a *App) newSession() {
	if a.anyStreaming() {
		a.stopStream()
	}
	now := time.Now().UnixMilli()
	a.mu.Lock()
	cur := a.ensureActiveLocked()
	ws := sessionWorkspaceDir(cur, a.cfg.Workspace)
	var draft *Session
	if len(cur.Messages) == 0 && (cur.Title == "" || cur.Title == "新对话") {
		draft = cur
	} else {
		for _, cand := range a.store.Sessions {
			if cand == nil || len(cand.Messages) > 0 {
				continue
			}
			if t := cand.Title; t != "" && t != "新对话" {
				continue
			}
			if sameWorkspace(sessionWorkspaceDir(cand, a.cfg.Workspace), ws) {
				draft = cand
				break
			}
		}
	}
	if draft != nil {
		a.store.ActiveID = draft.ID
	} else {
		s := &Session{ID: nextID("ses"), Title: "新对话", Workspace: ws, CreatedAt: now, UpdatedAt: now}
		a.store.Sessions = append([]*Session{s}, a.store.Sessions...)
		a.store.ActiveID = s.ID
	}
	a.rememberWorkspaceLocked(ws)
	a.saveStoreLocked()
	a.mu.Unlock()
	a.scrollY, a.scrollTarget = 0, 0
	a.invalidateCache()
	a.postRefresh()
}

func (a *App) selectSession(id string) {
	a.mu.Lock()
	if a.findSessionLocked(id) == nil {
		a.mu.Unlock()
		return
	}
	oldWS := sessionWorkspaceDir(a.findSessionLocked(a.store.ActiveID), a.cfg.Workspace)
	newWS := sessionWorkspaceDir(a.findSessionLocked(id), a.cfg.Workspace)
	a.store.ActiveID = id
	a.rememberWorkspaceLocked(newWS)
	a.saveStoreLocked()
	a.mu.Unlock()
	if !sameWorkspace(oldWS, newWS) {
		a.onWorkspaceChanged(oldWS, newWS)
	}
	a.scrollY, a.scrollTarget = 0, 0
	a.scrollToBottom()
	a.postRefresh()
}

func (a *App) deleteSession(id string) {
	a.mu.Lock()
	s := a.findSessionLocked(id)
	title := "新对话"
	if s != nil {
		title = s.Title
	}
	wasStreaming := a.streaming && a.streamSession == id
	a.mu.Unlock()
	if s == nil {
		return
	}
	if messageBox(a.hwnd, "确定删除会话「"+title+"」吗？\n此操作无法撤销。", "OpenCode - 删除会话", mbYesNo|mbIconQuestion) != idYes {
		return
	}
	if wasStreaming {
		a.stopStream()
	}
	a.mu.Lock()
	out := a.store.Sessions[:0]
	for _, s := range a.store.Sessions {
		if s.ID != id {
			out = append(out, s)
		}
	}
	a.store.Sessions = out
	if a.store.ActiveID == id {
		a.store.ActiveID = ""
		now := time.Now().UnixMilli()
		ws := s.Workspace
		if strings.TrimSpace(ws) == "" {
			ws = absWorkspace(a.cfg.Workspace)
		}
		ns := &Session{ID: nextID("ses"), Title: "新对话", Workspace: ws, CreatedAt: now, UpdatedAt: now}
		a.store.Sessions = append([]*Session{ns}, a.store.Sessions...)
		a.store.ActiveID = ns.ID
		a.rememberWorkspaceLocked(ws)
	}
	a.saveStoreLocked()
	a.mu.Unlock()
	a.scrollY, a.scrollTarget = 0, 0
	a.invalidateCache()
	a.postRefresh()
}

func (a *App) stopStream() {
	a.mu.Lock()
	cancel := a.cancel
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) streamIsActive() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.streaming
}

// sendPrompt admits a user message and starts the agent loop in the background.
func (a *App) sendPrompt(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if a.streamIsActive() {
		return
	}
	a.mu.Lock()
	// If the active session is currently being generated, do not allow a second run.
	if a.streaming {
		a.mu.Unlock()
		return
	}
	sess := a.activeSessionLocked()
	now := time.Now().UnixMilli()
	if len(sess.Messages) == 0 || sess.Title == "新对话" {
		sess.Title = deriveTitle(text)
	}
	sess.UpdatedAt = now
	userMsg := Message{ID: nextID("msg"), Role: "user", Content: text, CreatedAt: now}
	asstMsg := Message{ID: nextID("msg"), Role: "assistant", Content: "", CreatedAt: now + 1}
	sess.Messages = append(sess.Messages, userMsg, asstMsg)
	// Move this session to the top of the sidebar and sort by recency.
	sort.SliceStable(a.store.Sessions, func(i, j int) bool {
		return a.store.Sessions[i].UpdatedAt > a.store.Sessions[j].UpdatedAt
	})
	ctx, cancel := context.WithCancel(context.Background())
	a.streaming = true
	a.streamSession = sess.ID
	a.streamMsg = asstMsg.ID
	a.cancel = cancel
	lastUsage := a.lastUsage
	_ = lastUsage
	a.lastUsage = wireUsage{}
	a.statusNote = ""
	sessID, msgID := sess.ID, asstMsg.ID
	a.saveStoreLocked()
	a.mu.Unlock()
	a.scrollToBottom()
	a.postRefresh()
	go a.runAgent(ctx, sessID, msgID)
}

func deriveTitle(text string) string {
	t := strings.TrimSpace(text)
	if i := strings.IndexAny(t, "\r\n"); i >= 0 {
		t = t[:i]
	}
	t = strings.Join(strings.Fields(t), " ")
	if t == "" {
		return "新对话"
	}
	r := []rune(t)
	if len(r) > 24 {
		return string(r[:24]) + "…"
	}
	return t
}

func (a *App) mutateMessage(sessID, msgID string, fn func(m *Message)) {
	a.mu.Lock()
	s, idx := a.findMessageLocked(sessID, msgID)
	if idx >= 0 {
		fn(&s.Messages[idx])
		s.Messages[idx].Rev++
		s.UpdatedAt = time.Now().UnixMilli()
	}
	a.mu.Unlock()
}

func (a *App) appendAssistant(sessID string) string {
	now := time.Now().UnixMilli()
	m := Message{ID: nextID("msg"), Role: "assistant", Content: "", CreatedAt: now}
	a.mu.Lock()
	if s := a.findSessionLocked(sessID); s != nil {
		s.Messages = append(s.Messages, m)
		s.UpdatedAt = now
	}
	a.mu.Unlock()
	return m.ID
}

const maxAgentSteps = 8

func (a *App) runAgent(ctx context.Context, sessID, msgID string) {
	defer func() {
		a.mu.Lock()
		if a.streamSession == sessID {
			a.streaming = false
			a.streamSession = ""
			a.streamMsg = ""
			a.cancel = nil
		}
		a.saveStoreLocked()
		a.mu.Unlock()
		a.postRefresh()
	}()

	cfg := a.snapshotConfig()
	// Tools, run_command and the system prompt operate in the session's own
	// workspace, captured when the run starts.
	ws := a.sessionWorkspace(sessID)
	cfg.Workspace = ws
	currentMsg := msgID
	for step := 0; step < maxAgentSteps; step++ {
		if ctx.Err() != nil {
			a.finishStopped(sessID, currentMsg)
			return
		}
		a.mu.Lock()
		s := a.findSessionLocked(sessID)
		var history []Message
		if s != nil {
			history = append(history, s.Messages...)
		}
		a.streamMsg = currentMsg
		a.mu.Unlock()
		wire := buildWireMessages(cfg, history)

		var tcMu sync.Mutex
		toolCalls := map[int]*ToolCall{}
		h := streamHandlers{
			OnContent: func(delta string) {
				a.mutateMessage(sessID, currentMsg, func(m *Message) { m.Content += delta })
				a.postRefresh()
			},
			OnReasoning: func(delta string) {
				a.mutateMessage(sessID, currentMsg, func(m *Message) { m.Reasoning += delta })
				a.postRefresh()
			},
			OnToolCall: func(id, name, argsDelta string, index int) {
				tcMu.Lock()
				tc, ok := toolCalls[index]
				if !ok {
					tc = &ToolCall{}
					toolCalls[index] = tc
				}
				if id != "" {
					tc.ID = id
				}
				if name != "" {
					if tc.Name == "" {
						tc.Name = name
					} else if tc.Name != name && !strings.HasPrefix(name, tc.Name) {
						tc.Name += name
					}
				}
				tc.Arguments += argsDelta
				tcMu.Unlock()
			},
			OnUsage: func(u wireUsage) {
				a.mu.Lock()
				a.lastUsage = u
				a.mu.Unlock()
			},
		}

		finish, _, err := streamChat(ctx, cfg, wire, true, h)
		// Some OpenAI-compatible gateways do not implement the tools extension.
		// Retry once without tools when the server rejects the request itself.
		if err != nil && !errors.Is(err, context.Canceled) && step == 0 && strings.Contains(err.Error(), "HTTP 400") {
			finish, _, err = streamChat(ctx, cfg, wire, false, h)
		}
		if err != nil {
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				a.finishStopped(sessID, currentMsg)
				return
			}
			emsg := err.Error()
			a.mutateMessage(sessID, currentMsg, func(m *Message) {
				m.Error = true
				if strings.TrimSpace(m.Content) == "" {
					m.Content = emsg
				} else {
					m.Content += "\n\n⚠️ " + emsg
				}
			})
			return
		}

		// Persist tool call accumulation.
		if len(toolCalls) > 0 {
			keys := make([]int, 0, len(toolCalls))
			for k := range toolCalls {
				keys = append(keys, k)
			}
			sort.Ints(keys)
			calls := make([]ToolCall, 0, len(keys))
			n := 0
			for _, k := range keys {
				tc := *toolCalls[k]
				if tc.ID == "" {
					tc.ID = nextID("call")
				}
				if tc.Name == "" {
					continue
				}
				calls = append(calls, tc)
				n++
			}
			if len(calls) > 0 {
				a.mutateMessage(sessID, currentMsg, func(m *Message) { m.ToolCalls = calls })
			}
		}

		a.mu.Lock()
		s = a.findSessionLocked(sessID)
		var calls []ToolCall
		if s != nil {
			if _, idx := a.findMessageLocked(sessID, currentMsg); idx >= 0 {
				calls = append(calls, s.Messages[idx].ToolCalls...)
			}
		}
		a.mu.Unlock()

		if finish == "tool_calls" && len(calls) > 0 {
			for _, call := range calls {
				if ctx.Err() != nil {
					a.finishStopped(sessID, currentMsg)
					return
				}
				res := executeTool(ctx, a, call, ws)
				a.mutateMessage(sessID, currentMsg, func(m *Message) { m.ToolResults = append(m.ToolResults, res) })
				a.postRefresh()
			}
			currentMsg = a.appendAssistant(sessID)
			a.postRefresh()
			continue
		}
		return
	}
	// Step limit reached: add a gentle note.
	a.mutateMessage(sessID, currentMsg, func(m *Message) {
		if strings.TrimSpace(m.Content) == "" {
			m.Content = "已达到单轮工具调用上限 (8 步)，请继续输入以推进任务。"
		}
	})
}

func (a *App) finishStopped(sessID, msgID string) {
	a.mutateMessage(sessID, msgID, func(m *Message) {
		m.Stopped = true
		if strings.TrimSpace(m.Content) == "" && strings.TrimSpace(m.Reasoning) == "" {
			m.Content = "已停止生成。"
		}
	})
}

func (a *App) shutdown() {
	a.stopStream()
	a.mu.Lock()
	a.saveStoreLocked()
	a.mu.Unlock()
}

func bytesTrimBOM(raw []byte) []byte {
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return raw[3:]
	}
	return raw
}

func absWorkspace(ws string) string {
	if strings.TrimSpace(ws) == "" {
		ws = "."
	}
	if abs, err := filepath.Abs(ws); err == nil {
		return abs
	}
	return ws
}
