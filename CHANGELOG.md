# Changelog

## v0.4.0

### 简体中文

普通代理自动原地升级。旧 TUN 授权不会转为整机授权。

- 从 v0.1.0 至 v0.3.0 升级时，直接更新客户端，再用原账号运行 lazyclash。普通代理保留原内核、订阅、设置、节点选择、系统代理和自启。运行中的内置监护服务会短暂重启。系统实例需由管理员单独运行一次。
- 已开启旧版 TUN 或仍有单用户授权时，请在终端确认切回普通代理。撤销旧授权需要 sudo。取消或无法交互时保留原状。以后开启整机 TUN 需另行授权，影响其他用户和系统服务。
- v0.2.0 及更早版本请通过原安装渠道更新客户端。核验失败时请保留原文件，用原账号检查安装和服务归属。

- Linux 使用 Mihomo 原生 TUN。首次开启需管理员确认，之后可以热切换。关闭仍保留授权。修复部分 systemd 用户会话继承额外权限导致 TUN 启动失败的问题，以及缺少 IPv6 出口时的连接问题。
- KDE Plasma 和 GNOME 等桌面无需 Python 或 Qt 绑定即可设置系统代理。开启会替换现用代理，关闭后保持关闭。KDE 首次开启后，仍直连的应用请重开。
- 支持按域名指定 DNS 上游，并可分别查询系统和 Mihomo 的解析结果。
- 可复制多种 Shell 的代理命令。已安装 Shell 集成的用户请在「终端代理」中更新集成并重开终端。`lazyclash off` 会清除当前终端的代理地址，包括手动设置的地址。
- 节点卡片右上角可单独测速，点击卡片主体切换节点。改善图形终端的流量图和 SSH 下的鼠标操作。

详见[原地升级与中断恢复](https://github.com/lazyclash/lazyclash/blob/v0.4.0/docs/permissions.md#升级到-v040)。感谢 [jeffusion 贡献 DNS 设置和查询功能](https://github.com/lazyclash/lazyclash/pull/10)。

### English

Ordinary proxies upgrade in place. TUN needs separate host-wide approval.

- Update the client and run lazyclash under the original account. Installations from v0.1.0 through v0.3.0 keep Mihomo, profiles, settings, node selection, system proxy and autostart. Running built-in supervisors restart briefly. Run the system instance separately as administrator.
- If TUN was enabled or a per-user grant remains, review the switch to ordinary proxy mode in a terminal. Revocation uses sudo. Canceling or running without a terminal leaves the old state intact. Enabling TUN later affects other users and system services.
- On v0.2.0 or earlier, update the client through your original installation channel. If verification fails, keep the files and check service ownership under the original account.

- Linux uses Mihomo’s native TUN. An administrator must approve the first activation. Later toggles take effect without a restart. Turning TUN off retains the grant. Fixed TUN startup when the systemd user manager passes on extra capabilities. Fixed connectivity on hosts without an IPv6 route.
- Set the system proxy on KDE Plasma, GNOME and other supported desktops without Python or Qt bindings. Enabling it replaces the current proxy. Disabling it leaves the proxy off. On KDE, reopen apps that still connect directly after first use.
- Choose DNS upstreams by domain and query the system and Mihomo resolvers separately. Thanks to [jeffusion for the contribution](https://github.com/lazyclash/lazyclash/pull/10).
- Copy proxy commands for several shells. If you use shell integration, update it under Terminal proxy and reopen the terminal. `lazyclash off` clears proxy addresses in the current shell, including ones you set manually.
- Click the top right of a node card to test latency or the card body to switch nodes. Improved traffic charts in graphics-capable terminals and mouse input over SSH.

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
