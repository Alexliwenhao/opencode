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
| `apps/desktop/assets/fonts/InterVariable.ttf` | `go:embed`-ed verbatim, extracted at runtime and registered in a GDI+ private font collection; all UI text is Inter (Win7 GDI+ loads this TrueType variable font directly, including its Bold style) |
| `apps/desktop/assets/fonts/CommitMono-400/700-Regular.otf` | Embedded monospace font for code blocks, terminal, source viewer and tool output (GDI+ on Win7 rejects upstream OpenMono.ttf, so the bundled CommitMono faces are used). Win7 GDI+ 6.1 cannot add CFF `.otf` files to a private collection (`AddFontFile` fails silently falling back to proportional Tahoma), so `scripts/make_win7_ttf_fonts.py` (fontTools + cu2qu) converts the upstream OTF outlines to TrueType `glyf` `CommitMono-*.ttf` files with identical glyphs/metrics; the generated TTFs are committed so builds need no Python |
| `apps/desktop/assets/icon-prod/icon.png`, `icon.ico` | Welcome-screen artwork (GDI+ image draw) and exe/window icon compiled by windres |
| `crates/opencode-i18n/locales/rune/zh.json` | 616 Simplified Chinese UI strings generated into `desktopStrings` |

Regenerate (from `packages/win7`): `python scripts/gen_from_desktop.py`

## Features

- **Rune desktop layout**: 46px top tab strip (sessions menu, workspace, quick-open icons; letter-badge session
  tabs with active/hover/close/streaming-dot states; `+` new chat; status indicator; settings gear); one rounded
  white session card on a light canvas; a model pill showing `deepseek-v4-flash`; resizable/maximized window with
  DPI-aware manifest.
- **Per-session workspaces (upstream project model)**: every session carries its own `workspace` project directory, so
  different sessions can live in different workspaces; sessions saved without one are pinned to the configured default
  workspace on load, and `recentWorkspaces` remembers the projects this client opened (up to 6).
  - **Workspace popover** (workspace chip in the session card header, or the `2×2` icon): shows the active session's
    workspace path; "切换工作区…" opens the native Windows 7 folder picker (`SHBrowseForFolderW`, `BIF_EDITBOX` lets you
    type a path); "新建会话" starts a session in the active workspace; "最近工作区" lists recent projects (the active one
    carries a "当前" tag, clicking another switches to it). Switching a session that already has history opens (or reuses
    an existing empty draft in) a session in the target workspace, while an empty draft simply moves over; a toast
    confirms "已切换工作区：<name>" / "已在工作区 <name> 新建会话".
  - **Sessions popover**: groups every session (including blank drafts) by workspace, with folder glyph, workspace name,
    full path and session count in each group header; the title shows "N 个 · M 个工作区".
  - **Session card header**: a workspace chip (folder glyph + workspace name, click opens the workspace popover) sits
    left of the model pill; the welcome pill follows the active session's workspace too.
  - **Workspace isolation**: agent tools (`list_directory`, `read_file`, `write_file`, `run_command`, `load_skill`) and
    the Workspace line of the system prompt use the workspace of the session that started the run; the files pane (tree,
    open tabs, viewer root), terminal (`pwd`/`cd`/command cwd and header), extension scan (skills / plugins / LSP) and
    the browser home / relative-path resolution all follow the active session's workspace. Switching session or
    workspace resets file tabs / tree caches, terminal directories and the extension cache, and points a browser showing
    the old project's directory listing at the new workspace home.
  - **Draft cleanup**: stale empty "新对话" sessions are dropped on load (only the active draft is kept), and new chat /
    workspace switches reuse the empty draft of the same workspace instead of piling up blank sessions.
- **Popover panels**: `≡` / search opens the Sessions panel (sessions grouped by workspace + new chat); the `2×2` icon
  opens the Workspace panel (active workspace path, switch-workspace / new-session buttons, recent workspaces, model,
  message count, five built-in tools, clickable real workspace directory listing: clicking a file opens it straight in
  the files pane, clicking a folder opens the tree tab with that folder expanded; the footer button "浏览工作区文件"
  switches to the files pane's tree tab). Click outside or press `Esc` to close.
- **Welcome screen**: real OpenCode icon, title, three suggestion cards (click to send), model/workspace pill,
  shortcut hints.
- **Streaming chat**: any OpenAI-compatible `/chat/completions` endpoint (SSE, `reasoning_content` / `reasoning`
  deltas, non-streaming JSON fallback), live tab dot / status / stop button, cancellation, friendly error panel.
- **Markdown rendering**: headings, paragraphs, bold/italic, inline code, bullet and numbered lists, quotes,
  dividers, light fenced code blocks with language header and `syntax-*` colours, a copy button (toast "已复制代码"),
  collapsible "思考过程" reasoning panel with character count, CJK-aware line wrapping.
- **Agent tools** (OpenAI function calling): `list_directory`, `read_file`, `write_file`, `run_command`,
  `load_skill` (reads a skill's `SKILL.md`; the tool card is labelled "加载技能"). Tool cards show an icon, argument
  summary, done/failed/running state and monospace output preview. Writes and commands ask for confirmation in a
  native dialog unless `autoApproveTools` is true; all paths are confined to the workspace.
- **Sessions**: persisted in `%APPDATA%\OpenCodeWin7\sessions.json` (each session stores its `workspace`, the store its
  `recentWorkspaces`); create, switch, close, delete, auto-titling, recency ordering; the active tab is always visible;
  `+` / "新建对话" opens (or reuses) an empty draft in the active session's workspace; deleting the active session keeps
  its workspace for the replacement draft.
- **Settings** (`Ctrl+,`, `Ctrl+O`, gear or model pill): sheet with API URL, API key, model, HTTP proxy,
  workspace, system prompt, **Test connection**, Cancel and Save.
- **Theme switching & dark mode**: the "外观" row in Settings cycles through all 47 bundled upstream `themes.json`
  themes (OpenCode `oc-2`, Alabaster, Catppuccin, Dracula, Tokyo Night, GitHub, Gruvbox, ...) and toggles dark
  mode with live preview; saving persists `theme` / `darkMode` to `config.json` and survives restarts. Native EDIT
  controls (composer, settings fields) follow the theme surface/text colours too.
- **Split pane + multi-tab built-in terminal panel**: the `>_` tab-strip icon or `Ctrl+`` ` (backtick) opens a
  resizable right-hand terminal pane split beside the session card. Its header carries a terminal tab strip
  ("终端 1", "终端 2", ...): click a tab to switch, `×` closes that tab (closing the last tab collapses the pane),
  `+` opens a new terminal tab. Every tab keeps its own transcript, command history (`↑/↓`), working directory and
  running state, and tab titles reserve room for the close button so hovering never truncates them. Click the pane
  or its bottom input and type `cmd.exe` commands (`Enter` runs, `↑/↓` command history, `Esc` returns to the
  composer); output appears in real time in the CommitMono transcript with exit code and duration, auto-follow
  scrolling, wheel scrolling and a slim scrollbar. Built-ins: `cd`, `pwd`, `cls`, `exit` (`exit` closes its tab, or
  the pane for the last tab). Drag the divider between card and pane to resize (pane min 320px, card min 520px).
  The pane follows the active light/dark theme.
- **Automations (scheduled prompts)**: the clock icon in the tab strip opens the "自动化" popover listing each
  automation's enabled dot, name, toggle switch, schedule and next run, last run time and run count, with
  `运行` / `编辑` / `删除` buttons. The footer "新建自动化" opens a native modal editor (580×548) with name, interval
  in minutes, or daily time `HH:MM` (local time), and a prompt; it validates required fields and time format
  (`请输入名称`, `提示词不能为空`, `时间格式无效，请输入 HH:MM（例如 09:30）`, ...), previews the "下次运行" time live
  while typing, and offers `删除自动化` when editing. A once-per-second scheduler fires due automations by
  switching to (or creating) the session "自动化 · <name>" and sending the prompt through the normal agent loop;
  if a generation is already running the scheduled run defers by one minute (manual `运行` shows a toast instead).
  Automations persist in `%APPDATA%\OpenCodeWin7\automations.json` (enabled state and run statistics survive
  restarts).
- **Extensions panel (skills / plugins / LSP)**: the plug icon in the tab strip opens the "扩展" popover with a
  `刷新` button to rescan:
  - **Skills**: scans `.opencode\skills`, `.claude\skills` and `.agents\skills` in the workspace and user home
    (`<name>\SKILL.md` folders or loose `*.md`), reading `name` / `description` from YAML frontmatter and showing a
    workspace/global scope pill; clicking a skill row fills the composer with "请使用 <name> 技能：" (caret at the
    end) and shows a toast;
  - **Plugins**: lists entries of the `"plugin"` array in workspace/global `opencode.json(c)` plus `.js` / `.ts` /
    `.mjs` / `.cjs` files under `.opencode\plugin` (JS plugins need the Bun runtime and are listed only, not
    executed);
  - **LSP**: detects relevant language servers from the workspace's source file extensions (Go, TypeScript /
    JavaScript, Python, Rust, C / C++, Java, Lua → `gopls`, `typescript-language-server`/`vtsls`,
    `pyright-langserver`/`pylsp`, `rust-analyzer`, `clangd`, `jdtls`, `lua-language-server`), counts files and
    checks `PATH` for each server (green "已安装" / amber "未安装");
  - each section is capped (6 skills / 2 plugins / 4 languages) with a "… 还有 N 个" overflow line.
- **`load_skill` tool**: when the user refers to a skill by name, the model calls `load_skill` to read the full
  `SKILL.md` and then follows its steps with `list_directory` / `read_file` / `run_command`; an unknown name returns
  the list of available skills.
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
- **Split pane + workspace files panel (file tree & file viewer)**: the document icon in the tab strip or `Ctrl+P`
  opens a right-hand "文件" pane (mutually exclusive with the terminal and browser panes, resizable divider, follows
  the light/dark theme):
  - **Header tab strip**: a fixed "工作区文件" tree tab plus one tab per opened file (base name, `×` closes the tab,
    hover highlight; closing the last file tab returns to the tree); the header `×` closes the whole pane;
  - **Workspace tree**: shows the workspace root path, folders first then case-insensitive name order, skipping
    `node_modules` and `.git`; click a folder to expand/collapse (indented children, flattened rows capped at 600),
    click a file to open it; mouse-wheel scrolling and a slim scrollbar;
  - **Viewer toolbar**: a language chip (`go` / `html` / `markdown` / `json` / `png` / ... from the extension) plus
    file size and line count (e.g. `165 B · 7 行`; images show dimensions such as `186 KB · 512×512`) on the left;
    buttons on the right to left: `复制路径` (icon: copy the workspace-relative path with toast "已复制路径", upstream
    `plugin.file.open.copyPath`), `复制` (copy the whole file to the clipboard with toast "已复制文件内容"), `换行`
    (soft-wrap toggle for source views; hidden while a Markdown preview or CSV/TSV table is showing), `查找`
    (magnifier icon: toggle find in file), `源码` / `预览` (Markdown and CSV/TSV: switch between the rendered
    preview or table view and raw source) and `在浏览器中打开` (HTML files only, leftmost in the toolbar — see below);
  - **Markdown preview**: `.md` / `.markdown` / `.mdx` open rendered by default through the same block renderer as the
    chat transcript (headings, paragraphs, lists, quotes, highlighted fenced code blocks with copy buttons — copy
    buttons are kept only for blocks visible inside the body); "源码" shows the raw text with line numbers;
  - **CSV/TSV table view** (mirrors upstream `table_view.rs` / `delimited.rs`): `.csv` (comma) and `.tsv` (tab) files
    open as a decoded table by default when the whole read parses: quote-aware fields (`""` is a literal quote;
    fields may contain the delimiter and line breaks), empty lines omitted (rows of empty fields separated by the
    delimiter are kept), the first retained row is the bold header, 28px row height with hairline grid lines;
    column width follows upstream `48 + 7.5 × chars` pixels (chars = the widest line of the column's RAW cell lines,
    capped at 40, at least 1); the toolbar left side shows a `csv` / `tsv` chip and `size · N 行 · M 列` (N data
    rows, M columns); hovering any cell shows a 24×24 copy button on its right, clicking copies the complete decoded
    cell value (keeping quoted commas, literal quotes and embedded line breaks) with toast "已复制单元格" (or
    "无法复制此单元格" on failure); sheets above 1000 rows (header included) keep the first 999 data rows and end with
    a `显示前 999 行，共 M 行。` note row; sheets wider than 128 columns or truncated reads fall back to the source
    view; when columns overflow the pane a bottom horizontal scrollbar appears (drag the thumb, click the track to
    page, or `Shift+wheel`), the wheel scrolls rows vertically; "源码" switches to the raw CSV text (line numbers,
    syntax highlighting) and "预览" returns to the table; the find bar stays usable in table view and highlights
    matches directly inside decoded cells (toggling 源码/预览 with the bar open switches between source-line and
    cell matches);
  - **Source view**: CommitMono monospace with line-number gutter and generic syntax highlighting (comments, strings,
    numbers, keywords); tabs display as 4 spaces; with "换行" on, lines soft-wrap by cell width (wide runes = 2 cells)
    without repeating line numbers on continuation rows; with wrapping off, long lines are clipped at the pane edge;
  - **Find in file** (upstream FindBar look: a 240×28 floating bar pinned 8pt from the viewer's top-right): opened and
    closed by the toolbar magnifier or `Ctrl+F` (opening find over a rendered Markdown preview switches to the source
    view so matches can be highlighted; over a CSV/TSV table the table view stays and matches are highlighted directly
    inside the decoded cells, like the upstream `table_view.rs` cell marks); typing searches the current file live and
    case-insensitively, highlights all matches on the monospace cell grid or table cells (soft amber for all matches,
    stronger fill + outline for the active one; mapped across wrapped continuation rows in source view, positioned by
    exact prefix advances in the proportional table font) and centres the active match by scrolling (table view also
    scrolls horizontally when the active match cell is off-screen; cells under the floating bar register no copy hit
    region so clicks on the bar never fall through); the counter shows `active/total` (e.g. `2/11`; `0/0` with the step
    buttons dimmed when nothing matches; hidden while the field is empty); `Enter` / down button next, `Shift+Enter` /
    up button / `Shift+F3` previous, `F3` next, `Esc` or `×` closes the bar and returns focus to the composer; the
    field supports `Ctrl+A` select-all; each file tab keeps its own query and open state (table matches and source
    matches are cached separately and switch with the active view);
  - **Image preview**: `.png` / `.jpg` / `.jpeg` / `.gif` / `.bmp` / `.tif` / `.tiff` / `.ico` are decoded by the GDI+
    built-in codecs (`gp_image_open` caches the decoded image, `gp_image_paint` draws it with high-quality bicubic
    scaling), scaled to fit the pane, centred and outlined with a hairline border; the toolbar chip shows `png` / `jpg`
    etc. plus pixel dimensions; corrupt or unsupported images show "无法预览此图片"; animated GIF / multi-page TIFF
    show the first frame only;
  - **Open in browser (HTML)** (aligned with upstream `viewer.rs` `files-open-browser-btn` / `plugin.file.view.openInBrowser`;
    `opens_as_page` covers `.html` / `.htm` only): when an HTML file is open, the leftmost viewer toolbar button is
    "在浏览器中打开"; clicking it switches to the right-hand browser pane (mutually exclusive with the files split) and
    loads the file through a `file:///` URL (`openFileInBrowser`, path encoded by `escapeFileURL` and confined to the
    workspace by `safeJoin`); the page's CSS and inline scripts run in the embedded IE engine and a toast
    "已在浏览器中打开：<file>" appears at the bottom of the session card; the file tab stays open in the files pane —
    click the tab-strip files icon to switch back;
  - **File watching / auto-refresh** (aligned with upstream `features/files/src/watch.rs`: `filesystem.changed` → `reload()`
    keeping view/scroll): while the files pane is open, `watchFiles` runs once per second and compares each open file tab's
    mtime and size; when an external editor or the agent's `write_file` tool changes the file on disk it is reloaded in
    place, keeping the view mode (Markdown rendered / CSV table / source), scroll position and the find bar query (matches
    are recomputed and highlighted), the tab and toolbar size/line count update, and a toast announces
    "文件已更新，已自动刷新：<file>" at the bottom of the session card; the workspace root and every expanded directory
    are polled the same way so added/removed files refresh the tree cache automatically (e.g. an externally created
    `new-file.txt` appears in the tree without clicking anything); the toolbar refresh button still forces a full reload;
  - **Robustness**: reads are capped at 512 KB / 4000 lines (toolbar shows "已截断" and the body notes the truncation);
    binary files (NUL byte in the first 8 KB or too many invalid UTF-8 bytes) show "二进制文件 · N 字节" without
    decoding; images above 64 million pixels are not loaded; paths go through `safeJoin` to stay inside the workspace
    and read failures show an error message; the viewer is read-only (no in-pane editing/saving).
- **One-click migration**: on first run imports the first OpenAI-compatible provider from an existing OpenCode
  config (`%USERPROFILE%\.config\opencode\opencode.jsonc` / `opencode.json`).
- **Keyboard**: `Enter` send, `Shift+Enter` newline, `Ctrl+N` new session, `Ctrl+,` / `Ctrl+O` settings, `Ctrl+`` `
  toggle the right-hand pane (terminal/browser), `Ctrl+P` toggle the right-hand files pane (both registered as thread
  accelerators so they also work while focus is inside the browser page), `Ctrl+F` open/close find in file in the
  files pane, `F3` / `Shift+F3` step to the next/previous match while the find bar is open, `Esc` close the find bar /
  panel / stop generation; in the terminal pane `Enter` runs a command, `↑/↓` walks history and `Esc` returns to the
  composer; mouse wheel and draggable scrollbar; over the files pane the wheel scrolls the active file or the file tree
  (in a CSV/TSV table `Shift+wheel` scrolls horizontally, and the bottom horizontal scrollbar thumb can be dragged).
- **Off-screen rendering**: `opencode-win7.exe -snapshot out.png [-demo] [-snapshot-view welcome|sessions|workspace|reasoning|streaming|terminal|browser|automations|extensions|files|files-md|files-code|files-find|files-image|files-table|files-table-trunc|files-table-find] [-theme <id>] [-dark]`
  renders the real UI into a PNG (visual regression checks, screenshots; `terminal` / `browser` show the split
  terminal pane (with two demo tabs) and the browser preview pane; `automations` / `extensions` show the automations
  popover (with sample scheduled tasks) and the extensions panel; `files` / `files-md` / `files-code` show the
  workspace file tree, a Markdown rendered preview (with a code block) and a Go source-view sample; `files-find` shows
  the source view with the floating find bar and match highlights; `files-image` shows the image preview of
  `assets/desktop/icon.png`; `files-table` shows a decoded CSV table (with the hovered-cell copy button),
  `files-table-trunc` shows the end of a >1000-row sheet with the `显示前 999 行，共 1004 行。` note row and
  `files-table-find` shows in-table find for `er` with cell highlights (active + passive) and the `1/2` counter).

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
| `workspace` | Default project directory for new sessions; each session can switch to its own workspace in the workspace popover, and tools / terminal / files pane follow the active session's workspace |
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

The multi-tab terminal was verified on the same Win7 VM (saved dark Catppuccin Frappe theme):

- opening the pane via `>_` shows the tab strip with "终端 1", a `+` button and the close `×`; running `dir /b` in
  tab 1 prints `hello.go`, `notes.txt`, `opencode.json`, `preview.html`, `README.md`, `src` (`退出码 0 · 0.23s`);
- clicking `+` creates and activates "终端 2"; `echo tab two` prints `tab two` (`退出码 0 · 0.22s`);
- clicking back to "终端 1" shows its own transcript and working directory — each tab keeps separate commands,
  output, history and cwd;
- hovering an inactive tab no longer truncates its title (width reserves the close slot); clicking a tab's `×`
  closes that tab and activates the remaining one; closing the last tab collapses the pane and restores the
  full-width card; `exit` closes the current tab.

Automations were verified on the same Win7 VM:

- clicking the clock icon opens the "自动化" popover (empty state "还没有自动化。"); "新建自动化" opens the modal
  editor "新建自动化 - OpenCode for Windows 7" with the first field focused; clicking "保存" on an empty form shows
  the red hint `请输入名称`;
- filling name `Win7 Auto Test`, interval `1` minute and prompt `Reply with exactly: AUTO_OK` and saving adds the
  row `每 1 分钟 · 下次 2026-12-25 17:46 · 尚未运行`;
- clicking "运行" switches to a new session "自动化 · Win7 Auto Test", streams back `AUTO_OK` and updates the row to
  `已运行 1 次`;
- after one minute the scheduler fires the automation on schedule (run count climbed to `已运行 4 次`, toast
  "自动化已运行: Win7 Auto Test");
- the toggle disables it (`每 1 分钟 · 已停用`, no further runs); after restarting the app the automation is still
  listed as disabled with `已运行 4 次` and its last run time;
- "编辑" opens "编辑自动化 - OpenCode for Windows 7" prefilled with `Win7 Auto Test`, interval `1` and the prompt;
  changing the interval to `5` updates the dialog's "下次运行" live from `17:54` to `17:58`; saving updates the row
  to `每 5 分钟 · 下次 2026-12-25 17:58`;
- "删除自动化" in the editor (and "删除" on the row) removes it and restores the empty state; "取消" closes the
  editor without changes.

The extensions panel and the `load_skill` tool were verified on the same Win7 VM:

- clicking the plug icon opens the "扩展" popover: `.opencode\skills\win7-check\SKILL.md` is listed under
  "技能 (1)" as `win7-check` (workspace scope); the `"plugin"` array in `opencode.json` lists
  `opencode-win7-demo-plugin` and `opencode-workspace-lint` under "插件 (2)" (marked as list-only); LSP shows
  "Go · 2 个文件 · gopls 未安装（PATH 中未找到 gopls）"; "刷新" rescans;
- clicking the `win7-check` skill row closes the popover, fills the composer with "请使用 win7-check 技能：" (caret at
  the end — typing `APPEND_OK` appends after the prefix) and toasts "已填入技能提示：win7-check";
- sending the prompt makes the model call `load_skill` (tool card "加载技能 win7-check · 完成" showing the SKILL.md
  content), then `list_directory`, `read_file` (`notes.txt`, `hello.go`) and `run_command`
  (`echo WIN7_SKILL_OK & echo EXITCODE=%ERRORLEVEL%` → `WIN7_SKILL_OK`, `EXITCODE=0`), ending with
  `SKILL win7-check loaded`.

The files pane was verified on the same Win7 VM (dark Catppuccin Frappe theme), together with two Win7-specific fixes
(Win7 GDI+ 6.1 cannot load CFF `.otf` private fonts, which made CommitMono silently fall back to proportional Tahoma,
and per-span measurement drifted multi-colour spans):

- clicking the document icon or pressing `Ctrl+P` opens the "文件" pane with the "工作区文件" tab; the tree shows the
  root path `C:\OpenCode\workspace` and the real entries `.opencode/`, `src/`, `hello.go`, `notes.txt`,
  `opencode.json`, `preview.html`, `README.md`;
- clicking `src` expands it (`util.go` indented, chevron down); clicking `util.go` opens the source view (`go` chip,
  `110 B · 7 行`, line numbers, syntax colours, tabs expanded to 4 spaces, wrapped continuation rows without repeated
  line numbers);
- clicking `README.md` opens the Markdown rendered preview by default (`markdown` chip, `165 B · 7 行`, heading
  `Demo Workspace`, paragraph, bullets); "源码" switches to raw Markdown with line numbers (buttons become 预览 / 换行 /
  复制) and "预览" switches back;
- clicking `preview.html` shows `html · 3 KB · 70 行` in source view; "换行" toggles soft wrapping on and off;
- "复制" shows the toast "已复制文件内容" and pasting (`Ctrl+V`) into the composer yields the README text starting with
  `# Demo Workspace`;
- the file tab `×` closes `README.md` and returns to the tree tab; the header `×` closes the pane and restores the
  full-width card; `Ctrl+P` reopens the files pane;
- workspace popover: rows are clickable (hover highlight + "打开"); clicking `notes.txt` opens it in the files pane
  (`txt · 50 B · 1 行`); the footer "浏览工作区文件 · 文件面板" switches to the tree tab; the tools list includes
  `load_skill 加载技能`;
- mouse wheel over the source view scrolls `preview.html` from lines 1–8 to lines 11–16 and moves the scrollbar thumb;
- dragging the divider widens the files pane (~420 → 620px), re-wrapping the source at the new width while the card
  narrows;
- mutual exclusion: the terminal icon closes the files pane and opens the terminal (file tabs and scroll position are
  kept), and the files icon restores the files pane; the globe icon opens the browser instead, and the files icon
  restores the files pane again.

Find in file, copy path and image preview were verified on the same Win7 VM (final build `a686583c…`; the workspace
additionally holds `logo.png`, a copy of the embedded `icon.png`, listed between `hello.go` and `notes.txt`):

- clicking `logo.png` in the tree shows the 512×512 icon preview (`png` chip, `186 KB · 512×512`), scaled to fit and
  centred with a hairline outline; the toolbar keeps only the `复制路径` icon button (no `复制` / `换行` / `查找` for
  images);
- clicking the `复制路径` icon shows the toast "已复制路径" and pasting (`Ctrl+V`) into the composer yields `logo.png`;
- with `README.md` open (rendered preview), `Ctrl+F` switches to the source view and opens the floating find bar at the
  top-right (240×28: magnifier, native EDIT field, counter, up/down arrows, close `×`, focus ring when focused); typing
  `e` immediately shows `1/11` and highlights all matches on the monospace grid (soft amber; the active match gets a
  stronger fill plus an amber outline); `Enter` → `2/11`, `Enter` → `3/11`, `Shift+Enter` → `2/11`, `F3` → `3/11`;
  clicking the down arrow → `4/11` (hover highlight), up arrow → `3/11`, the `×` closes the find bar and clears the
  highlights;
- switching back to "预览" (rendered Markdown) closes the find bar; pressing `Ctrl+F` in the rendered preview switches
  back to source and restores the query `e` (`3/11`); the toolbar magnifier reopens the bar with the last query kept;
  pressing `Esc` in the field closes the bar and typing `x` then lands in the composer (focus restored, then cleared);
- `Ctrl+A` selects the whole query in the field (Win7 single-line EDIT has no built-in Ctrl+A): replacing it with `the`
  shows `1/1` (the `the` on line 3 highlighted active), replacing it with `zzz` shows `0/0` with the step arrows dimmed.

The CSV/TSV table view was verified on the same Win7 VM (build `0d59f0ef…`, and build `fd6b25e3…` after adding in-table
find highlighting; the workspace additionally holds `team.csv` and `users.csv`, listed after `README.md`):

- clicking `team.csv` opens the decoded table by default (`csv` chip, `261 B · 4 行 · 5 列`): bold `name/role/team/joined`
  header, hairline grid, quoted commas (`Core, Infra`, `New York, NY`), Chinese `核心, 平台` and an embedded line break
  flattened to `Arlington, VA` all decode correctly; the `notes` column overflows the pane edge and the toolbar shows
  only `源码`, the find icon, `复制` and the copy-path icon (`换行` hidden in table view);
- hovering the `Ada` row `team` cell shows the 24×24 copy button (rounded highlight, overlapping-sheets glyph) at the
  cell's right edge; clicking it shows the toast "已复制单元格" and `Ctrl+V` in the composer pastes `Core, Infra` (the
  quoted comma is preserved);
- dragging the bottom horizontal scrollbar thumb fully right scrolls the table to reveal the `joined` and `notes`
  columns (`Works on, compiler`, `"quoted" note`, `plain text`, `multi-line cell`), with `"""quoted"" note` decoded
  to a literal quote;
- clicking `源码` switches to the raw CSV source with line numbers (6 lines showing the quoted fields and the embedded
  line break as written), the toolbar then shows `预览`, `换行`, `复制` etc.; clicking `预览` returns to the table and
  resets horizontal scroll;
- pressing `Ctrl+F` in the table view opens the floating find bar directly over the table (the view does not switch;
  the focused field shows a blue focus ring); typing `er` shows `1/3`: the `er` in `Engineer` (row 1, role column) is
  the active match (amber fill + outline) and the `er` in `Maintainer` (row 3) is a passive soft-amber match;
  pressing `Enter` → `2/3` jumps the active match to `Works on, compiler` in the `notes` column and the table scrolls
  horizontally so the `notes` column enters view with the `compiler` `er` highlighted; clicking the find bar's down
  arrow → `3/3` returns the active match to `Maintainer` (the table scrolls back so the target cell is visible and the
  arrow button shows its hover highlight); `Esc` closes the bar and clears all cell highlights (still in table view);
  pressing `Ctrl+F` again reopens the find bar in table view with the query `er` kept (`3/3`);
- clicking `users.csv` in the tree shows `csv 717 B · 40 行 · 3 列`; the mouse wheel scrolls down to rows 6–14 with the
  `paused` rows following `i % 7 == 0`, the vertical scrollbar thumb moves down, and the hovered `User 8` cell shows
  its copy button.

![Files pane with the workspace file tree in the Win7 VM](docs/screenshot-vm-win7-files-tree.png)
![README.md rendered Markdown preview in the Win7 VM](docs/screenshot-vm-win7-files-markdown.png)
![README.md source view in the Win7 VM (CommitMono, line numbers, highlighting, wrapping)](docs/screenshot-vm-win7-files-source.png)
![Find in file in the Win7 VM (floating find bar and match highlights over the README source view)](docs/screenshot-vm-win7-files-find.png)
![Image preview in the Win7 VM (logo.png, 512×512)](docs/screenshot-vm-win7-files-image.png)
![CSV/TSV table view in the Win7 VM (decoded team.csv table)](docs/screenshot-vm-win7-files-table.png)
![Toast "已复制单元格" after clicking a table cell copy button in the Win7 VM](docs/screenshot-vm-win7-files-table-copy.png)
![Horizontal scrollbar dragged right to reveal the joined and notes columns in the Win7 VM](docs/screenshot-vm-win7-files-table-scroll.png)
![Ctrl+F in the table view: er found 1/3 with Engineer active and Maintainer passive highlights in the Win7 VM](docs/screenshot-vm-win7-files-table-find.png)
![Enter jumps to 2/3 and scrolls horizontally to the compiler highlight in the notes column in the Win7 VM](docs/screenshot-vm-win7-files-table-find-jump.png)
![users.csv table (40 rows · 3 columns) scrolled vertically in the Win7 VM](docs/screenshot-vm-win7-files-table-users.png)
![Files pane and terminal pane mutual exclusion in the Win7 VM](docs/screenshot-vm-win7-files-terminal-exclusive.png)
![Win7 VM: the "在浏览器中打开" button in the HTML source view toolbar (notes-project/preview.html)](docs/screenshot-vm-win7-files-open-browser-btn.png)
![Win7 VM: after clicking "在浏览器中打开" the browser pane loads preview.html via file:/// and runs its script (HTML_OK), toast "已在浏览器中打开：preview.html"](docs/screenshot-vm-win7-files-open-browser.png)
![Win7 VM: file watching auto-refresh — after an external append of AUTO REFRESH OK the toast reads "文件已更新，已自动刷新：notes2.txt" and the header updates from 104 B / 3 lines to 121 B / 4 lines](docs/screenshot-vm-win7-files-watch.png)
![Win7 VM: tree auto-refresh — an externally created new-file.txt appears in the notes-project tree without clicking refresh](docs/screenshot-vm-win7-files-watch-tree.png)
![Browser pane listing the workspace directory](docs/screenshot-vm-win7-browser-open.png)
![preview.html rendered with script output JS_OK](docs/screenshot-vm-win7-browser-preview.png)
![Link navigation to notes.txt with synced address bar](docs/screenshot-vm-win7-browser-notes.png)
![Empty address bar placeholder](docs/screenshot-vm-win7-browser-placeholder.png)
![Dragging the divider widens the browser pane](docs/screenshot-vm-win7-browser-resized.png)
![Ctrl+` from inside the page switches to the terminal pane](docs/screenshot-vm-win7-browser-terminal-switch.png)
![Welcome screen in the Win7 VM](docs/screenshot-vm-win7-rune-welcome.png)
![Streaming and tool cards in the Win7 VM](docs/screenshot-vm-win7-rune-streaming.png)
![Full answer in the Win7 VM](docs/screenshot-vm-win7-rune-chat.png)
![Sessions panel grouped by workspace in the Win7 VM (notes-project: 1 session, workspace: 6 sessions)](docs/screenshot-vm-win7-rune-sessions.png)
![Workspace panel in the Win7 VM (active workspace, switch / new-session buttons, recent workspaces)](docs/screenshot-vm-win7-rune-workspace.png)
![Win7 VM: native folder picker choosing C:\OpenCode\notes-project as the new workspace](docs/screenshot-vm-win7-workspace-picker.png)
![Win7 VM: toast "已切换工作区：notes-project" and the session workspace chip after switching](docs/screenshot-vm-win7-workspace-switched.png)
![Win7 VM: files pane follows the session workspace (notes-project: hello2.go / notes2.txt / plan.md / todo.csv)](docs/screenshot-vm-win7-workspace-files.png)
![Win7 VM: terminal follows the session workspace (pwd prints C:\OpenCode\notes-project)](docs/screenshot-vm-win7-workspace-terminal.png)
![Win7 VM: switching back to the recent "workspace" project (toast "已切换工作区：workspace")](docs/screenshot-vm-win7-workspace-recent.png)
![Win7 VM: a session with history switching workspace opens a new session there ("已在工作区 notes-project 新建会话")](docs/screenshot-vm-win7-workspace-new-session.png)
![Win7 VM: sessions popover grouped by workspace (notes-project: 1 session / workspace: 6 sessions)](docs/screenshot-vm-win7-workspace-sessions.png)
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
![Multi-tab terminal in the Win7 VM (tab 1 and tab 2 keep separate transcripts)](docs/screenshot-vm-win7-terminal-tabs.png)
![Automations popover in the Win7 VM (enabled scheduled task)](docs/screenshot-vm-win7-automations.png)
![Edit automation dialog in the Win7 VM (prefilled fields and next-run preview)](docs/screenshot-vm-win7-auto-dialog.png)
![Extensions panel in the Win7 VM (skills / plugins / LSP detection)](docs/screenshot-vm-win7-extensions.png)
![load_skill tool card and skill run in the Win7 VM](docs/screenshot-vm-win7-skill-tool.png)
![Off-screen snapshot: split terminal (Rune light oc-2)](docs/screenshot-rune-terminal-light.png)
![Off-screen snapshot: split terminal (Catppuccin Frappe dark)](docs/screenshot-rune-terminal-dark.png)
![Off-screen snapshot: multi-tab terminal (Rune light oc-2)](docs/screenshot-rune-terminal-tabs-light.png)
![Off-screen snapshot: multi-tab terminal (Catppuccin Frappe dark)](docs/screenshot-rune-terminal-tabs-dark.png)
![Off-screen snapshot: automations popover (Rune light oc-2)](docs/screenshot-rune-automations-light.png)
![Off-screen snapshot: automations popover (Catppuccin Frappe dark)](docs/screenshot-rune-automations-dark.png)
![Off-screen snapshot: extensions panel (Rune light oc-2)](docs/screenshot-rune-extensions-light.png)
![Off-screen snapshot: extensions panel (Catppuccin Frappe dark)](docs/screenshot-rune-extensions-dark.png)
![Off-screen snapshot: workspace file tree (Rune light oc-2)](docs/screenshot-rune-files-light.png)
![Off-screen snapshot: workspace file tree (Catppuccin Frappe dark)](docs/screenshot-rune-files-dark.png)
![Off-screen snapshot: Markdown rendered preview (Rune light oc-2)](docs/screenshot-rune-files-md-light.png)
![Off-screen snapshot: Markdown rendered preview (Catppuccin Frappe dark)](docs/screenshot-rune-files-md-dark.png)
![Off-screen snapshot: Go source view (Rune light oc-2)](docs/screenshot-rune-files-code-light.png)
![Off-screen snapshot: Go source view (Catppuccin Frappe dark)](docs/screenshot-rune-files-code-dark.png)
![Off-screen snapshot: find in file with match highlights (Rune light oc-2)](docs/screenshot-rune-files-find-light.png)
![Off-screen snapshot: find in file with match highlights (Catppuccin Frappe dark)](docs/screenshot-rune-files-find-dark.png)
![Off-screen snapshot: image preview (Rune light oc-2)](docs/screenshot-rune-files-image-light.png)
![Off-screen snapshot: image preview (Catppuccin Frappe dark)](docs/screenshot-rune-files-image-dark.png)
![Off-screen snapshot: CSV table view with hovered-cell copy button (Rune light oc-2)](docs/screenshot-rune-files-table-light.png)
![Off-screen snapshot: CSV table view with hovered-cell copy button (Catppuccin Frappe dark)](docs/screenshot-rune-files-table-dark.png)
![Off-screen snapshot: table truncation note row (Rune light oc-2)](docs/screenshot-rune-files-table-trunc-light.png)
![Off-screen snapshot: table truncation note row (Catppuccin Frappe dark)](docs/screenshot-rune-files-table-trunc-dark.png)
![Off-screen snapshot: in-table find highlights (er, 1/2; Rune light oc-2)](docs/screenshot-rune-files-table-find-light.png)
![Off-screen snapshot: in-table find highlights (er, 1/2; Catppuccin Frappe dark)](docs/screenshot-rune-files-table-find-dark.png)
![Off-screen snapshot: split browser preview (Rune light oc-2)](docs/screenshot-rune-browser-light.png)
![Off-screen snapshot: split browser preview (Catppuccin Frappe dark)](docs/screenshot-rune-browser-dark.png)
![Off-screen snapshot: oc-2 dark](docs/screenshot-rune-dark-oc2.png)
![Off-screen snapshot: Catppuccin dark](docs/screenshot-rune-theme-catppuccin-dark.png)
![Off-screen snapshot: Tokyo Night light](docs/screenshot-rune-theme-tokyonight.png)
![Expanded reasoning (off-screen snapshot)](docs/screenshot-rune-reasoning.png)
![Sessions popover grouped by workspace (off-screen snapshot, oc-2 light)](docs/screenshot-rune-sessions.png)
![Workspace popover with switch / new-session buttons and recent workspaces (off-screen snapshot, oc-2 light)](docs/screenshot-rune-workspace.png)

## Layout

| File | Responsibility |
| --- | --- |
| `main.go` | Flags (`-snapshot`, `-snapshot-view`, `-demo`, `-version`) and entry point. |
| `window.go` | Main window class, message loop, native `EDIT` composer subclass (placeholder painting, Enter send, shortcuts). |
| `settings.go` | Light settings window (fields, Test connection, Save/Cancel). |
| `app.go` | App state, sessions, agent loop (streaming + tool-call steps; builds the system prompt and passes the session workspace to tools), config application. |
| `workspace.go` | Per-session workspaces: `sessionWorkspaceDir` / `activeWorkspace` / `sessionWorkspace`, `wsLabel` / `sameWorkspace`, `recentWorkspaces` / `rememberWorkspaceLocked`, `switchWorkspace` (move an empty draft or open/reuse a draft in the target workspace), `onWorkspaceChanged` (resets file tabs / tree caches, terminal directories, extension cache and the browser workspace home), `browseForFolder` / `pickWorkspace` (`SHBrowseForFolderW` folder picker with initial-directory callback). |
| `chat.go` | Config load/save/import, OpenAI wire types, SSE streaming client, model listing, error mapping. |
| `tools.go` | Built-in tools (`list_directory`, `read_file`, `write_file`, `run_command`, `load_skill`). |
| `events.go` | Mouse/keyboard/wheel/timer handling, panel toggling, hit testing, toasts, split divider drag, terminal wheel scrolling and the automation scheduler tick. |
| `terminal.go` | Multi-tab split terminal pane: `termTab` state (per-tab transcript/history/cwd/scroll/busy), tab strip (switch, close, `+` new tab), `cmd.exe` execution (`chcp 65001`, `cd`/`pwd`/`cls`/`exit` built-ins, command history), monospace wrapping and GDI+ painting. |
| `browser.go` | Split browser preview pane: `atl.dll`/`Shell.Explorer.2` (`IWebBrowser2`) COM calls, URL normalization, back/forward/reload/home, address bar + page location sync, `FEATURE_BROWSER_EMULATION` setup, toolbar and snapshot-preview painting. |
| `automations.go` | Automation model and `automations.json` persistence, interval/daily schedule computation, once-per-second `tickAutomations` scheduler and `fireAutomation` (reuses the normal agent loop), popover painting. |
| `automation_dialog.go` | Modal automation editor (`AutomationWindow`, 580×548): native EDIT fields for name/interval/daily time/prompt, live next-run preview, validation hints, Save / Cancel / Delete automation. |
| `extensions.go` | Extensions panel: skill discovery (workspace and home `.opencode`/`.claude`/`.agents` `skills` + `SKILL.md` frontmatter), plugin inventory (`"plugin"` array in `opencode.json(c)` and `.opencode\plugin` files), LSP detection (source-file counts by extension + `PATH` lookup of server binaries), popover painting. |
| `files.go` | Workspace files pane (third right-hand split pane): `fileTab` state and multi-file tabs, `readTreeDir`/`fileTreeRows` cached tree (skips `node_modules`/`.git`, 600-row cap), `loadFileTab` (512 KB / 4000-line cap, `binaryLikely` detection, tab expansion, `highlightCode`, images via `openGPImage`, records `ModTime`), `watchFiles` (file watching: once per second compares each open file tab's mtime/size and reloads in place keeping view/scroll/find bar, toast "文件已更新，已自动刷新：<file>"; invalidates tree caches whose root/expanded directory mtime changed; driven from `onTimer` while the files pane is open), `refreshFiles` (manual forced reload), `isHTMLPath` / `openFileInBrowser` ("在浏览器中打开": `.html` / `.htm` files are turned into `file:///` URLs by `escapeFileURL` and handed to the browser pane with a toast), `langFromPath`/`formatFileSize`/`isImagePath`, Markdown preview (reuses `parseMarkdownBlocks`/`paintBlocks`, keeps only visible copy buttons) and source view (line-number gutter, `wrapCodeSpans` cell-based soft wrapping, sentinel-glyph advance measurement to cancel Win7 GDI+ span drift), image preview (fit-to-pane, centred, hairline outline), toolbar (copy path, copy, wrap, find, source/preview; icon buttons via `paintFileIconBtn`), find in file (`ensureFileMatches` case-insensitive matching + cell mapping, `toggleFileFind`/`closeFileFind`/`fileFindChanged`/`fileFindStep`, floating `paintFileFindBar` with `n/total` counter, prev/next, close, match highlights and scroll-to-centre), tree/viewer painting and scrollbars. |
| `ui_layout.go` | Rune layout geometry (tab strip/card/composer/panels), hit regions, message layout cache, tool summaries (incl. "加载技能"). |
| `ui_paint.go` | All GDI+ painting: tab strip (incl. clock/plug/document icons), session card, chat, Markdown blocks, code blocks (copy button), tool cards, welcome, composer, toast, sessions/workspace/automations/extensions panels. |
| `markdown.go` | Markdown block/inline parser, CJK-aware wrapping, syntax highlighting (theme tokens), Inter/CommitMono font specs. |
| `table.go` | CSV/TSV decoded table view (mirrors upstream `delimited.rs` / `table_view.rs`): `fileTable` model, `parseDelimitedTable` (quotes / escaped quotes / embedded line breaks / CRLF, empty-line omission, 1000-row incl. header and 128-column caps, rows past the cap counted only), `tableDisplayCell`/`tableColumnW`/`tableCellChars` (48 + 7.5 × chars from the widest raw cell line, capped at 40), `paintFileTable` (bold header + 28px rows + hairline grid, clipped cell text, hovered 24×24 copy button, `file_tcell`/`file_tcell_copy` hit regions (suppressed under the find bar), in-cell find match highlights (`g.advance` exact prefix measurement; active fill + outline), `FindJump` vertical centring + horizontal scroll-into-view, truncated note row), horizontal scrollbar `tableHScrollGeometry`/`tableHScrollHit`/`paintFileTableHScrollbar`, demo sheets `demoTableTab`/`demoTableTruncTab`. |
| `gfx.go`, `gp.c`, `gp.h` | GDI+ flat-API binding (private font collection, one-shot image drawing `gp_image_draw`, image handles `gp_image_open`/`gp_image_paint`/`gp_image_close` + `gpImage` wrapper, `gp_text_advance`/`Graphics.advance` typographic-format exact advance measurement for in-table find highlight alignment), theme colour variables, off-screen DIB. |
| `desktop_theme_gen.go` | **Generated**: resolved `oc-2` tokens from `theme.json`/`themes.json` (107 light / 107 dark), 147 palette colours, 616 `zh.json` strings. |
| `desktop_assets.go` | `go:embed` for upstream fonts and icon (InterVariable.ttf, TrueType-converted CommitMono TTFs, icon.png); extracts them to `%LOCALAPPDATA%\OpenCodeWin7\desktop-assets`. |
| `scripts/gen_from_desktop.py` | Reads `packages/desktop` to generate theme/strings and copy fonts/icon. |
| `scripts/make_win7_ttf_fonts.py` | Converts upstream `CommitMono-*.otf` (CFF) to TrueType `glyf` `CommitMono-*.ttf` (fontTools + cu2qu) so Win7 GDI+ can load them. |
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
  composer, settings, copy, welcome, 47 upstream themes + dark mode, resizable split pane + multi-tab terminal
  panel + embedded browser/preview pane, workspace files pane (file tree / file tabs / Markdown rendered preview
  and source toggle / CSV/TSV decoded table view with in-table find highlights / code viewer / find in file / copy path / image preview), automations, extensions panel with
  skills / plugins / LSP detection and the `load_skill` tool), but not the entire upstream desktop feature set.
  Known gaps:
  - **The files pane is read-only** — no in-pane editing/saving (`write_file` can still write files), no PDF /
    Office / video preview, no diff view, no workspace-wide find/replace across files; file watching is 1-second
    polling while the files pane is open (not `ReadDirectoryChangesW` notifications) — changed open tabs reload keeping
    view/scroll/find, while added/removed files refresh the root and expanded directory caches only (collapsed
    folders are read when expanded); HTML browser preview uses the system IE engine (hosted `Shell.Explorer.2`, so
    rendering depends on the IE version installed on Win7 — stock IE8 lacks HTML5/CSS3 features) and SVG and other
    markup files stay in the source view (GDI+ has no SVG decoder); the tree hides `node_modules` and `.git`;
    reads are capped at 512 KB / 4000 lines; open file tabs live for the current run only (not persisted);
  - **Image preview** uses the Win7 GDI+ built-in codecs (PNG/JPEG/GIF/BMP/TIFF/ICO) with no WebP or other extra
    decoders; animated GIF / multi-page TIFF show the first frame only; images are fit to the pane and centred with
    no manual zoom/pan/save/copy-image; images above 64 million pixels are not loaded;
  - **Find in file** covers the current file's source view or CSV/TSV table view (up to 1000 matches); opening find
    over a rendered Markdown preview switches to the source view (no highlight layer inside the rendered preview);
    in table view matches are highlighted inside the decoded cells (matched on the flattened display text and
    positioned in the proportional font; parts clipped by the ellipsis are not visible); no regular expressions,
    whole-word or case-sensitivity toggles, and no across-files search;
  - **CSV/TSV table view** is a read-only decoded table: only `.csv` (comma) and `.tsv` (tab), no custom delimiters,
    sorting, filtering, formula evaluation or cell editing; at most 1000 rows (header included; more rows show the
    truncation note) and 128 columns (wider sheets or truncated reads fall back to the source view); column widths
    use the fixed upstream formula instead of fitting the pane; horizontal scrolling only via the bottom horizontal
    scrollbar (drag thumb / click track) or `Shift+wheel` and the vertical scrollbar is not draggable; long cell text
    is ellipsized (hover copy still yields the full decoded value); find in table view covers the retained rows
    only (within 1000 rows / 128 columns) and matches the flattened display text;
  - **JS/TS plugins are listed only, not executed** — running them needs the Bun runtime, which cannot run on
    Win7; the panel shows the `"plugin"` config entries and `.opencode\plugin` files;
  - **LSP is local detection only** — relevant language servers are inferred from workspace file extensions and
    checked against `PATH`; no language-server client sessions (completion, diagnostics, go-to-definition) yet;
  - **Automations only run while the app is running** — the scheduler lives in the app's message loop; supported
    plans are "every N minutes" and "daily at HH:MM" (upstream cron/event triggers and approval flows are not
    wired); one generation at a time, so a due run defers by one minute if a reply is streaming;
  - **Skills come from local folders** — `.opencode\skills`, `.claude\skills`, `.agents\skills` in the workspace
    and user home; no remote skill marketplace/download;
  - other upstream desktop features not implemented here: multi-engine browser, Office preview, auto-update,
    multi-window, subagent panels, command palette, ...
- Fonts: upstream ships CommitMono as CFF `.otf`, which Win7 GDI+ cannot load; this port embeds lossless TrueType
  conversions `CommitMono-*.ttf` (same glyph shapes and metrics) generated from the upstream OTF files. Inter is the
  verbatim upstream `InterVariable.ttf`.
- The browser pane uses Windows 7's built-in IE/MSHTML engine (`atl.dll` + `Shell.Explorer.2`), not Chromium: rendering
  depends on the installed IE version (stock Win7 ships IE8; installing IE11 enables more modern CSS/JS). First use
  writes the current user's `HKCU\Software\Microsoft\Internet Explorer\Main\FeatureControl\FEATURE_BROWSER_EMULATION`
  to enable the newest document mode; double-clicking a file in the directory listing is handled by the shell's
  default open action (type the file name in the address bar to preview it inside the pane).
- The terminal pane is a `cmd.exe` pipe-based command runner (Windows 7 has no ConPTY), not a full VT100 emulator:
  full-screen interactive programs (`vim`, `top`), ANSI colour sequences and Tab completion are not supported; each
  tab runs one command at a time, and tabs are kept for the current app session only.
- The release ships both a formal installer (`opencode-win7-setup.exe`) and the portable executable; the installer is
  not code-signed, so Windows shows the standard "unknown publisher" prompt when it is run from a network share or
  the internet.
- One active generation at a time; switching sessions while generating is allowed, but a new prompt waits until
  the active run finishes.
