# Pi Desktop

基于 Go ([MyGo](https://github.com/egoist/mygo), Direct3D 11) 与薄 TypeScript Sidecar (`@earendil-works/pi-coding-agent` SDK) 的原生 Pi Coding Agent 桌面工作台。

## 核心特性

- **原生多窗口与 Floating App Shell**：浅/深两套黑白极简主题（支持跟随系统），标题栏菜单栏与左侧工作区无缝融合，内容区与右侧 Git / 文件 / 终端工作台合二为一。
- **按工作区（项目）分组侧栏**：自动按目录归类历史会话、支持「展开显示 / 收起」、缺失目录灰显、移除/隐藏项目、统一自绘右键菜单与对话重命名弹窗。
- **极简输入与多媒体预览**：Ghost 风格附件按钮与固定思考深度槽位的模型选择器，支持 `@` 文件引用、`/` Pi 命令与 Skill 补全、剪贴板图片/文件直接粘贴、附件缩略图与应用内高清 Lightbox 预览。
- **与 Pi CLI 无缝共享配置与会话**：直接复用 `~/.pi/agent/` 下的 `auth.json`、`models.json`、`settings.json` 与 `sessions/`，并监听外部会话变更实时同步。

## 目录结构

- `desktop/native/`：Go 原生桌面壳（MyGo UI、自绘菜单与弹层、多窗口管理、图片解码与预览、Git / 文件工作台）
- `desktop/pi-sidecar/`：TypeScript 多会话路由器，直接调用 Pi SDK 管理 `AgentSession`、`ModelRuntime`、`SessionManager`、`SettingsManager` 与 `DefaultResourceLoader`
- `docs/`：项目架构与交接文档

## 开发与构建

前置要求：Windows、PowerShell 7、Go 1.27+、Node.js 22+。

```powershell
# 启动开发模式（首次自动安装并构建 pi-sidecar）
pwsh -NoProfile -File desktop/native/dev.ps1

# 或构建发布可执行文件（输出到 output/native/PiDesktop.exe）
pwsh -NoProfile -File desktop/native/build.ps1

# 运行构建与核心测试
npm --prefix desktop/pi-sidecar run build
npm --prefix desktop test
```
