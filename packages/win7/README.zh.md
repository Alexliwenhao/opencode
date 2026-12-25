# OpenCode for Windows 7（移植 OpenCode 原生桌面界面）

面向 **Windows 7 SP1 x64** 的原生桌面版 OpenCode。界面直接取自上游 OpenCode 原生桌面客户端
`packages/desktop`（Rune）的源码资源，在 Windows 7 上用 Go 1.20 + 系统自带 **GDI+** 原生实现：
无需 WebView2、.NET、Bun 或 Rust 运行时，双击即可运行。

`opencode-win7.exe` 仅依赖 Windows 7 自带的系统 DLL：

```
gdiplus.dll, KERNEL32.dll, msvcrt.dll
```

![对话界面（Rune 浅色主题）](docs/screenshot-rune-chat.png)
![欢迎页（Rune 风格）](docs/screenshot-rune-welcome.png)

## 与上游 `packages/desktop` 的关系

上游 `packages/desktop` 是一个 Rust（edition 2024，工具链固定 Rust 1.99.1）工作区，基于
`anomalyco/rune` 自绘引擎，使用 DX12 / Vulkan / WebGPU，且是 Bun/TypeScript `opencode` 服务端的客户端，
官方要求 Windows 10 1803+。在当前环境实测无法在 Windows 7 上直接编译运行：

- `rustc 1.96.0` 编译的 Hello World 在 Win7 虚拟机启动即报
  `api-ms-win-core-synch-l1-2-0.dll is missing`（Rust 1.78+ 最低要求 Win10）——见
  `docs/screenshot-vm-win7-rust-error.png`；
- 本机 rustup 没有 Win7 目标；上游依赖 `ucrtbase`、`d3d12.dll`/`dwmapi.dll` 的 Win10 API、
  raw-dylib 导入与 AF_UNIX；服务端 `opencode` 需要 Bun（Win10+）。

因此本目录是 **Win7 原生移植层**：凡是界面能直接复用的上游源码资源，全部通过脚本从
`packages/desktop` 读取/复制后编译进 exe，而不是另画一套仿制品：

| 上游源码资源（`packages/desktop/`） | Win7 客户端中的用途 |
| --- | --- |
| `apps/desktop/assets/theme.json`、`themes.json`（默认主题 `oc-2`） | `scripts/gen_from_desktop.py` 解析调色板与 107 个浅色/深色语义色 token，生成 `desktop_theme_gen.go`；所有颜色按语义 token 取名（`background-bg-base`、`text-strong`、`surface-raised-stronger-non-alpha`、`syntax-*`、`state-fg-*` 等） |
| `apps/desktop/assets/fonts/InterVariable.ttf` | `go:embed` 内嵌，运行时解出并通过 GDI+ 私有字体集合注册，界面全部使用 Inter |
| `apps/desktop/assets/fonts/CommitMono-400/700-Regular.otf` | 内嵌并注册为等宽字体（代码块、行内代码、工具参数/输出）；上游 OpenMono.ttf 被 Win7 GDI+ 拒绝加载，故用同目录的 CommitMono |
| `apps/desktop/assets/icon-prod/icon.png`、`icon.ico` | 欢迎页应用图标（GDI+ 图片绘制）与 exe/窗口图标（windres 编译进资源） |
| `crates/opencode-i18n/locales/rune/zh.json` | 616 条简体中文文案生成到 `desktopStrings` 表 |

生成命令（在 `packages/win7` 目录）：`python scripts/gen_from_desktop.py`

## 功能一览

- **Rune 桌面布局**：46px 顶部标签栏（会话菜单 / 工作区 / 快速打开图标、带首字母徽标的会话标签、
  悬停显示关闭按钮、生成中黄点、`+` 新建、状态指示、设置齿轮）；浅灰画布上的一张白色圆角会话卡片；
  右上角模型胶囊（`deepseek-v4-flash`）。支持窗口最大化/缩放、DPI 感知。
- **原生窗口控件 + 自绘界面**：双缓冲 GDI+ 绘制、悬停反馈、提示条（toast）、自绘滚动条、右键/滚轮、
  原生 SET 光标；带应用图标、清单和版本信息资源。
- **弹出面板**：左上 `≡`/搜索图标打开「会话」浮层（全部会话 + 新建对话）；`2×2` 图标打开「工作区」浮层
  （工作区路径、模型、当前会话消息数、四个内置工具、工作区真实文件列表）。点击外部或 `Esc` 关闭。
- **欢迎页**：真实 OpenCode 图标、标题、三个建议卡片（点击即发送对应提示词）、当前模型/工作区胶囊、快捷键提示。
- **对话与流式输出**：对接任意 OpenAI 兼容 `/chat/completions` 接口（SSE 流式，兼容 `reasoning_content` /
  `reasoning` 思考字段和普通 JSON 返回）；生成中标签/顶部状态/停止按钮实时反馈；可随时停止；错误提示面板。
- **Markdown 渲染**：标题、段落、粗体/斜体、行内代码、无序/有序列表、引用、分隔线、带语言标签与语法高亮的
  浅色代码块（语法色取自 `syntax-*` token），代码块右上角「复制」按钮可复制代码（toast 提示「已复制代码」）；
  推理模型的「思考过程」可折叠（折叠/展开、字数统计）；中文按字断行。
- **内置 Agent 工具**（OpenAI function calling）：`list_directory`、`read_file`、`write_file`、`run_command`。
  工具卡片显示图标、参数摘要、完成/失败/运行中状态与等宽字体输出预览；写文件/执行命令默认弹出原生授权框
  （`autoApproveTools: true` 可免确认）；所有路径限制在配置的工作目录内。
- **会话管理**：保存到 `%APPDATA%\OpenCodeWin7\sessions.json`，支持新建、切换、删除、自动起标题、按时间排序；
  标签栏按最近使用排列并始终显示当前会话。
- **设置窗口**（`Ctrl+,`、`Ctrl+O` 或右上角齿轮 / 模型胶囊）：浅色设置面板，包含 API 地址、API Key、模型名称、
  HTTP 代理、工作目录、系统提示词，以及「测试连接」（请求 `/models` 并探测当前模型）、「取消」「保存设置」。
- **自动导入配置**：首次启动时尝试读取本机已有的 OpenCode 配置（`%USERPROFILE%\.config\opencode\opencode.jsonc` /
  `opencode.json`）中的第一个 OpenAI 兼容 provider。
- **快捷键**：`Enter` 发送、`Shift+Enter` 换行、`Ctrl+N` 新建会话、`Ctrl+,` / `Ctrl+O` 打开设置、`Esc` 关闭面板/停止生成；
  鼠标滚轮与滚动条拖动滚动对话。
- **离屏预览**：`opencode-win7.exe -snapshot out.png [-demo] [-snapshot-view welcome|sessions|workspace|reasoning|streaming]`
  可在无显示器的情况下把真实界面渲染成 PNG（用于视觉回归测试与截图）。

## 快速开始（在 Windows 7 上）

1. 把 `opencode-win7.exe` 复制到 Windows 7 SP1 x64 机器上，双击运行（免安装）。
2. 首次运行：若本机存在 OpenCode 配置会自动导入；否则点击右上角齿轮（或按 `Ctrl+,`），填写 API 地址 / API Key /
   模型名称，点击 **测试连接** 确认，再点 **保存设置**。
3. 在底部输入框提问，按 `Enter` 发送。也可以直接点击欢迎页的「探索工作区」卡片验证工具调用。

配置保存在 `%APPDATA%\OpenCodeWin7\config.json`，格式见 `config.example.json`：

| 字段 | 说明 |
| --- | --- |
| `baseUrl` | OpenAI 兼容接口地址，通常以 `/v1` 结尾 |
| `apiKey` | 接口密钥（免鉴权的本地服务可留空） |
| `model` | 模型名称，例如 `deepseek-v4-flash` |
| `proxy` | 可选的 HTTP 代理；留空则读取 `HTTP_PROXY` / `HTTPS_PROXY` 环境变量 |
| `workspace` | 工具可读写的工作目录 |
| `systemPrompt` | 系统提示词 |
| `temperature` / `maxTokens` | 采样参数（`maxTokens` 为 0 表示不传） |
| `autoApproveTools` | 为 `true` 时 `write_file` / `run_command` 不再弹窗确认 |

运行时会在 `%LOCALAPPDATA%\OpenCodeWin7\desktop-assets\` 解出内嵌的 Inter/CommitMono 字体与图标供 GDI+ 加载。
环境变量（便于自动化测试）：`OPENCODE_WIN7_HOME` 可覆盖数据目录；首次运行还支持 `OPENCODE_WIN7_BASE_URL`、
`OPENCODE_WIN7_API_KEY`、`OPENCODE_WIN7_MODEL`、`OPENCODE_WIN7_PROXY`。

注意事项：

- 使用 HTTPS 接口时依赖 Go 1.20 的 TLS 栈（Windows 7 上需系统时间正确、根证书未过期）；使用 HTTP 接口或 HTTP 代理可避开证书问题。
- 必须使用 **Go 1.20.x** 构建：Go 1.21 起官方不再支持 Windows 7，新版本编译的程序无法在 Win7 启动。

## 构建与打包

环境要求：Windows 构建机；**Go 1.20.x**（推荐 1.20.14）；**MinGW-w64** 的 `gcc` 与 `windres`。

```powershell
$env:GOROOT = "C:\tools\go"
$env:PATH   = "$env:GOROOT\bin;D:\MinGW\mingw64\bin;$env:PATH"
.\scripts\package.ps1 -GoExe "$env:GOROOT\bin\go.exe" -Gcc "D:\MinGW\mingw64\bin\gcc.exe" -Windres "D:\MinGW\mingw64\bin\windres.exe"
```

`build.ps1` 先用 `windres` 把 `win7.rc`（应用图标、清单、版本信息）编译为 `win7.syso`，再执行
`go build -trimpath -ldflags "-H=windowsgui -s -w"` 生成 `dist\opencode-win7.exe`（约 7.6 MB），并检查导入的 DLL
是否都在 Windows 7 自带范围内。`scripts/package.ps1` 再组装便携 zip（exe、中文说明、示例配置、截图、SHA256SUMS）。

## 在 Windows 7 虚拟机中验证（Docker + VNC）

`scripts/run-win7-vm.ps1` 使用 [dockur/windows](https://github.com/dockur/windows) 从本地 Windows 7 SP1 x64 ISO
启动虚拟机，VNC 暴露在 `5900` 端口（noVNC：`http://localhost:8006`），并把共享目录挂载为虚拟机的 `Z:` 盘。

已在一台 **Windows 7 Ultimate SP1 x64（6.1.7601）** 虚拟机（KVM、1280×800）中实测通过（模型 `deepseek-v4-flash`，
接口 `http://192.168.31.3:8080/v1`）：

- 启动后自动载入上次会话：顶部标签栏、圆角会话卡片、Inter 中文/英文混排与 CommitMono 代码字体渲染正常；
- 点击 `+` 进入欢迎页（真实 OpenCode 图标、建议卡片），点击「探索工作区」：模型调用 `list_directory` 与多次
  `read_file`，流式过程中标签出现黄点、顶部显示「生成中…」、工具卡片显示「完成」、底部显示停止按钮，
  最终输出带代码块与列表的完整回答；
- 点击 `≡` 打开会话浮层、点击 `2×2` 打开工作区浮层（列出 `src`、`hello.go`、`notes.txt`、`README.md`）；
- 在输入框键入 `Reply with exactly: WIN7_EDIT_OK` 回车，得到回复 `WIN7_EDIT_OK`（输入框占位文案与输入文本不再重叠）；
- 悬停会话标签出现 `×`，点击可关闭该会话；点击其他标签可切换会话；
- 点击代码块右上角复制按钮，弹出提示「已复制代码」；
- 点击齿轮打开设置（浅色面板），「测试连接」提示
  `连接成功: deepseek-v4-flash（服务端列出 8 个模型）`，点击「保存设置」后返回会话界面。

![Win7 虚拟机：欢迎页](docs/screenshot-vm-win7-rune-welcome.png)
![Win7 虚拟机：流式输出与工具卡片](docs/screenshot-vm-win7-rune-streaming.png)
![Win7 虚拟机：完整回答](docs/screenshot-vm-win7-rune-chat.png)
![Win7 虚拟机：会话浮层](docs/screenshot-vm-win7-rune-sessions.png)
![Win7 虚拟机：工作区浮层](docs/screenshot-vm-win7-rune-workspace.png)
![Win7 虚拟机：复制代码提示](docs/screenshot-vm-win7-rune-copy-toast.png)
![Rune 风格设置状态（离屏快照）：思考过程展开](docs/screenshot-rune-reasoning.png)

## 代码结构

| 文件 | 职责 |
| --- | --- |
| `main.go` | 命令行参数（`-snapshot`、`-snapshot-view`、`-demo`、`-version`）与入口。 |
| `window.go` | 主窗口类、消息循环、原生 `EDIT` 输入框子类化（占位自绘、回车发送、快捷键）、绘制到屏幕。 |
| `settings.go` | 浅色设置窗口（字段、测试连接、保存/取消）。 |
| `app.go` | 应用状态、会话、Agent 循环（流式 + 工具调用步骤）、应用配置。 |
| `chat.go` | 配置读写/导入、OpenAI 协议类型、SSE 流式客户端、模型列表、错误映射。 |
| `tools.go` | 内置工具（`list_directory`、`read_file`、`write_file`、`run_command`）。 |
| `events.go` | 鼠标/键盘/滚轮/定时器事件、面板开关、命中测试、toast。 |
| `ui_layout.go` | Rune 布局几何（标签栏/卡片/Composer/面板）、命中区域、消息布局缓存、工具摘要。 |
| `ui_paint.go` | 全部 GDI+ 绘制：标签栏、会话卡片、对话、Markdown 块、代码块（复制按钮）、工具卡片、欢迎页、Composer、toast、会话/工作区浮层。 |
| `markdown.go` | Markdown 块级/行内解析、CJK 断行、语法高亮（syntax token）、Inter/CommitMono 字体规格。 |
| `gfx.go`、`gp.c`、`gp.h` | GDI+ flat API 绑定（私有字体注册、PNG 绘制）、主题颜色变量、离屏 DIB。 |
| `desktop_theme_gen.go` | **自动生成**：上游 `theme.json`/`themes.json`（oc-2）解析出的 107 个浅色/深色 token、147 个调色板色、616 条 zh.json 文案。 |
| `desktop_assets.go` | `go:embed` 内嵌上游字体与图标，解出到 `%LOCALAPPDATA%\OpenCodeWin7\desktop-assets`。 |
| `scripts/gen_from_desktop.py` | 从 `packages/desktop` 生成主题/文案并复制字体与图标。 |
| `win32.go` | user32 / gdi32 / kernel32 系统调用封装（含剪贴板）。 |
| `snapshot.go` | 离屏 PNG 渲染与演示状态。 |
| `win7.rc`、`win7.manifest`、`icon.ico` | 图标（上游 icon-prod/icon.ico）、DPI 感知清单、版本信息资源。 |
| `build.ps1`、`build.bat`、`scripts/package.ps1` | 构建与打包脚本。 |
| `scripts/run-win7-vm.ps1` | Windows 7 虚拟机 + VNC 辅助脚本（用于验收）。 |

## 说明与限制

- 仅支持 64 位 Windows 7 SP1；界面文字为简体中文。
- 上游 `packages/desktop` 的 Rust/Rune 源码本身无法在 Win7 上编译运行（见上文证据），本客户端是使用其
  主题、字体、图标、中文文案与界面结构的 **Win7 原生移植层**，Go 源码实现界面与交互。
- 当前覆盖了原生桌面的核心界面与功能（会话标签、面板、对话/流式/推理/代码/工具卡片、Composer、设置、复制等），
  但尚未实现上游完整桌面端的全部能力（多窗格分屏、内置浏览器、终端面板、插件/技能市场、LSP、自动化任务、
  多主题切换、深色模式切换等）；`desktopStrings` 中已包含对应中文文案，可在后续版本按需接入。
- 同一时间只允许一个生成任务运行；生成过程中可以切换会话，但新提问需等待当前生成结束。
