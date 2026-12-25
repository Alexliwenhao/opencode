# OpenCode for Windows 7（Windows 7 原生桌面版）

面向 **Windows 7 SP1 x64** 的原生桌面版 OpenCode，独立于上游的 Bun + Rust/Rune + WebGPU 技术栈：
使用 Go 1.20 编写，界面通过系统自带的 **GDI+** 直接绘制（Win32 窗口 + 自绘控件），无需 WebView2、.NET、Bun 或 Rust 运行时，双击即可运行。

`opencode-win7.exe` 仅依赖 Windows 7 自带的系统 DLL：

```
gdiplus.dll, KERNEL32.dll, msvcrt.dll
```

![对话界面](docs/screenshot-chat.png)
![欢迎页](docs/screenshot-welcome.png)

## 功能一览

- **原生可视化界面**：双缓冲 GDI+ 自绘窗口——深色会话侧边栏、聊天气泡、流式光标、悬停反馈、提示条、自绘滚动条、应用内「设置」对话框；带应用图标、DPI 感知清单和版本信息。
- **流式对话**：对接任意 OpenAI 兼容 `/chat/completions` 接口（SSE 流式，兼容 `reasoning_content` / `reasoning` 思考字段和普通 JSON 返回），支持随时停止、错误面板（401/403/404/429/网络错误均有友好中文提示）。
- **Markdown 渲染**：标题、段落、粗体/斜体、行内代码、无序/有序列表、引用、分隔线、带语言标签和语法高亮的代码块；推理模型的「思考过程」可折叠面板；中文按字断行。
- **内置 Agent 工具**（OpenAI function calling）：
  - `list_directory`、`read_file`：只读查看工作区；
  - `write_file`、`run_command`：默认弹出原生对话框请求授权，也可在配置中开启 `autoApproveTools`；
  - 所有路径都限制在配置的工作目录内。
- **会话管理**：保存到 `%APPDATA%\OpenCodeWin7\sessions.json`，支持新建、切换、删除、自动起标题、按时间排序。
- **设置窗口**（`Ctrl+,` 或右上角齿轮）：API 地址、API Key、模型名称、HTTP 代理（例如 Clash 的 `http://127.0.0.1:7890`）、工作目录、系统提示词，并带「测试连接」按钮（请求 `/models` 并探测当前模型）。
- **自动导入配置**：首次启动时会尝试读取本机已有的 OpenCode 配置（`%USERPROFILE%\.config\opencode\opencode.jsonc` / `opencode.json`）中的第一个 OpenAI 兼容 provider。
- **快捷键**：`Enter` 发送、`Shift+Enter` 换行、`Ctrl+N` 新建会话、`Ctrl+,` / `Ctrl+O` 打开设置、`Esc` 停止生成；鼠标滚轮滚动对话。
- **离屏预览**：`opencode-win7.exe -snapshot out.png [-demo]` 可在无显示器的情况下把真实界面渲染成 PNG（用于视觉回归测试）。

## 快速开始（在 Windows 7 上）

1. 把 `opencode-win7.exe` 复制到 Windows 7 SP1 x64 机器上，双击运行（免安装）。
2. 首次运行：若本机存在 OpenCode 配置会自动导入；否则点击 **设置**（或按 `Ctrl+,`），填写 API 地址 / API Key / 模型名称，点击 **测试连接** 确认，再点 **保存设置**。
3. 在底部输入框提问，按 `Enter` 发送。可以试试「列出当前工作区的文件并说明项目结构」来验证 `list_directory` 工具调用。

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

环境变量（便于自动化测试）：`OPENCODE_WIN7_HOME` 可覆盖数据目录；首次运行时还支持 `OPENCODE_WIN7_BASE_URL`、`OPENCODE_WIN7_API_KEY`、`OPENCODE_WIN7_MODEL`、`OPENCODE_WIN7_PROXY`。

注意事项：

- 使用 HTTPS 接口时依赖 Go 1.20 的 TLS 栈（Windows 7 上需系统时间正确、根证书未过期）；使用 HTTP 接口或 HTTP 代理可避开证书问题。
- 必须使用 **Go 1.20.x** 构建：Go 1.21 起官方不再支持 Windows 7，新版本编译的程序无法在 Win7 启动。

## 构建与打包

环境要求：

- 一台 Windows 构建机（或交叉工具链）；
- **Go 1.20.x**（推荐 1.20.14，这是最后一个支持 Windows 7 的 Go 版本）；
- **MinGW-w64** 的 `gcc` 与 `windres`（GDI+ 绘制层通过 cgo 编译）。请使用 x86_64 工具链。

```powershell
$env:GOROOT = "C:\Go"
$env:PATH   = "$env:GOROOT\bin;C:\mingw64\bin;$env:PATH"
.\build.ps1
```

`build.ps1` 会先用 `windres` 把 `win7.rc`（应用图标、清单、版本信息）编译为 `win7.syso`，再执行
`go build -trimpath -ldflags "-H=windowsgui -s -w"`，生成 `dist\opencode-win7.exe`（约 5.9 MB），并检查导入的 DLL 是否都在 Windows 7 自带范围内。`build.bat` 是等价的纯 cmd 脚本；也可以直接在本目录 `go build`（不带资源，图标回退为系统默认图标）。

生成便携发布包（zip 内含 exe、中文说明、示例配置和 SHA256 校验值）：

```powershell
.\scripts\package.ps1
# 输出: dist\release\opencode-win7-2.6.7-win7.1-x64.zip
```

也可以在仓库根目录运行 `bun run win7`（构建）/ `bun run win7:package`（构建并打包）/ `bun run win7:vm`（启动验证虚拟机）。

## 在 Windows 7 虚拟机中验证（Docker + VNC）

`scripts/run-win7-vm.ps1` 使用 [dockur/windows](https://github.com/dockur/windows) 从本地 Windows 7 SP1 x64 ISO 启动虚拟机，把 VNC 暴露在 `5900` 端口（同时提供 `http://localhost:8006` 的 noVNC 网页），并把 `packages\win7\dist` 作为共享目录挂载给虚拟机：

```powershell
.\scripts\run-win7-vm.ps1 -Iso D:\iso\win7-pro-x64.iso -Shared .\dist
```

- 虚拟机磁盘默认保存在 Docker 命名卷 `<容器名>-storage`（默认 `opencode-win7-storage`）中，稀疏磁盘不会占满宿主机；传入 `-Storage D:\vm\win7` 可改用普通目录（Docker Desktop 的 9p 绑定挂载会预分配整块磁盘，不推荐）。
- 没有 KVM 的主机（如 Docker Desktop / WSL2）会传入 `KVM=N DEBUG=Y`，QEMU 使用纯软件模拟（TCG），速度较慢但可用。
- WSL2 若已开启嵌套虚拟化（`%USERPROFILE%\.wslconfig` 中 `nestedVirtualization=true`，重启 WSL 后执行
  `wsl -d docker-desktop -e sh -lc "modprobe kvm_amd"` 或 `kvm_intel` 生成 `/dev/kvm`），可加 `-Kvm` 参数启用硬件加速。
- 进入 Windows 桌面后，双击桌面上的 `Shared` 图标（即 `Z:` 盘），运行 `opencode-win7.exe` 或共享目录里的启动脚本；VNC / noVNC 可直接操作整个 Windows 桌面。

已用上述脚本创建的一台 **Windows 7 Ultimate SP1 x64（6.1.7601）** 虚拟机实测通过（KVM 加速、1280×800、3 GB 内存，模型 `deepseek-v4-flash`）：

- 点击「探索工作区」卡片：模型自动调用 `list_directory`、`read_file` 读取 `C:\OpenCode\workspace` 下的文件并流式输出 Markdown 回答；
- 输入 `Reply with exactly: WIN7_VM_OK`：模型返回 `WIN7_VM_OK`，折叠的「思考过程」面板正常显示；
- 打开设置（`Ctrl+,`）点击「测试连接」：提示 `连接成功：deepseek-v4-flash（服务端列出 8 个模型）`。

![Win7 虚拟机中调用工具](docs/screenshot-vm-win7-explore.png)
![Win7 虚拟机中对话](docs/screenshot-vm-win7-chat.png)
![Win7 虚拟机中设置与测试连接](docs/screenshot-vm-win7-settings.png)

## 代码结构

| 文件 | 职责 |
| --- | --- |
| `main.go` | 命令行参数（`-snapshot`、`-demo`、`-version`）与入口。 |
| `window.go` | 主窗口类、消息循环、原生 `EDIT` 输入框子类化、绘制到屏幕。 |
| `settings.go` | 设置窗口（字段、测试连接、保存/取消）。 |
| `app.go` | 应用状态、会话、Agent 循环（流式 + 工具调用步骤）、应用配置。 |
| `chat.go` | 配置读写/导入、OpenAI 协议类型、SSE 流式客户端、模型列表、错误映射。 |
| `tools.go` | 内置工具（`list_directory`、`read_file`、`write_file`、`run_command`）。 |
| `events.go` | 鼠标/键盘/滚轮/定时器事件与命中测试。 |
| `ui_layout.go` | 布局尺寸、命中区域、消息布局缓存、工具摘要。 |
| `ui_paint.go` | 全部 GDI+ 绘制：侧边栏、标题栏、对话、Markdown 块、代码块、工具卡片、输入区。 |
| `markdown.go` | Markdown 块级/行内解析、CJK 断行、语法高亮。 |
| `gfx.go`、`gp.c`、`gp.h` | GDI+ flat API 绑定、颜色、字体、离屏 DIB。 |
| `win32.go` | user32 / gdi32 / kernel32 系统调用封装。 |
| `snapshot.go` | 离屏 PNG 渲染。 |
| `win7.rc`、`win7.manifest`、`icon.ico` | 图标、DPI 感知清单、版本信息资源。 |
| `build.ps1`、`build.bat`、`scripts/package.ps1` | 构建与打包脚本。 |
| `scripts/run-win7-vm.ps1` | Windows 7 虚拟机 + VNC 辅助脚本（用于验收）。 |

## 说明与限制

- 仅支持 64 位 Windows 7 SP1；界面文字为简体中文。
- 这是一个独立的桌面对话/Agent 客户端（会话、流式输出、Markdown、四个本地工具），并非上游完整 TUI、插件系统与 LSP 栈的移植。
- 同一时间只允许一个生成任务运行；生成过程中可以切换会话，但新提问需等待当前生成结束。
