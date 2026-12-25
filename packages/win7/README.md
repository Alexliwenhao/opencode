# OpenCode for Windows 7

A native, self-contained desktop edition of OpenCode for **Windows 7 SP1 (x64)**.

The upstream app is built with Bun, Rust/Rune and WebGPU and requires Windows 10 or newer. This package is a
separate implementation written in Go 1.20 with a small C shim over the system GDI+ flat API, so it runs on a
stock Windows 7 install without WebView2, .NET, Bun, Rust or any runtime to install. The resulting
`opencode-win7.exe` imports only DLLs that ship with Windows 7:

```
gdiplus.dll, KERNEL32.dll, msvcrt.dll
```

![Chat view](docs/screenshot-chat.png)
![Welcome view](docs/screenshot-welcome.png)

## Features

- **Native GUI**: a double-buffered Win32 window drawn with GDI+ — dark session sidebar, chat bubbles, streaming
  caret, toast notifications, hover states, custom scrollbar and an in-app settings dialog.
- **Streaming chat**: talks to any OpenAI-compatible `/chat/completions` endpoint (SSE, including
  `reasoning_content` / `reasoning` deltas and non-streaming JSON fallbacks), with stop/regenerate-safe
  cancellation and a friendly error panel for 401/403/404/429 and network failures.
- **Markdown rendering**: headings, paragraphs, bold/italic/inline code, bullet and numbered lists, block
  quotes, dividers, fenced code blocks with a language header and syntax highlighting; collapsible "thinking
  process" panel for reasoning models.
- **Agent tools** (OpenAI function calling):
  - `list_directory`, `read_file` — read-only helpers.
  - `write_file`, `run_command` — ask for confirmation in a native dialog unless `autoApproveTools` is enabled.
  - All paths are resolved inside the configured workspace.
- **Sessions**: persisted to `%APPDATA%\OpenCodeWin7\sessions.json`; create, switch, delete, auto-titling and
  search-less recency ordering.
- **Settings** (`Ctrl+,` or the gear button): API URL, API key, model, optional HTTP proxy (e.g. Clash on
  `http://127.0.0.1:7890`), workspace directory, system prompt, and a **Test connection** button that calls
  `/models` and probes the selected model.
- **One-click migration**: on first run the app imports the first OpenAI-compatible provider from an existing
  OpenCode configuration (`%USERPROFILE%\.config\opencode\opencode.jsonc` or `opencode.json`).
- **Keyboard**: `Enter` send, `Shift+Enter` newline, `Ctrl+N` new session, `Ctrl+,` / `Ctrl+O` settings,
  `Esc` stop generation. Mouse wheel scrolls the conversation.
- **Off-screen rendering**: `opencode-win7.exe -snapshot out.png [-demo] [-snapshot-width 1280 -snapshot-height 800]`
  renders the real UI into a PNG (used for visual checks and CI; works without a display).

## Building

Requirements:

- Windows host (or a cross toolchain), **Go 1.20.x** — 1.20.14 is the last Go release that supports Windows 7
  (Go 1.21 dropped it).
- **MinGW-w64** `gcc` + `windres` (cgo is required for the GDI+ drawing shim). A `x86_64` toolchain is expected.

```powershell
$env:GOROOT = "C:\Go"
$env:PATH   = "$env:GOROOT\bin;C:\mingw64\bin;$env:PATH"
.\build.ps1
```

The script compiles `win7.rc` (application icon, manifest, version info) into `win7.syso`, runs
`go build -trimpath -ldflags "-H=windowsgui -s -w"` and writes `dist\opencode-win7.exe` (about 5.9 MB).
`build.bat` is a plain-cmd equivalent. You can also run `go build` directly from this directory; it works
without the resources (the icon falls back to the stock Windows icon).

## Configuration

Configuration is read from `%APPDATA%\OpenCodeWin7\config.json`. The settings dialog writes the same file.

```json
{
  "baseUrl": "http://192.168.31.3:8080/v1",
  "apiKey": "sk-...",
  "model": "deepseek-v4-flash",
  "proxy": "",
  "workspace": "C:\\work",
  "systemPrompt": "You are OpenCode ...",
  "temperature": 0.3,
  "maxTokens": 0,
  "autoApproveTools": false
}
```

- `baseUrl` — OpenAI-compatible base URL, usually ending in `/v1`.
- `proxy` — optional HTTP proxy for model requests; when empty, the standard `HTTP_PROXY` / `HTTPS_PROXY`
  environment variables are used.
- `workspace` — root directory for the built-in tools.
- `autoApproveTools` — when `true`, `write_file` and `run_command` run without the confirmation dialog.

Environment variables (useful for automated tests and portable setups):

| Variable | Purpose |
| --- | --- |
| `OPENCODE_WIN7_HOME` | Overrides the data directory (`config.json`, `sessions.json`). |
| `OPENCODE_WIN7_BASE_URL`, `OPENCODE_WIN7_API_KEY`, `OPENCODE_WIN7_MODEL`, `OPENCODE_WIN7_PROXY` | First-run values when no `config.json` exists yet. |

## Running on Windows 7

1. Copy `opencode-win7.exe` to the Windows 7 SP1 x64 machine (no installer needed).
2. Start it. If an OpenCode config is present it is imported; otherwise click **设置** (Settings) and fill in
   the API URL / key / model, then **测试连接** to verify.
3. Ask a question. Use **探索工作区** or ask "列出当前工作区的文件" to exercise the `list_directory` tool.

Notes:

- The machine needs network access to the API endpoint. HTTPS endpoints rely on Go 1.20's TLS stack (TLS 1.2 on
  Windows 7 needs the system time to be correct and up-to-date root certificates; HTTP endpoints or an HTTP
  proxy avoid that).
- Go 1.20 is required: binaries built with Go 1.21+ call Win8+ APIs and will not start on Windows 7.

## Verification in a Windows 7 VM (Docker + VNC)

`scripts/run-win7-vm.ps1` starts a [dockur/windows](https://github.com/dockur/windows) container from a local
Windows 7 SP1 x64 ISO, exposes VNC on port `5900` (and noVNC on `http://localhost:8006`), and shares
`packages\win7\dist` with the guest:

```powershell
.\scripts\run-win7-vm.ps1 -Iso D:\iso\win7-pro-x64.iso -Shared .\dist
```

- VM storage defaults to the Docker named volume `<name>-storage` (default `opencode-win7-storage`) so the
  sparse disk image stays sparse. Pass `-Storage D:\vm\win7` to use a host folder instead (not recommended on
  Docker Desktop: the 9p bind mount pre-allocates the whole disk image).
- On hosts without KVM (for example Docker Desktop / WSL2) the script passes `KVM=N DEBUG=Y` and QEMU runs in
  software emulation (TCG), which is slow but works.
- With WSL2 nested virtualization you can pass `-Kvm` to use hardware acceleration. WSL2 needs
  `nestedVirtualization=true` in `%USERPROFILE%\.wslconfig`, then `wsl --shutdown` and `wsl -d docker-desktop -e
  sh -lc "modprobe kvm_amd"` (or `kvm_intel`) so `/dev/kvm` exists before running the script.
- Inside the guest, open the desktop `Shared` icon (drive `Z:`), then run `opencode-win7.exe` or the launcher
  script from the shared folder. VNC / noVNC control the whole Windows desktop.

Verified on a **Windows 7 Ultimate SP1 x64 (6.1.7601)** VM created by the script (KVM, 1280x800, 3 GB RAM,
`deepseek-v4-flash`):

- Clicking the "探索工作区" card: the model calls `list_directory` and `read_file` on `C:\OpenCode\workspace` and
  streams a Markdown answer.
- Typing `Reply with exactly: WIN7_VM_OK` returns `WIN7_VM_OK` with the collapsible reasoning panel.
- Opening Settings (`Ctrl+,`) and clicking "测试连接" reports `连接成功：deepseek-v4-flash（服务端列出 8 个模型）`.

![Tools running in the Windows 7 VM](docs/screenshot-vm-win7-explore.png)
![Chat in the Windows 7 VM](docs/screenshot-vm-win7-chat.png)
![Settings and connection test in the Windows 7 VM](docs/screenshot-vm-win7-settings.png)

## Layout

| File | Responsibility |
| --- | --- |
| `main.go` | Flags (`-snapshot`, `-demo`, `-version`) and entry point. |
| `window.go` | Main window class, message loop, native `EDIT` composer subclass, painting to screen. |
| `settings.go` | Settings dialog (fields, Test connection, Save/Cancel). |
| `app.go` | App state, sessions, agent loop (streaming + tool-call steps), config application. |
| `chat.go` | Config load/save/import, OpenAI wire types, SSE streaming client, model listing, error mapping. |
| `tools.go` | Built-in tools (`list_directory`, `read_file`, `write_file`, `run_command`). |
| `events.go` | Mouse/keyboard/wheel/timer handling and hit testing. |
| `ui_layout.go` | Layout metrics, hit regions, message layout cache, tool summaries. |
| `ui_paint.go` | All GDI+ painting: sidebar, header, chat, Markdown blocks, code blocks, tool cards, composer. |
| `markdown.go` | Markdown block/inline parser, CJK-aware line wrapping, syntax highlighter. |
| `gfx.go`, `gp.c`, `gp.h` | GDI+ flat-API binding, colors, fonts, off-screen DIB. |
| `win32.go` | Syscall wrappers for user32/gdi32/kernel32. |
| `snapshot.go` | Off-screen PNG rendering. |
| `win7.rc`, `win7.manifest`, `icon.ico` | Icon, DPI-aware manifest and version resources. |
| `build.ps1`, `build.bat` | Reproducible builds (`dist\opencode-win7.exe`). |
| `scripts/package.ps1` | Builds the portable release zip (`dist\release\opencode-win7-<version>-x64.zip`). |
| `config.example.json` | Example `config.json` without secrets. |
| `README.zh.md` | Chinese quick start and build guide (shipped inside the release zip as `README.md`). |
| `scripts/run-win7-vm.ps1` | Windows 7 VM + VNC helper for acceptance testing. |

## Limitations

- 64-bit Windows 7 SP1 only; the UI strings are Simplified Chinese.
- It is a standalone chat/agent client (sessions, streaming, Markdown, four local tools), not a port of the
  full upstream TUI, plugin system or LSP stack.
- The binary supports one active generation at a time; switching sessions while generating is allowed, but a
  new prompt waits until the active run finishes.
