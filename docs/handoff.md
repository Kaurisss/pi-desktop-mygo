# Pi Desktop 交接文档

## 1. 当前定位与已锁定的架构决策

本项目已从原 MiniCode（Rust Agent + Go Native + TUI）彻底转向 **Pi 专属原生桌面端（Pi Desktop）**：

- **后端接入方式**：Go 原生壳 + 薄 TypeScript Sidecar（`desktop/pi-sidecar/`），直接调用官方 SDK `@earendil-works/pi-coding-agent`（当前 `^1.7.0`）的 `ModelRuntime`、`AgentSession`、`SessionManager`、`SettingsManager`、`DefaultResourceLoader`，与 Pi CLI 共享 `~/.pi/agent/` 下的 `auth.json`、`models.json`、`settings.json` 与 `sessions/`。
- **桥接协议**：精简后的 Pi 原生 JSONL 协议 v3（stdio 单路多路复用，按 `clientKey` / `sessionId` 路由）。协议定义见 `desktop/pi-sidecar/src/protocol.ts`，路由器见 `desktop/pi-sidecar/src/router.ts`，会话树转换见 `desktop/pi-sidecar/src/session-convert.ts`。
- **界面形态**：
  - **Floating App Shell**：标题栏与左侧面板无缝相连；内容区与右侧工作台合并在同一个圆角悬浮容器中，中间以 1px 可拖拽分隔线（`innerSplitter`）连接，不再拆分独立卡片。
  - **两套黑白极简主题**（支持跟随系统）：
    - 浅色：内容/工作台 `#ffffff`，标题栏/左侧面板 `#fafafa`，强调色黑色 `#111111`。
    - 深色：内容/工作台 `#181818`，标题栏/左侧面板 `#191d20`，强调色白色 `#ffffff`。
  - **ChatGPT 桌面端风格 + Codex 式多窗口**：无最左侧图标 rail，标题栏舍弃标签页改为 `文件 / 编辑 / 视图 / 帮助` 菜单栏，左侧栏页脚仅保留单个「设置」按钮；同进程共享单个 `pi-sidecar`，通过 `文件 → 新建窗口`、`Ctrl+Shift+N` 或 `--new-window` 开多窗口。

## 2. 已完成并验证的工作

- **Pi Sidecar 实现与修复**（`desktop/pi-sidecar/`）：
  - 多工作区/多会话 `AgentSession` 实例池（LRU 回收）、流式文本/思考/工具调用与 Diff 参数归一化（`edit` 的 `oldText/newText` → `old_string/new_string`）、`steer / followUp` 队列、`abort`、手动 `compact`、图片附件、`/` 命令（内置 + 扩展 + Skill + Prompt 模板）、消息 `forkSession`。
  - 完整绑定 `ExtensionUIContext`，将扩展与 OAuth 登录的 `confirm / select / input / editor / notify / setStatus / setWidget / openUrl` 透传到 Go 原生弹层。
  - 递归监听 `~/.pi/agent/sessions`（300ms 防抖），外部或 CLI 创建会话时广播 `sessions_changed`。
- **Go 原生壳改造**（`desktop/native/`）：
  - 桥接启动与构建：`internal/bridge/launch.go`、`dev.ps1`、`build.ps1`、`desktop/package.json`。
  - 状态与多窗口：`main.go`（`windowHub` + `OnFocus` 刷新会话）、`state.go`、`state_events.go`、`state_sessions.go`、`internal/model/types.go`、`internal/model/feed.go`。
  - 原生扩展交互与精简设置页：`pi_dialogs.go`、`pi_settings.go`、`overlays.go`、`settings.go`（仅保留通用、模型与思考、Provider 鉴权、扩展与技能只读清单、快捷键、运行记录、关于）。
  - UI 与主题重构：`theme.go`、`shell.go`、`composer.go`、`attachments.go`、`images.go`、`feed.go`：
    - 左侧按工作区（项目）分组对话树（支持稳定排序、单项目超过 5 条折叠「展开显示 / 收起」、缺失目录异步灰显、持久化隐藏/移除任意工作区）。
    - 全部原生右键与下拉菜单替换为统一自绘悬浮菜单；对话重命名升级为独立弹窗并补齐 Sidecar `sessionId` 一致性校验。
    - 极简输入框（单 ghost `+` 附件图标、ghost 模型选择器与固定思考深度槽位、恒定微阴影统一四边描边）、`assets/logo.svg` 品牌图标、欢迎页下点描边工作区切换。
    - 支持系统文件剪贴板 / 本地图片路径 / 剪贴板位图直接粘贴进输入框，附件以 `58×58` 真实缩略图展示，点击图片在应用内打开高清 Lightbox 预览。
- **旧 MiniCode 仓库目录清理与 Git 重新初始化**：
  - 已删除仓库根目录下不再使用的旧目录/文件与旧 `desktop/package-lock.json`，精简 `.gitignore` 与 `mygo.json`，并重新初始化 Git 仓库。
- **验证状态**（实测全部通过）：
  - `npm --prefix desktop/pi-sidecar run build`（`tsc` 零报错）
  - `cd desktop/native && go vet ./...`
  - `cd desktop/native && go test ./internal/...`（`bridge` / `content` / `model` / `workspace` 全过）
  - `cd desktop/native && go test -run 'TestPiSidecar|TestExtensionUIRequestFlow|TestBuildWorkspaceTree|TestSidebarWorkspaceTree|TestCustomContextMenu|TestClipboardImage|TestReadImage|TestMarkdownImages|TestLiveImage|TestRingRespectsReducedMotion|TestSessionGrouping' .`（全过）

## 3. 下一步待办重点（按优先级建议）

1. **继续清理 `desktop/native/` 内部的旧 MiniCode 残留代码与测试**
   - 仍留在 `desktop/native/` 但已不再被主路径使用的旧文件/代码段：
     - `extensions_settings.go`、`instructions_settings.go`、`legacy_preferences.go`、`choices.go` 中的 `permissionChoice`、以及 `settings.go` 下半部分原有的服务商定价/子助手编辑函数。
     - `internal/model/types.go` 中为兼容旧测试暂留的 `Configuration`、`Service`、`ServiceModel`、`Agent`、`Budget`、`Discovery`、`Capabilities` 字段。
     - Go 模块名与配置：`desktop/native/go.mod` 当前模块名仍为 `minicode.desktop`，`mygo.json` 与 `updates.go` / `localization.go` 中仍有旧产品名与旧配置字段，待统一重命名与清理。
     - 一批旧的 `*_test.go`（如 `approval_state_test.go`、`connection_probe_test.go`、`credential_import_test.go`、`extensions_settings_test.go`、`permission_options_test.go`、`responses_pricing_test.go`、`ui_test.go`、`ui_v3_test.go` 等）仍面向旧 MiniCode 设置与布局，建议按新 Pi 架构裁撤或重写为高价值测试。
2. **评估并升级 MyGo 版本**
   - 用户反馈当前 vendored 的 `github.com/egoist/mygo`（`0.5.5`）版本偏老；升级前请先确认目标版本 API 变更（尤其是 `ui`、`Window`、`TitleBar`、`DialogBase`、`PopoverBase` 和 `updater/native`）。
3. **UI 细节打磨与 v2 特性**
   - 右侧工作台目前仍保留原 4 个 Tab（`改动 / 文件 / 终端 / 任务`），Pi 默认无内置任务表，可考虑精简「任务」Tab 或改为会话统计 / 会话树入口。
   - v2 规划项：可视化会话树（`/tree` 分支导航与切换）、自定义 `models.json` 编辑、Pi Package 安装管理。
   - 用真实已配置模型跑完整多轮对话、工具 Diff、图片附件、`steer/followUp` 与扩展 `extension_ui_request` 端到端手测。

## 4. 关键避坑记录（不要回退）

- **ModelRuntime 初始化刷新**：`desktop/pi-sidecar/src/router.ts` 中 `ModelRuntime.create({ allowModelNetwork: false })` 必须保持默认 `refreshOnCreate: true`，否则 `models.json` 中的自定义 Provider 与 `auth.json` 不会被标记为可用。
- **带 `/` 的模型 ID**：部分自定义 Provider 的 `model.id` 本身包含 `/`（如 `vendor/model-name`）。`formatModelKey` 必须判断 `!modelId.startsWith(provider + "/")` 再拼接 `provider/`，不可用 `!modelId.includes("/")`。
- **Sidecar 退出时机与 stdout 隔离**：`desktop/pi-sidecar/src/index.ts` 将 `console.*` 全部重定向到 `stderr` 避免污染 JSONL 流，并在 `stdin` 关闭时等待 `inFlight` 请求全部 settle 后再退出。
- **Windows 多会话同步**：外部 Pi CLI 会话同步依赖 Sidecar `fs.watch(..., { recursive: true })` + Go 侧 `window.OnFocus` 兜底刷新；不要只靠启动时一次 `initialize`。
- **图标资源白名单**：图标全部来自 `desktop/native/assets/icons/*.svg`（编译期 `embed`），新增 UI 图标前先核对目录中是否存在对应 SVG。

## 5. 建议使用的 skill

- **`refactor`**：在清理 `desktop/native/` 内部旧 MiniCode 残留文件、重命名模块（`minicode.desktop`）和拆解 `settings.go` 时调用，确保每步小步重构并持续跑测试验证。
- **`test-value`**：在整理、删减旧 MiniCode `*_test.go` 并为 Pi Sidecar / 多窗口 / Fork / 扩展弹层补充高价值测试时调用。
- **`emil-design-eng` / `make-interfaces-feel-better`**：在继续打磨 ChatGPT 风格微交互、右侧工作台精简和动效细节时调用。
- **`discuss`**：在决定升级 MyGo 方案或设计 v2 会话树（`/tree`）交互前调用，先对齐边界再动手。
