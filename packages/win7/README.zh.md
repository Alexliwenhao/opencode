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

- `rustc 1.96.0`（msvc 目标）编译的 Hello World 在 Win7 虚拟机启动即报
  `api-ms-win-core-synch-l1-2-0.dll is missing`（Rust 1.78+ 最低要求 Win10）——见
  `docs/screenshot-vm-win7-rust-error.png`；
- 同一 Hello World 改用 `x86_64-pc-windows-gnu` 目标（rustc 1.96.0）编译后在 Win7 报
  `The procedure entry point GetSystemTimePreciseAsFileTime could not be located in the dynamic link library KERNEL32.dll`
  ——见 `docs/screenshot-vm-win7-rust-gnu-error.png`；改用老工具链 `rustc 1.70.0`（msvc）则因缺少
  `VCRUNTIME140.dll` 无法启动（`docs/screenshot-vm-win7-rust170-error.png`），而 `packages/desktop`
  使用 edition 2024（需要 Rust ≥ 1.85），老工具链无法编译它；
- 本机 rustup 没有 Win7 目标；上游依赖 `ucrtbase`、`d3d12.dll`/`dwmapi.dll` 的 Win10 API、
  raw-dylib 导入与 AF_UNIX；服务端 `opencode` 需要 Bun（Win10+）。

因此本目录是 **Win7 原生移植层**：凡是界面能直接复用的上游源码资源，全部通过脚本从
`packages/desktop` 读取/复制后编译进 exe，而不是另画一套仿制品：

| 上游源码资源（`packages/desktop/`） | Win7 客户端中的用途 |
| --- | --- |
| `apps/desktop/assets/theme.json`、`themes.json`（内置 **47 套主题**，默认 `oc-2`） | `scripts/gen_from_desktop.py` 解析调色板、基础语义色（82×2）与全部 47 套主题的浅色/深色覆盖层（含 `oc-2` 107×2 token），生成 `desktop_theme_gen.go`；运行时按上游叠加规则（`theme.json` 基础 token + 主题覆盖层）切换主题与深浅色，所有颜色按语义 token 取名（`background-bg-base`、`text-strong`、`surface-raised-stronger-non-alpha`、`syntax-*`、`state-fg-*`、`border-*` 等） |
| `apps/desktop/assets/fonts/InterVariable.ttf` | `go:embed` 原样内嵌，运行时解出并通过 GDI+ 私有字体集合注册，界面全部使用 Inter（Win7 GDI+ 可直接加载该 TrueType 可变字体，含粗体样式） |
| `apps/desktop/assets/fonts/CommitMono-400/700-Regular.otf` | 代码块、终端、源码查看器等处的等宽字体。上游 OpenMono.ttf 被 Win7 GDI+ 拒绝加载，故用同目录的 CommitMono；又因 Win7 GDI+ 6.1 无法把 CFF 轮廓的 `.otf` 加入私有字体集（`AddFontFile` 报错，会静默回退到比例字体 Tahoma），由 `scripts/make_win7_ttf_fonts.py`（fontTools + cu2qu）把上游 OTF 的曲线转成 TrueType `glyf` 轮廓生成 `CommitMono-*.ttf` 后内嵌（字形与度量不变，已随仓库提交，构建不依赖 Python） |
| `apps/desktop/assets/icon-prod/icon.png`、`icon.ico` | 欢迎页应用图标（GDI+ 图片绘制）与 exe/窗口图标（windres 编译进资源） |
| `crates/opencode-i18n/locales/rune/zh.json` | 616 条简体中文文案生成到 `desktopStrings` 表 |

生成命令（在 `packages/win7` 目录）：`python scripts/gen_from_desktop.py`

## 功能一览

- **Rune 桌面布局**：46px 顶部标签栏（会话菜单 / 工作区 / 快速打开图标、带首字母徽标的会话标签、
  悬停显示关闭按钮、生成中黄点、`+` 新建、状态指示、设置齿轮）；浅灰画布上的一张白色圆角会话卡片；
  右上角模型胶囊（`deepseek-v4-flash`）。支持窗口最大化/缩放、DPI 感知。
- **原生窗口控件 + 自绘界面**：双缓冲 GDI+ 绘制、悬停反馈、提示条（toast）、自绘滚动条、右键/滚轮、
  原生 SET 光标；带应用图标、清单和版本信息资源。
- **会话级工作区（对齐上游项目/工作区模型）**：每个会话拥有独立的 `workspace` 项目目录，不同会话可以属于不同工作区；
  旧会话在加载时自动固定到原默认工作区，`recentWorkspaces` 记录最近工作区（上限 6 个）。
  - **工作区浮层**（会话卡片头部的工作区胶囊，或 `2×2` 图标）：显示当前会话工作区路径；「切换工作区…」调用 Win7 原生
    文件夹选择框（`SHBrowseForFolderW`，BIF_EDITBOX 可直接输入路径）；「新建会话」在当前工作区新建；「最近工作区」列出
    最近项目（当前工作区带「当前」标签，点击其他项目即可切换）。有历史消息的会话切换工作区时会按上游语义在目标工作区新建
    （或复用已有的空白草稿）会话，空白草稿则直接迁移到目标工作区；切换后 toast 提示「已切换工作区：<名称>」或
    「已在工作区 <名称> 新建会话」，并记住最近工作区。
  - **会话浮层**：按工作区分组展示全部会话（含空白草稿），组头显示文件夹图标、工作区名称、完整路径与会话数；标题栏显示
    「N 个 · M 个工作区」。
  - **会话卡片头部**：模型胶囊左侧新增当前会话工作区胶囊（文件夹图标 + 工作区名，点击打开工作区浮层）；欢迎页胶囊同步显示
    当前会话工作区。
  - **工作区隔离**：Agent 工具（`list_directory`/`read_file`/`write_file`/`run_command`/`load_skill`）与系统提示词中的
    Workspace 均取发起该轮运行的会话的工作区；文件面板（文件树、打开的文件标签、查看器根路径）、终端（`pwd`/`cd`/命令
    执行目录与标题栏 cwd）、扩展扫描（技能/插件/LSP）、浏览器「回到工作区」与相对路径解析全部跟随当前会话工作区；
    切换会话或工作区时自动重置文件标签/树缓存、终端目录、扩展缓存，浏览器位于旧工作区目录页时跳转到新工作区首页。
  - **草稿清理**：加载时清理历史遗留的空白「新对话」会话（仅保留当前激活的草稿），新建对话/切换工作区时复用同工作区的空白
    草稿，避免空白会话堆积。
- **弹出面板**：左上 `≡`/搜索图标打开「会话」浮层（按工作区分组 + 新建对话）；`2×2` 图标打开「工作区」浮层
  （当前工作区路径、切换工作区/新建会话按钮、最近工作区、模型、当前会话消息数、五个内置工具、可点击的工作区真实文件列表：
  点击文件直接在文件面板打开、点击目录打开文件树并展开该目录；底部「浏览工作区文件」按钮切到文件面板的「工作区文件」树标签）。
  点击外部或 `Esc` 关闭。
- **欢迎页**：真实 OpenCode 图标、标题、三个建议卡片（点击即发送对应提示词）、当前模型/工作区胶囊、快捷键提示。
- **对话与流式输出**：对接任意 OpenAI 兼容 `/chat/completions` 接口（SSE 流式，兼容 `reasoning_content` /
  `reasoning` 思考字段和普通 JSON 返回）；生成中标签/顶部状态/停止按钮实时反馈；可随时停止；错误提示面板。
- **Markdown 渲染**：标题、段落、粗体/斜体、行内代码、无序/有序列表、引用、分隔线、带语言标签与语法高亮的
  浅色代码块（语法色取自 `syntax-*` token），代码块右上角「复制」按钮可复制代码（toast 提示「已复制代码」）；
  推理模型的「思考过程」可折叠（折叠/展开、字数统计）；中文按字断行。
- **内置 Agent 工具**（OpenAI function calling）：`list_directory`、`read_file`、`write_file`、`run_command`、
  `load_skill`（读取技能 `SKILL.md` 全文，工具卡片显示「加载技能」）。工具卡片显示图标、参数摘要、完成/失败/运行中状态与
  等宽字体输出预览；写文件/执行命令默认弹出原生授权框（`autoApproveTools: true` 可免确认）；所有路径限制在配置的工作目录内。
- **会话管理**：保存到 `%APPDATA%\OpenCodeWin7\sessions.json`（会话含 `workspace`，存储含 `recentWorkspaces`），支持新建、
  切换、删除、自动起标题、按时间排序；标签栏按最近使用排列并始终显示当前会话；`+`/`新建对话` 在当前会话工作区打开
  （或复用）空白草稿；删除当前会话后的新草稿沿用被删会话的工作区。
- **设置窗口**（`Ctrl+,`、`Ctrl+O` 或右上角齿轮 / 模型胶囊）：设置面板，包含 API 地址、API Key、模型名称、
  HTTP 代理、工作目录、系统提示词，以及「测试连接」（请求 `/models` 并探测当前模型）、「取消」「保存设置」。
- **主题切换与深色模式**：设置窗口底部「外观」一栏可循环切换上游 `themes.json` 的全部 47 套主题（OpenCode `oc-2`、
  Alabaster、Catppuccin、Dracula、Tokyo Night、GitHub、Gruvbox 等）并开关深色模式，点击即时预览，保存后写入
  `config.json` 的 `theme` / `darkMode` 字段并在重启后保持；原生输入框（Composer、设置字段）同步切换底色与文字色。
- **分屏 + 多标签内置终端面板**：顶部标签栏 `>_` 图标或 `Ctrl+`` `（反引号）打开右侧可调宽度的分屏终端面板，
  标题栏内含终端标签条：「终端 1」「终端 2」…，点击标签切换，标签上 `×` 关闭该标签（关闭最后一个标签时收起面板），
  `+` 新建终端标签；每个标签拥有独立的转录、命令历史（`↑/↓`）、工作目录与运行中状态，标签标题宽度预留关闭按钮位置、
  悬停不会截断。点击面板内或底部输入框后可直接输入 `cmd.exe` 命令（`Enter` 执行、`↑/↓` 历史命令、`Esc` 回到对话输入框），
  输出以 CommitMono 等宽字体实时显示在转录区（带退出码与耗时、自动跟随滚动、滚轮滚动、细滚动条）；内置
  `cd` / `pwd` / `cls` / `exit` 处理（`exit` 关闭当前标签，最后一个标签则收起面板）；中间分隔条可鼠标拖动调整
  会话卡片与终端面板的宽度（最小 320px，会话卡片最小 520px）；终端面板随主题切换浅色/深色配色。
- **自动化（计划任务）**：顶部标签栏时钟图标打开「自动化」浮层：列出每个自动化的启用圆点、名称、开关、计划与下次运行时间、
  上次运行时间与运行次数，以及 `运行` / `编辑` / `删除` 按钮；底部「新建自动化」打开原生模态编辑对话框（580×548），
  可填名称、间隔分钟数（如每 60 分钟）或每日时间 `HH:MM`（本地时间）、提示词，实时预览「下次运行」时间，带必填与格式校验
  提示（`请输入名称`、`提示词不能为空`、`时间格式无效，请输入 HH:MM（例如 09:30）` 等）；编辑已有自动化时对话框可
  `删除自动化`。到点后每秒检查的调度器自动切换到（或新建）会话「自动化 · <名称>」并通过正常 Agent 循环发送提示词；
  若到点时正在生成回复则自动顺延 1 分钟；`运行` 可手动立即触发（生成中会 toast 提示）。自动化保存在
  `%APPDATA%\OpenCodeWin7\automations.json`，重启后保留启用状态与运行统计。
- **扩展面板（技能 / 插件 / LSP）**：顶部标签栏插头图标打开「扩展」浮层，右上角 `刷新` 重新扫描：
  - **技能**：扫描工作区与用户主目录的 `.opencode\skills`、`.claude\skills`、`.agents\skills`
    （支持 `<名称>\SKILL.md` 或目录下的 `*.md`），读取 YAML frontmatter 的 `name` / `description`，显示作用域标签
    （工作区/全局）；点击技能行会把「请使用 <名称> 技能：」填入输入框（光标位于末尾）并 toast 提示；
  - **插件**：列出工作区/全局 `opencode.json(c)` 中 `"plugin"` 数组的条目以及 `.opencode\plugin` 下的
    `.js`/`.ts`/`.mjs`/`.cjs` 文件（JS 插件需要 Bun 运行时，本移植版仅列出不执行）；
  - **LSP 语言服务器**：按工作区源码文件扩展名（Go / TypeScript / JavaScript / Python / Rust / C / C++ / Java / Lua）
    列出相关语言服务器（`gopls`、`typescript-language-server`/`vtsls`、`pyright-langserver`/`pylsp`、`rust-analyzer`、
    `clangd`、`jdtls`、`lua-language-server`），统计文件数量并在 `PATH` 中检测是否已安装（绿点「已安装」/ 黄点「未安装」）；
  - 每个分区最多显示 6 个技能 / 2 个插件 / 4 种语言，超出部分以「… 还有 N 个」提示。
- **技能加载工具 `load_skill`**：模型在对话中引用技能名称时会调用 `load_skill` 工具读取对应 `SKILL.md` 全文并按其步骤
  使用 `list_directory` / `read_file` / `run_command` 等工具完成任务；未找到时返回可用技能列表。
- **分屏 + 内置浏览器 / 预览面板**：顶部标签栏地球图标打开右侧「浏览器」分屏面板（与终端面板互斥共用右侧窗格），
  托管 Windows 7 自带的 IE/MSHTML WebBrowser 控件（`atl.dll` 的 `AtlAxWin` + `Shell.Explorer.2`、`IWebBrowser2`），
  无需 Chromium/WebView2；工具栏提供后退、前进、刷新、回到工作区按钮，原生 `EDIT` 地址栏支持
  `http://`/`https://` 网址、`file://` 本地文件、Windows 绝对路径或工作区相对路径（如 `preview.html`），按 Enter 打开，
  空地址栏显示占位提示；打开时默认显示工作区目录列表，页面内点击链接跳转后地址栏自动同步（轮询 `get_LocationURL` /
  `get_Busy`，加载中标题栏显示黄点「加载中…」）；首次打开时按本机 IE 版本写入 `HKCU\...\FeatureControl\FEATURE_BROWSER_EMULATION`
  以启用最新文档模式（如 IE8 标准模式）；标题栏 `×` 或再次点击地球图标关闭，分隔条可拖动调宽（≥320px），
  浏览器外围界面随浅色/深色主题切换。支持关闭后保留浏览历史。
- **分屏 + 工作区文件面板（文件树与文件查看器）**：顶部标签栏文档图标或 `Ctrl+P` 打开右侧「文件」分屏面板
  （与终端、浏览器互斥共用右侧窗格，分隔条可拖动调宽，随浅色/深色主题切换）：
  - **标题栏标签条**：固定的「工作区文件」树标签 + 每个已打开文件一个标签（显示文件名、`×` 关闭该标签、悬停高亮，
    关闭最后一个文件标签回到树标签）；标题栏右侧 `×` 关闭整个面板；
  - **工作区文件树**：顶部显示工作区根路径，目录优先、不区分大小写排序，跳过 `node_modules` 与 `.git`；点击目录展开/折叠
    （子项缩进，扁平化行数上限 600），点击文件在面板中打开；支持滚轮滚动与细滚动条；
  - **文件查看器工具栏**：左侧语言标签（`go`/`html`/`markdown`/`json`/`png`…，按扩展名推断）+ 文件大小与行数
    （如 `165 B · 7 行`；图片显示尺寸如 `186 KB · 512×512`）；右侧按钮从右到左为 `复制路径`（图标，复制工作区相对路径，
    toast「已复制路径」，对应上游 `plugin.file.open.copyPath`）、`复制`（复制文件全文到剪贴板，toast「已复制文件内容」）、
    `换行`（源码视图软换行开关，Markdown/CSV 在渲染或表格视图下不显示）、`查找`（放大镜图标，开关「在文件中查找」）、
    `源码`/`预览`（Markdown 与 CSV/TSV：在渲染预览或表格视图与原始源码间切换）、`在浏览器中打开`（仅 `.html`/`.htm` 文件，
    位于工具栏最左侧，见下文「在浏览器中打开」）；
  - **Markdown 渲染预览**：`.md`/`.markdown`/`.mdx` 默认以渲染模式打开，复用对话的 Markdown 块级渲染器
    （标题、段落、列表、引用、带语法高亮和复制按钮的围栏代码块），可见区域内的代码块可点击复制；`源码` 切到带行号的原始文本；
  - **CSV/TSV 表格视图**（对齐上游 `table_view.rs` / `delimited.rs`）：`.csv`（逗号）与 `.tsv`（制表符）文件在整份读取解析成功时
    默认以解码后的表格打开：引号字段（`""` 表示字面引号，字段内可含分隔符与换行）、空行省略（仅含分隔符的空字段行保留）、
    首个保留行为粗体表头，28px 行高 + 细分隔线网格；列宽按上游 `48 + 7.5 × 字符数` 像素计算（取该列各单元格**原始各行**最长者，
    上限 40 字符、最小 1）；工具栏左侧显示 `csv`/`tsv` 标签与 `大小 · N 行 · M 列`（N 为数据行数、M 为列数）；
    悬停任意单元格时右侧出现 24×24 复制按钮，点击复制该单元格完整解码值（保留带引号的逗号、字面引号与内嵌换行），
    toast「已复制单元格」（失败「无法复制此单元格」）；超过 1000 行（含表头）时只保留前 999 个数据行并在末尾显示
    「显示前 999 行，共 M 行。」提示行；列数超过 128 列或读取被截断时回退到源码视图；列超出面板宽度时底部出现横向滚动条
    （可拖动滑块、点击轨道翻页，或 `Shift+滚轮` 横向滚动），滚轮纵向滚动全部行；`源码` 切到原始 CSV 文本（带行号、语法高亮），
    `预览` 切回表格；表格视图下查找栏保持打开并直接高亮解码后单元格内的匹配（查找栏开启时切换 `源码`/`预览`，匹配在源码行与
    表格单元格之间切换）；
  - **源码视图**：CommitMono 等宽字体 + 行号栏 + 通用语法高亮（注释、字符串、数字、关键字），制表符按 4 空格显示，
    开启「换行」时按单元格宽度（宽字符占 2 格）软换行、续行不重复行号；关闭换行后按行横向裁切；
  - **在文件中查找**（上游 FindBar 样式，240×28 浮动在查看器右上角）：工具栏放大镜或 `Ctrl+F` 打开/关闭（在 Markdown
    渲染预览下打开查找会自动切到源码视图以便高亮；CSV/TSV 表格视图下保持在表格视图，匹配项直接高亮在解码后的单元格内，对齐上游
    `table_view.rs` 的单元格 marks）；输入即实时、不区分大小写地查找当前文件，匹配项在源码网格或表格单元格上高亮
    （全部匹配为淡琥珀色，当前匹配为更深的填充 + 描边；源码视图跨换行续行时按单元格映射，表格视图按比例字体精确测量前缀宽度定位），
    源码视图自动把当前匹配行滚动到视图中央，表格视图自动纵向居中目标行并在活动匹配单元格不可见时横向滚动到该单元格；
    查找栏下的表格单元格不注册复制命中区（避免点击查找栏透传到被遮挡的复制按钮）；
    计数显示 `当前/总数`（如 `2/11`，无匹配时 `0/0` 且上/下箭头禁用，输入为空时不显示计数）；`Enter` / 下箭头下一个，
    `Shift+Enter` / 上箭头 / `Shift+F3` 上一个，`F3` 下一个，`Esc` 或 `×` 关闭查找栏并把焦点交回对话输入框；
    查找框支持 `Ctrl+A` 全选；每个文件标签各自保留查询与打开状态（表格视图的匹配与源码视图的匹配分别缓存，切换视图时自动切换）；
  - **图片预览**：`.png` / `.jpg` / `.jpeg` / `.gif` / `.bmp` / `.tif` / `.tiff` / `.ico` 通过 GDI+ 内置解码器显示
    （`gp_image_open` 解码并缓存句柄、`gp_image_paint` 高质量双三次缩放绘制），在面板内按比例缩放适配、居中显示并加细描边；
    工具栏语言标签为 `png`/`jpg` 等并显示像素尺寸；损坏或不受支持的图片显示「无法预览此图片」；动图/多页 TIFF 仅显示首帧；
  - **在浏览器中打开（HTML）**（对齐上游 `viewer.rs` 的 `files-open-browser-btn` / `plugin.file.view.openInBrowser`，
    `opens_as_page` 仅对 `.html`/`.htm` 开放）：打开 HTML 文件时查看器工具栏最左侧新增「在浏览器中打开」按钮；
    点击后切换到右侧浏览器面板（与文件分屏互斥）并以 `file:///` URL 加载该文件（`openFileInBrowser`，路径经
    `escapeFileURL` 编码、变量域仍限制在工作区内），页面样式与内联脚本由嵌入式 IE 引擎执行，会话卡片底部 toast
    「已在浏览器中打开：<文件名>」；文件标签保留在文件面板中，再次点击顶栏文件图标即可切回；
  - **文件监听自动刷新**（对齐上游 `features/files/src/watch.rs`：`filesystem.changed` → `reload()` 保留视图/滚动）：
    文件面板打开期间每秒轮询已打开文件标签的 mtime 与大小（`watchFiles`），磁盘内容被外部编辑器或 Agent 的
    `write_file` 工具修改后自动重新加载：保留当前视图模式（Markdown 渲染/CSV 表格/源码）、滚动位置与查找栏查询
    （匹配自动重算并高亮），文件标签与工具栏大小/行数同步更新，并在会话卡片底部 toast「文件已更新，已自动刷新：<文件名>」；
    同时比较工作区根目录与已展开目录的 mtime 变化，新增/删除文件后自动刷新文件树缓存（如外部新建 `new-file.txt`
    立即出现在树中）；点击工具栏「刷新」仍可手动强制重读全部文件与文件树；
  - **健壮性**：读取上限 512 KB / 4000 行（超出在工具栏标注「已截断」并在正文末尾提示）；二进制文件（前 8 KB 含 NUL 或
    非法 UTF-8 比例过高）显示「二进制文件 · N 字节」不尝试解码；图片超过 6400 万像素不加载；路径经 `safeJoin` 限制在
    工作区内，读取失败显示错误说明；查看器为只读查看（暂不支持在面板内编辑保存）。
- **自动导入配置**：首次启动时尝试读取本机已有的 OpenCode 配置（`%USERPROFILE%\.config\opencode\opencode.jsonc` /
  `opencode.json`）中的第一个 OpenAI 兼容 provider。
- **快捷键**：`Enter` 发送、`Shift+Enter` 换行、`Ctrl+N` 新建会话、`Ctrl+,` / `Ctrl+O` 打开设置、`Ctrl+`` ` 开关右侧分屏
  （终端/浏览器）、`Ctrl+P` 开关右侧「文件」分屏面板（两者都通过线程加速键注册，焦点在浏览器页面内时同样生效）、
  `Ctrl+F` 在文件面板打开/关闭「在文件中查找」、`F3` / `Shift+F3` 在查找栏开启时跳到下一个/上一个匹配，
  `Esc` 关闭查找栏/面板/停止生成；终端面板内 `Enter` 执行命令、`↑/↓` 历史命令、`Esc` 回到对话输入框；
  鼠标滚轮与滚动条拖动滚动对话，鼠标在文件面板内时滚轮滚动当前文件或文件树（表格视图下 `Shift+滚轮` 横向滚动，拖动底部横向滚动条亦可）。
- **离屏预览**：`opencode-win7.exe -snapshot out.png [-demo] [-snapshot-view welcome|sessions|workspace|reasoning|streaming|terminal|browser|automations|extensions|files|files-md|files-code|files-find|files-image|files-table|files-table-trunc|files-table-find] [-theme <id>] [-dark]`
  可在无显示器的情况下把真实界面渲染成 PNG（用于视觉回归测试与截图，`-theme` / `-dark` 可预览任意上游主题与深色模式，
  `terminal` / `browser` 分别展示分屏终端面板（含双标签示例）与浏览器预览面板，`automations` / `extensions`
  分别展示自动化浮层（含示例计划任务）与扩展面板，`files` / `files-md` / `files-code` 分别展示工作区文件树、
  Markdown 渲染预览（含代码块）与 Go 源码视图示例，`files-find` 展示带查找栏与匹配高亮的 Go 源码视图，
  `files-image` 展示 `assets/desktop/icon.png` 的图片预览，`files-table` 展示 CSV 解码表格（含悬停单元格的复制按钮），
  `files-table-trunc` 展示超过 1000 行表格的末尾与「显示前 999 行，共 1004 行。」截断提示，`files-table-find` 展示表格视图内
  查找 `er` 时单元格内的活动/被动匹配高亮与 `1/2` 计数）。

## 安装程序（推荐）

在 Windows 7 SP1 x64 上双击 `opencode-win7-setup.exe`（单文件，内嵌程序主体，无需联网）：

1. 弹出确认框「将 OpenCode for Windows 7 2.6.7-win7.1 安装到：`%LOCALAPPDATA%\Programs\OpenCodeWin7`」→ 点击 **Yes**；
2. 自动写入 `opencode-win7.exe`、`uninstall.exe`、`README.md`、`config.example.json`，创建**桌面快捷方式** `OpenCode Win7`、
   **开始菜单快捷方式**（`OpenCode Win7` 与 `卸载 OpenCode Win7`），并注册卸载项
   `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\OpenCodeWin7`（无需管理员权限，保留用户配置 `%APPDATA%\OpenCodeWin7`）；
3. 弹出「安装完成！… 是否立即启动 OpenCode for Windows 7？」→ 点击 **Yes** 即可从安装目录启动。

卸载：开始菜单「卸载 OpenCode Win7」、控制面板「程序和功能」中的 OpenCode for Windows 7，或运行
`"%LOCALAPPDATA%\Programs\OpenCodeWin7\uninstall.exe" --uninstall`。卸载会结束正在运行的进程、删除程序文件、快捷方式和注册表项；
`uninstall.exe` 在确认框关闭后自动删除自身与空目录，配置与会话记录仍保留在 `%APPDATA%\OpenCodeWin7`。

命令行（便于自动化/静默部署）：

```
opencode-win7-setup.exe [--silent] [--dir <安装目录>]        # 静默安装，无对话框、不自动启动
uninstall.exe --uninstall [--silent]                         # 静默卸载
```

也可以不使用安装程序，直接运行便携版 `opencode-win7.exe`（免安装）。

## 快速开始（在 Windows 7 上）

1. 运行 `opencode-win7-setup.exe` 安装（见上）或直接双击便携版 `opencode-win7.exe`。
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
| `workspace` | 新会话的默认工作目录；每个会话可在「工作区」浮层单独切换，工具/终端/文件面板跟随当前会话的工作区 |
| `systemPrompt` | 系统提示词 |
| `temperature` / `maxTokens` | 采样参数（`maxTokens` 为 0 表示不传） |
| `autoApproveTools` | 为 `true` 时 `write_file` / `run_command` 不再弹窗确认 |
| `theme` | 上游 `themes.json` 主题 id，例如 `oc-2`、`catppuccin`、`tokyonight` |
| `darkMode` | `true` 时使用所选主题的深色外观（OpenCode Desktop 的 light/dark 切换） |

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
`go build -trimpath -ldflags "-H=windowsgui -s -w"` 生成 `dist\opencode-win7.exe`（约 7.7 MB），并检查导入的 DLL
是否都在 Windows 7 自带范围内。`scripts/build-installer.ps1` 把 `opencode-win7.exe`、`README.zh.md`、`config.example.json`
暂存为 `installer\payload\`，用 `go:embed` 内嵌进 `installer\main.go`（Go 1.20，`CGO_ENABLED=0`，仅导入 `kernel32.dll`）
并编译 `installer\win7.rc`（图标/版本信息/清单）生成 `dist\opencode-win7-setup.exe`（约 9.3 MB）。
`scripts/package.ps1` 依次调用二者并组装发布 zip：`opencode-win7.exe`、`opencode-win7-setup.exe`、中文说明 `README.md`、
`config.example.json`、`docs\` 截图、`SHA256SUMS.txt`（含 exe 与 setup exe 两行哈希）；同时在 `dist\release\` 输出独立安装程序
`opencode-win7-setup-<版本>-x64.exe`。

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
- 点击齿轮打开设置，「测试连接」提示
  `连接成功: deepseek-v4-flash（服务端列出 8 个模型）`，点击「保存设置」后返回会话界面；
- 在设置「外观」一栏连续点击主题按钮切到 `catppuccin-frappe` 并打开「深色模式」：设置面板实时预览为深色；
  点击「保存设置」后主窗口、原生输入框、代码块与工具卡片整体切换为 Catppuccin Frappe 深色主题；
  重启虚拟机后再次启动，应用仍以该深色主题打开（`theme` / `darkMode` 已持久化到 `config.json`）。

安装程序在同一台 Win7 虚拟机中实测通过：

- 运行 `opencode-win7-setup.exe` → 中文确认框显示安装目录 `C:\Users\Docker\AppData\Local\Programs\OpenCodeWin7`；
- 点击 Yes → 「安装完成！」对话框，桌面立即出现带 OpenCode 图标的 `OpenCode Win7` 快捷方式；
- 点击 Yes 启动：应用从安装目录运行，恢复上次会话并保持已保存的深色 Catppuccin Frappe 主题；
- 安装目录文件：`opencode-win7.exe`（7,714,304 B）、`uninstall.exe`（9,280,000 B）、`README.md`、`config.example.json`；
  桌面快捷方式 `OpenCode Win7.lnk`；开始菜单 `OpenCode Win7.lnk` 与 `卸载 OpenCode Win7.lnk`；
  注册表 `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\OpenCodeWin7` 含 `DisplayName`、`DisplayVersion`、
  `Publisher`、`InstallLocation`、`DisplayIcon`、`UninstallString`、`QuietUninstallString`、`NoModify`、`NoRepair`、`EstimatedSize`；
- 通过桌面快捷方式启动成功（`wmic` 显示进程路径为安装目录下的 `opencode-win7.exe`）；
- 运行 `uninstall.exe --uninstall` → 中文确认框（说明保留 `%APPDATA%\OpenCodeWin7`）→ Yes → 「卸载完成。」对话框；
  卸载后复查：安装目录（含 `uninstall.exe` 自身）已删除、注册表项已删除、桌面与开始菜单快捷方式已删除、
  进程已结束，而 `%APPDATA%\OpenCodeWin7\config.json`（含 `"theme": "catppuccin-frappe"`、`"darkMode": true`）
  与 `sessions.json` 完好保留。

分屏终端面板在同一台 Win7 虚拟机（已保存的深色 Catppuccin Frappe 主题）中实测通过：

- 点击标签栏 `>_` 按钮：右侧出现「终端」分屏面板，会话卡片自动收窄；空转录区显示用法提示；底部为原生命令输入框；
- 点击输入框键入 `dir /b` 回车：显示 `hello.go`、`notes.txt`、`README.md`、`src` 与 `退出码 0 · 0.25s`；
- 键入 `go run hello.go`（虚拟机未安装 Go）：显示 `'go' is not recognized ...` 与 `退出码 1 · 0.36s`；
- `↑` 调出历史命令再次执行；`cd src` → `当前目录: C:\OpenCode\workspace\src`，`dir /b` → `util.go`，`cd ..` 返回工作区，
  `echo hello terminal` → `hello terminal`；
- 分隔条拖动：向左拖动后终端面板变宽至 560px（会话卡片变窄、文字自动重排），向右拖动后收窄到最小 320px；
- 终端面板打开时在主输入框发送 `Reply with exactly: SPLIT_OK`，模型正常流式回复 `SPLIT_OK`（分屏同时显示对话与终端）；
- `Ctrl+`` ` 可收起/再次展开终端面板；点击终端标题栏 `×` 关闭面板后会话卡片恢复全宽；`Esc` 从终端输入框回到对话输入框。

分屏浏览器面板在同一台 Win7 虚拟机（IE 8.0.7601，深色 Catppuccin Frappe 主题）中实测通过：

- 点击标签栏地球图标：右侧出现「浏览器」分屏面板，标题栏徽标/工具栏/地址栏随深色主题渲染；默认导航到工作区目录
  `file:///C:/OpenCode/workspace/`，IE 控件显示 `src`、`hello.go`、`notes.txt`、`preview.html`、`README.md` 目录列表；
  地址栏为空时显示占位提示「输入网址或工作区文件路径，Enter 打开」；
- 在地址栏输入工作区相对路径 `preview.html` 回车：渲染本地 HTML（标题、徽标、卡片、表格），页面脚本检测到
  `文档模式 8` / `MSIE 8.0`（`FEATURE_BROWSER_EMULATION` 生效）；点击页面内「运行脚本」按钮显示 `JS_OK 5:15:00 PM`，
  证明页面脚本可执行；
- 点击页面内 `notes.txt` 链接：跳转到文本文件并显示 `TODO: verify OpenCode Win7 edition inside the VM.`，
  地址栏自动同步为 `file:///C:/OpenCode/workspace/notes.txt`；
- 工具栏按钮：后退回到 `preview.html`，前进再回到 `notes.txt`，刷新重新加载当前页，回到工作区按钮返回目录列表，
  地址栏同步为 `file:///C:/OpenCode/workspace`；关闭再打开浏览器后历史保留（后退可从 `preview.html` 回到工作区目录）；
- 分隔条拖动：向左拖宽浏览器面板后页面随窗口变宽重排、目录列表显示更多列（`Size`），向右拖窄到最小 320px；
- 焦点位于浏览器页面内时按 `Ctrl+`` `：右侧窗格切换为「终端」面板（浏览器隐藏并保留页面/历史），再按 `Ctrl+`` ` 收起；
  点击地球图标重新打开浏览器即恢复上次页面（`preview.html`）；
- 点击浏览器标题栏 `×`：关闭面板，会话卡片恢复全宽；`Esc` 从地址栏回到对话输入框。

多标签终端面板在同一台 Win7 虚拟机（已保存的深色 Catppuccin Frappe 主题）中实测通过：

- 点击 `>_` 打开终端面板，标签条显示「终端 1」与 `+` 按钮、`×` 关闭按钮；在标签 1 执行 `dir /b` 输出
  `hello.go`、`notes.txt`、`opencode.json`、`preview.html`、`README.md`、`src`（`退出码 0 · 0.23s`）；
- 点击 `+` 新建「终端 2」并切换为活动标签，执行 `echo tab two` 输出 `tab two`（`退出码 0 · 0.22s`）；
- 点回「终端 1」仍显示自己的转录与工作目录，两个标签的命令、输出、历史、目录互不干扰；
- 悬停非活动标签时其标题不再被截断（标题宽度已为关闭按钮预留空间）；点击标签上的 `×` 关闭该标签并自动切到剩余标签；
  关闭最后一个标签后右侧面板收起、会话卡片恢复全宽；`exit` 命令关闭当前标签。

自动化在同一台 Win7 虚拟机中实测通过：

- 点击标签栏时钟图标打开「自动化」浮层：初始为空状态「还没有自动化。」；点击底部「新建自动化」打开模态对话框
  （标题「新建自动化 - OpenCode for Windows 7」），首个字段自动获得焦点；不填内容点「保存」提示红字 `请输入名称`；
- 填写名称 `Win7 Auto Test`、间隔 `1` 分钟、提示词 `Reply with exactly: AUTO_OK` 保存后，浮层出现该行：
  `每 1 分钟 · 下次 2026-12-25 17:46 · 尚未运行`；
- 点击「运行」：立即切换到新建的会话「自动化 · Win7 Auto Test」并流式返回 `AUTO_OK`，行内更新为 `已运行 1 次`；
- 等待 1 分钟后调度器按计划自动再次触发（依次达到 `已运行 4 次`，并弹出 toast「自动化已运行: Win7 Auto Test」）；
- 点击开关停用：行显示 `每 1 分钟 · 已停用` 且不再触发；重启应用后自动化仍在（停用状态、已运行 4 次、上次运行 17:49 保留）；
- 点击「编辑」打开「编辑自动化 - OpenCode for Windows 7」：名称 `Win7 Auto Test`、间隔 `1`、提示词预填；
  把间隔改为 `5` 时对话框内「下次运行」实时由 `17:54` 变为 `17:58`（无需重新打开）；保存后行更新为 `每 5 分钟 · 下次 2026-12-25 17:58`；
- 在编辑对话框点击「删除自动化」或在行上点击「删除」：该行消失并恢复空状态；`取消` 关闭对话框不改动数据。

扩展面板与 `load_skill` 工具在同一台 Win7 虚拟机中实测通过：

- 点击标签栏插头图标打开「扩展」浮层：工作区 `.opencode\skills\win7-check\SKILL.md` 被发现为「技能 (1) win7-check
  （工作区）检查 Windows 7 工作区的构建与运行状态，输出验证步骤清单」；`opencode.json` 中 `"plugin"` 数组的
  `opencode-win7-demo-plugin`、`opencode-workspace-lint` 列为「插件 (2)」（标注仅列出不执行）；LSP 检测到工作区
  2 个 Go 文件并显示「Go · 2 个文件 · gopls 未安装（PATH 中未找到 gopls）」；点击「刷新」重新扫描；
- 点击 `win7-check` 技能行：浮层关闭，输入框自动填入「请使用 win7-check 技能：」并 toast「已填入技能提示：win7-check」，
  光标位于末尾，继续键入 `APPEND_OK` 追加在冒号之后；
- 发送提示后模型调用 `load_skill`（工具卡片显示「加载技能 win7-check · 完成」及 SKILL.md 内容），随后按技能步骤依次调用
  `list_directory`、`read_file`（`notes.txt`、`hello.go`）、`run_command`（`echo WIN7_SKILL_OK & echo EXITCODE=%ERRORLEVEL%`
  → `WIN7_SKILL_OK`、`EXITCODE=0`），最终回答以 `SKILL win7-check loaded` 结尾。

文件面板在同一台 Win7 虚拟机（深色 Catppuccin Frappe 主题）中实测通过（同时修复了两个 Win7 专属问题：Win7 GDI+ 6.1
无法加载 CFF `.otf` 私有字体导致 CommitMono 静默回退成 Tahoma，以及多色 span 逐段测量造成的字距漂移）：

- 点击标签栏文档图标或按 `Ctrl+P`：右侧出现「文件」分屏面板，标题栏含「工作区文件」树标签；文件树显示工作区根路径
  `C:\OpenCode\workspace` 与真实条目 `.opencode/`、`src/`、`hello.go`、`notes.txt`、`opencode.json`、`preview.html`、`README.md`；
- 点击 `src` 目录展开（箭头朝下、`util.go` 缩进显示），再次点击折叠；点击 `util.go` 打开源码视图（`go` 标签、`110 B · 7 行`、
  行号、语法高亮、制表符展开、默认开启「换行」时续行不重复行号）；
- 点击 `README.md`：默认以 Markdown 渲染预览打开（`markdown` 标签、`165 B · 7 行`、标题 `Demo Workspace`、段落与列表）；
  点击工具栏「源码」切到带行号的 Markdown 原始文本（按钮变为「预览」「换行」「复制」），再点「预览」切回渲染；
- 点击 `preview.html`：源码视图显示 `html · 3 KB · 70 行`，滚动后点「换行」可见自动换行与取消换行的效果；
- 点击「复制」出现 toast「已复制文件内容」，在输入框 `Ctrl+V` 可粘贴出 README 全文（以 `# Demo Workspace` 开头）；
- 点击文件标签上的 `×` 关闭 `README.md` 标签并回到树标签；点击面板标题栏 `×` 关闭面板、会话卡片恢复全宽；
  按 `Ctrl+P` 可重新打开文件面板；
- 工作区浮层：文件列表每行可点击（悬停高亮并显示「打开」），点击 `notes.txt` 直接在文件面板打开该文件
  （`txt · 50 B · 1 行`）；底部「浏览工作区文件 · 文件面板」按钮切到文件面板的树标签；工具列表新增 `load_skill 加载技能`；
- 在源码视图内滚动鼠标滚轮：`preview.html` 从第 1–8 行滚到第 11–16 行，滚动条滑块同步下移；
- 拖动分隔条：文件面板变宽（约 420 → 620px），源码按新宽度重新换行、会话卡片相应变窄；
- 互斥：点击终端图标后文件面板关闭并切到终端（保留已打开的文件标签/滚动位置），再点文件图标恢复文件面板；
  点击地球图标打开浏览器时文件面板同样让位，再点文件图标浏览器隐藏、文件面板恢复。

查找栏、复制路径与图片预览在同一台 Win7 虚拟机（最终构建 `a686583c…`，工作区额外放入由内嵌 `icon.png` 复制的
`logo.png`，在文件树中位于 `hello.go` 与 `notes.txt` 之间）中实测通过：

- 点击文件树 `logo.png`：右侧显示 512×512 图标预览（`png` 标签、`186 KB · 512×512`），按比例缩放居中并带细描边；
  工具栏只保留「复制路径」图标按钮（`复制`/`换行`/`查找` 对图片不显示）；
- 点击「复制路径」图标：toast「已复制路径」，输入框 `Ctrl+V` 粘贴出 `logo.png`；
- 打开 `README.md`（默认渲染预览）后按 `Ctrl+F`：自动切到源码视图并打开右上角浮动查找栏（240×28：放大镜 + 输入框 +
  计数 + 上/下箭头 + 关闭 `×`，聚焦时蓝色焦点环）；输入 `e` 即时显示 `1/11` 并在源码网格上高亮全部匹配
  （淡琥珀色；当前匹配为更深填充 + 琥珀描边）；`Enter` → `2/11`、再 `Enter` → `3/11`、`Shift+Enter` → `2/11`、
  `F3` → `3/11`；鼠标点击下箭头 → `4/11`（悬停高亮）、上箭头 → `3/11`、`×` 关闭查找栏且高亮消失；
- 切回「预览」（渲染 Markdown）时查找栏自动关闭；在渲染预览下再按 `Ctrl+F` 自动切回源码并恢复查询 `e`（`3/11`）；
  点击工具栏放大镜图标也能重新打开并保留上次查询；在查找框按 `Esc` 关闭查找栏后直接键入 `x` 进入对话输入框
  （焦点已回到 Composer，随后清空）；
- 查找框内 `Ctrl+A` 全选查询（Win7 单行 EDIT 默认不提供）：替换为 `the` 显示 `1/1`（第 3 行 `the` 为活动高亮），
  替换为 `zzz` 显示 `0/0` 且上/下箭头变暗禁用。

CSV/TSV 表格视图在同一台 Win7 虚拟机（构建 `0d59f0ef…` 与加入表格内查找高亮后的构建 `fd6b25e3…`，工作区额外放入 `team.csv` 与
`users.csv`，在文件树中位于 `README.md` 之后）中实测通过：

- 点击 `team.csv`：默认以解码表格打开（`csv` 标签、`261 B · 4 行 · 5 列`），粗体表头 `name/role/team/joined`，网格线分隔，
  带引号逗号（`Core, Infra`、`New York, NY`）、中文 `核心, 平台` 与内嵌换行展平（`Arlington, VA`）均正确解码；
  `notes` 列超出面板宽度被裁切，工具栏仅显示 `源码`、查找、`复制`、`复制路径`（表格视图隐藏 `换行`）；
- 鼠标悬停 `Ada` 行 `team` 单元格：右侧出现带圆角高亮的 24×24 复制按钮（复制的叠页图标）；点击后 toast「已复制单元格」，
  在输入框 `Ctrl+V` 粘贴出 `Core, Infra`（带引号的逗号原样保留）；
- 拖动底部横向滚动条滑块到最右：表格横向滚动显示 `joined` 与 `notes` 列（`Works on, compiler`、`"quoted" note`、`plain text`、
  `multi-line cell`），`"""quoted"" note` 解码后的字面引号正确显示；
- 点击「源码」：切到带行号的原始 CSV 文本（6 行，逐行显示带引号字段与内嵌换行的原始写法），工具栏变为 `预览`、`换行`、`复制` 等；
  点击「预览」切回表格视图（横向滚动复位）；
- 表格视图下按 `Ctrl+F`：查找栏直接浮在表格右上角（不切换视图，聚焦输入框带蓝色焦点环）；输入 `er` 显示 `1/3`：
  `Engineer`（第 1 行 角色 列）中的 `er` 为琥珀色填充 + 描边的活动高亮，`Maintainer`（第 3 行）中的 `er` 为淡琥珀色被动高亮；
  按 `Enter` → `2/3`，活动匹配跳到 `notes` 列的 `Works on, compiler`，表格自动横向滚动使 `notes` 列进入视图且 `compiler` 的 `er`
  高亮显示；点击查找栏下箭头 → `3/3`，活动高亮回到 `Maintainer`（表格横向滚回使目标单元格可见，悬停箭头按钮高亮）；
  按 `Esc` 关闭查找栏且单元格高亮全部消失（仍为表格视图）；再次按 `Ctrl+F` 仍在表格视图打开查找栏并保留查询 `er`（`3/3`）；
- 点击文件树 `users.csv`：表格视图显示 `csv 717 B · 40 行 · 3 列`，滚轮纵向滚动到第 6–14 行（`paused` 行按 `i % 7 == 0` 出现），
  右侧竖向滚动条滑块同步下移，悬停的 `User 8` 单元格显示复制按钮。

![Win7 虚拟机：文件面板（工作区文件树）](docs/screenshot-vm-win7-files-tree.png)
![Win7 虚拟机：README.md 的 Markdown 渲染预览](docs/screenshot-vm-win7-files-markdown.png)
![Win7 虚拟机：README.md 源码视图（CommitMono、行号、语法高亮、自动换行）](docs/screenshot-vm-win7-files-source.png)
![Win7 虚拟机：在文件中查找（README 源码视图中的浮动查找栏与匹配高亮）](docs/screenshot-vm-win7-files-find.png)
![Win7 虚拟机：图片预览（logo.png，512×512）](docs/screenshot-vm-win7-files-image.png)
![Win7 虚拟机：CSV/TSV 表格视图（team.csv 解码表格）](docs/screenshot-vm-win7-files-table.png)
![Win7 虚拟机：点击表格单元格复制按钮后的 toast「已复制单元格」](docs/screenshot-vm-win7-files-table-copy.png)
![Win7 虚拟机：拖动横向滚动条后显示 joined 与 notes 列](docs/screenshot-vm-win7-files-table-scroll.png)
![Win7 虚拟机：表格视图内按 Ctrl+F 查找 er（1/3：Engineer 活动高亮、Maintainer 被动高亮）](docs/screenshot-vm-win7-files-table-find.png)
![Win7 虚拟机：按 Enter 跳至 2/3 并自动横向滚动到 notes 列的 compiler 高亮](docs/screenshot-vm-win7-files-table-find-jump.png)
![Win7 虚拟机：users.csv 表格（40 行 · 3 列）滚轮纵向滚动](docs/screenshot-vm-win7-files-table-users.png)
![Win7 虚拟机：文件面板与终端互斥切换](docs/screenshot-vm-win7-files-terminal-exclusive.png)
![Win7 虚拟机：HTML 源码视图工具栏的「在浏览器中打开」按钮（notes-project/preview.html）](docs/screenshot-vm-win7-files-open-browser-btn.png)
![Win7 虚拟机：点击「在浏览器中打开」后浏览器面板以 file:/// 加载 preview.html 并执行脚本（HTML_OK），toast「已在浏览器中打开：preview.html」](docs/screenshot-vm-win7-files-open-browser.png)
![Win7 虚拟机：文件监听自动刷新（外部追加 AUTO REFRESH OK 后 toast「文件已更新，已自动刷新：notes2.txt」，大小 104 B → 121 B、行数 3 → 4）](docs/screenshot-vm-win7-files-watch.png)
![Win7 虚拟机：文件树自动刷新（外部新建 new-file.txt 后无需点击刷新即出现在 notes-project 文件树中）](docs/screenshot-vm-win7-files-watch-tree.png)
![Win7 虚拟机：浏览器面板（工作区目录列表）](docs/screenshot-vm-win7-browser-open.png)
![Win7 虚拟机：浏览器渲染 preview.html 并执行脚本（JS_OK）](docs/screenshot-vm-win7-browser-preview.png)
![Win7 虚拟机：点击页面链接跳转到 notes.txt（地址栏同步）](docs/screenshot-vm-win7-browser-notes.png)
![Win7 虚拟机：地址栏占位提示](docs/screenshot-vm-win7-browser-placeholder.png)
![Win7 虚拟机：拖动分隔条加宽浏览器面板](docs/screenshot-vm-win7-browser-resized.png)
![Win7 虚拟机：页面内按 Ctrl+` 切换为终端面板](docs/screenshot-vm-win7-browser-terminal-switch.png)
![Win7 虚拟机：欢迎页](docs/screenshot-vm-win7-rune-welcome.png)
![Win7 虚拟机：流式输出与工具卡片](docs/screenshot-vm-win7-rune-streaming.png)
![Win7 虚拟机：完整回答](docs/screenshot-vm-win7-rune-chat.png)
![Win7 虚拟机：会话浮层（按工作区分组：notes-project 1 个会话 / workspace 6 个会话）](docs/screenshot-vm-win7-rune-sessions.png)
![Win7 虚拟机：工作区浮层（当前工作区、切换工作区/新建会话、最近工作区）](docs/screenshot-vm-win7-rune-workspace.png)
![Win7 虚拟机：原生文件夹选择框（输入 C:\OpenCode\notes-project 作为新工作区）](docs/screenshot-vm-win7-workspace-picker.png)
![Win7 虚拟机：切换工作区后的 toast「已切换工作区：notes-project」与会话工作区胶囊](docs/screenshot-vm-win7-workspace-switched.png)
![Win7 虚拟机：文件面板跟随会话工作区（显示 notes-project 的 hello2.go / notes2.txt / plan.md / todo.csv）](docs/screenshot-vm-win7-workspace-files.png)
![Win7 虚拟机：终端跟随会话工作区（pwd 输出 C:\OpenCode\notes-project）](docs/screenshot-vm-win7-workspace-terminal.png)
![Win7 虚拟机：从最近工作区切回 workspace 的 toast「已切换工作区：workspace」](docs/screenshot-vm-win7-workspace-recent.png)
![Win7 虚拟机：有历史的会话切换工作区时在 notes-project 新建会话「已在工作区 notes-project 新建会话」](docs/screenshot-vm-win7-workspace-new-session.png)
![Win7 虚拟机：会话浮层按工作区分组（notes-project 1 个会话 / workspace 6 个会话）](docs/screenshot-vm-win7-workspace-sessions.png)
![Win7 虚拟机：复制代码提示](docs/screenshot-vm-win7-rune-copy-toast.png)
![Win7 虚拟机：设置外观栏（浅色 oc-2）](docs/screenshot-vm-win7-rune-appearance-light.png)
![Win7 虚拟机：设置外观栏（Catppuccin Frappe + 深色模式）](docs/screenshot-vm-win7-rune-appearance-dark.png)
![Win7 虚拟机：保存后主窗口切换为 Catppuccin Frappe 深色主题（重启后仍保持）](docs/screenshot-vm-win7-rune-dark.png)
![Win7 虚拟机：安装程序确认框](docs/screenshot-vm-win7-install-confirm.png)
![Win7 虚拟机：安装完成（桌面已出现 OpenCode Win7 快捷方式）](docs/screenshot-vm-win7-install-done.png)
![Win7 虚拟机：从安装目录启动后的主窗口](docs/screenshot-vm-win7-installed-running.png)
![Win7 虚拟机：卸载确认框](docs/screenshot-vm-win7-uninstall-confirm.png)
![Win7 虚拟机：卸载完成](docs/screenshot-vm-win7-uninstall-done.png)
![Win7 虚拟机：分屏终端面板打开](docs/screenshot-vm-win7-terminal-open.png)
![Win7 虚拟机：终端执行 dir /b](docs/screenshot-vm-win7-terminal-dir.png)
![Win7 虚拟机：cd、dir、echo 等命令与退出码](docs/screenshot-vm-win7-terminal-commands.png)
![Win7 虚拟机：分屏下对话与终端同时工作（SPLIT_OK）](docs/screenshot-vm-win7-terminal-split-chat.png)
![Win7 虚拟机：拖动分隔条调整终端面板宽度](docs/screenshot-vm-win7-terminal-resized.png)
![Win7 虚拟机：多标签终端（终端 1 / 终端 2 独立转录）](docs/screenshot-vm-win7-terminal-tabs.png)
![Win7 虚拟机：自动化浮层（已启用的计划任务）](docs/screenshot-vm-win7-automations.png)
![Win7 虚拟机：编辑自动化对话框（预填字段与下次运行预览）](docs/screenshot-vm-win7-auto-dialog.png)
![Win7 虚拟机：扩展面板（技能 / 插件 / LSP 检测）](docs/screenshot-vm-win7-extensions.png)
![Win7 虚拟机：load_skill 工具卡片与技能执行结果](docs/screenshot-vm-win7-skill-tool.png)
![离屏快照：分屏终端（Rune 浅色 oc-2）](docs/screenshot-rune-terminal-light.png)
![离屏快照：分屏终端（深色 Catppuccin Frappe）](docs/screenshot-rune-terminal-dark.png)
![离屏快照：多标签终端（Rune 浅色 oc-2）](docs/screenshot-rune-terminal-tabs-light.png)
![离屏快照：多标签终端（深色 Catppuccin Frappe）](docs/screenshot-rune-terminal-tabs-dark.png)
![离屏快照：自动化浮层（Rune 浅色 oc-2）](docs/screenshot-rune-automations-light.png)
![离屏快照：自动化浮层（深色 Catppuccin Frappe）](docs/screenshot-rune-automations-dark.png)
![离屏快照：扩展面板（Rune 浅色 oc-2）](docs/screenshot-rune-extensions-light.png)
![离屏快照：扩展面板（深色 Catppuccin Frappe）](docs/screenshot-rune-extensions-dark.png)
![离屏快照：工作区文件树（Rune 浅色 oc-2）](docs/screenshot-rune-files-light.png)
![离屏快照：工作区文件树（深色 Catppuccin Frappe）](docs/screenshot-rune-files-dark.png)
![离屏快照：Markdown 渲染预览（Rune 浅色 oc-2）](docs/screenshot-rune-files-md-light.png)
![离屏快照：Markdown 渲染预览（深色 Catppuccin Frappe）](docs/screenshot-rune-files-md-dark.png)
![离屏快照：Go 源码视图（Rune 浅色 oc-2）](docs/screenshot-rune-files-code-light.png)
![离屏快照：Go 源码视图（深色 Catppuccin Frappe）](docs/screenshot-rune-files-code-dark.png)
![离屏快照：在文件中查找与匹配高亮（Rune 浅色 oc-2）](docs/screenshot-rune-files-find-light.png)
![离屏快照：在文件中查找与匹配高亮（深色 Catppuccin Frappe）](docs/screenshot-rune-files-find-dark.png)
![离屏快照：图片预览（Rune 浅色 oc-2）](docs/screenshot-rune-files-image-light.png)
![离屏快照：图片预览（深色 Catppuccin Frappe）](docs/screenshot-rune-files-image-dark.png)
![离屏快照：CSV 表格视图与悬停复制按钮（Rune 浅色 oc-2）](docs/screenshot-rune-files-table-light.png)
![离屏快照：CSV 表格视图与悬停复制按钮（深色 Catppuccin Frappe）](docs/screenshot-rune-files-table-dark.png)
![离屏快照：表格截断提示行（Rune 浅色 oc-2）](docs/screenshot-rune-files-table-trunc-light.png)
![离屏快照：表格截断提示行（深色 Catppuccin Frappe）](docs/screenshot-rune-files-table-trunc-dark.png)
![离屏快照：表格视图内查找高亮（er，1/2；Rune 浅色 oc-2）](docs/screenshot-rune-files-table-find-light.png)
![离屏快照：表格视图内查找高亮（er，1/2；深色 Catppuccin Frappe）](docs/screenshot-rune-files-table-find-dark.png)
![离屏快照：分屏浏览器预览（Rune 浅色 oc-2）](docs/screenshot-rune-browser-light.png)
![离屏快照：分屏浏览器预览（深色 Catppuccin Frappe）](docs/screenshot-rune-browser-dark.png)
![离屏快照：oc-2 深色模式](docs/screenshot-rune-dark-oc2.png)
![离屏快照：Catppuccin 深色](docs/screenshot-rune-theme-catppuccin-dark.png)
![离屏快照：Tokyo Night 浅色](docs/screenshot-rune-theme-tokyonight.png)
![离屏快照：思考过程展开](docs/screenshot-rune-reasoning.png)
![离屏快照：会话浮层按工作区分组（Rune 浅色 oc-2）](docs/screenshot-rune-sessions.png)
![离屏快照：工作区浮层（切换工作区/新建会话/最近工作区；Rune 浅色 oc-2）](docs/screenshot-rune-workspace.png)

## 代码结构

| 文件 | 职责 |
| --- | --- |
| `main.go` | 命令行参数（`-snapshot`、`-snapshot-view`、`-demo`、`-version`）与入口。 |
| `window.go` | 主窗口类、消息循环、原生 `EDIT` 输入框子类化（占位自绘、回车发送、快捷键）、绘制到屏幕。 |
| `settings.go` | 浅色设置窗口（字段、测试连接、保存/取消）。 |
| `app.go` | 应用状态、会话、Agent 循环（流式 + 工具调用步骤；按会话工作区构建系统提示词并传入工具）、应用配置。 |
| `workspace.go` | 会话级工作区：`sessionWorkspaceDir`/`activeWorkspace`/`sessionWorkspace`（按激活会话解析工作区）、`wsLabel`/`sameWorkspace`、`recentWorkspaces`/`rememberWorkspaceLocked`（最近工作区列表）、`switchWorkspace`（草稿迁移或新建/复用目标工作区草稿）、`onWorkspaceChanged`（重置文件标签/树缓存、终端目录、扩展缓存、浏览器工作区首页）、`browseForFolder`/`pickWorkspace`（`SHBrowseForFolderW` 原生文件夹选择框 + 初始目录回调）。 |
| `chat.go` | 配置读写/导入、OpenAI 协议类型、SSE 流式客户端、模型列表、错误映射。 |
| `tools.go` | 内置工具（`list_directory`、`read_file`、`write_file`、`run_command`、`load_skill`）。 |
| `events.go` | 鼠标/键盘/滚轮/定时器事件、面板开关、命中测试、toast、分屏拖动手柄、终端滚轮与自动化调度 tick。 |
| `terminal.go` | 多标签分屏终端面板：`termTab` 状态（独立转录/历史/目录/滚动/运行中）、标签条（切换、关闭、`+` 新建）、`cmd.exe` 执行（`chcp 65001`、`cd`/`pwd`/`cls`/`exit` 内建、历史命令）、等宽自动换行与 GDI+ 绘制。 |
| `browser.go` | 分屏浏览器预览面板：`atl.dll`/`Shell.Explorer.2`（`IWebBrowser2`）COM 调用、URL 规范化、后退/前进/刷新/工作区、地址栏与页面位置同步、`FEATURE_BROWSER_EMULATION` 设置、工具栏与快照预览绘制。 |
| `automations.go` | 自动化计划任务：`Automation` 模型与 `automations.json` 持久化、间隔/每日时间计划计算、每秒 `tickAutomations` 调度与 `fireAutomation` 触发（复用正常 Agent 循环）、浮层绘制。 |
| `automation_dialog.go` | 自动化模态编辑对话框（`AutomationWindow`，580×548）：名称/间隔/每日时间/提示词原生 EDIT、实时「下次运行」预览、校验提示、保存/取消/删除自动化。 |
| `extensions.go` | 扩展面板：技能发现（工作区与主目录 `.opencode`/`.claude`/`.agents` 的 `skills` + `SKILL.md` frontmatter）、插件清单（`opencode.json(c)` 的 `"plugin"` 数组与 `.opencode\plugin` 文件）、LSP 检测（按工作区源文件扩展名统计 + `PATH` 查找服务器）、浮层绘制。 |
| `files.go` | 工作区文件面板（右侧第三分屏）：`fileTab` 状态与多文件标签、`readTreeDir`/`fileTreeRows` 缓存文件树（跳过 `node_modules`/`.git`，上限 600 行）、`loadFileTab`（512 KB / 4000 行上限、`binaryLikely` 二进制检测、制表符展开、`highlightCode` 高亮、图片文件走 `openGPImage`，记录 `ModTime`）、`watchFiles`（文件监听：每秒对比已打开文件标签的 mtime/大小并原地重载，保留视图/滚动/查找栏，toast「文件已更新，已自动刷新：<文件名>」；对比根目录与已展开目录 mtime 使文件树缓存失效；由 `onTimer` 在文件面板打开时驱动）、`refreshFiles`（手动强制刷新）、`isHTMLPath`/`openFileInBrowser`（「在浏览器中打开」：`.html`/`.htm` 文件经 `escapeFileURL` 转为 `file:///` URL 交给浏览器面板并 toast）、`langFromPath`/`formatFileSize`/`isImagePath`、Markdown 预览（复用 `parseMarkdownBlocks`/`paintBlocks` 并过滤可见区复制按钮）与源码视图（行号栏、`wrapCodeSpans` 按等宽单元格软换行、用“哨兵字形”差值测量真实 advance 消除 Win7 GDI+ 字距漂移）、图片预览（按比例缩放居中 + 细描边）、工具栏（复制路径、复制、换行、查找、源码/预览，图标按钮 `paintFileIconBtn`）、在文件中查找（`ensureFileMatches` 大小写不敏感匹配 + 单元格映射、`toggleFileFind`/`closeFileFind`/`fileFindChanged`/`fileFindStep`、浮动查找栏 `paintFileFindBar`：计数 `n/total`、上/下箭头、关闭、匹配高亮与滚动居中）、树与查看器绘制及滚动条。 |
| `ui_layout.go` | Rune 布局几何（标签栏/卡片/Composer/面板）、命中区域、消息布局缓存、工具摘要（含「加载技能」）。 |
| `ui_paint.go` | 全部 GDI+ 绘制：标签栏（含时钟/插头/文档图标）、会话卡片、对话、Markdown 块、代码块（复制按钮）、工具卡片、欢迎页、Composer、toast、会话/工作区/自动化/扩展浮层。 |
| `markdown.go` | Markdown 块级/行内解析、CJK 断行、语法高亮（syntax token）、Inter/CommitMono 字体规格。 |
| `table.go` | CSV/TSV 解码表格视图（对齐上游 `delimited.rs` / `table_view.rs`）：`fileTable` 模型、`parseDelimitedTable`（引号/转义引号/内嵌换行/CRLF、跳过空行、1000 行含表头与 128 列上限、超出后仅计数）、`tableDisplayCell`/`tableColumnW`/`tableCellChars`（48 + 7.5×字符数，原始各行最长者上限 40）、`paintFileTable`（表头粗体 + 28px 行高 + 网格、单元格裁剪绘制与悬停 24×24 复制按钮、`file_tcell`/`file_tcell_copy` 命中区（查找栏下的单元格不注册）、单元格内查找匹配高亮（`g.advance` 精确测量前缀定位，活动匹配填充+描边）、`FindJump` 纵向居中与横向滚入活动匹配、截断提示行）、横向滚动条 `tableHScrollGeometry`/`tableHScrollHit`/`paintFileTableHScrollbar`、演示表格 `demoTableTab`/`demoTableTruncTab`。 |
| `gfx.go`、`gp.c`、`gp.h` | GDI+ flat API 绑定（私有字体注册、一次性图片绘制 `gp_image_draw`、图片句柄 `gp_image_open`/`gp_image_paint`/`gp_image_close` 与 `gpImage` 包装、`gp_text_advance`/`Graphics.advance` 无内边距排版格式精确 advance 测量用于表格内查找高亮对齐）、主题颜色变量、离屏 DIB。 |
| `desktop_theme_gen.go` | **自动生成**：上游 `theme.json`/`themes.json`（oc-2）解析出的 107 个浅色/深色 token、147 个调色板色、616 条 zh.json 文案。 |
| `desktop_assets.go` | `go:embed` 内嵌上游字体与图标（InterVariable.ttf + TrueType 化后的 CommitMono TTF + icon.png），解出到 `%LOCALAPPDATA%\OpenCodeWin7\desktop-assets`。 |
| `scripts/gen_from_desktop.py` | 从 `packages/desktop` 生成主题/文案并复制字体与图标。 |
| `scripts/make_win7_ttf_fonts.py` | 把上游 `CommitMono-*.otf`（CFF）转为 TrueType `glyf` 的 `CommitMono-*.ttf`（fontTools + cu2qu），使 Win7 GDI+ 能加载 |
| `win32.go` | user32 / gdi32 / kernel32 系统调用封装（含剪贴板）。 |
| `snapshot.go` | 离屏 PNG 渲染与演示状态。 |
| `win7.rc`、`win7.manifest`、`icon.ico` | 图标（上游 icon-prod/icon.ico）、DPI 感知清单、版本信息资源。 |
| `installer\main.go`、`installer\go.mod`、`installer\win7.rc` | 自包含安装/卸载程序（Go 1.20，`go:embed all:payload` 内嵌载荷；Win32 MessageBox、IShellLinkW 快捷方式、HKCU 卸载项）。 |
| `build.ps1`、`build.bat`、`scripts\build-installer.ps1`、`scripts\package.ps1` | 构建、安装程序编译与打包脚本。 |
| `scripts/run-win7-vm.ps1` | Windows 7 虚拟机 + VNC 辅助脚本（用于验收）。 |

## 说明与限制

- 仅支持 64 位 Windows 7 SP1；界面文字为简体中文。
- 上游 `packages/desktop` 的 Rust/Rune 源码本身无法在 Win7 上编译运行（见上文证据），本客户端是使用其
  主题、字体、图标、中文文案与界面结构的 **Win7 原生移植层**，Go 源码实现界面与交互。
- 当前覆盖了原生桌面的核心界面与功能（会话标签、面板、对话/流式/推理/代码/工具卡片、Composer、设置、复制、
  47 套上游主题切换与深色模式、可调分屏 + 多标签终端面板、嵌入式浏览器/本地 HTML 预览面板、工作区文件面板
  （文件树 / 文件标签 / Markdown 渲染预览与源码切换 / CSV/TSV 解码表格视图（含表格内查找高亮）/ 代码查看 / 在文件中查找 / 复制路径 / 图片预览）、自动化计划任务、
  扩展面板（技能 / 插件 / LSP 检测）与 `load_skill` 技能加载工具），但尚未实现上游完整桌面端的全部能力，主要包括：
  - **文件面板为只读查看**：不支持在面板内编辑/保存文件（`write_file` 工具仍可写文件）、PDF/Office/视频预览、
    差异视图、工作区内跨文件查找/替换；文件监听为 1 秒轮询（仅在文件面板打开期间，非 `ReadDirectoryChangesW` 实时通知），
    外部修改后文件标签保留视图/滚动/查找并自动重载，新增/删除文件只刷新根目录与已展开目录的缓存（折叠目录在展开时读取）；
    HTML 的浏览器预览使用系统 IE 内核（嵌入式 `Shell.Explorer.2`，渲染能力取决于 Win7 上安装的 IE 版本，自带 IE8 不支持 HTML5/CSS3
    新特性），SVG 等其他标记文件仍以源码视图显示（GDI+ 无 SVG 解码器）；文件树隐藏 `node_modules` 与 `.git`；读取上限 512 KB / 4000 行；已打开文件标签仅在本次运行内保留（不持久化到磁盘）；
  - **图片预览**使用 Win7 GDI+ 内置解码器（PNG/JPEG/GIF/BMP/TIFF/ICO），不支持 WebP 等需额外解码器的格式；动图/多页 TIFF
    只显示首帧；仅按面板大小自适应缩放居中，不提供手动缩放/平移/保存/复制图片；超过 6400 万像素不加载；
  - **在文件中查找**作用于当前文件的源码视图或 CSV/TSV 表格视图（最多 1000 处匹配）：Markdown 渲染预览下打开查找会自动切到
    源码视图（渲染层内无高亮）；表格视图下查找直接在解码后的单元格内高亮（按展平显示文本匹配与定位；被省略号裁切的部分不可见）；
    不支持正则表达式、整词/大小写匹配选项与跨文件查找；
  - **CSV/TSV 表格视图**为只读解码表格：仅支持 `.csv`（逗号）与 `.tsv`（制表符），不支持自定义分隔符、排序、筛选、公式求值或
    单元格编辑；最多保留 1000 行（含表头，超出显示截断提示行）与 128 列（超出或读取被截断时回退源码视图）；列宽按上游公式
    固定计算而非自适应面板；横向滚动仅通过拖动/点击底部横向滚动条或 `Shift+滚轮`，竖向滚动条不可拖动；单元格文本过长时以
    省略号裁切（悬停复制得到完整解码值）；查找在表格视图下仅覆盖已保留的行（1000 行以内、128 列以内），按显示用展平文本匹配；
  - **JS/TS 插件仅列出不执行**：插件运行需要 Bun 运行时（Win7 无法运行），扩展面板只显示 `"plugin"` 配置项与
    `.opencode\plugin` 文件清单；
  - **LSP 仅做本地检测**：按工作区源码文件扩展名与 `PATH` 检测语言服务器是否安装并展示状态，尚未启动真正的语言
    服务器客户端会话（补全、诊断、跳转等编辑器能力）；
  - **自动化仅在应用运行时生效**：调度器运行在主程序消息循环中，关闭应用后不会触发；计划类型支持「每 N 分钟」与
    「每日 HH:MM」（上游的 cron/事件等计划形式、审批流程未接入）；同一时间只运行一个生成任务，到点遇到生成中会顺延；
  - **技能来源为本地目录**：扫描工作区与用户主目录的 `.opencode\skills`、`.claude\skills`、`.agents\skills`，不含
    远程技能市场/在线下载；
  - 上游桌面端其余高级能力（如内置多引擎浏览器、Office 预览、自动更新、多窗口、子代理面板、命令面板等）尚未实现。
- 字体：上游 CommitMono 以 CFF `.otf` 发布，Win7 GDI+ 无法加载，本移植版使用脚本从上游 OTF 无损转换出的 TrueType
  `CommitMono-*.ttf`（字形与度量一致）；Inter 直接使用上游 `InterVariable.ttf`。
- 浏览器面板使用 Windows 7 自带的 IE/MSHTML 内核（`atl.dll` + `Shell.Explorer.2`），不是 Chromium：渲染能力取决于
  本机 IE 版本（Win7 原版为 IE8，升级 IE11 后支持更多现代 CSS/JS）；首次打开会写入当前用户的
  `HKCU\Software\Microsoft\Internet Explorer\Main\FeatureControl\FEATURE_BROWSER_EMULATION` 以启用最新文档模式；
  目录列表页的「双击文件」会交由系统外壳用默认程序打开（可在地址栏直接输入文件名在面板内预览）。
- 终端面板基于 `cmd.exe` 管道（Windows 7 无 ConPTY），是命令转录式的命令运行器，不是完整的 VT100 交互式终端模拟器
  （不支持 `vim`/`top` 等全屏交互程序、颜色转义序列与 Tab 补全）；多标签各自独立执行一条命令，标签仅在本次运行内保留。
- 发布包同时提供正式安装程序 `opencode-win7-setup.exe` 与便携版；安装程序未做数字签名，从网络共享/互联网下载运行时
  Windows 会显示「无法验证发布者」安全提示，这是未签名程序的正常现象。
- 同一时间只允许一个生成任务运行；生成过程中可以切换会话，但新提问需等待当前生成结束。
