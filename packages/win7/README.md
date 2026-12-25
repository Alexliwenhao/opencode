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

- A Hello World built with local `rustc 1.96.0` fails to start in the Win7 VM with
  `api-ms-win-core-synch-l1-2-0.dll is missing` (Rust 1.78+ requires Windows 10) — screenshot
  `docs/screenshot-vm-win7-rust-error.png`; `rust-run-log.txt` stays empty.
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
- **Settings** (`Ctrl+,`, `Ctrl+O`, gear or model pill): flat light sheet with API URL, API key, model, HTTP proxy,
  workspace, system prompt, **Test connection**, Cancel and Save.
- **One-click migration**: on first run imports the first OpenAI-compatible provider from an existing OpenCode
  config (`%USERPROFILE%\.config\opencode\opencode.jsonc` / `opencode.json`).
- **Keyboard**: `Enter` send, `Shift+Enter` newline, `Ctrl+N` new session, `Ctrl+,` / `Ctrl+O` settings, `Esc`
  close panel / stop generation; mouse wheel and draggable scrollbar.
- **Off-screen rendering**: `opencode-win7.exe -snapshot out.png [-demo] [-snapshot-view welcome|sessions|workspace|reasoning|streaming]`
  renders the real UI into a PNG (visual regression checks, screenshots).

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
7.6 MB), then checks the imported DLLs. `scripts/package.ps1` assembles the portable zip (exe, Chinese README,
example config, screenshots, SHA256SUMS).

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
- the gear opens the light settings sheet; "测试连接" reports
  `连接成功: deepseek-v4-flash（服务端列出 8 个模型）`; "保存设置" closes the sheet and returns to the session.

![Welcome screen in the Win7 VM](docs/screenshot-vm-win7-rune-welcome.png)
![Streaming and tool cards in the Win7 VM](docs/screenshot-vm-win7-rune-streaming.png)
![Full answer in the Win7 VM](docs/screenshot-vm-win7-rune-chat.png)
![Sessions panel in the Win7 VM](docs/screenshot-vm-win7-rune-sessions.png)
![Workspace panel in the Win7 VM](docs/screenshot-vm-win7-rune-workspace.png)
![Copy-code toast in the Win7 VM](docs/screenshot-vm-win7-rune-copy-toast.png)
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
| `events.go` | Mouse/keyboard/wheel/timer handling, panel toggling, hit testing, toasts. |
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
| `build.ps1`, `build.bat`, `scripts/package.ps1` | Build and packaging scripts. |
| `scripts/run-win7-vm.ps1` | Windows 7 VM + VNC helper for acceptance testing. |
| `README.zh.md` | Chinese guide shipped in the release zip as `README.md`. |

## Limitations

- 64-bit Windows 7 SP1 only; the UI language is Simplified Chinese.
- Upstream `packages/desktop` Rust/Rune code cannot be built or run on Win7 (see evidence above); this is a
  Win7-native port using its theme, fonts, icon, strings and interface structure, implemented in Go.
- The core native desktop surface is covered (session tabs, panels, chat/streaming/reasoning/code/tool cards,
  composer, settings, copy, welcome), but not the entire upstream desktop feature set (split panes, embedded
  browser, terminal panel, plugin/skill marketplace, LSP, automations, theme/dark-mode switching, ...). Their
  Chinese strings already sit in `desktopStrings` for future wiring.
- One active generation at a time; switching sessions while generating is allowed, but a new prompt waits until
  the active run finishes.
