# Pi Desktop

一个个人自用的 Pi Coding Agent 桌面客户端，目前仍是半成品。项目基于 Go ([MyGo](https://github.com/egoist/mygo), Direct3D 11) 和 TypeScript Sidecar (`@earendil-works/pi-coding-agent` SDK)，按自己的使用习惯逐步调整。

![Pi Desktop](docs/screenshots/app.png)

## 当前功能

- 原生多窗口界面，提供浅色和深色主题。
- 按工作区整理历史会话，并复用 `~/.pi/agent/` 下的 Pi 配置和会话。
- 支持 `@` 文件引用、`/` 命令与 Skill 补全、附件和多标签工作台。

功能、界面和兼容性仍会变化。这个仓库主要服务于个人使用，暂不承诺稳定版本或完整支持。

## 目录结构

- `desktop/native/`：Go 原生桌面壳（MyGo UI、自绘菜单与弹层、多窗口管理、图片解码与预览、Git / 文件工作台）
- `desktop/pi-sidecar/`：TypeScript 多会话路由器，直接调用 Pi SDK 管理 `AgentSession`、`ModelRuntime`、`SessionManager`、`SettingsManager` 与 `DefaultResourceLoader`
- `docs/`：项目架构与交接文档

## 本地开发

前置要求：Windows、PowerShell 7、Go 1.27+、Node.js 22+。

```powershell
# 启动开发模式
pwsh -NoProfile -File desktop/native/dev.ps1

# 构建可执行文件（输出到 output/native/PiDesktop.exe）
pwsh -NoProfile -File desktop/native/build.ps1

# 构建 Sidecar 并运行测试
npm --prefix desktop/pi-sidecar run build
npm --prefix desktop test
```
