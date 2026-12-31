# Linux 用户与系统实例

普通用户管理自己的 `user` 实例，root 管理独立的 `system` 实例。HTTP/SOCKS 代理、服务状态、订阅和内核版本分别保存。授权后，两种实例的原生 TUN 默认都覆盖整机。

`sudo lazyclash` 选择 root 实例。普通用户首次授权、撤权、卸载或更换带权内核时，在自己的实例内通过交互式 sudo 确认。托管方式保持不变。旧 unit、manifest、命令和单 UID 授权不自动迁移。

## 作用域、路径与身份

| 项目 | 普通用户 `user` | root `system` |
| --- | --- | --- |
| systemd 托管 | 用户管理器，操作用 `systemctl --user` | 系统管理器，操作用 `systemctl` |
| 默认数据目录 | `$XDG_DATA_HOME/lazyclash`，否则 `~/.local/share/lazyclash` | `/var/lib/lazyclash/lazyclash-mihomo` |
| systemd unit 目录 | 用户配置目录的 `systemd/user/` | `/etc/systemd/system/` |
| Mihomo 运行身份 | 当前普通用户 | 每个服务专用的非登录、非 root 账号 |
| 未授权普通代理 | 当前用户权限，无额外能力 | 能力上界和 ambient 集合为空 |
| 已授权内核 | 受保护的用户专属二进制，只授予 `CAP_NET_ADMIN` | 服务以专用非 root 账号获得 `CAP_NET_ADMIN` |
| 注销后运行 | systemd 需要明确启用 linger。内置托管使用独立会话 | 独立系统实例 |
| 开机自启 | systemd 可启用 user unit。内置托管不可用 | systemd 可启用 system unit。内置托管不可用 |

默认服务名均为 `lazyclash-mihomo`。同名 user/system unit 属于不同 manager，各用自己的配置、密钥、安装记录和 `installation/runtime/control.sock`。运行目录由内核账户持有，权限为 `0700`。root 可进入系统实例的运行目录，同一 UID 的进程可进入对应的用户实例目录。CLI 和 TUI 会通过 Unix 对端凭据核对连接来自本实例的内核主进程。并存实例仍需为代理和显式启用的外部控制分配各自的监听端口。发现端口占用时会报告并保留其他实例。

systemd 后端优先通过 D-Bus 读取管理器和服务属性。用户实例连接 `$XDG_RUNTIME_DIR/bus` 并核对对端 UID。系统实例和 logind 查询使用 `/run/dbus/system_bus_socket`。缺少标准入口时，分别回退到 `systemctl show` 或 `loginctl show-user`。身份验证失败或响应异常时，服务状态查询报错，无法确定的 linger 状态保持未知。启停、重载和自启仍由 `systemctl` 执行，启用 linger 仍需明确确认。详见[外部命令与替代方案](external-commands.md)。

`SystemState=degraded` 仍可安装，只有服务名明确返回 `LoadState=not-found` 时才视为空闲。

### CentOS 7 与 systemd 219

安装和状态查询会读取当前管理器的 `Version`。systemd 219 不提供 `NRestarts`，查询时省略重启计数，仍核对主进程 PID、启动时间和自启状态。安装后还会检查 `LoadState=loaded`，加载失败时撤回本次写入的服务文件。诊断信息包含管理器版本和服务名，不显示可能含敏感信息的命令原始输出。

systemd 240 之前使用 `Type=simple`，启动限频写在 `[Service]` 中。服务路径不能包含 `$`，以防旧版管理器展开环境变量。普通用户仍需可用的 `systemctl --user` 会话。系统实例 TUN 至少需要 systemd 229 的 ambient 能力支持，旧系统可继续使用普通代理。

排查系统实例时可以运行以下命令。检查用户实例时给 `systemctl` 加上 `--user`，并使用对应用户的服务文件路径。

```sh
systemctl show -p Version -p SystemState
systemctl show lazyclash-mihomo.service -p LoadState -p ActiveState -p MainPID -p UnitFileState
systemd-analyze verify /etc/systemd/system/lazyclash-mihomo.service
```

### 实例路径

每位普通用户使用自己的 `lazyclash-mihomo.service`。数据保存在 `$XDG_DATA_HOME/lazyclash`，未设置绝对 XDG 数据目录时使用 `$HOME/.local/share/lazyclash`。注册后，两个托管后端都通过 Linux 账号家目录里的 `~/.local/state/lazyclash/registry/instance-home` 核对数据路径。更改 XDG 前，应在原环境中停止并卸载内核，再切换目录。systemd 仍核对已加载 unit 和磁盘定义。更改 `XDG_CONFIG_HOME` 后如无法管理原服务，恢复安装时的值。

root 使用系统 manager 和 `/var/lib/lazyclash/lazyclash-mihomo`，实例定位独立于调用者的 HOME、XDG 和 sudo 环境。系统路径及其祖先须受 root 保护，安装目录须可由服务账号遍历。内核运行时会隐藏 `/tmp`、`/var/tmp`、`/home`、`/root`、`/run/user`。隔离系统测试使用 `/var/lib/lazyclash` 下单独的受保护目录。

升级旧布局前，请先在原环境中用原版本关闭 TUN、撤权并卸载内核。不会将单 UID 许可转换成整机网络管理权限。

## 日常操作

安装发布内核、默认配置和所选后端的托管定义，内核保持停止。systemd 用户管理器可用时，`core start` 和 `core restart` 无需 linger。用户级开机自启需要 linger，root 的系统实例不做此项检查。`core enable` 和 `core disable` 只改变自启动，`core stop` 只改变当前运行意图。退出 TUI 不会停止内核。未启用 linger 时，如果断开终端结束了最后一个登录会话，systemd 可能停止用户服务。

```sh
# 普通用户的本机代理
lazyclash core install --core-version latest
lazyclash core start

# 管理员已将可信发行版安装到受保护的位置；这些命令操作 root 实例
sudo /usr/local/bin/lazyclash core install --core-version latest
sudo /usr/local/bin/lazyclash status
sudo /usr/local/bin/lazyclash core start
```

可在概览「代理设置」或[虚拟网卡设置](settings.md#虚拟网卡)中启用和关闭虚拟网卡。两个作用域都可在设置窗口查看网络授权状态，选择「授权并开启」或「撤销授权」。运行时显示实际状态，遇到其他实例占用或开关未生效时显示原因。首次授权和撤销授权默认选中「取消」。内核已停止时，启用设置在下次启动时生效。

## 系统部署与执行权限

系统安装在数据目录内分别保存 root 管理的内核、配置代际、manifest、事务记录和生命周期入口。安装时把当前 lazyclash 可执行程序复制为受保护的 `installation/lazyclash`，供系统实例执行生命周期命令及内置托管。摘要与所属关系检查会拒绝该副本被替换的安装。

发布目录由 root 拥有，服务账号只获得所需的遍历、配置读取和二进制执行权限。`installation/runtime` 单独归该服务账号所有，是运行缓存的可写边界。原始 Profile、订阅、密钥和事务日志不对其他用户开放。版本探测与配置校验也降至专用账号，清理附加组与 root 环境。准备校验副本时，一次性进程先降权再遍历运行目录，拒绝复制服务账号无权读取的文件。setuid/setgid 和带文件 capabilities 的内核会被拒绝。

系统 unit 使用 `NoNewPrivileges=true`、`ProtectHome=true` 和私有临时目录。systemd 240 及以上使用 `ProtectSystem=strict` 和 `ReadWritePaths=`，更早版本使用 `ReadOnlyDirectories=/` 和 `ReadWriteDirectories=`。系统服务授权后设置 `CapabilityBoundingSet=CAP_NET_ADMIN` 和 `AmbientCapabilities=CAP_NET_ADMIN`。生命周期管理和 Mihomo 执行身份分离。

在 systemd 229–232 上，`PermissionsStartOnly=true` 让启动和退出钩子以 root 运行，但只读挂载也会作用于这些钩子。仅在这个版本范围的已授权系统服务中，为钩子保留两个可写挂载路径。钩子在本实例的数据目录中原子发布 `installation/boot.yaml` 和启动诊断，在 `/var/lib/lazyclash/owners/0` 中更新系统实例的归属。两个目录均归 root 所有，专用账号仍只能写入 `installation/runtime`。其余版本和未授权的系统服务只需为运行目录配置写入例外。实现差异见 [systemd 229](https://github.com/systemd/systemd/blob/v229/src/core/execute.c#L1768-L1791)、[systemd 232](https://github.com/systemd/systemd/blob/v232/src/core/execute.c#L2049-L2062) 和 [systemd 233](https://github.com/systemd/systemd/blob/v233/src/core/execute.c#L1996-L2007)。

## TUN 策略、冲突与清理

普通用户初始路径为数据目录中的 `installation/mihomo`。获得授权后，执行路径切换到 `/var/lib/lazyclash/cores/<uid>/mihomo`。每位用户有一份正式内核，根目录和文件由 root 保护，通过 ACL 限制执行范围。系统实例保持原安装路径。普通代理和授权内核的启动策略见[首次授权与撤权](permissions.md#普通用户首次开启)。

运行中的内核热切换 TUN，服务注册和正常开关时的 PID 保持不变。已经通过 TUN 建立的连接在关闭时可能断开。停止时只保存策略。订阅、路由模式、端口和内核更新保留已确认的策略。

用户和系统实例都会在创建网卡前[自动检测 IPv6](settings.md#代理设置)。仅接管 IPv4 时，IPv6 流量沿用系统路由，可能绕过代理。

同一网络命名空间只允许一个受管 TUN。归属绑定 UID、安装 ID、服务、内核 PID 和启动时间。所有实例都必须先关闭原 TUN 并确认资源释放，才能由另一实例接管。只停止服务会保留原策略，下一次启动仍会尝试恢复。冲突时保留普通代理并显示占用者。

Mihomo 根据生效配置创建网卡、路由和 DNS 劫持。lazyclash 核对操作阶段、实际网卡及路由。无法确认资源已释放时将阻止新的接管，保留记录供检查。[切换和异常恢复](runtime-lifecycle.md#tun-的启动与退出)

## 内核托管与管理事务

systemd 的 user 和 system unit 直接运行各自的内核，负责 cgroup、异常重启、停止超时和自启动。`ExecStartPre`、`ExecStartPost`、`ExecStopPost` 调用实例的生命周期入口，在普通代理就绪后协调原生 TUN。两种作用域都不需要另一套网络服务。

无 systemd 的新安装使用内置托管。`lazyclash-watch` 仅在运行实例期间存在，核验进程身份并在异常退出后限频重试。带文件能力的 exec 可能清除父进程死亡信号。下次管理时，监护进程如已消失，会独立核对启动标识、会话、命令行、UID、能力、控制套接字对端和 pidfd。归属不明的进程会保留并报告。

首次安装通过 systemd 启动标志选择后端，后续读取安装记录。管理器短暂失联会报告错误。内置托管要求 `pidfd_open` 与 `pidfd_send_signal`。内置系统实例还需要专用非登录账号，以及 Linux 5.12 起提供的递归只读 `mount_setattr` 和私有挂载命名空间。TUN 需要可用的 `/dev/net/tun` 和服务能力上界。自动重定向还需要 Mihomo 对应的防火墙功能。IPv6 依据配置和实际出口检测启用。

CLI 和 TUI 共用 `internal/app` 用例。普通错误由当前调用回滚，中断后的事务由后续管理调用恢复。管理员进程如被强制终止，按[权限故障与恢复](permissions.md#权限故障与恢复)核对暂存区。两种托管后端均能独立处理内核退出。显式停止优先于恢复。

## 打包与验证

[`make package`](verification.md#客户端发行包) 在 `bin/packages/` 生成 Linux/amd64、Linux/arm64 的 `.gz` 文件与 SHA256SUMS。每份 `.gz` 直接压缩 `lazyclash` 可执行文件。离线安装时，校验并解压后用 `install` 复制到目标目录。Mihomo 由安装用例下载或从明确选择的本地文件安装。

双作用域验收使用 `scripts/service-scopes-e2e.sh VM /absolute/packaged/lazyclash /absolute/vm/mihomo`。测试在专用 VM 中隔离目录、服务名和端口，验证真实 TUN 的 HTTP/DNS、异常恢复和停止清理。内置托管另有 Linux 验收入口。[验证说明](verification.md)
