# Changelog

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
