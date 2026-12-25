# OpenCode for Windows 7 (port of OpenCode's native desktop UI)

A native, self-contained desktop edition of OpenCode for **Windows 7 SP1 (x64)**. Its visual language and design
resources come straight from OpenCode's own native desktop client (`packages/desktop`, Rune): the `oc-2` theme
tokens, Inter + CommitMono fonts, the application icon and the Simplified Chinese UI strings are read from the
upstream sources and compiled into the executable. The Win7 host is written in Go 1.20 with a small C shim over
the system GDI+ flat API, so it runs on a stock Windows 7 install without WebView2, .NET, Bun, Rust or any
runtime. `opencode-win7.exe` imports only DLLs that ship with Windows 7:

```
gdiplus.dll, KERNEL32.dll, msvcrt.dll
```

![Chat view (Rune light theme)](docs/screenshot-rune-chat.png)
![Welcome view](docs/screenshot-rune-welcome.png)

## Relationship to upstream `packages/desktop`

Upstream `packages/desktop` is a Rust workspace (edition 2024, toolchain pinned to Rust 1.99.1) built on the
`anomalyco/rune` renderer (DX12 / Vulkan / WebGPU) and is a client of the Bun/TypeScript `opencode` server; it
officially requires Windows 10 1803+. It cannot be compiled or run on Windows 7, as verified here:

- A Hello World built with local `rustc 1.96.0` (msvc) fails to start in the Win7 VM with
  `api-ms-win-core-synch-l1-2-0.dll is missing` (Rust 1.78+ requires Windows 10) — screenshot
  `docs/screenshot-vm-win7-rust-error.png`.
- The same hello with the `x86_64-pc-windows-gnu` target (rustc 1.96.0) fails with
  `The procedure entry point GetSystemTimePreciseAsFileTime could not be located in the dynamic link library KERNEL32.dll`
  (`docs/screenshot-vm-win7-rust-gnu-error.png`); with the old `rustc 1.70.0` msvc toolchain it fails on missing
  `VCRUNTIME140.dll` (`docs/screenshot-vm-win7-rust170-error.png`), and that old toolchain cannot compile edition
  2024 used by `packages/desktop` (needs Rust >= 1.85).
- rustup has no Windows 7 target; the workspace relies on `ucrtbase`, Win10-only APIs imported through raw-dylib
  (`d3d12.dll`, `dwmapi.dll`, ...), AF_UNIX, and a Bun (Win10+) server.

This package is therefore a **Win7-native port layer** that reuses the actual upstream desktop sources and assets
wherever they can run on Windows 7, instead of inventing a look-alike:

| Upstream source (`packages/desktop/`) | Use in the Win7 client |
| --- | --- |
| `apps/desktop/assets/theme.json`, `themes.json` (default theme `oc-2`) | `scripts/gen_from_desktop.py` resolves the palette and 107 light/dark semantic tokens into `desktop_theme_gen.go`; every colour is named after its token (`background-bg-base`, `text-strong`, `surface-raised-stronger-non-alpha`, `syntax-*`, `state-fg-*`, ...) |
| `apps/desktop/assets/fonts/InterVariable.ttf` | `go:embed`-ed, extracted at runtime and registered in a GDI+ private font collection; all UI text is Inter |
| `apps/desktop/assets/fonts/CommitMono-400/700-Regular.otf` | Embedded monospace font for code blocks, inline code and tool output (GDI+ on Win7 rejects upstream OpenMono.ttf, so the bundled CommitMono faces are used) |
| `apps/desktop/assets/icon-prod/icon.png`, `icon.ico` | Welcome-screen artwork (GDI+ image draw) and exe/window icon compiled by windres |
| `crates/opencode-i18n/locales/rune/zh.json` | 616 Simplified Chinese UI strings generated into `desktopStrings` |

Regenerate (from `packages/win7`): `python scripts/gen_from_desktop.py`

## Features

- **Rune desktop layout**: 46px top tab strip (sessions menu, workspace, quick-open icons; letter-badge session
  tabs with active/hover/close/streaming-dot states; `+` new chat; status indicator; settings gear); one rounded
  white session card on a light canvas; a model pill showing `deepseek-v4-flash`; resizable/maximized window with
  DPI-aware manifest.
- **Popover panels**: `≡` / search opens the Sessions panel (all sessions + new chat); the `2×2` icon opens the
  Workspace panel (workspace path, model, message count, four built-in tools, real workspace directory listing).
  Click outside or press `Esc` to close.
- **Welcome screen**: real OpenCode icon, title, three suggestion cards (click to send), model/workspace pill,
  shortcut hints.
- **Streaming chat**: any OpenAI-compatible `/chat/completions` endpoint (SSE, `reasoning_content` / `reasoning`
  deltas, non-streaming JSON fallback), live tab dot / status / stop button, cancellation, friendly error panel.
- **Markdown rendering**: headings, paragraphs, bold/italic, inline code, bullet and numbered lists, quotes,
  dividers, light fenced code blocks with language header and `syntax-*` colours, a copy button (toast "已复制代码"),
  collapsible "思考过程" reasoning panel with character count, CJK-aware line wrapping.
- **Agent tools** (OpenAI function calling): `list_directory`, `read_file`, `write_file`, `run_command`. Tool cards
  show an icon, argument summary, done/failed/running state and monospace output preview. Writes and commands ask
  for confirmation in a native dialog unless `autoApproveTools` is true; all paths are confined to the workspace.
- **Sessions**: persisted in `%APPDATA%\OpenCodeWin7\sessions.json`; create, switch, close, delete, auto-titling,
  recency ordering; the active tab is always visible.
- **Settings** (`Ctrl+,`, `Ctrl+O`, gear or model pill): sheet with API URL, API key, model, HTTP proxy,
  workspace, system prompt, **Test connection**, Cancel and Save.
- **Theme switching & dark mode**: the "外观" row in Settings cycles through all 47 bundled upstream `themes.json`
  themes (OpenCode `oc-2`, Alabaster, Catppuccin, Dracula, Tokyo Night, GitHub, Gruvbox, ...) and toggles dark
  mode with live preview; saving persists `theme` / `darkMode` to `config.json` and survives restarts. Native EDIT
  controls (composer, settings fields) follow the theme surface/text colours too.
- **Split pane + built-in terminal panel**: the `>_` tab-strip icon or `Ctrl+`` ` (backtick) opens a resizable
  right-hand terminal pane split beside the session card. Click the pane or its bottom input and type `cmd.exe`
  commands (`Enter` runs, `↑/↓` command history, `Esc` returns to the composer); output appears in real time in the
  CommitMono transcript with exit code and duration, auto-follow scrolling, wheel scrolling and a slim scrollbar.
  Built-ins: `cd`, `pwd`, `cls`, `exit`. Drag the divider between card and pane to resize (pane min 320px, card min
  520px). The pane follows the active light/dark theme.
- **Split pane + built-in browser / preview panel**: the globe icon in the tab strip opens a right-hand "浏览器" pane
  (sharing the right-hand slot with the terminal; they are mutually exclusive) that hosts Windows 7's built-in
  IE/MSHTML WebBrowser control (`atl.dll` `AtlAxWin` + `Shell.Explorer.2`, `IWebBrowser2`) — no Chromium or WebView2
  needed. The toolbar has back, forward, reload and back-to-workspace buttons; the native `EDIT` address bar accepts
  `http://`/`https://` URLs, `file://` URLs, Windows absolute paths or workspace-relative paths (e.g. `preview.html`)
  and opens them on Enter, showing a placeholder when empty. On first open it navigates to the workspace directory
  listing; clicking links inside the page updates the address bar (polling `get_LocationURL` / `get_Busy`; a yellow
  dot + "加载中…" shows while loading). On first use it writes `HKCU\...\FeatureControl\FEATURE_BROWSER_EMULATION`
  for the installed IE version to enable the newest document mode (e.g. IE8 standards). Close with the header `×` or
  the globe icon; drag the divider to resize (≥320px); the chrome follows the light/dark theme and browser history
  survives closing/reopening the pane.
- **One-click migration**: on first run imports the first OpenAI-compatible provider from an existing OpenCode
  config (`%USERPROFILE%\.config\opencode\opencode.jsonc` / `opencode.json`).
- **Keyboard**: `Enter` send, `Shift+Enter` newline, `Ctrl+N` new session, `Ctrl+,` / `Ctrl+O` settings, `Ctrl+`` `
  toggle the right-hand pane (terminal/browser; registered as a thread accelerator so it also works while focus is
  inside the browser page), `Esc` close panel / stop generation; mouse wheel and draggable scrollbar.
- **Off-screen rendering**: `opencode-win7.exe -snapshot out.png [-demo] [-snapshot-view welcome|sessions|workspace|reasoning|streaming|terminal|browser] [-theme <id>] [-dark]`
  renders the real UI into a PNG (visual regression checks, screenshots; `terminal` / `browser` show the split
  terminal pane and the browser preview pane).

## Installer (recommended)

Double-click `opencode-win7-setup.exe` on Windows 7 SP1 x64 (single file, payload embedded, no network needed):

1. A confirmation box "将 OpenCode for Windows 7 2.6.7-win7.1 安装到：`%LOCALAPPDATA%\Programs\OpenCodeWin7`" →
   click **Yes**;
2. It writes `opencode-win7.exe`, `uninstall.exe`, `README.md` and `config.example.json`, creates a **Desktop**
   shortcut `OpenCode Win7`, **Start Menu** shortcuts (`OpenCode Win7` and `卸载 OpenCode Win7`), and registers an
   uninstall entry under `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\OpenCodeWin7` (per-user, no admin
   rights needed; user data in `%APPDATA%\OpenCodeWin7` is preserved);
3. The "安装完成！ … 是否立即启动 OpenCode for Windows 7？" box offers to launch the installed app.

Uninstall via the Start Menu shortcut, "Programs and Features" in Control Panel, or
`"%LOCALAPPDATA%\Programs\OpenCodeWin7\uninstall.exe" --uninstall`. It stops a running instance, removes files,
shortcuts and the registry entry; after the confirmation dialog is dismissed `uninstall.exe` deletes itself and the
now-empty install directory, keeping configuration and sessions in `%APPDATA%\OpenCodeWin7`.

Command line (silent deployment):

```
opencode-win7-setup.exe [--silent] [--dir <install dir>]   # no dialogs, does not launch the app
uninstall.exe --uninstall [--silent]                       # silent uninstall
```

The portable `opencode-win7.exe` can also be run directly without installing.

## Building

Requirements: Windows host, **Go 1.20.x** (1.20.14 is the last release supporting Windows 7; Go 1.21+ binaries do
not start on Win7), and **MinGW-w64** `gcc` + `windres`.

```powershell
$env:GOROOT = "C:\tools\go"
$env:PATH   = "$env:GOROOT\bin;D:\MinGW\mingw64\bin;$env:PATH"
.\scripts\package.ps1 -GoExe "$env:GOROOT\bin\go.exe" -Gcc "D:\MinGW\mingw64\bin\gcc.exe" -Windres "D:\MinGW\mingw64\bin\windres.exe"
```

`build.ps1` compiles `win7.rc` (application icon from upstream `icon-prod/icon.ico`, manifest, version info) into
`win7.syso`, runs `go build -trimpath -ldflags "-H=windowsgui -s -w"` and writes `dist\opencode-win7.exe` (about
7.7 MB), then checks the imported DLLs. `scripts/build-installer.ps1` stages `opencode-win7.exe`, `README.zh.md` and
`config.example.json` into `installer\payload\`, embeds them with `go:embed` into `installer\main.go` (Go 1.20,
`CGO_ENABLED=0`, imports only `kernel32.dll`) and compiles `installer\win7.rc` into
`dist\opencode-win7-setup.exe` (about 9.3 MB). `scripts/package.ps1` runs both and assembles the release zip:
`opencode-win7.exe`, `opencode-win7-setup.exe`, Chinese README, example config, `docs\` screenshots and
`SHA256SUMS.txt` (hashes of both executables); it also writes the standalone installer to
`dist\release\opencode-win7-setup-<version>-x64.exe`.

## Configuration

Configuration lives in `%APPDATA%\OpenCodeWin7\config.json`; the settings dialog writes the same file. Embedded
fonts and icon are extracted to `%LOCALAPPDATA%\OpenCodeWin7\desktop-assets\` for GDI+ to load.

| Field | Meaning |
| --- | --- |
| `baseUrl` | OpenAI-compatible base URL, usually ending in `/v1` |
| `apiKey` | API key (may be empty for local servers) |
| `model` | Model name, e.g. `deepseek-v4-flash` |
| `proxy` | Optional HTTP proxy; when empty `HTTP_PROXY` / `HTTPS_PROXY` are used |
| `workspace` | Root directory for the built-in tools |
| `systemPrompt` | System prompt |
| `temperature` / `maxTokens` | Sampling parameters (`maxTokens: 0` omits the field) |
| `autoApproveTools` | `true` skips confirmation for `write_file` / `run_command` |
| `theme` | Upstream `themes.json` theme id, e.g. `oc-2`, `catppuccin`, `tokyonight` |
| `darkMode` | `true` uses the selected theme's dark appearance |

Environment overrides: `OPENCODE_WIN7_HOME` (data directory); first-run values `OPENCODE_WIN7_BASE_URL`,
`OPENCODE_WIN7_API_KEY`, `OPENCODE_WIN7_MODEL`, `OPENCODE_WIN7_PROXY`.

## Verification in a Windows 7 VM (Docker + VNC)

`scripts/run-win7-vm.ps1` starts a [dockur/windows](https://github.com/dockur/windows) container from a local
Windows 7 SP1 x64 ISO, exposes VNC on port `5900` (noVNC: `http://localhost:8006`) and shares a host folder as `Z:`.

Verified on a **Windows 7 Ultimate SP1 x64 (6.1.7601)** VM (KVM, 1280×800, model `deepseek-v4-flash` at
`http://192.168.31.3:8080/v1`):

- Restored session renders with the tab strip, rounded card, Inter CJK/Latin text and CommitMono code font;
- `+` opens the welcome screen; clicking "探索工作区" makes the model call `list_directory` and several `read_file`
  tools: streaming amber tab dot, "生成中…" status, light tool cards with "完成", stop button, then a full Markdown
  answer with a code block and bullet list;
- `≡` opens the sessions panel; the `2×2` icon opens the workspace panel (lists `src`, `hello.go`, `notes.txt`,
  `README.md`);
- typing `Reply with exactly: WIN7_EDIT_OK` and pressing Enter returns `WIN7_EDIT_OK` (composer placeholder no longer
  overlaps typed text);
- hovering a session tab shows `×` (closes that session); clicking tabs switches sessions;
- clicking the copy button in a code block shows the toast "已复制代码";
- the gear opens the settings sheet; "测试连接" reports
  `连接成功: deepseek-v4-flash（服务端列出 8 个模型）`; "保存设置" closes the sheet and returns to the session;
- in Settings' "外观" row, cycling the theme button to `catppuccin-frappe` and enabling "深色模式" previews dark
  live; after "保存设置" the main window, native EDIT controls, code blocks and tool cards switch to Catppuccin
  Frappe dark; after restarting the VM and relaunching, the app opens in that same dark theme (`theme` /
  `darkMode` persisted in `config.json`).

The installer was verified on the same Win7 VM:

- running `opencode-win7-setup.exe` shows the Chinese confirmation box with the target directory
  `C:\Users\Docker\AppData\Local\Programs\OpenCodeWin7`;
- clicking Yes shows "安装完成！" and the Desktop immediately gets the OpenCode-icon `OpenCode Win7` shortcut;
- clicking Yes launches the app from the install directory with the persisted dark Catppuccin Frappe theme restored;
- install directory contents: `opencode-win7.exe` (7,714,304 B), `uninstall.exe` (9,280,000 B), `README.md`,
  `config.example.json`; Desktop `OpenCode Win7.lnk`; Start Menu `OpenCode Win7.lnk` and `卸载 OpenCode Win7.lnk`;
  registry `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\OpenCodeWin7` with `DisplayName`,
  `DisplayVersion`, `Publisher`, `InstallLocation`, `DisplayIcon`, `UninstallString`, `QuietUninstallString`,
  `NoModify`, `NoRepair`, `EstimatedSize`;
- launching through the Desktop shortcut works (`wmic` reports the process path as the installed
  `opencode-win7.exe`);
- `uninstall.exe --uninstall` shows the Chinese confirmation box (explaining `%APPDATA%\OpenCodeWin7` is kept), then
  "卸载完成。"; afterwards the install directory (including `uninstall.exe` itself), registry key, Desktop and
  Start Menu shortcuts are gone and the process is stopped, while `%APPDATA%\OpenCodeWin7\config.json` (with
  `"theme": "catppuccin-frappe"`, `"darkMode": true`) and `sessions.json` remain intact.

The split terminal pane was verified on the same Win7 VM (saved dark Catppuccin Frappe theme):

- clicking the `>_` tab-strip icon opens the right-hand "终端" pane and shrinks the session card; the empty transcript
  shows usage hints; the bottom holds a native command EDIT;
- `dir /b` prints `hello.go`, `notes.txt`, `README.md`, `src` and `退出码 0 · 0.25s`;
- `go run hello.go` (Go is not installed in the VM) prints `'go' is not recognized ...` and `退出码 1 · 0.36s`;
- `↑` recalls the previous command; `cd src` → `当前目录: C:\OpenCode\workspace\src`, `dir /b` → `util.go`, `cd ..`
  returns to the workspace, `echo hello terminal` prints `hello terminal`;
- dragging the divider left widens the pane to 560px (card narrows, text re-wraps), dragging right shrinks it to the
  320px minimum;
- with the pane open, sending `Reply with exactly: SPLIT_OK` in the main composer streams back `SPLIT_OK` (chat and
  terminal visible side by side);
- `Ctrl+`` ` collapses/reopens the pane; the pane's `×` button closes it and restores the full-width card; `Esc` in the
  terminal input returns focus to the composer.

The split browser pane was verified on the same Win7 VM (IE 8.0.7601, saved dark Catppuccin Frappe theme):

- clicking the globe icon opens the right-hand "浏览器" pane whose badge/toolbar/address bar follow the dark theme; it
  navigates to the workspace directory `file:///C:/OpenCode/workspace/` and IE lists `src`, `hello.go`, `notes.txt`,
  `preview.html`, `README.md`; an empty address bar shows the placeholder "输入网址或工作区文件路径，Enter 打开";
- typing the workspace-relative `preview.html` in the address bar renders the local HTML page (heading, chips,
  cards, table); its script reports `文档模式 8` / `MSIE 8.0` (`FEATURE_BROWSER_EMULATION` in effect) and clicking the
  in-page "运行脚本" button shows `JS_OK 5:15:00 PM`;
- clicking the in-page `notes.txt` link navigates to the text file (`TODO: verify OpenCode Win7 edition inside the VM.`)
  and the address bar syncs to `file:///C:/OpenCode/workspace/notes.txt`;
- toolbar: back returns to `preview.html`, forward to `notes.txt`, reload reloads the page, the home button returns to
  the workspace listing (`file:///C:/OpenCode/workspace`); after closing and reopening the pane the history is kept
  (back goes from `preview.html` to the workspace listing);
- dragging the divider left widens the browser pane and reflows the page (the directory listing shows more columns),
  dragging right shrinks it to the 320px minimum;
- with focus inside the browser page, `Ctrl+`` ` switches the right-hand slot to the terminal pane (the browser is
  hidden with its page/history intact); pressing it again collapses the pane, and clicking the globe icon reopens
  the browser at its last page (`preview.html`);
- the header `×` closes the pane and restores the full-width card; `Esc` in the address bar returns to the composer.

![Browser pane listing the workspace directory](docs/screenshot-vm-win7-browser-open.png)
![preview.html rendered with script output JS_OK](docs/screenshot-vm-win7-browser-preview.png)
![Link navigation to notes.txt with synced address bar](docs/screenshot-vm-win7-browser-notes.png)
![Empty address bar placeholder](docs/screenshot-vm-win7-browser-placeholder.png)
![Dragging the divider widens the browser pane](docs/screenshot-vm-win7-browser-resized.png)
![Ctrl+` from inside the page switches to the terminal pane](docs/screenshot-vm-win7-browser-terminal-switch.png)
![Welcome screen in the Win7 VM](docs/screenshot-vm-win7-rune-welcome.png)
![Streaming and tool cards in the Win7 VM](docs/screenshot-vm-win7-rune-streaming.png)
![Full answer in the Win7 VM](docs/screenshot-vm-win7-rune-chat.png)
![Sessions panel in the Win7 VM](docs/screenshot-vm-win7-rune-sessions.png)
![Workspace panel in the Win7 VM](docs/screenshot-vm-win7-rune-workspace.png)
![Copy-code toast in the Win7 VM](docs/screenshot-vm-win7-rune-copy-toast.png)
![Appearance row (light oc-2)](docs/screenshot-vm-win7-rune-appearance-light.png)
![Appearance row (Catppuccin Frappe + dark mode)](docs/screenshot-vm-win7-rune-appearance-dark.png)
![Main window after save: Catppuccin Frappe dark, still applied after restart](docs/screenshot-vm-win7-rune-dark.png)
![Installer confirmation dialog in the Win7 VM](docs/screenshot-vm-win7-install-confirm.png)
![Installation complete: Desktop shortcut created](docs/screenshot-vm-win7-install-done.png)
![App launched from the install directory](docs/screenshot-vm-win7-installed-running.png)
![Uninstall confirmation dialog](docs/screenshot-vm-win7-uninstall-confirm.png)
![Uninstall complete](docs/screenshot-vm-win7-uninstall-done.png)
![Split terminal pane opened in the Win7 VM](docs/screenshot-vm-win7-terminal-open.png)
![Terminal running dir /b](docs/screenshot-vm-win7-terminal-dir.png)
![Terminal running cd, dir and echo with exit codes](docs/screenshot-vm-win7-terminal-commands.png)
![Chat streaming SPLIT_OK while the terminal stays open](docs/screenshot-vm-win7-terminal-split-chat.png)
![Terminal pane resized 320px by dragging the divider](docs/screenshot-vm-win7-terminal-resized.png)
![Off-screen snapshot: split terminal (Rune light oc-2)](docs/screenshot-rune-terminal-light.png)
![Off-screen snapshot: split terminal (Catppuccin Frappe dark)](docs/screenshot-rune-terminal-dark.png)
![Off-screen snapshot: split browser preview (Rune light oc-2)](docs/screenshot-rune-browser-light.png)
![Off-screen snapshot: split browser preview (Catppuccin Frappe dark)](docs/screenshot-rune-browser-dark.png)
![Off-screen snapshot: oc-2 dark](docs/screenshot-rune-dark-oc2.png)
![Off-screen snapshot: Catppuccin dark](docs/screenshot-rune-theme-catppuccin-dark.png)
![Off-screen snapshot: Tokyo Night light](docs/screenshot-rune-theme-tokyonight.png)
![Expanded reasoning (off-screen snapshot)](docs/screenshot-rune-reasoning.png)

## Layout

| File | Responsibility |
| --- | --- |
| `main.go` | Flags (`-snapshot`, `-snapshot-view`, `-demo`, `-version`) and entry point. |
| `window.go` | Main window class, message loop, native `EDIT` composer subclass (placeholder painting, Enter send, shortcuts). |
| `settings.go` | Light settings window (fields, Test connection, Save/Cancel). |
| `app.go` | App state, sessions, agent loop (streaming + tool-call steps), config application. |
| `chat.go` | Config load/save/import, OpenAI wire types, SSE streaming client, model listing, error mapping. |
| `tools.go` | Built-in tools (`list_directory`, `read_file`, `write_file`, `run_command`). |
| `events.go` | Mouse/keyboard/wheel/timer handling, panel toggling, hit testing, toasts, split divider drag and terminal wheel scrolling. |
| `terminal.go` | Split terminal pane: state, `cmd.exe` execution (`chcp 65001`, `cd`/`pwd`/`cls`/`exit` built-ins, command history), monospace wrapping and GDI+ painting. |
| `browser.go` | Split browser preview pane: `atl.dll`/`Shell.Explorer.2` (`IWebBrowser2`) COM calls, URL normalization, back/forward/reload/home, address bar + page location sync, `FEATURE_BROWSER_EMULATION` setup, toolbar and snapshot-preview painting. |
| `ui_layout.go` | Rune layout geometry (tab strip/card/composer/panels), hit regions, message layout cache, tool summaries. |
| `ui_paint.go` | All GDI+ painting: tab strip, session card, chat, Markdown blocks, code blocks (copy button), tool cards, welcome, composer, toast, sessions/workspace panels. |
| `markdown.go` | Markdown block/inline parser, CJK-aware wrapping, syntax highlighting (theme tokens), Inter/CommitMono font specs. |
| `gfx.go`, `gp.c`, `gp.h` | GDI+ flat-API binding (private font collection, PNG drawing), theme colour variables, off-screen DIB. |
| `desktop_theme_gen.go` | **Generated**: resolved `oc-2` tokens from `theme.json`/`themes.json` (107 light / 107 dark), 147 palette colours, 616 `zh.json` strings. |
| `desktop_assets.go` | `go:embed` for upstream fonts and icon; extracts them to `%LOCALAPPDATA%\OpenCodeWin7\desktop-assets`. |
| `scripts/gen_from_desktop.py` | Reads `packages/desktop` to generate theme/strings and copy fonts/icon. |
| `win32.go` | Syscall wrappers for user32/gdi32/kernel32 (including clipboard). |
| `snapshot.go` | Off-screen PNG rendering and demo states. |
| `win7.rc`, `win7.manifest`, `icon.ico` | Icon (upstream `icon-prod/icon.ico`), DPI-aware manifest and version resources. |
| `installer\main.go`, `installer\go.mod`, `installer\win7.rc` | Self-contained installer/uninstaller (Go 1.20, `go:embed all:payload`; Win32 MessageBox, IShellLinkW shortcuts, HKCU uninstall entry). |
| `build.ps1`, `build.bat`, `scripts\build-installer.ps1`, `scripts\package.ps1` | Build, installer and packaging scripts. |
| `scripts/run-win7-vm.ps1` | Windows 7 VM + VNC helper for acceptance testing. |
| `README.zh.md` | Chinese guide shipped in the release zip as `README.md`. |

## Limitations

- 64-bit Windows 7 SP1 only; the UI language is Simplified Chinese.
- Upstream `packages/desktop` Rust/Rune code cannot be built or run on Win7 (see evidence above); this is a
  Win7-native port using its theme, fonts, icon, strings and interface structure, implemented in Go.
- The core native desktop surface is covered (session tabs, panels, chat/streaming/reasoning/code/tool cards,
  composer, settings, copy, welcome, 47 upstream themes + dark mode, resizable split pane + built-in terminal
  panel + embedded browser/preview pane), but not the entire upstream desktop feature set (multi-tab terminal,
  plugin/skill marketplace, LSP, automations, ...). Their Chinese strings already sit in `desktopStrings` for future
  wiring.
- The browser pane uses Windows 7's built-in IE/MSHTML engine (`atl.dll` + `Shell.Explorer.2`), not Chromium: rendering
  depends on the installed IE version (stock Win7 ships IE8; installing IE11 enables more modern CSS/JS). First use
  writes the current user's `HKCU\Software\Microsoft\Internet Explorer\Main\FeatureControl\FEATURE_BROWSER_EMULATION`
  to enable the newest document mode; double-clicking a file in the directory listing is handled by the shell's
  default open action (type the file name in the address bar to preview it inside the pane).
- The terminal pane is a `cmd.exe` pipe-based command runner (Windows 7 has no ConPTY), not a full VT100 emulator:
  full-screen interactive programs (`vim`, `top`), ANSI colour sequences and Tab completion are not supported.
- The release ships both a formal installer (`opencode-win7-setup.exe`) and the portable executable; the installer is
  not code-signed, so Windows shows the standard "unknown publisher" prompt when it is run from a network share or
  the internet.
- One active generation at a time; switching sessions while generating is allowed, but a new prompt waits until
  the active run finishes.
