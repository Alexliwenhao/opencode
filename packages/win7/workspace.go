//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Per-session workspaces (upstream OpenCode's projects): every session belongs
// to a project directory, and different sessions may live in different
// directories. Sessions created before workspaces were session-scoped are
// pinned to the configured default directory when the store is loaded.

const maxRecentWorkspaces = 6

// sessionWorkspaceDir resolves the workspace of s, falling back to the
// configured default when the session has none.
func sessionWorkspaceDir(s *Session, fallback string) string {
	if s != nil && strings.TrimSpace(s.Workspace) != "" {
		return absWorkspace(s.Workspace)
	}
	return absWorkspace(fallback)
}

// wsLabel returns the short display name of a workspace directory (its base
// name, or the drive root for "C:\").
func wsLabel(ws string) string {
	p := strings.TrimRight(absWorkspace(ws), `\/`)
	if p == "" {
		return "工作区"
	}
	if len(p) == 2 && p[1] == ':' {
		return p + `\`
	}
	base := filepath.Base(p)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return p
	}
	return base
}

// sameWorkspace compares two workspace directories case-insensitively on
// Windows after resolving them to absolute clean paths.
func sameWorkspace(a, b string) bool {
	aa, bb := absWorkspace(a), absWorkspace(b)
	return strings.EqualFold(strings.TrimRight(aa, `\/`), strings.TrimRight(bb, `\/`))
}

// activeWorkspace returns the absolute project directory of the active session.
func (a *App) activeWorkspace() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return sessionWorkspaceDir(a.ensureActiveLocked(), a.cfg.Workspace)
}

// sessionWorkspace returns the absolute project directory of session id.
func (a *App) sessionWorkspace(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return sessionWorkspaceDir(a.findSessionLocked(id), a.cfg.Workspace)
}

// rememberWorkspaceLocked moves ws to the front of the recent workspaces list.
func (a *App) rememberWorkspaceLocked(ws string) {
	ws = absWorkspace(ws)
	if strings.TrimSpace(ws) == "" {
		return
	}
	out := []string{ws}
	for _, p := range a.store.RecentWorkspaces {
		if sameWorkspace(p, ws) {
			continue
		}
		out = append(out, p)
		if len(out) >= maxRecentWorkspaces {
			break
		}
	}
	a.store.RecentWorkspaces = out
}

// recentWorkspaces returns the recent project directories, most recent first,
// always including the active session's workspace.
func (a *App) recentWorkspaces() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	active := sessionWorkspaceDir(a.ensureActiveLocked(), a.cfg.Workspace)
	out := []string{active}
	for _, p := range a.store.RecentWorkspaces {
		if !sameWorkspace(p, active) {
			out = append(out, absWorkspace(p))
		}
	}
	if len(out) > maxRecentWorkspaces {
		out = out[:maxRecentWorkspaces]
	}
	return out
}

// sessionCountsByWorkspaceLocked returns how many sessions belong to each
// workspace directory (keyed by lower-cased absolute path).
func (a *App) sessionCountsByWorkspaceLocked() map[string]int {
	counts := map[string]int{}
	for _, s := range a.store.Sessions {
		if s == nil {
			continue
		}
		ws := sessionWorkspaceDir(s, a.cfg.Workspace)
		counts[strings.ToLower(ws)]++
	}
	return counts
}

// switchWorkspace changes the project directory of the current draft session,
// or opens a new session in dir when the current session already has history
// (upstream sessions stay bound to the project they were started in).
func (a *App) switchWorkspace(dir string) {
	abs := absWorkspace(dir)
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		a.showToast("无法打开该工作区目录")
		invalidate(a.hwnd)
		return
	}
	now := time.Now().UnixMilli()
	a.mu.Lock()
	cur := a.ensureActiveLocked()
	oldWS := sessionWorkspaceDir(cur, a.cfg.Workspace)
	if sameWorkspace(oldWS, abs) {
		a.rememberWorkspaceLocked(abs)
		a.saveStoreLocked()
		a.mu.Unlock()
		a.showToast("当前会话已在该工作区：" + wsLabel(abs))
		invalidate(a.hwnd)
		return
	}
	created := false
	if len(cur.Messages) == 0 && (cur.Title == "" || cur.Title == "新对话") {
		cur.Workspace = abs
	} else {
		// Reuse an existing empty draft in the target workspace when there is
		// one, so switching back and forth does not pile up blank sessions.
		var draft *Session
		for _, cand := range a.store.Sessions {
			if cand == nil || cand == cur || len(cand.Messages) > 0 {
				continue
			}
			if t := cand.Title; t != "" && t != "新对话" {
				continue
			}
			if sameWorkspace(sessionWorkspaceDir(cand, a.cfg.Workspace), abs) {
				draft = cand
				break
			}
		}
		if draft != nil {
			a.store.ActiveID = draft.ID
		} else {
			ns := &Session{ID: nextID("ses"), Title: "新对话", Workspace: abs, CreatedAt: now, UpdatedAt: now}
			a.store.Sessions = append([]*Session{ns}, a.store.Sessions...)
			a.store.ActiveID = ns.ID
			created = true
		}
	}
	a.rememberWorkspaceLocked(abs)
	a.saveStoreLocked()
	a.mu.Unlock()

	a.onWorkspaceChanged(oldWS, abs)
	a.scrollY, a.scrollTarget = 0, 0
	a.invalidateCache()
	if created {
		a.showToast("已在工作区 " + wsLabel(abs) + " 新建会话")
	} else {
		a.showToast("已切换工作区：" + wsLabel(abs))
	}
	a.postRefresh()
}

// onWorkspaceChanged resets every workspace-scoped view (files pane, terminal
// tabs, extension inventory, browser home) after the active session's project
// directory changed from oldWS to newWS.
func (a *App) onWorkspaceChanged(oldWS, newWS string) {
	if sameWorkspace(oldWS, newWS) {
		return
	}
	// Open files and tree caches are relative to the previous project.
	for _, t := range a.fileTabs {
		if t != nil && t.Img != nil {
			t.Img.free()
			t.Img = nil
		}
	}
	a.fileTabs = nil
	a.fileTabActive = 0
	a.ensureFileMaps()
	a.fileTreeExpanded = map[string]bool{}
	a.fileTreeCache = map[string][]fileEntry{}
	a.fileTreeErr = map[string]string{}
	a.fileTreeDirMod = map[string]int64{}
	a.fileTreeScroll = 0
	a.fileTreeScrollMax = 0
	a.dragFileH = false
	// Terminal tabs keep their transcript but restart from the new project root.
	a.termMu.Lock()
	for _, t := range a.terms {
		t.dir = ""
	}
	a.termMu.Unlock()
	// Skills, plugins and language servers are discovered per workspace.
	a.extScanned = false
	// A browser showing the old project's directory listing follows the session.
	if a.browserOpen && a.browserWB != 0 {
		loc := strings.ToLower(a.browserLocation())
		oldHome := strings.ToLower(dirFileURL(oldWS))
		if loc == "" || strings.HasPrefix(loc, oldHome) {
			a.navigateBrowser("")
		}
	}
}

// --- native folder picker (upstream "Add project" folder dialog) ------------

const (
	bifReturnOnlyFSDirs = 0x0001
	bifEditBox          = 0x0010
	bifNewDialogStyle   = 0x0040
	bffmInitialized     = 0x0001
	bffmSetSelectionW   = 0x0467 // WM_USER + 103
)

type browseInfoW struct {
	hwndOwner      uintptr
	pidlRoot       uintptr
	pszDisplayName *uint16
	lpszTitle      *uint16
	ulFlags        uint32
	lpfn           uintptr
	lParam         uintptr
	iImage         int32
}

var (
	shell32DLL            = syscall.NewLazyDLL("shell32.dll")
	ole32DLL              = syscall.NewLazyDLL("ole32.dll")
	procSHBrowseForFolder = shell32DLL.NewProc("SHBrowseForFolderW")
	procSHGetPathFromIDL  = shell32DLL.NewProc("SHGetPathFromIDListW")
	procCoTaskMemFree     = ole32DLL.NewProc("CoTaskMemFree")
	folderPickInitial     string
)

var folderPickCallback = syscall.NewCallback(func(hwnd, msg, lparam, data uintptr) uintptr {
	if msg == bffmInitialized && folderPickInitial != "" {
		if p, err := syscall.UTF16PtrFromString(folderPickInitial); err == nil {
			user32.NewProc("SendMessageW").Call(hwnd, bffmSetSelectionW, 1, uintptr(unsafe.Pointer(p)))
		}
	}
	return 0
})

// browseForFolder shows the Win7 shell folder picker starting at initial and
// returns the chosen directory. Empty result means the user cancelled.
func browseForFolder(owner uintptr, title, initial string) (string, bool) {
	titlePtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return "", false
	}
	display := make([]uint16, 260)
	folderPickInitial = absWorkspace(initial)
	bi := browseInfoW{
		hwndOwner:      owner,
		pszDisplayName: &display[0],
		lpszTitle:      titlePtr,
		ulFlags:        bifReturnOnlyFSDirs | bifNewDialogStyle | bifEditBox,
		lpfn:           folderPickCallback,
	}
	pidl, _, _ := procSHBrowseForFolder.Call(uintptr(unsafe.Pointer(&bi)))
	folderPickInitial = ""
	if pidl == 0 {
		return "", false
	}
	defer procCoTaskMemFree.Call(pidl)
	buf := make([]uint16, 260)
	ok, _, _ := procSHGetPathFromIDL.Call(pidl, uintptr(unsafe.Pointer(&buf[0])))
	if ok == 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

// pickWorkspace opens the folder picker and switches the active session (or a
// new one) to the chosen directory.
func (a *App) pickWorkspace() {
	a.panelOpen = ""
	invalidate(a.hwnd)
	cur := a.activeWorkspace()
	dir, ok := browseForFolder(a.hwnd, "选择工作区目录", cur)
	if !ok || strings.TrimSpace(dir) == "" {
		invalidate(a.hwnd)
		return
	}
	a.switchWorkspace(dir)
}
