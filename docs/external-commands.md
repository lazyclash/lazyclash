# 外部命令与替代方案

下面按调用场景列出 lazyclash 及随包脚本会直接启动的程序。只有进入相应功能时才需要对应工具。内核、外部编辑器和用户自己的 Shell 启动文件还可能运行其他程序。

有标准 D-Bus 总线时，读取服务状态无需启动命令行工具。准备配置校验目录也无需安装 `cp`。两项改动都复用了已有依赖或 Go 标准库。systemd 托管仍需要 `systemctl`，配置校验仍需要所选版本的 Mihomo。

## 已改用 Go 的路径

| 原调用 | 当前实现 | 取舍 |
| --- | --- | --- |
| `/bin/cp -R -P` 复制 `mihomo -t` 的校验输入 | [`os.Root`、`fs.WalkDir` 和 `io.CopyN`](../internal/mihomo/validation_assets.go) | 用标准库限定读写范围，分段响应取消。文件名无需拼入命令行，避免参数长度限制。 |
| `systemctl [--user] show` 读取管理器版本、状态、服务归属和进程 | [systemd D-Bus 属性](../internal/service/systemd_properties.go) | 复用桌面代理已依赖的 `github.com/godbus/dbus/v5`。一次读取服务属性，只取需要的字段并校验类型。 |
| `loginctl show-user UID --property=Linger` | 同一 D-Bus 库读取 logind 的 `User.Linger` | 只查询当前普通用户。无法确定时保留未知状态，开启自启前仍须确认。 |

校验副本跳过顶层 `cache.db`、`.cache` 和各层的套接字、管道、设备。符号链接先按原值复制，再由[候选目录校验](../internal/app/geo_candidate.go)重定位指向运行目录内部的绝对链接，处理断链并拒绝越界或循环。普通用户在 Go 进程内复制。系统实例通过 `/proc/self/exe` 启动一次性进程，清空附加组并切换到服务的 GID 和 UID 后再遍历文件。这样无需让服务账号执行只允许 root 读取的管理程序，也不会把仅 root 可读的内容转交给服务。

[总线连接](../internal/dbusconn/dial.go)使用指定的本地 Unix 套接字。用户服务读 `$XDG_RUNTIME_DIR/bus`，认证前核对对端 UID。系统服务和 logind 读 `/run/dbus/system_bus_socket`。服务的 D-Bus 读取路径忽略环境中的总线地址，不会自动运行 `dbus-launch`。缺少标准入口时保留对应的 `show` 或 `show-user` 命令。连接被拒、超时、取消、身份不符或属性异常时，直接返回错误或未知状态。协议见 [systemd 管理器与单元](https://www.freedesktop.org/software/systemd/man/latest/org.freedesktop.systemd1.html) 和 [logind 用户属性](https://www.freedesktop.org/software/systemd/man/latest/org.freedesktop.login1.html)。

## 保留的运行时命令

| 场景 | 程序与参数 | 可选方案及保留理由 |
| --- | --- | --- |
| [内核校验](../internal/mihomo/config.go)与[托管运行](service-scopes.md) | Mihomo `-v`、`-t -d … -f …`、`-d … -f …` | Go 可以预检配置结构。实际解析、版本和代理行为由安装的内核决定，继续用该内核验收。 |
| [systemd 管理](../internal/service/systemd.go) | `systemctl` 的 `start`、`stop`、`restart`、`try-restart`、`enable`、`disable`、`--runtime disable`、`daemon-reload`、`reset-failed`，用户实例加 `--user`。另有 `loginctl enable-linger UID` | 可继续使用 godbus，或引入 [github.com/coreos/go-systemd/v22/dbus](https://pkg.go.dev/github.com/coreos/go-systemd/v22/dbus)。写操作涉及作业完成、失败反馈、启用链接和重新加载，linger 涉及交互授权，保留系统工具处理。 |
| [创建系统账号](../internal/service/system_identity.go) | `useradd --system`，缺少时用 `busybox addgroup` 和 `busybox adduser`。`nologin` 只查找路径并设为登录 Shell | `os/user` 已用于查询。账号分配、锁和系统策略由发行版工具处理，避免直接写账号数据库。 |
| [普通用户的管理员确认](../internal/service/tun/approve.sh) | `sudo -- sh -c` 运行固定脚本，使用 `id`、`mkdir`、`stat`、`mktemp`、`cat`、`sha256sum`、`chmod`、`env`、`rm`、`rmdir`。发行版另用 `curl`、`cmp` 核对摘要 | `os`、`crypto/sha256` 和 `net/http` 可实现单项操作。必须先由受信任的入口独立核验镜像，才能以 root 执行该镜像。保留一次性脚本和前台确认。 |
| [交互式子 Shell](../internal/proxy/shellproxy/subshell_linux.go) | 已核实的 Bash、Zsh、Fish `-i`，临时模式用 `/bin/bash --noprofile --rcfile … -i` | 子进程不能直接更改父 Shell 的环境。保留用户选择的解释器和会话边界。 |
| [外部编辑器](../internal/editor/editor.go) | 用户设置、`$VISUAL`、`$EDITOR`，再按 `nano`、`vi`、`nvim`、`vim` 选择 | 已用 `google/shlex` 拆分参数，直接传文件路径。内嵌编辑器会改变用户的编辑流程。 |
| [打开镜像说明](../internal/tui/mirror_guide.go) | 本地非 root 图形会话里用 Linux `xdg-open` 或 macOS `/usr/bin/open` | Linux 也可选[桌面门户 OpenURI](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.OpenURI.html)。保留系统默认浏览器入口，打开失败或远程会话可复制固定链接。 |

下列内部入口复用 lazyclash 自身，不增加安装依赖。`__service` 负责 `prepare`、`ready`、`cleanup`、`supervise` 和 `exec-core`，`__core-permission` 完成一次性授权，`__copy-validation-assets` 处理系统实例的降权复制。`__shell` 包含会话附加、就绪检查、认证、结束和异步卸载。客户端[自更新](../internal/selfupdate/install.go)会运行候选程序的 `--version`。

## 脚本、依赖与开发工具

- [Shell 钩子](../internal/proxy/shellproxy/scripts)用 `mv` 原子提交回执，用 `rm`、`rmdir` 清理。Zsh 还可用 `printenv` 检查变量，Fish 用 `date +%s` 计时。手动复制的带认证 POSIX 和 Fish 命令使用 `sh`、`stty`、`grep -Eq` 完成隐藏输入和格式检查。文件操作可调用 Go 帮助进程，代价是每次同步都要启动客户端。
- TUI 依赖中的 colorprofile 和 Bubble Tea 在 tmux 环境会探测 `tmux info` 和 `allow-passthrough`。Bubbles 的剪贴板依赖会按环境查找或调用 `wl-copy`、`wl-paste`、`xclip`、`xsel`、`termux-clipboard-get`、`termux-clipboard-set`、`powershell.exe`、`clip.exe` 等，macOS 下使用 `pbcopy` 和 `pbpaste`。应用显式的终端剪贴板请求使用 OSC 52。
- [npm 启动脚本](../packaging/npm/lazyclash)使用 `sh`、`uname -m` 和 `readlink -f` 选择平台二进制。[Homebrew Cask](../packaging/lazyclash.rb.in) 同样用 `/bin/sh` 执行[安装检查](../packaging/preflight.sh)，其中用 `tr` 清理显示文本。这些步骤发生在 Go 程序运行前。

开发、发布和验收还会用到下表中的工具。具体命令随操作系统和所选用例变化，环境要求见[验证指南](verification.md)。

| 任务 | 主要工具 | 可替换部分 |
| --- | --- | --- |
| [编译和缓存](../scripts/project-go) | Make、Python 3、Go、`du`，macOS 上还可用 `diskutil` | 文件遍历可用 Go 标准库，统计实际占用还要处理稀疏文件和平台差异。 |
| [打包和发布](../.github/workflows) | Git、GoReleaser、`gh`、`curl`、`jq`、`sha256sum`、`openssl`、`gzip`、`tar`、Homebrew、Ruby、npm、Node.js | 下载、JSON、摘要和归档都能用 Go 标准库实现。渠道验收仍要运行对应的包管理器。 |
| [隔离及端到端测试](../scripts) | `ssh`、`sshd`、`orb`、`mac`、QEMU、`sudo`、`unshare`、`systemd-run`、`systemd-analyze`、`journalctl`、`ip`、`ss`、`setfacl`、`dbus-run-session`、`gdbus`、`dconf`、`gsettings` 及各种 Shell | 保留系统工具作为独立观察者，交叉检查 Go 代码读到的服务、网络、进程和桌面状态。 |
