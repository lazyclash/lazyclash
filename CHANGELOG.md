# Changelog

## v0.4.0

### 简体中文

**升级提醒**

- 撤销旧 TUN 授权需确认，开启整机 TUN 需另行授权。
- v0.2.0 及更早版本请通过原安装渠道更新。

**新增功能**

- 支持 Mihomo 原生 TUN，首次授权后可热切换，无需重启内核。
- 支持 KDE Plasma、GNOME 等桌面的系统代理，无需 Python 或 Qt 绑定。KDE 首次启用后，仍然直连的应用需重新打开。
- 支持按域名配置 DNS 上游，分别查询系统和 Mihomo 的解析结果。[#10](https://github.com/lazyclash/lazyclash/pull/10) by [**@jeffusion**](https://github.com/jeffusion)
- 支持自动原地升级，保留原有内核、配置和运行状态，支持失败回滚和中断恢复。用户实例和系统实例独立升级。[#12](https://github.com/lazyclash/lazyclash/pull/12)
- 支持复制多种 Shell 的代理命令。已安装 Shell 集成的用户，请在「终端代理」中更新集成并重开终端。
- 支持点击节点卡片右上角单独测速，点击卡片主体切换节点。

**优化与修复**

- 优化图形终端的流量图展示。
- 改善 SSH 环境下的鼠标操作体验。
- 修复部分 systemd 用户会话中 TUN 启动失败的问题。
- 修复缺少 IPv6 出口时的 TUN 连接问题。
- `lazyclash off` 现在会清除当前终端的代理地址，包括手动设置的地址。

### English

**Upgrade notes**

- Revoking existing TUN grants requires confirmation. Host-wide TUN requires separate approval.
- On v0.2.0 or earlier, update through your original installation channel.

**New features**

- Added native Mihomo TUN with live switching after initial authorization, without restarting the core.
- Added system proxy support for KDE Plasma, GNOME and other desktops without Python or Qt bindings. On KDE, reopen applications that still connect directly after first use.
- Added domain-specific DNS upstreams and independent queries through system and Mihomo resolvers. [#10](https://github.com/lazyclash/lazyclash/pull/10) by [**@jeffusion**](https://github.com/jeffusion)
- Added automatic in-place upgrades with rollback and interruption recovery, preserving the existing core, configuration and service state. User and system instances upgrade independently. [#12](https://github.com/lazyclash/lazyclash/pull/12)
- Added support for copying proxy commands for multiple shells. If you use shell integration, update it under Terminal proxy and reopen your terminal.
- Added individual node latency testing. Click the top-right corner of a node card to test latency or the card body to switch nodes.

**Improvements and fixes**

- Improved traffic charts in graphics-capable terminals.
- Improved mouse handling over SSH.
- Fixed TUN startup failures in some systemd user sessions.
- Fixed TUN connectivity on hosts without an IPv6 route.
- `lazyclash off` now clears proxy addresses in the current shell, including manually configured ones.

## v0.3.0

### 简体中文

v0.2.0 及更早版本的内置更新器只识别 `.tar.gz`，无法安装新版的单文件 `.gz` 包。请通过[原安装渠道](https://lazyclash.pages.dev/guide/updates/)手动升级一次。

- 订阅保存后在后台校验，每个订阅可单独设置下载方式。
- 按需下载并复用已校验的 GEO 数据，可查看下载进度、取消或重试。
- 在临时 Bash 中立即启用终端代理，输入 `exit` 返回原会话。
- 各代理端口可单独开关，关闭时保留端口号，也可随机选取可用端口。
- 支持点击定位光标、跨行选择文本和隐藏滚动条。
- 首次安装时显示下载速度和预计剩余时间。
- 支持读取 systemd 219 的服务状态。

### English

v0.2.0 and earlier cannot install the new `.gz` files. [Update once via your original install method](https://lazyclash.pages.dev/en/guide/updates/).

- Validate profiles in the background and set a download method per profile.
- Reuse verified GEO files. Track, cancel or retry downloads.
- Open a proxied Bash session. Type `exit` to return.
- Toggle proxy ports without losing values, or pick a free port.
- Click to move the cursor, select text across lines or hide scrollbars.
- See download speed and ETA at setup.
- View systemd 219 service status.

## v0.2.0

- 简化首次安装，支持断点续传和重复安装检测。首次安装 Mihomo 可沿用安装脚本选定的镜像。
- 开启终端代理时可一并启动 Mihomo，终端和系统代理可共用绕过规则。
- 新增出口 IP 归属地、IPPure 风险等级和可选的 Nerd Fonts 图标。
- 卸载时自动停止 Mihomo 并关闭自启，保留订阅和通用设置。非交互卸载需加 `--yes`。

- Resume downloads, detect duplicate installs and reuse the same mirror for Mihomo setup.
- Start Mihomo with the terminal proxy and share bypass rules with the system proxy.
- View IP location and IPPure risk levels, and opt into Nerd Fonts icons.
- Uninstall stops Mihomo and disables autostart but keeps profiles and settings. Scripts need `--yes`.

## v0.1.0 - 2026-12-18

### 首次发布

lazyclash 是 Linux 上的 Mihomo 终端客户端，支持本地和 SSH 远程管理。

[安装指南](https://lazyclash.pages.dev/guide/start/) · [在线演示](https://lazyclash.pages.dev/#demo)

### Initial release

lazyclash lets you manage Mihomo from a Linux terminal, locally or over SSH.

[Installation guide](https://lazyclash.pages.dev/en/guide/start/) · [Interactive demo](https://lazyclash.pages.dev/en/#demo)
