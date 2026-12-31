# Linux 系统代理

在本地图形桌面打开 lazyclash，进入「概览 → 代理设置」或「设置 → 代理设置」。**系统代理开关表示桌面是否指向当前 lazyclash**。它只影响遵循桌面代理的应用。终端代理和虚拟网卡各有独立开关。

| 看到的开关 | 点击后的结果 |
| --- | --- |
| 关闭 | 启用 lazyclash，直接替换当前手动代理、PAC 等配置 |
| 开启 | 关闭系统代理。此前使用的代理不会重新启用 |

点击齿轮可以查看实际桌面和代理模式。手动代理会显示可安全识别的地址，协议指向不同目标时分别列出。PAC 只显示模式。若只想停用当前的其他代理，在详情中选择「关闭系统代理」。**关闭无需安装或启动 Mihomo。**

启用需要已运行的 Mihomo 允许本机免认证访问混合端口。可在「内核配置 → 代理端口」检查。退出 TUI 不会关闭代理。

## 桌面支持

Linux 版本是纯 Go 单文件，无需安装 Python、桌面语言绑定或额外的命令行工具。桌面本身需要提供可用的配置后端与用户 D-Bus 服务。

| 桌面 | 使用的设置 |
| --- | --- |
| KDE Plasma 5、6 | KConfig 的 `kioslaverc`，提交后通知 KIO |
| GNOME、Cinnamon、[MATE](https://github.com/mate-desktop/mate-control-center/blob/fa8342e70a00e64f8dc80d0440c2807381bbe961/capplets/network/mate-network-properties.c#L37-L80)、Budgie、Unity、Pantheon、UKUI | 识别 `org.gnome.system.proxy` 和各协议子 schema，要求标准 dconf 用户库、可用的写入服务和未锁定的代理键 |
| Deepin DDE | 使用 `com.deepin.wrap.gnome.system.proxy`，额外核对正在运行的 [Network1 服务](https://github.com/linuxdeepin/dde-network-core/blob/54bb16d6b2d20724c4b709a429e9b241ae15fd78/network-service-plugin/src/session/networkproxy.cpp)返回的模式、端点和绕过项，检查扩展认证开关 |
| Xfce、LXQt、LXDE、COSMIC 及其他未确认后端的桌面 | 无法可靠地设置整个桌面代理，可使用终端代理或应用自身的网络设置 |

支持活动的本地 Wayland 和 X11 登录，包括 Wayland 下的 Xwayland 终端。请使用当前账号直接打开的桌面终端。SSH、sudo、pkexec、tmux 和 screen 无法可靠确认当前操作的是哪个图形登录。同一账号的多个登录可能共用代理设置。

Budgie、Unity 和 Pantheon 也可能注册 `org.gnome.Shell`。只有桌面标识一致，且用户总线确认该名称和对应桌面服务属于同一进程时，才接受这个兼容名称。仅凭 `com.canonical.Unity` 无法识别 Unity，[Ubuntu Dock](https://github.com/micheleg/dash-to-dock/blob/ubuntu-dock/launcherAPI.js#L54-L65) 也会注册这个名称。

**KDE 首次开启**时，如果某个应用没有跟随变化，请重开这个应用。部分版本的 libproxy 在应用启动时找不到 `kioslaverc` 就不会监听后续创建的文件。关闭会保留文件并明确写入 `ProxyType=0`。已经打开的连接可能仍走旧路径，个别客户端处理通知前发出的新请求也可能使用旧设置。可用新请求复核。

应用如果使用自己的代理、环境变量、浏览器策略或不支持对应的桌面后端，也可能保持直连。了解[实现选择和兼容性边界](desktop-proxy-design.md)。

## 内核生命周期

- 启动、刷新或切回支持焦点事件的终端时，概览和设置页从桌面读取实际状态。需要时可按 `Ctrl+R` 手动刷新。命令行沿用 `lazyclash status --json`。
- 主动开启后，端口变更和[绕过规则](settings.md#绕过规则)仅同步到本实例最近写入且仍保持原样的桌面设置。发现外部修改就停止自动写入。改回相同地址或重启程序都不会让自动同步重新生效。
- 在可用的本地桌面上停止或卸载内核时，如果这些条件仍成立，系统代理会关闭。重新启动内核不会主动启用已关闭的代理。重启期间暂时无法确认监听地址时，会保留当前配置。
- 通过 SSH 操作内核时，桌面设置保持不变。下次在本地图形会话读取状态时，才会根据确认的运行情况同步或关闭。客户端退出、内核异常退出到下次检查之间可能暂时无法联网。
- 关闭 lazyclash 设置的代理会尽量恢复原有地址、认证开关和例外，但模式保持关闭。关闭由其他程序设置的代理仅修改启用模式。已保存的 PAC URL 和认证凭据不参与写入。

## 常见问题

| 提示或现象 | 处理建议 |
| --- | --- |
| 无法确认会话或显示服务 | 使用活动桌面的本地终端，检查同账号是否有多个活动的图形登录 |
| 桌面会话冲突 | 先核对登录桌面和终端中的桌面标识。如果有 `busctl`，可用 `busctl --user list` 查看 `org.gnome.Shell` 的 PID。Budgie 对照 `org.buddiesofbudgie.BudgieScreenshot`，Unity 对照 `com.canonical.Unity`，Pantheon 对照 `io.elementary.gala`。若名称分属不同进程，退出冲突的桌面登录后再试 |
| 代理配置已锁定或权限异常 | 在桌面设置中核对策略。检查配置及父目录的所有者、写入权限和 ACL，保留管理员限制 |
| 正在使用 `kioslaverc` | 关闭正在编辑代理的设置窗口再试 |
| GSettings 或 dconf 不可用 | 检查桌面代理 schema、用户 D-Bus 和 dconf 服务。确保桌面和终端使用相同的配置目录和标准用户数据库 |
| 无法安全保存当前配置 | 在桌面设置中检查带认证信息的地址、特殊格式或不可识别的例外 |
| 设置已保存但通知失败 | 核对桌面设置，重开仍使用旧代理的应用 |
| 内核变更成功，桌面同步失败 | 核对混合端口、系统代理详情和当前登录，按需用开关切换 |

## 重跑验收

从仓库根目录执行。常规 Go 测试不修改真实桌面。原生客户端仅供集成测试，CMake 会按可用的 GIO、Qt 和 KF 开发包构建对应客户端。`dconf` 命令可用于额外的策略编译和认证开关测试。安装 `setfacl` 后会增加文件和目录 ACL 验证。隔离测试还会使用 `dbus-run-session` 和 GIO 的桌面代理解析器。在最小环境中检查 `glib-networking` 是否提供了对应模块。Plasma 5 可优先选择 `kio_client` 测试。

```sh
export CGO_ENABLED=0
out=$(mktemp -d)
cmake -S internal/proxy/sysproxy/testdata -B "$out"
cmake --build "$out"
go test ./internal/proxy/sysproxy -count=1
LAZYCLASH_TEST_DESKTOP_CLIENT="$out/qt_client" go test ./internal/proxy/sysproxy -run '^TestQtLockInteroperability$' -count=1 -v
LAZYCLASH_TEST_DESKTOP_PROXY=isolated LAZYCLASH_TEST_DESKTOP_CLIENT="$out/gio_client" \
  go test ./internal/proxy/sysproxy -run '^Test(GnomeSessionIntegration|DconfWriterUsesTheObservedDatabase)$' -count=1 -v
```

以下测试会修改当前账号的桌面设置。仅在一次性的本地图形登录中运行，选择对应桌面的命令。测试结束核对控制中心的原设置和临时服务清理情况。

```sh
# GNOME 或采用相同 schema 的桌面
LAZYCLASH_TEST_DESKTOP_PROXY=session LAZYCLASH_TEST_DESKTOP_CLIENT="$out/gio_client" \
  go test ./internal/proxy/sysproxy -run '^TestGnomeSessionIntegration$' -count=1 -v

# Plasma 5 和 6 共用一个入口，可将 qt_client 换成 kio_client
LAZYCLASH_TEST_DESKTOP_PROXY=plasma LAZYCLASH_TEST_DESKTOP_CLIENT="$out/qt_client" \
  go test ./internal/proxy/sysproxy -run '^TestPlasmaClientIntegration$' -count=1 -v

# 用本地已有的 Mihomo 可执行文件运行真实用户服务。按实际环境选择客户端
go build -o "$out/fixture" ./scripts/fixture
export LAZYCLASH_TEST_FIXTURE="$out/fixture" LAZYCLASH_TEST_MIHOMO=/absolute/path/to/mihomo
LAZYCLASH_TEST_DESKTOP_TRAFFIC=1 LAZYCLASH_TEST_DESKTOP_CLIENT="$out/gio_client" \
  go test ./internal/app -run '^TestLiveDesktopProxyTraffic$' -count=1 -v -timeout 45m
```

- 在隔离账号中分别从无文件、已有文件但没有 `ProxyType` 和已有 `ProxyType=0` 开始。首次创建时对比早已打开和之后打开的应用。复测同进程切换可使用已存在的文件。在真实流量用例中用 `LAZYCLASH_TEST_DESKTOP_CLIENT="$out/kio_client:$out/qt_client"` 可同时观察两个客户端。
- 同一客户端进程使用新 URL，验证直连 → 混合端口 A → 端口 B → 关闭后直连，再复开和关闭。用虚拟机非回环地址上的源站与 Mihomo `/connections` 核对每个请求。分别记录第一次请求和后续结果。
- 浏览器实测可将 `LAZYCLASH_TEST_DESKTOP_CLIENT` 设为 `internal/proxy/sysproxy/testdata/` 下 `firefox_traffic.py` 或 `chromium_client.py` 的绝对路径。换端口时，Chromium 可能先报 `net::ERR_PROXY_CONNECTION_FAILED`。测试记录这次失败，保持同一标签页，用新 URL 复查。每次设置变化后须在 6 秒内确认实际路径，持续失败仍判为不通过。
- 覆盖其他手动代理和 PAC。验证启动时不改、主动打开时直接切换、关闭时模式为关。核对其他字段、例外、权限和私有记录。只改 HTTPS 地址，刷新后改回，再切换端口并停止内核，外部设置应保留。

- 验证既有的 Plasma 绕过项时，让 `lc-desktop-bypass.test` 只解析到客机的非回环 IPv4 地址，先在桌面例外中加入该域名，再设置 `LAZYCLASH_TEST_PLASMA_BYPASS=lc-desktop-bypass.test`。首次建文件的场景可用 `LAZYCLASH_TEST_CLIENT_START_ENABLED=1` 验证已开启后启动的应用。
- 另用真实 Mihomo 核对域名绕过时，先确认客机和内核能将测试域名解析到同一源站。在断网的测试机上可以同时配置客机的 `/etc/hosts` 和测试订阅的 `hosts`。先验证未加例外时请求确实出现在 `/connections`，再加入例外，核对请求到达源站且不再经过混合端口。
- 设置 `LAZYCLASH_TEST_DESKTOP_SESSION` 后运行 `TestLiveDesktopSession`。按实际桌面填入 `kde`、`gnome`、`cinnamon`、`mate`、`budgie`、`unity`、`deepin`、`pantheon` 或 `ukui`。在同账号 SSH 和 sudo Shell 下分别设置为 `none` 验证拒绝。Xfce 或 LXQt 可另设 `LAZYCLASH_TEST_UNSUPPORTED_DESKTOP=1` 配合 GIO 客户端运行 `TestUnsupportedDesktopGSettingsIntegration`。
- Deepin 可用 `LAZYCLASH_TEST_DESKTOP_PROXY=deepin-session` 运行 `TestDeepinSessionIntegration`，缺少服务时用 `deepin-no-service` 验证不开放开关。测试会用到 `dconf`、`gsettings` 和 `gdbus`。
- 可选浏览器用例使用测试机的 Python 3 标准库。Chromium 另需匹配版本的 ChromeDriver，入口为 `LAZYCLASH_TEST_BROWSER_PROXY=kde` 与 `TestChromiumClientIntegration`。Firefox 入口为 `LAZYCLASH_TEST_DESKTOP_FIREFOX=/usr/bin/firefox-esr`（按实际路径设置） 与 `TestDesktopFirefoxIntegration`，要求客机将 `lc-desktop-origin.test` 和 `lc-desktop-bypass.test` 分别解析到 `127.0.0.2` 和 `127.0.0.3`。
- 仅在已确认默认 GIO 解析器始终直连的环境使用 `LAZYCLASH_TEST_GIO_STAYS_DIRECT=1` 断言此行为。只有 FTP 直连时使用 `LAZYCLASH_TEST_GIO_FTP_DIRECT=1`。

在桌面终端中可用 `"$out/gio_client" --resolver` 查看 GIO 解析器。再用 `"$out/gio_client" http://desktop-test.invalid` 查看首选代理。查询不会访问目标站点，输出可能含代理凭据，分享前请脱敏。即使多个桌面共用 GSettings，客户端选用的解析器也可能不同。测试时应核实新连接的实际路径。
