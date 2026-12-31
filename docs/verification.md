# 验证指南

从仓库根目录运行命令。构建需要 Go 1.26 或更新版本、Python 3 和 Make。按用例选择本机、[测试机 tx](#tx-隔离测试) 或[专用虚拟机](#linux-虚拟机)。

## 本地检查

日常开发和验证使用主工作树的 `dev-next`。开始前用 `git status --short --branch` 核对分支和本地改动，用 `git rev-parse HEAD` 记录提交。手动验证前重新运行 `make build`，用 `go version -m ./bin/lazyclash` 核对构建版本。旧工作树的 `bin/lazyclash` 可能来自另一份草稿。

跨机器验证时使用同一份源码快照。若有未提交改动，快照也要包含相关新增文件。在两端核对传输包和复用的测试程序的 SHA-256，分别记录本机和容器的结果。对照界面时固定语言、终端尺寸、颜色模式和模拟场景。

本机优先运行编译、`go vet`、纯单元测试及其竞态检查、脚本单测和使用模拟后端的 PTY 测试。使用临时工作区和独立的 HOME、XDG 目录。当前旧内核工作机缺少 `pidfd`，依赖进程身份、真实服务、权限和网络的验证用 `tx` 的隔离容器。范围不明时也用容器。

```sh
make build
./scripts/project-go vet ./... github.com/charmbracelet/ultraviolet/...
./scripts/project-go test ./internal ./internal/i18n
python3 -m unittest discover -s scripts -p 'test_*.py'
```

`make check` 对主模块和项目固定的 Ultraviolet 依赖运行 Go 测试与 vet。`make race` 对同一组包运行竞态检测，每个包默认限时 40 分钟，慢速环境可以用 `make race RACE_TIMEOUT=60m` 调整。Python 测试覆盖分发渠道、终端画面解析、下载请求审计、Go 构建缓存和测试产物保留。

完整 Linux 套件可按包分给本机和 [tx 容器](#tx-隔离测试)。使用同一份源码和固定依赖，按包记录执行环境和结果。当前工作机的 `/dev/shm` 无法取得清理旧配置代所需的写租约，测试数据放在本地 ext4 的短路径临时目录，避免超过 Unix 套接字的路径长度。内置监护后端的注册与移除依赖 `pidfd`，仍需在 `tx` 验证。

`./scripts/project-go test`（含 `test -c`）默认对 `internal/tui` 使用 `-dwarf=false`，减少反复编译测试时写入的调试信息。其他包和正常构建不受影响。需要用调试器时，可运行 `./scripts/project-go test -c -gcflags='all=-N -l' ./internal/tui`。命令行或环境变量 `GOFLAGS` 中显式设置的 `-gcflags` 优先。

修改 Linux 系统代理时，按[桌面验收步骤](desktop-proxy.md#重跑验收)在专用账号的本地图形终端运行测试。核对首次开启、切换端口、关闭后的字段与权限、外部修改和多实例行为。用同一客户端的新请求和 Mihomo 连接记录确认实际路径。在 SSH 和 sudo 会话核对拒绝访问。

修改页面布局或长列表交互时，可以单独比较绘制、导航和追加记录的耗时与分配。对比前后版本时使用相同的机器、窗口尺寸和运行参数。

```sh
./scripts/project-go test ./internal/tui ./internal/tui/pages/{proxies,logs} -run '^$' \
  -bench 'Benchmark(DashboardFrame|ProfileNavigation|Connections5000|RulesProxyWindow5000|ProxyGridNavigation|LogAppendAndView)$' \
  -benchmem -count=3
```

`BenchmarkProfileNavigation` 在 5 个和 1,000 个订阅下交替执行 Tab 与 Shift+Tab，另测窗口在 120×32 和 121×32 之间切换。每次计入完整的模型更新，不含终端输出和异步请求。

大文档输入、规则搜索、连接筛选和连续滚动的基准与回归要点见[交互性能验证](performance.md)。

已有与宿主架构匹配的 Mihomo 时，可单独运行控制 API 和配置集成测试。将环境变量指向实际的可执行文件。

```sh
LAZYCLASH_TEST_MIHOMO=/absolute/path/to/mihomo \
  ./scripts/project-go test ./internal/mihomo/controller -run 'TestMihomo.*Integration$' -count=1 -v
```

集成测试会等待夹具的代理端口或配置规则就绪。控制接口开始响应时，内核可能仍在加载配置。探测本机 HTTP 转发时，只对启动阶段的 502 做短暂重试。

其中 `TestMihomoDNSPolicyOrderIntegration` 使用本机 UDP 应答器和 HTTP 测试服务，让两个规则集同时命中。普通域名和代理节点域名使用相反的策略顺序，分别验证原序、逆序和覆写首项后的上游选择。测试使用独立的 Unix 控制套接字，不改动系统 DNS。

在一次性的 Linux systemd 普通用户会话中，可以检查访问规则切换。先构建 `go build -o "$out/lazyclash-fixture" ./scripts/fixture`，其中 `out` 为临时目录的绝对路径。将夹具和测试程序放入同一隔离环境后运行。用例安装独立用户服务，切换局域网访问开关，核对 IPv6 绑定地址、空白名单和拒绝规则，再停止并移除服务。使用 tx 时遵守下方容器约定。

```sh
LAZYCLASH_TEST_FIXTURE="$out/lazyclash-fixture" \
LAZYCLASH_TEST_SYSTEMD_MIHOMO=/absolute/path/to/mihomo \
  ./scripts/project-go test ./internal/app -run '^TestAccessRulesWithRealSystemdMihomo$' -count=1 -v
```

分享链接转换的测试矩阵可以在 Linux 用实际 Mihomo 验证。它为十二类链接各生成一份配置并运行内核的 `-t` 检查，不启动服务或连接节点：

```sh
LAZYCLASH_TEST_MIHOMO=/absolute/path/to/mihomo \
  ./scripts/project-go test ./internal/tui -run '^TestNodeShareLinkMihomoIntegration$' -count=1 -v
```

普通用户可用真实内核检查 GeoData 跨地址复用。测试只启动临时回环下载源并执行 `mihomo -t`，覆盖两种加载模式下的 GeoSite、GeoIP DAT、缺分类补库和部分文件损坏。还会检查 DNS 过滤条件，以及内核仅给出警告就跳过的内联规则。准备三个分类互不兼容的版本后，再尝试补一个不存在的分类。检查补库失败后，三个版本仍能跨地址反复复用且没有下载请求。

```sh
LAZYCLASH_TEST_MIHOMO=/absolute/path/to/mihomo \
  ./scripts/project-go test ./internal/app -run '^TestRealGeoCandidateSharedDAT$' -count=1 -v
```

### macOS 外接构建盘（可选）

未配置外接盘的工作区继续使用原有路径。经常编译时，用 `make` 或 `./scripts/project-go` 复用同一份缓存。每次为 `GOCACHE` 或 `XDG_CACHE_HOME` 新建临时目录都会额外保留一套编译结果。

每个工作区可用未纳入 Git 的 `.build-volume` 文件指定一个外接宗卷，文件中只写 `diskutil info` 显示的 Volume UUID。先在该卷上创建专用的 `lazyclash/{go-build,go-mod,go-tmp,bin,test-artifacts}` 目录，将仓库的 `bin` 和 `.test-artifacts` 分别链接到其中的 `bin` 和 `test-artifacts`。切换前先保存已有文件，测试产物目录不能混放其他资料，会按保留规则清理。

构建和测试前会核对宗卷及链接。未挂载、换了同名盘或目录不安全时会停止。用 `./scripts/project-go env GOCACHE GOMODCACHE GOTMPDIR` 检查编译缓存、独立模块缓存和临时目录。首次使用时需下载依赖。源码、Git 和其他项目的 Go 缓存保持原位。

普通 `go` 命令不会自动读取该文件。其他工具可用 `python3 -B scripts/build_storage.py 命令 参数…` 启动，继承外接盘临时目录并关闭 Python 字节码缓存。显式输出路径仍按原样使用。脚本测试可运行 `python3 -B scripts/build_storage.py python3 -m unittest discover -s scripts -p 'test_*.py'`。

断开前先等待构建和测试结束。要恢复内置盘构建，先保存需要的外接盘文件，核对并移除仓库内的两个链接和 `.build-volume`，再恢复本地输出目录。无需删除外接盘中的文件。

## 真实终端

在装有 Go、Bash、Zsh 和 Fish 的 Linux 上，从仓库根目录运行以下命令，检查 `go run .`、`go run ./`、`go run main.go` 和有 Make 时的 `make run` 能否识别启动它们的 Shell。测试使用临时家目录，通过真实终端检查子 Shell 自动激活、退出后原会话的代理变量、手动加载、跨进程会话识别、代理开关和卸载清理，不启动 Mihomo。装有 Dash 和 `/bin/bash` 时还会检查临时 Bash 能否跳过已有的 `.bashrc`，并拒绝在 `sudo` 环境中提供临时会话。

```sh
mkdir -p .test-artifacts/shell
go build -o .test-artifacts/shell/lazyclash .
go test -c -o .test-artifacts/shell/shell.test ./internal/proxy/shellproxy
python3 scripts/shell-integration-pty.py --go-run \
  --binary .test-artifacts/shell/lazyclash --helper .test-artifacts/shell/shell.test
```

概览、设置、代理、连接、规则和日志都有独立的 PTY 脚本。以下示例在终端中运行概览测试夹具，检查中文界面在不同尺寸下的渲染与交互。

```sh
python3 scripts/overview-pty.py --lang zh-Hans --profile truecolor --scenario running
```

用 `python3 scripts/overview-pty.py --scenario desktop` 检查概览「代理设置」的整行悬停高亮。脚本在 160×45 下依次指向名称、齿轮、状态文字、开关和行内空白，核对控件配色与点击范围，并检查移出卡片后底色是否恢复。

用 `python3 scripts/overview-pty.py --scenario start-limit --profile truecolor` 在 239×54、80×24 和 160×45 检查 systemd 启动限频提示。脚本在 160×45 点击「重试」，模拟启动被拒，检查错误通知约 8 秒后消失，内核状态卡仍保留限频原因。再次重试成功后，成功通知保留约 3 秒。

用 `./scripts/project-go test ./internal/tui -run '^TestTUNSettings(Gears|Fallback)'` 验证概览和设置页的齿轮在首帧显示全部十项参数。缺少当前配置的参数时，检查补读在 150 毫秒后才显示提示，取消或读取完成后迟到的提示不影响编辑。配置已更换时，旧结果应失效，重试会打开新配置。

用 `python3 scripts/overview-pty.py --scenario tun-notices --profile truecolor` 可在 160×45 验证首次 TUN 授权提示由切换结果替换，启用和关闭成功通知各保留约 3 秒。该场景还会以 160×45、120×32 和 80×24 打开虚拟网卡设置，检查默认占位提示、用 `F1` 和悬停图标查看说明、协议栈与系统 DNS 分段选择（保留 `mips`、`native` 等原值，`auto` 表示省略 `dns-mode`）、开关、列表粘贴与自适应高度、变更审阅和恢复默认设置。确认「授权并开启」和顶部开关都进入整机确认，直接按 Enter 取消后保留草稿。在 160×45、120×32、80×24、40×24 下交替点击右上角的「表单」和按 `F2` 切回 YAML，核对标题、切换按钮和底部操作栏的位置。检查误填 `tun.enable` 时保留草稿，按 `Ctrl+S` 审阅有效改动，返回编辑和重置后仍在 YAML 模式。该场景使用模拟授权，不执行 sudo 或修改路由。

验证虚拟网卡默认值时，分别检查订阅原文、生成的 YAML 和 Mihomo 的 `GET /configs`。原文保持不变，生成的 YAML 只包含明确保存的受管字段，内核回读则可能补齐默认值。只改 MTU 后应保留高级覆写，其余九项均省略。再确认显式保存的 `false` 和 `[]` 能跨开关保留。在界面选择「恢复默认设置」并确认保存后，等待保存结束再读取当前配置，十项及两个旧网段别名都应省略，开关、授权和高级覆写保持不变。

`proxies-pty.py` 和 `proxy-providers-pty.py` 在模拟终端中应答同步输出状态查询（DECRQM），让程序按真实终端的刷新顺序处理鼠标点击。两个脚本在中文界面按「规则」「全局」「直连」定位路由模式，在英文界面按 `rule`、`global`、`direct` 定位。

「站点延迟」的四个场景覆盖默认四站的两行两列布局、闪电按钮的悬停与聚焦提示、单站和批量测试、超时与失败、增删改、拖动排序和「全部站点」列表。另用 `ip-route` 检查切换路由后，出口地址、归属地、风险系数和 IP 类型都来自最新一次查询。120×32 下悬停可查看完整归属地和被截短的英文 IP 类型，提示需避开地址。80×24 和 40×16 下检查长 IPv6 分别分成两行和三行，归属地保留州名。默认检查中英文、真彩、256 色和无色终端，使用内存后端模拟响应。结果截图包含 160×45、120×32、80×24 和 40×16。

```sh
python3 scripts/overview-pty.py --scenario websites --scenario manage-websites \
  --scenario website-diagonal --scenario website-list --scenario ip-route
```

「实时流量」的 PTY 测试按实际时间采样，检查图表是否占满卡片内宽、聚焦后六项读数是否都在时间轴下方可见。160×45 验证滚轮和 `PgDn` 能向下滚动两行看全读数，120×15 和 120×14 验证上下排列与同行显示的切换，40×16 验证窄屏简写。下面的命令覆盖正常采样、等待首帧、零速率、断流恢复和内核重启。只运行 `--scenario steady` 时，可加 `--samples 61 --png --keep-artifacts` 留下完整时间窗口的截图。

```sh
python3 scripts/traffic-pty.py --lang zh-Hans --profile truecolor \
  --scenario steady --scenario waiting --scenario zero --scenario gap --scenario restart
```

以上 PTY 脚本验证文字回退。图形路径可先运行以下测试，覆盖终端回复顺序、开关与图表独立回退、绘图区裁剪、缺测、配色和缓存。

```sh
./scripts/project-go test ./internal/tui/internal/terminal ./internal/tui/internal/graphics \
  ./internal/tui/pages/overview ./internal/tui -run 'Test(Graphics|Image|SSHStartup|Switch|Traffic|Stroke)'
```

原生截图需要在支持图形协议的终端（例如 Kitty）中直接运行夹具。下列命令使用内存后端和模拟数据，不访问真实服务。

```sh
dir=$(mktemp -d)
./scripts/project-go test -c -o "$dir/tui.test" ./internal/tui
LAZYCLASH_TRAFFIC_PTY_REPORT="$dir/traffic.json" LAZYCLASH_TRAFFIC_PTY_LANGUAGE=zh-Hans \
  LAZYCLASH_TRAFFIC_PTY_SCENARIO=steady "$dir/tui.test" -test.run '^TestTrafficPTYFixture$' -test.count=1
```

在 160×49 下等待约 60 秒，检查曲线和图形开关。缩至 80×24 和 40×16 后按 `Esc`、`Tab`、`End` 定位流量卡，确认图像不盖住坐标、时间标签或读数，放大窗口后没有残影。若能扩至 391×49，在 Kitty 中检查宽图最右侧仍持续更新，曲线经过分块边界时连续。按 `q` 退出。设置 `LAZYCLASH_SWITCH_STYLE=pixel` 复测时，开关应使用像素样式，曲线仍为图像。设置 `NO_COLOR=1` 后两者均回退到文字。

检查代理卡片时，沿用上面编译的夹具。

```sh
LAZYCLASH_PROXIES_PTY_REPORT="$dir/proxies.json" LAZYCLASH_PROXIES_PTY_LANGUAGE=zh-Hans \
  "$dir/tui.test" -test.run '^TestProxiesPTYFixture$' -test.count=1
```

在 120×32 下查看概览的「路由模式」，在 160×40 下按 `2` 查看代理页顶部。用支持 iTerm2 图形协议的 WezTerm 或 Kitty 检查选中胶囊四周的蓝灰细边。切换三种模式、移动键盘焦点和悬停时，标签应始终居中，选中块与悬停块可同时显示。

在 Termius 等使用半圆字形的终端中，分别用深浅主题检查「规则」和「直连」被选中时的两端。宽屏下整组宽 36 格，左右各留一格。上下细边仅在两端对称渐变，段与段之间不应出现色差。点击上下细边不应切换模式。缩至 80×24 检查概览中紧邻路径的分段器退回单行，路径仍完整可见。用 `NO_COLOR=1` 复测选中和焦点标记。

在 160×40 下按 `2`、`Home`、`Enter` 展开代理组。分别在开启和关闭 Kitty 图形时检查卡片。每排连同排间距共占四行，上下内边距各半行，选中竖条宽半列，两端与卡片齐平。同时支持 OSC 66 宽度和缩放时，两行文字之间和相邻卡片之间各留半行。只支持宽度或未收到有效回复时，文字相邻，卡片之间留一行。切换选中项或图形能力时，文字和点击位置应保持不变。

检查悬停测速和子组箭头，翻页后按 `Home` 返回，再在 120×35 和 120×36 之间切换，确认箭头与第二行对齐，滚动和缩放后没有残影。35 行时，首排选中竖条应延伸到排间空行的上半格，点击该行不应切换节点。

在 100×32 下进入设置，检查禁用开关、主题菜单和高级设置中的输入框。展开下拉框后，菜单外框应与触发器连在一起，选择和取消仍由原来的选项及快捷键处理。切换浅色主题，检查聚焦描边、文本选择和保存按钮。缩小窗口，使输入框、按钮或卡片滚到边缘，确认没有残留的图形盖住标题、弹窗或页脚。

单独运行关于页和安装夹具也不会启动服务。下列命令使用上面创建的临时目录。

```sh
./scripts/project-go build -o "$dir/lazyclash" .
"$dir/lazyclash" about
NO_COLOR=1 "$dir/lazyclash" about
python3 -B scripts/graphics-pty.py --binary "$dir/lazyclash" --tui-binary "$dir/tui.test"

report="$dir/first-run.json"
touch "$report.checking"
LAZYCLASH_INSTALL_PTY_REPORT="$report" LAZYCLASH_INSTALL_PTY_LANGUAGE=zh-Hans \
  LAZYCLASH_INSTALL_PTY_SCENARIO=phases "$dir/tui.test" -test.run '^TestInstallFlowPTYFixture$' -test.count=1
```

- `graphics-pty.py` 在隔离的 PTY 中模拟 Kitty、iTerm2、WezTerm 和 Sixel 应答。确认未知终端在 SSH 下分段回复 `e=T,U=1` 并通过基础查询后能显示图形。只有基础查询成功时，Rio 可根据终端版本应答兼容，未知终端保留文字。名称为 Kitty 的终端明确缺少 `U=1` 时应退回已报告的 Sixel。还覆盖仅有功能回复、tmux、无色、缺少同步更新、字符格高度不匹配和终端无应答。
- 加上 `--tui-binary` 后，会在 160×45 的概览夹具中检查 Kitty 上传的 PNG 尺寸、透明通道和图像占位符，确认只有自动模式发送矢量图标。图标可能先于第一条流量样本显示，因此从启动累计到首张图表所在帧结束。后续按帧比较稀疏更新时的图表上传像素数。打开「添加订阅」弹窗后，模拟字号变化，将字符格从 12×24 像素改为 11×23 像素，窗口改为 145×42 格。检查弹窗背后的压暗图标和关闭后恢复的图标均按新尺寸绘制。模拟 Kitty 图形探测超时后，确认程序只补发一次半圆字形查询，并在缺字时绘制像素开关。实际合成效果需在原生终端检查。
- 在 80×24 下确认猫咪与 [README](images/logo.svg) 一致，点击猫和日月，检查爱心和昼夜过渡。放大到 160×49 后再点击，检查触发位置。切出窗口后应停止动画写入，切回后只能有一个动画计时器。用 tmux 复测半块字符画，用无色模式复测线条猫。
- 在 160×49 下对照深浅主题，切换侧栏首项和末项。选中行左端平直，右端与正文相连，上下两处圆角随选中项移动。缩到 120×24 检查圆角和半行底色是否对齐，缩到 120×9 检查侧栏滚动条是否完整。用键盘和鼠标分别切页，确认焦点和点击位置不变。
- 在 160×49 下按 `a` 打开添加订阅弹窗，确认侧栏圆角、曲线、开关和进度条随背景压暗。在「设置 → 内核配置」中点击「DNS 覆写」右侧开关，检查顶部的应用提示，取消后确认原状态不变。点齿轮进入「DNS 覆写」，滚动到域名分流，点击标题栏右上角的「YAML」，再按 `F2` 返回表单，检查字段、焦点和按钮位置。缩到 80×24 后在概览定位流量图，打开抽屉，确认抽屉选区保留右边框，露出的图表保持原来的比例。用 `LAZYCLASH_REDUCE_MOTION=1` 复测即时切换和「关于」页静止状态。
- 安装夹具在 126×35 下应显示两张卡片。按 Enter 开始模拟下载，进度停在 60% 时截图，检查进度条、速度曲线和剩余留白。按 Esc 取消。重新运行时换用新的报告名。
- `./scripts/project-go test ./internal/tui/... -run 'Test(Graphic|Icon|GridEdge|Kitty|SSHStartup|About|TrafficImage|Raster|ImageTiles|InstallChart|ScrollbarImage|Animation|PanelPieces|NavigationCorner|Meter|Plot|Spinner|.*Transition|.*Backdrop|.*Motion|MirrorGuide)'` 覆盖图形位置、裁剪、动画快照、采样间断和协议降级。PTY 脚本的文字截图只能验证文字层，图形外观需要原生终端截图。

首装夹具在真实 PTY 中运行 TUI，内核、下载、订阅和服务操作由内存后端模拟。以下命令覆盖首次查询、内核与 GeoData 下载进度、下载中断、导入及首次启动重试。去掉 `--theme light` 可检查深色主题。

用 `--scenario import` 检查从结果卡进入常规订阅页后输入框自动获得焦点，成功后出现订阅卡片。用 `--scenario start` 检查结果卡默认聚焦「启动内核」，无需订阅即可启动，成功后直接显示概览。两种场景均不应出现睡猫动画。

彩色终端的 `phases` 场景检查首帧直接出现表单，版本查询期间可以展开来源菜单。160×45 和 120×32 检查双栏，80×24 检查单栏。从 160×45 依次调整到 239×54、80×24、60×20 再恢复原尺寸，检查单栏和双栏布局切换后安装按钮的位置与焦点。

GeoData 下载期间，双栏布局检查「Mihomo」在右侧「安装环境」中与「服务管理」左对齐，行末显示「已安装 ✓」，左栏操作区上方保留完整分隔线。单栏布局检查安装状态仍在最后一个文件下方。用 `slow-stall` 检查剩余时间在双栏紧跟已完成数量，在单栏与内核安装状态同排。

用 `--scenario options` 切换内核来源，核对版本号、「本地内核」的可执行文件路径和加速地址。确认「导入配置」单独说明订阅链接和本地配置文件。全屏首装直接显示居中的卡片，顶部没有品牌标识和步骤栏。默认双栏表单高 17 行，上下各留两行，手动启动提示与安装按钮同排。已有非默认配置时，右侧提示到「订阅」页管理配置。

用 `--scenario service-conflict` 检查同名服务阻止安装时的界面。确认安装向导保留进度和错误提示，按返回后没有开始安装。

手动选择「GitHub 加速」且没有历史地址时，检查输入框为空并提示填写可信的镜像地址。用 `--scenario mirror` 在 160×45、120×32 和 80×24 下检查首次安装。确认向导预选「GitHub 加速」并显示安装脚本选定的镜像地址，切回「直连」后重新查询版本。

`--scenario mirror` 和 `--scenario options` 模拟 SSH 会话，分别用鼠标和键盘打开候选镜像弹窗。检查完整网址指向当前语言的快速开始文档，打开和关闭弹窗期间始终留在全屏界面，按 Esc 或 Enter 返回后保留原加速地址。`mirror` 检查弹窗内的复制按钮，`options` 检查地址下方的复制按钮，两者发出的 OSC 52 请求都应包含文档链接。`options` 还验证返回后仍能预览下载 URL。桌面环境可用普通用户手动检查默认浏览器能否定位到候选镜像列表。

`phases` 还会点击底栏中的目标语言，检查 `L` 的位置和已查询的版本。随后按 `Ctrl+T` 隐藏底栏，用 `l` 或 `L` 切回，确认两种语言下画面都没有额外入口，再恢复底栏。检查卡片标题随 Mihomo 下载、解压、校验、安装和 GeoData 下载切换。安装完成后标题旁显示绿色 ✓。下载期间检查底栏已隐藏、取消按钮带有 `Esc` 提示且「已用时」与按钮同排靠右，进入 GeoData 阶段后核对已完成数量、四行进度和合计速率。安装结束后核对标题区的总用时、「尚未启动」及默认直连提示。用 Shift+Tab 从「启动内核」移到「导入配置」和 GeoData，确认橙色焦点跟随控件，展开详情后默认直连提示仍在，按钮位置不变。用 `success` 检查暂存完成后的 ✓ 和就绪数量，用 `slow-stall` 检查整体剩余时间在下载停滞时消失。`-download` 和 `-geodata` 分别记录这两个阶段。安装 Pillow 后可追加 `--png --keep-artifacts --output .test-artifacts/onboarding`，根据终端单元格生成截图。`-first` 显示版本查询期间的首帧，`-initial` 显示版本就绪后的表单，`-language` 和 `-hidden` 分别显示切换语言和隐藏底栏后的界面。`-result` 显示仍在首装页的安装结果，`-success` 显示返回概览后的界面。

```sh
mkdir -p .test-artifacts/onboarding
./scripts/project-go test -c -o .test-artifacts/onboarding/tui.test ./internal/tui
python3 scripts/onboarding-pty.py --binary .test-artifacts/onboarding/tui.test --test-binary \
  --lang zh-Hans --profile truecolor --theme light --size 160x45 --size 120x32 --size 80x24 \
  --scenario phases --scenario resume --scenario import --scenario start-retry
```

跨页改动可用以下脚本回放中英文操作。它们使用内存后端和真实伪终端。`empty-states-pty.py` 在 40×16、80×24 检查代理、连接、规则、日志的空状态及操作计数。`rules-pty.py` 覆盖从规则跳到代理再返回。`settings-pty.py --core-only` 覆盖分区跳转、九项内核配置的顺序和全局覆写入口。

`input-fields-pty.py` 检查输入框在 160×45、80×24、60×20、40×16 下的光标位置、清空按钮与草稿保留。在初始窗口按下中文字符的第二格并拖动，光标应停在该字符前。右键单击后仍能直接左键定位，鼠标上报保持开启。修改混合端口后，按一次 Ctrl+C 应提示再次按键将放弃改动并退出。这些输入操作都不应发出 OSC 52 剪贴板请求。

用下面的三个场景检查字段名。160×45 和 80×24 时，字段名应在输入框左侧并对齐文字行。高级设置在 60×20 和 40×16 时整组改为上方标签。两种布局中，说明图标与对应字段名都只隔一格。按 Tab 失焦、按 Shift+Tab 返回及清空内容后，标签和说明图标应保持原位，三行输入框的上边线保持完整。

```sh
python3 scripts/input-fields-pty.py --scenario website-address --scenario advanced-agent --scenario editor-command
```

`settings-pty.py --download-only` 用虚构的代理账号和密码检查「环境变量代理」。在 160×45、80×24、40×24 和 40×16 下核对完整地址和变量名，确认切换标签后地址消失。测试还覆盖镜像预览、模拟连接测试、保存和取消。分享真实终端截图前，请检查是否包含代理凭据。

`settings-pty.py --modals-only` 和 `--bind-only` 检查代理端口、用户验证、HTTP(S) 监听、允许局域网及来源 IP 限制。回放核对所有终端输出和读取次数，确认已有快照时不再读取整套监听设置，快速打开时看不到加载窗口。用户验证和 HTTP(S) 监听仍按需读取凭据。单测另用模拟时钟验证 150 毫秒后的进度提示、取消与过期结果，并检查异步地址列表不会覆盖手动输入。

`settings-pty.py --ports-only` 检查代理端口的分组和对齐、随机选号、开关悬停、停用后的端口保留、键盘焦点及保存。连续点击随机图标时，输入框、下一行和底部按钮应保持原位。测试仅短暂探测本机端口，使用内存后端。

`settings-pty.py --dns-only` 在中英文 40×24、80×24、120×36 和 160×45 终端中检查单页滚动、表单与 YAML 双向编辑、切换时标题与操作栏位置不变、域名分流、查询返回、草稿保留、保存和恢复。关闭覆写后仍可保存预设，内层「启用 DNS」不影响外层开关。模拟解析器分别覆盖「未查询」和「结果未采用」。后者仍显示系统解析结果，终端原始输出中不可出现已失效的 Mihomo 地址和耗时。测试还会检查带凭据上游的主机名和参数未出现在列表或终端输出中。

`settings-pty.py --ipv6-only` 模拟运行中的双栈虚拟网卡，后端报告修改 IPv6 需要重启。在 160×45、80×24、40×24 检查断连提示、默认返回编辑和明确确认只保存一次。单独修改全局 IPv6 时的热加载由真实内核验收覆盖。

`settings-pty.py --icons-only` 检查默认选择自动且无图形回复时显示基础图标、Nerd Fonts 预览取消与保存、预览和页头的两格间距、侧栏图标位置和菜单名居中、说明图标前的一格间距、说明图标两格都只显示提示且不触发整行设置、切回基础样式，以及切换图标时不发起字形查询。

在支持图形的真实终端里，分别用 `LAZYCLASH_ICONS=auto` 和 `LAZYCLASH_ICONS=basic` 启动同一夹具。在 160×45 下核对七个侧栏图标、概览标题、设置页说明和操作按钮。切换中英文，确认图标固定在第 3 列，菜单名各自居中。英文的 `Logs` 和 `Connections` 在切换图标样式时应保持原位。切换明暗主题，悬停并点击图标，检查焦点、禁用色和点击范围。在 80×24 下打开侧栏、输入搜索词并清除，缩放窗口和字号，检查图标是否重绘、菜单收起后是否残留。基础模式应保留其他图形组件。

截图脚本按伪终端的字符和颜色重绘画面，英文和图标共用 `--font` 指定的字体。下例使用完整的 JetBrainsMono Nerd Font Mono。检查中英文预览里的图标是否清晰，40×16 下补充字体名是否完整显示在同一行。要验证[补充字体](settings.md#图标缺失或显示为方框)的实际效果，请在本地终端打开图标预览。

```sh
python3 scripts/empty-states-pty.py --profile truecolor
python3 scripts/sidebar-status-pty.py --profile truecolor
python3 scripts/rules-pty.py --profile truecolor
python3 scripts/settings-pty.py --download-only
python3 scripts/settings-pty.py --profile truecolor --core-only
python3 scripts/settings-pty.py --profile truecolor --geo-only
python3 scripts/settings-pty.py --ports-only
python3 scripts/settings-pty.py --dns-only
python3 scripts/settings-pty.py --ipv6-only
python3 scripts/settings-pty.py --icons-only
# 保留中英文图标截图，检查图标是否显示成空方块
python3 scripts/settings-pty.py --icons-only --png --keep-artifacts \
  --font "$HOME/Library/Fonts/JetBrainsMonoNerdFontMono-Regular.ttf" \
  --output .test-artifacts/icon-review
```

macOS 和 Linux 均可检查产品启动时的终端配色。

```sh
make build
python3 scripts/theme-pty.py --binary "$PWD/bin/lazyclash" --colors-only
```

订阅导入和通知场景需要在 Linux 以普通用户运行，并指定可执行的本地 Mihomo。脚本会在临时实例中安装内核，让它保持停止，再检查真实的订阅导入、更新或通知。先将测试夹具构建到产品二进制旁边。

```sh
make build
./scripts/project-go build -o bin/lazyclash-fixture ./scripts/fixture
python3 scripts/profiles-pty.py --binary "$PWD/bin/lazyclash" --mihomo-bin "$MIHOMO"
python3 scripts/theme-pty.py --binary "$PWD/bin/lazyclash" --mihomo-bin "$MIHOMO" --notifications-only
```

`MIHOMO` 是这台 Linux 测试机上内核的绝对路径。订阅脚本会从订阅卡片的「⋯」进入「覆写」，在 160×40 终端依次保存、清空并修正无效 YAML。检查每次有效保存只发布一个配置代，错误输入留在原编辑器中，订阅原文、全局覆写和内核停用状态保持不变。加上 `--drag-only` 可单独验证卡片排序。各 PTY 脚本的 `--help` 列出可选的语言、颜色和场景。

加上 `--activation-only` 可单独验证订阅导入、重试和选用。脚本用本地 HTTP 服务分别模拟从自定义来源下载和从内置默认源加速下载，在 64 KiB 处暂停响应，检查速度降为零、已知总量时显示百分比。首次校验失败时，在 80×24 终端检查右上角提示、卡片原因和「重试」。内置默认源的第二个文件请求返回 HTTP 503 后，检查错误码只在卡片上显示一次，保留通知并打开「更改下载方式」，删除上游订阅后重试，再选用订阅。请求记录应表明只有失败的文件需要重试，校验阶段未改动运行目录。

最后让一张卡片保持在 GeoSite 下载中，再切换到需要另一份已缓存 GeoSite 的订阅。检查切换无需等待且没有新请求，并确认仍可新建、切换和编辑其他订阅。

## 客户端发行包

打包需要 [GoReleaser OSS](https://goreleaser.com/install/) v2，CI 使用 v2.20.6。普通的 `make build` 不需要它。下面的命令会清空并重建 `bin/packages/`，只生成本地快照，不会发布或更新分发渠道。

```sh
goreleaser check
make package
(cd bin/packages && sha256sum -c lazyclash_dev_SHA256SUMS)
```

macOS 上可将 `sha256sum` 换成 `shasum -a 256`。`make build`、`go install .` 和 `make package` 的默认版本均为 `dev`。默认快照的 `bin/release-meta/version.txt` 只包含 `dev`。用 `make package VERSION=v0.4.0` 在本地演练版本注入时，确认该文件和客户端的 `--version`、`-v` 均输出 `v0.4.0`。

在 Git 仓库中执行 `make build` 后，检查 `./bin/lazyclash --version` 和 `./bin/lazyclash -v` 输出相同，且与 `./bin/lazyclash about | head -n 1` 中的版本一致。开发版显示 `dev (提交号前八位)`，构建时有未提交改动应带 `-dirty`。使用 `-buildvcs=false` 构建开发版时，三处均回退为 `dev`。

每个 `.gz` 只压缩一个 `lazyclash` 可执行文件。验证两种架构的文件时，应能用 `gzip -dN` 在独立空目录中恢复同名程序。对照 `bin/release-meta/lazyclash_linux_<arch>.sha256` 核验程序摘要。npm 主包的 `LICENSE` 应与对应提交中的原文一致。两个架构包均应只含 `package.json` 和 `bin/lazyclash`。

gzip 文件头会保存程序的修改时间。GoReleaser 使用源码提交时间，避免同一版本因打包时间不同而改变摘要。复核正式构建时，用相同的提交、标签、Go 和 GoReleaser 版本在本地执行 `goreleaser release --clean --draft --skip=publish,announce`，逐一比对六份文件的 SHA-256。请使用独立的干净副本，保留原有产物以供比较。

正式[发行流程](settings.md#lazyclash-客户端更新与发布)会在草稿阶段为六份附件生成 [GitHub 构建来源证明](https://github.com/actions/attest)，证明元数据可能早于正式发布公开。标签工作流会重新下载附件，与构建产物逐一比对，用本次构建的签名证明验证工作流、标签和源码提交。快照不生成证明。

标签工作流成功后，可用有草稿访问权限的账号重新下载附件，在下载目录运行以下命令，通过 GitHub 独立复核来源。将 `approved_sha` 设为已核准的完整提交 SHA，版本号保留开头的 `v`。

```bash
version=v0.4.0
: "${approved_sha:?请设置已核准的完整提交 SHA}"
test "$(cat version.txt)" = "$version" || exit 1
sha256sum -c "lazyclash_${version}_SHA256SUMS" || exit 1
for asset in version.txt "lazyclash_${version}_SHA256SUMS" \
  lazyclash_linux_{amd64,arm64}.sha256 lazyclash_${version}_linux_{amd64,arm64}.gz
do
  gh attestation verify "$asset" --repo lazyclash/lazyclash \
    --signer-workflow lazyclash/lazyclash/.github/workflows/release.yml \
    --source-ref "refs/tags/$version" --source-digest "$approved_sha" --deny-self-hosted-runners || exit 1
done
```

在各自架构的 Linux 测试机上检查解压出的程序。`./lazyclash --version` 应输出预期版本，`./lazyclash --help` 应正常退出。将解压目录的绝对路径赋给 `PACKAGE`，在同一台测试机的项目目录中验收 Bash、Zsh 和 Fish 下的安装与 Shell 集成。

```sh
chmod 0755 "$PACKAGE/lazyclash"
python3 scripts/shell-startup-pty.py --binary "$PACKAGE/lazyclash"
```

Zsh 场景使用临时 `ZDOTDIR`，在测试进程中跳过 Debian 和 Ubuntu 的全局补全初始化，避免主机补全目录的权限询问抢占输入。测试等到用户 `.zshrc` 设置的提示符出现后，再检查会话和原有提示符钩子。

在专用 Debian VM 的[官网仓库](https://github.com/lazyclash/lazyclash.github.io)中验收系统安装。传入可信的稳定版 `.gz`，同一目录需有对应版本的 SHA256SUMS。再用 v0.2.0 的 `.tar.gz` 验证发布前的过渡期。测试需要免密 sudo、挂载命名空间和 `/usr/bin/curl`。脚本在私有挂载中临时覆盖 `/usr/local`、`/root`、`/var/lib` 和 curl，使用本地文件，不下载外部文件。检查 root 与 sudo 的安装位置、所有权、权限、更新失败后的旧版本和不安全目标拒绝行为。系统安装成功时，标准输出只有一行，中文为「已安装到 /usr/local/bin/lazyclash」，英文为「Installed /usr/local/bin/lazyclash」。

```sh
./scripts/verify-install-linux.sh /absolute/path/lazyclash_v0.4.0_linux_arm64.gz
```

客户端手动升级可在不发布软件包的情况下验证。下列测试用本地归档检查校验失败、版本不符、取消、替换后回滚和弹窗确认。Linux 验证脚本还会用独立的临时 HOME 启动测试程序，覆盖真实运行文件的原子替换、旧进程拒绝再次发布、npm 和 Homebrew 路径识别及未知位置的保护。测试用本地 HTTPS 镜像处理版本查询、校验清单和安装包请求，检查损坏的安装包不会替换原程序、切换镜像后需要重新确认，HTTP 镜像只能检查更新。

```sh
./scripts/project-go test ./internal/selfupdate ./internal/cli ./internal/tui ./internal/proxy/shellproxy \
  -run 'Test(ClientReplacement|LinuxClientImage|InstallationSource|ClientUpgrade|ClientPackage|AboutClientUpdate|StablePackageEntry|MissingClientPath)' -count=1
```

用 `TestClientUpgradePTY` 预览客户端升级弹窗。以下命令在当前终端启动隔离夹具，按 `U` 打开弹窗。检查 160×45、120×32、80×24 和 40×16 下的列表缩进、版本、镜像地址和按钮。使用 v0.4.0 的双语说明时，确认界面只显示对应语言，最小尺寸的首屏也能看到普通代理原地升级和 TUN 需要另行授权的提醒。在 40×16 下按 End 滚到底部，确认只有发行说明移动。点「下载并升级」后按 Esc 取消模拟下载。加上 `LAZYCLASH_CLIENT_PREVIEW_LANG=en` 可检查英文界面。设置 `LAZYCLASH_CLIENT_PREVIEW_SUCCESS=1` 可模拟成功，确认升级标题只出现一次，正文只说明如何使用新版本。

```sh
./scripts/project-go test -c -ldflags='-X github.com/nelvko/lazyclash/internal/version.Current=v0.3.0' \
  -o .test-artifacts/client-upgrade.test ./internal/tui
LAZYCLASH_CLIENT_PREVIEW=accelerated \
LAZYCLASH_CLIENT_PREVIEW_NOTES="$(python3 scripts/release-notes.py v0.4.0)" \
  ./.test-artifacts/client-upgrade.test -test.run '^TestClientUpgradePTY$'
```

v0.2.0 的内置升级只识别 `.tar.gz`。先验证旧客户端无法自动安装 `.gz`，原程序保持不变。用原账号重新运行官网脚本，或按原渠道升级一次。对于已支持 `.gz` 的版本，从上一正式版执行 `lazyclash upgrade --check`。核对 `source`、`installedVersion`、`latestVersion` 和 `canInstall`。用户标准路径安装应先测试取消，然后确认升级，重新启动后核对版本，并再次检查同版本不替换。npm 和 Homebrew 安装应只显示命令，分别用原包管理器完成升级。清理旧版本后新开 Bash、Zsh 和 Fish，验证终端代理仍可开关。仅替换客户端的测试应核对原 Mihomo 进程和用户配置保持不变。

按[升级步骤](permissions.md#升级到-v040)用官方 v0.1.0、v0.2.0、v0.3.0 分别安装用户和系统实例。用本地 Mihomo 导入测试订阅，选定节点，分别保留运行、停止、自启或禁用状态，直接替换客户端。核对内核 inode 和摘要、配置、选择、自启和服务状态。普通 systemd 实例保留 PID，内置监护只重启原本运行的实例。重复运行、重启和卸载应正常。Linux amd64 验收使用校验过的官方 v0.3.0 程序覆盖两个作用域。

另测已授权但未启用的单用户 TUN、正在运行的单用户及系统 TUN。拒绝、取消、无终端、JSON 输出和 sudo 失败时核对旧状态。确认后核实普通代理可用、旧授权已撤销、新整机权限未授予。篡改摘要、替换服务、打断切换后重试，检查是否恢复原状态或保留冲突现场。只在隔离环境运行这些测试。

在干净的 Linux 测试账号中分别验证最新稳定版和指定版本。检查 `~/.local/bin/lazyclash --version` 与对应标签一致，Shell 启动文件未改变，且安装目录中没有临时文件。以下命令一次选用一条。

```sh
# 中文提示（默认）
curl -fsSL https://lazyclash.pages.dev/install.sh | sh
# 英文提示
curl -fsSL https://lazyclash.pages.dev/en/install.sh | sh
# 指定版本时改用以下命令
# curl -fsSL https://lazyclash.pages.dev/en/install.sh | sh -s -- v0.2.0
```

在官网仓库运行 `npm run test:installer`，在临时目录模拟断网和损坏的发行包。测试将脚本通过标准输入交给 `sh`，用独立的伪终端验证选择、重试、取消及校验失败后保留原程序。

使用支持光标定位的终端进行在线系统安装。查询版本和获取校验清单时显示当前步骤，成功后清除，失败时保留出错步骤。下载时，首行直连显示「lazyclash v0.2.0」，使用加速站时显示「lazyclash v0.2.0 · gh-proxy.org」，第二行独立显示进度。版本号和站点以实际值为准。从低速菜单切换加速站后，菜单应消失，首行更新站点，进度条位置和长度保持不变。命中完整缓存时临时提示使用已缓存的版本。上述交互提示均不显示自动识别的架构。

进度达到 100% 后，校验和安装期间保留标题和进度。安装成功后清除这两行，在标题的位置显示「已安装到 /usr/local/bin/lazyclash」。没有额外警告时，首次下载、换源、跨次续传和命中缓存均应只留这一行。检查上方原有输出未被覆盖，前后没有多余空行。终端不支持光标移动时允许保留菜单。重试前的错误、下载来源保存失败等警告仍应可见。

无论校验清单来自 GitHub 还是镜像，SHA256 校验成功时都不输出提示。校验或安装自检失败时，保留进度，在下一行显示错误，返回非零状态。旧程序应保持不变，不得显示安装成功。普通用户的安装路径未加入 PATH 或有同名命令优先时，仍须显示操作提示。重定向标准错误或传入 `--non-interactive` 时，日志应保留查版本、获取清单、下载、校验和安装等步骤，记录各请求的站点名、带架构的完整文件名和续传字节数（如有），不含进度条或终端控制符。

只在官网仓库维护 `scripts/install.sh`。构建后检查 `/install.sh`、`/zh/install.sh` 和 `/en/install.sh` 仅默认语言不同。新版直接解压 gzip 数据，旧版只提取 `lazyclash`，两种格式都不得运行包内脚本。

在 120、80、60 和 40 列终端检查直连和加速下载。至少 40 列、9 行且支持光标移动时，标题和进度分行显示，其他情况使用紧凑的单行布局。80 列时显示进度条、百分比、下载量、速度、用时和预计剩余时间。90 列及以上在空间足够时再显示文件总大小。空间不足时缩短进度条或只保留百分比，按可用宽度省略统计信息。自定义加速站名过长时，先省略端口，仍然过长再从左侧缩短域名。实际请求和非交互日志应保留完整域名及端口。换源后重新采样，续传只估算剩余字节。检查超过一小时的显示、未知总大小及连续 5 秒未收到数据时的占位符，完成时应移除预计时间。彩色终端中已下载部分为绿色，剩余部分为灰色，下载速度的数值和单位均为青色，预计剩余时间的数值为黄色。百分比、文件大小、标签、已用时间和占位符保持原色。检查 UTF-8 终端的部分填充和下载完成时的全绿进度条，确认响应未提供文件大小时显示 `[...]`，在空间足够时仍显示已下载量和速度。

直连 GitHub 时，将发行包限速到 128 KB/s 以下并保持 8 秒。确认菜单首行显示「GitHub 直连较慢，可切换加速站」，第一项为「[1] 继续直连（默认）」，底部显示 `请选择：`，英文为 `Choice:`。中文界面中，输入的编号紧跟全角冒号。英文冒号后空一格。直接回车会继续直连。8 秒均速仅用于判断是否提示，进度行继续显示当前速度。低速菜单的选项 2 和 3 只显示站点域名。下载失败后的重试菜单将「（默认）」标在「重试直连 GitHub」后面，使用相同的输入提示。保留可信加速站提醒和「加速下载」前缀，英文为「Use mirror」。在支持光标定位的终端分别检查 80×24、60×24、40×24 和 40×8。确认换源菜单只有 5 行，黄色标出低速提示，青色标出编号与输入位置。设置 `NO_COLOR=1` 后，进度仍应刷新，进度条和提示均无颜色。确认进度条或百分比在选项上方，输入编号后等待进度刷新，数字和光标仍在最后一行。直接回车或下载完成后，菜单应自动收起。忽略提示时下载应继续，按回车换源后只请求同一版本发行包的剩余字节。

检查 `206` 响应的 `Content-Range` 与已下载位置和文件总大小一致，续传再次中断后使用新的偏移量。服务器忽略范围请求、返回 `416` 或分段不匹配时，应提示并从头下载。重新下载再次失败时，检查下次运行从两次下载中较大的有效偏移量继续。拼接后的文件必须通过原有 SHA256 校验。已选加速站或下载进度达到 90% 时不应出现低速提示。

分别在英文和中文系统中验证两个入口的默认语言，检查 `--lang zh-Hans` 与 `--lang en` 覆盖入口的默认语言，确认下载、校验和安装提示的语言一致。自动化运行可传 `--non-interactive` 禁止询问和动态进度。显式指定加速站时使用 `sh install.sh --mirror https://gh-proxy.org/ v0.2.0`，只选择可信站点。

分别验证中英文 README 和官网的加速安装命令。README 从对应语言的官网入口下载脚本，官网首页和快速开始页则通过 gh-proxy.org 下载默认分支的脚本并显式传入 `--lang`。两种命令都应通过 `--mirror https://gh-proxy.org/` 下载发行包。核对 README 中的 npm 和 Homebrew 命令与官网一致。

下载版本标记、校验清单的单次请求限时 30 秒，发行包限时 30 分钟。连接限时 8 秒，持续约 20 秒无数据时中止。版本标记最多 128 字节，校验清单最多 64 KiB，发行包最多 64 MiB。使用本地 HTTPS 夹具验证时，先返回带 512 字节正文的重定向，再返回短版本号，确认中间响应不会被误判为版本文件过大。也要检查超限的最终文件不会进入安装流程。

跨进程续传使用同一测试账号和隔离的 `XDG_CACHE_HOME`。下载中按 `Ctrl+C`，记录 `lazyclash/installer/` 下的 `.part` 文件大小。重新运行安装命令，确认脚本重新获取校验清单，续传请求从已保存的字节数开始，成功后移除对应文件。交互终端的进度应从已保存的下载量继续，无需单独显示断点位置。非交互日志仍应记录准确的续传字节数。版本、架构或校验值变化时不能复用旧文件。安装新版成功后，检查仅删除当前账号和架构下版本号更低的未完成下载。安装失败或缓存被占用时保留旧文件。缓存被其他进程锁定、路径不安全或没有 `flock` 时应使用临时目录。系统安装测试还会传入调用者的缓存目录，确认 root 只使用自己的缓存。

## tx 隔离测试

`tx` 是 Linux 测试机的 SSH 别名。按测试是否可能影响系统选择运行位置。

| 运行位置 | 适用范围 |
| --- | --- |
| 本机 | 纯单测、脚本单测、模拟终端和占用内存较多的竞态测试，例如 `./scripts/project-go test -race -count=1 -timeout=40m github.com/charmbracelet/ultraviolet/...`。 |
| `tx` 宿主机普通账号 | 在独立临时目录中编译、运行 `go vet`，或用 `-run` 指定已确认无系统副作用的单元测试，例如 `go test ./internal -run '^TestPackageDependencies$'`。 |
| `lc-test user` | 需要容器环境的 Go 测试、竞态检查、脚本或 PTY 测试，以及普通用户场景。 |
| `lc-test root` | 需要容器内 root 权限、无 systemd 的内置监护和网络隔离场景。 |
| `lc-test system` | 需要 systemd、用户服务、双账号、授权或服务生命周期的场景。 |

`tx` 宿主机使用独立的 `HOME`、XDG 目录和构建缓存。SSH 默认以 root 登录时，先切换到普通身份再执行项目命令。不要直接在宿主机安装、启停或替换 lazyclash、Mihomo，或改动已有实例、订阅、权限、网络、路由、DNS、防火墙和服务。涉及安装、权限、服务、网络或 TUN 的测试，以及无法确认副作用的测试，一律放在容器或专用 VM 中。不要把 `tx` 填入下文的 `$VM`。

当前 `lc-test` 的内存上限为 1 GiB。竞态测试被杀时先核对容器的内存事件。确认无系统副作用的包可在本机整包重跑。必须留在容器的包可降低 Go 的软内存目标，例如对 `internal/app` 单独设置 `GOMEMLIMIT=75MiB`。保留测试数据量和断言，按完整复跑结果计数，避免重复计算中断前的用例。

容器基础环境已预装 Go、Make、GCC、Git、Python、Pillow、Node.js、npm、Ruby、jq、`vi` 和 dconf 等工具，无需每次重装。部分工具及 Go 离线模块源通过 `/input/lc-test-tools-v1` 只读共享。单次容器内安装的软件随容器退出而丢弃。

用 `go env GOPROXY` 和 `go mod verify` 核对依赖。更新依赖后如遇缺包，需维护离线模块源或在宿主机编译测试程序。不要修改容器网络或覆盖共享工具目录。

安装和升级测试会检查暂存与恢复所需的磁盘空间。如果容器内提示可用空间不足，用 `df -h` 检查测试目录所在文件系统。可以逐包解压、核对摘要并运行测试程序，每包结束后释放该程序占用的空间，保留原有的安装检查。

大型测试包可按 [Linux 验证脚本](../scripts/verify-linux.sh) 的方式分开编译和执行。宿主机普通账号用 `./scripts/project-go test -c -o "$out" "$package"` 逐包编译，另跑 `./scripts/project-go vet ./... github.com/charmbracelet/ultraviolet/...`。在容器内还原包目录、所需源码和 `testdata`，进入对应目录运行测试程序。用 `-test.v -test.count=1 -test.timeout=15m` 记录通过、失败和按条件跳过的用例。完整检查要覆盖主模块和固定的 Ultraviolet 依赖。

使用容器前先执行 `ssh tx lc-test check`。该命令用预置的 Mihomo 验证隔离、双用户服务、ACL、文件能力、TUN 建卡和路由释放。通过后，按改动选择入口，将可信 Bash 脚本从标准输入传入。下例分别检查普通用户、无 systemd 的 root 环境和 systemd 用户服务。

```sh
ssh tx lc-test user <<'TEST'
set -eu
test "$(id -u)" = 1000
for tool in go make gcc git python3 node npm ruby jq vi dconf; do command -v "$tool"; done
go env GOPROXY
/input/mihomo -v
TEST

ssh tx lc-test root <<'TEST'
set -eu
test "$(id -u)" = 0
test "$(cat /proc/1/comm)" != systemd
ip link show lo
TEST

ssh tx lc-test system <<'TEST'
set -eu
systemctl is-active user@1000.service user@1001.service
runuser -u tester -- env XDG_RUNTIME_DIR=/run/user/1000 systemctl --user show-environment >/dev/null
TEST
```

- `user` 以普通账号 `tester` 运行。`root` 和 `system` 使用容器内的 root，只有 `system` 启动 systemd。两个普通账号是 `tester`（UID 1000）和 `peer`（UID 1001），没有免密 sudo。使用独立测试目录和专用服务名。
- 用户管理器已启动不代表已启用 linger。验证持久用户服务时，在当次 `lc-test system` 容器内用 `loginctl show-user tester -p Linger` 检查，按用例需要临时启用，结束后恢复。
- 可在 `tx` 宿主机以普通账号为 Linux amd64 编译测试程序，再交给容器执行。需要传入文件时，只在 `tx:/var/lib/lc-test/input/` 下为本次测试新建唯一子目录，容器通过 `/input/` 只读访问。确保目录可遍历、程序可执行。预置的 `/input/mihomo` 为 v1.19.36，需要授权时先复制到容器内的可写目录。禁止覆盖共享文件、上传真实订阅或凭据。结束后只清理自己创建的输入子目录。
- 每次调用都会创建独立的 Debian 13 容器，默认只有回环网络。把需要共享状态的准备、测试、核验和清理放在同一次调用内。退出后容器写入丢弃，输入目录保留。SSH 返回脚本退出码。自检只证明环境可用，仍须运行本次改动对应的测试。
- 同时只允许一个任务，资源上限为 1 GiB 内存、160% CPU、384 个任务和 90 分钟。入口忙时等待或改用专用 VM，不要终止其他会话或绕过锁。自检失败时保留诊断，不要在宿主机直接重试。

容器与宿主机共用内核。需要整机重启、更换内核、其他架构、真实外网或依赖 OrbStack 的完整脚本时，使用下文的专用 VM。记录实际运行环境、通过项和未覆盖项。

## Linux 虚拟机

在 macOS 上用 `orb list` 查看专用 OrbStack VM。已有测试机时，将其名称赋给 `VM`。新机可在仓库根目录执行以下命令，创建 Debian 12 测试机并准备用户服务和终端测试环境。

```sh
VM=lazyclash
orb create debian:12 "$VM"
orb -m "$VM" sh -ec '
  sudo apt-get update
  sudo apt-get install -y --no-install-recommends bash zsh fish vim-tiny python3 curl ca-certificates openssl iproute2 procps acl libcap2-bin dbus-user-session nftables unzip jq
  sudo loginctl enable-linger "$(id -un)"
'
orb -m "$VM" systemctl --user is-active default.target
```

手动测试时，在 macOS 终端运行 `./scripts/dev.sh "$VM"`，进入虚拟机后输入 `lazyclash`。每次调用都会通过 OrbStack 的 `mac` 命令在宿主运行 `go build`，再在 Linux 中启动。Go 检查 `bin/linux-<架构>/lazyclash` 的构建 ID，匹配时复用已有程序，跳过重新链接。此入口需要共享项目目录，使用虚拟机内的默认实例。输入 `exit` 返回 macOS。只有一台名称为 `lazyclash` 或以 `lazyclash-` 开头的虚拟机时，可以省略参数。

通用 Linux 检查需要普通用户、Python 3 和可通过 `vi` 调用的编辑器。在 macOS 上运行以下脚本，宿主构建对应架构的测试程序，再到 VM 中按包执行。

```sh
./scripts/verify-linux.sh "$VM"
```

如果 VM 同时具备 Bash、Zsh 和 Fish，脚本会额外构建 Linux 版 lazyclash，并通过 `TestShellIntegrationPTY` 在每种 Shell 的两个独立终端中运行。用例使用临时家目录，检查首次加载、重复开关和加载、双终端临时重定向、会话隔离、端点缺失或损坏、安装中断、端口同步、手改与撤销导出、关闭后清除六个地址和还原未手改的绕过列表。还会在交互式提示符粘贴环境变量命令，覆盖 Zsh 历史展开，检查普通命令只有六行、保留不同的大小写绕过列表，且后续端口变更不会接管手动设置。在 Bash、Zsh 以及可用的 Dash 中，还会在隐藏输入处按 Ctrl+C，检查代理环境和 Shell 选项是否保留。缺少任一 Shell 时，脚本会提示跳过这组用例，继续执行其他检查。

### systemd 和真实 Mihomo

在 `lc-test system` 容器或专用 Linux VM 中可单独核对 systemd 属性和进程计时。用户实例需启用 linger 并提供标准用户总线和系统总线。用户管理器测试会清空命令搜索路径，并设置不可用的总线地址，验证标准 Unix 套接字足以查询管理器、服务和 logind。CentOS 7 的 systemd 219 可在 root 系统实例运行以下测试。第一项查询独立服务名，系统实例还会用 `systemd-analyze verify` 检查临时生成的服务文件。第二项启动、重启并停止短时 `sleep` 服务，对照 D-Bus 与命令行报告的 PID、启动时间戳、运行标识和自启状态。两项都不会启动 Mihomo。

```sh
LAZYCLASH_TEST_SYSTEMD=1 LAZYCLASH_TEST_SYSTEMD_UPTIME=1 \
  ./scripts/project-go test ./internal/service -count=1 -v \
  -run '^TestSystemd(Manager|ProcessUptime)Integration$'
```

使用用户 manager 可用、已启用 linger 的 systemd VM。用户服务验收通过独立的测试夹具注入随机服务名、临时数据目录和本机端口，检查安装、升级、配置应用、控制 API、终端交互及退出清理。默认直连下载官方内核。需要沿用 VM 的 HTTP(S) 代理环境时，使用第二条命令。

```sh
./scripts/e2e.sh "$VM"
# 使用环境变量代理时运行
./scripts/e2e.sh "$VM" --download-method environment
```

本地安装用例启用自启并启动测试服务后，向 `core uninstall` 重定向输入 `y`，检查退出码为 2、提示包含 `--yes`、进程 PID 和自启状态保持不变。再运行 `core uninstall --yes`，核对 systemd 已卸载服务，安装目录、运行记录、停机标记和卸载日志均已清理。

局域网访问用例从虚拟机 IPv4 主路由表中读取默认路由的首选源地址。若路由未指定源地址，则读取对应网卡的主 IPv4 地址。这样即使用户 TUN 接管了到 `host.orb.internal` 的路由，macOS 也能探测虚拟机的局域网地址。关闭局域网访问时，宿主机必须连接失败（curl 返回 7），测试源站不能收到请求。开启后，宿主机必须收到 HTTP 200 和预期正文，源站恰好收到一次请求。

单独验证手动启停和崩溃重启时，将 `lazyclash-fixture` 放在产品二进制旁，`MIHOMO` 指向 VM 内的真实内核。在 VM 内运行下列命令。脚本使用临时目录、随机用户服务名和空闲端口，连续手动启停六轮、重启六次，再用 pidfd 向核对过可执行文件的临时内核发送 SIGKILL。检查自动重启五次后停止，且无需等满一分钟即可手动恢复。

```sh
python3 scripts/core-toggle-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO"
```

配置代用例在真实热加载及仅原文变化的磁盘提交后，核对当前代和上一成功代的独立原文，并用测试工具 `lazyclash-fixture` 的 `generation-stats` 操作交叉检查。该操作只读并输出 JSON，跳过事务恢复。`History` 包含正常保留的上一代，`Incomplete` 表示统计可能不完整。双作用域和内置托管用例也核对配置代数量。在隔离实例上可用 `./scripts/project-go test -count=1 ./internal/app -run '^TestGeneration(Retention|Stats)'` 复查事务保护、文件替换和引用释放。文件占用用例需要支持租约的 Linux 文件系统。

使用没有 lazyclash 配置和同名用户服务的专用虚拟机账号验证终端代理。将 `lazyclash-fixture` 放在产品二进制旁，`MIHOMO` 指向 VM 内已有的真实内核。在 systemd 上，脚本会使用真实的 `lazyclash-mihomo.service` 和用户配置目录。请使用没有现成 Fish 集成的测试账号。

运行 `python3 scripts/overview-pty.py --scenario terminal-start --profile truecolor`，在 120×32、80×24、40×16 检查启动确认、首次激活的三个选项以及取消后恢复「已关闭」且未写入剪贴板。这个场景使用内存后端。改用 `--scenario terminal-toggle` 可在 160×45、120×32 和 80×24 检查已加载集成时概览只更新开关，省略成功通知。

用 `--scenario terminal-settings` 检查终端设置和新终端默认偏好的帮助。120×32 和 80×24 下，Shell、代理状态和代理地址之间各留一行空白。40×16 下三项紧凑排列，「代理环境变量」保留全称，宽度不足时格式选择框和复制图标一起在下一行靠右显示。悬停复制图标应只显示「复制」，此时按一次 `?` 应展开详细说明。用键盘取消选择，再用鼠标切换到 Fish，核对识别到的 Shell 仍为 Bash。检查 OSC 52 只在主动复制时发送，命令不含绕过变量。

用 `--scenario terminal-integration` 检查「Shell 集成」一行在不同宽度下的状态、按钮和键盘焦点，确认移除时直接按 Enter 会返回设置。真实内核用例 `--integration-management` 依次在 Bash、Zsh 和 Fish 里安装、更新、修复和移除，检查启动文件的个人内容、其他 Shell 的集成、环境变量和内核进程。

用 `--scenario temporary-bash --scenario manual-dash --scenario manual-nu --scenario manual-credentials` 检查临时 Bash 选项、手动配置入口和复制凭据时的账号选择与取消。内核重启或热加载后，完整快照核验前应禁用复制环境变量，手动关闭命令仍可用。真实内核用例 `--temporary-bash` 从 Dash 打开临时 Bash，验证启停、HTTP 和 SOCKS 访问、启用验证后的同步、退出后原环境和启动文件保持不变。

`--cli` 在交互式 Bash、Zsh 和 Fish 中验证按需启动、重复开关、跨会话隔离、显式关闭清除继承和手改的地址、恢复未手改的绕过列表和 `off --stop`。用本机 HTTP 请求保持一条活跃连接，验证停核会给出断连提醒，空闲和重复停核时静默。它还会检查非交互调用不会启停服务，并通过本地 HTTP 服务检查用户验证和端口设置。这个场景也适用于没有 systemd 的 Alpine 测试机，会使用临时配置目录并检查内置监护进程拒绝开机自启。

```sh
python3 scripts/shell-tui-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO" --cli
python3 scripts/shell-tui-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO" --integration-management
python3 scripts/shell-tui-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO" --temporary-bash
```

下面的 TUI 验收需要 systemd。前两项通过代理请求 GitHub，最后一项使用本地 HTTP 服务。

```sh
python3 scripts/shell-tui-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO"
python3 scripts/shell-tui-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO" --missing-reference
python3 scripts/shell-tui-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO" --new-terminal-default
```

「允许局域网」用例从设置弹窗保存，在 VM 内用 `ss` 核对 Mihomo 的 TCP 和 UDP 监听，并通过 OrbStack 的 `mac curl` 从 macOS 宿主机请求 VM 内的回环 HTTP 服务。开启并绑定虚拟机网卡后应返回 HTTP 200，关闭后仅回环可用。用例同时开启所有接口并补齐临时实例缺失的 GeoSite 数据，以触发需要重启的保存。选择「返回编辑」后进程继续运行，确认「应用并重启」后，用户服务日志应只新增一次停止和一次启动，且 PID 随之变化。

同一套件还会在独立的普通用户实例中通过设置页验证五种恢复行为。

- **DNS 覆写**使用两个回环 UDP 上游和三个不同域名。经私有 Unix 套接字查询，验证开启前由订阅上游应答、开启后由实例上游应答。重新打开客户端，确认能读取已保存的覆写，关闭后恢复订阅上游。覆写关闭时点齿轮，应能看到并编辑原地址，按 Esc 返回后主列表开关仍关闭。三次查询的服务 PID 保持一致，设置页摘要和状态 JSON 不显示覆写地址。
- **TCP Keep Alive** 通过「内核配置 → 全局覆写」编辑 YAML。确认需要重启时按 Enter 返回草稿，核对文件与进程不变，再明确确认。关闭后，新建 SOCKS 连接的服务端没有保活计时器。重新开启后，从 Linux TCP 表读取首次探测前的 3 秒和发送探测后重新计时的 11 秒。
- **GEO 自动更新**在管理窗口启用并设置 52 小时间隔，验证内核 PID 不变、计划等待下次启动。再次停用后间隔保留，待生效提示清除，YAML 指定的 TCP 保活计时器继续生效。
- **外部控制**停用时，HTTP 和 HTTPS 均拒绝连接，私有 Unix 套接字仍可管理内核。重新开启后，测试使用 VM 内 `openssl` 生成的临时证书验证 TLS，并检查原 API 密钥、CORS 私有网络响应头和自定义 DoH 路径返回的本地 DNS 记录。普通用户实例在内核停止时验证保存的非零路由标记，运行时使用标记 0。
- **免验证网段**配置为 `127.0.0.2/32`。删除最后一个账号后，两个测试来源都可匿名访问。添加新账号后，该网段仍可匿名访问，另一个来源匿名请求返回 HTTP 407，使用新账号返回 HTTP 200。

可在同一类虚拟机上使用已有的真实 Mihomo 单独运行配置验收。将 Linux 架构匹配的产品和测试夹具 `lazyclash-fixture` 放在同一目录。脚本创建独立实例和用户服务，检查 YAML 合并、订阅刷新、规则意图保留、热加载及回滚。

```sh
python3 scripts/configuration-e2e.py --binary "$PWD/bin/lazyclash" --mihomo-bin "$MIHOMO"
```

在独立的 Linux 测试实例中按服务名核对 `__service watch-tun` 进程。仅授权但 TUN 关闭时应为 0，重启服务或切网后仍为 0。热开启或启动时恢复 TUN 成功后应为 1，重复开启、修改 MTU 和自动切换地址族时监听 PID 保持不变。关闭 TUN 后检查进程退出，连续快速开关后仅保留最后一次开启的进程。让测试内核异常退出，确认旧监听进程退出。托管后端成功恢复 TUN 时应出现一个新的监听进程。若普通用户实例因残留策略路由仅恢复普通代理，监听进程数应保持为 0。

可在专用 Linux VM 中使用 root 和 iproute2 单独验证 IPv6 自动检测。测试在独立的网络命名空间内运行。

```sh
dir=$(mktemp -d)
go test -c -o "$dir/tun.test" ./internal/service/tun
sudo env LAZYCLASH_TEST_TUN_IPV6=1 "$dir/tun.test" -test.run '^TestTUNAutoIPv6Route$' -test.v
```

用户与 root 实例并存、整机 TUN 和故障恢复使用发行包验收。执行 `make package VERSION=dev`，解压与 VM 架构匹配的归档。传入宿主上解压出的 lazyclash 和 VM 内已有的 Mihomo，两者均使用绝对路径。使用一次性 VM 中已具备非交互 sudo 的测试账号。测试机需要 Linux TUN、ACL 和文件能力支持。测试只可使用隔离数据和受控流量。

使用未安装 `~/.local/bin/lazyclash`、没有现存用户内核、系统实例、受保护内核或 TUN 归属的干净账号。用已内置摘要的官方 Mihomo，避免自定义内核的额外审批。脚本验证用户与系统实例的普通代理、真实终端授权、取消、服务类型不变、受保护的执行路径、实际进程身份和 `CAP_NET_ADMIN`。对 systemd 用户服务，在运行中确认 `/proc/<MainPID>/exe` 与获批文件相同。普通代理的许可和有效能力均为空，授权后两者仅含 `CAP_NET_ADMIN`，两个阶段的可继承和环境能力集均为空。不要在日常账号或生产主机运行。

检查两种作用域的热切换、连续 20 轮关闭再开启时的 PID、用户单元文件、既有 CONNECT 隧道和 SOCKS5 UDP 出站映射、普通用户及其他账号和 root 的 HTTP 流量、DNS 劫持、IPv6 出口、并发竞争、启动占用、交接与资源释放。外部规则占用原生路由表时应拒绝接管并保留其他网络设置。测试还会短暂修改活动测试设备的 MTU 并加入指向该表的额外策略规则，核对两次状态异常和原样恢复。应用需要保留外部规则。支持 `unshare --net` 时，还会从另一个网络命名空间通过原用户的 systemd 总线尝试关闭 TUN，核对请求被拒绝，原配置代、归属和监听都保持不变。订阅热加载和连续开关后，分别检查系统与用户实例只保留当前和上一代已提交的订阅副本。异常退出只清理能够证明归属的资源，未知残留应阻止后续接管。

在隔离环境中保持全局 IPv6 与 DNS IPv6 开启，使用同时含真实 AAAA 和 A 记录的受控 HTTPS 站点。先验证双栈出口下的 IPv6 请求经过 TUN。保持 TUN 开启，依次测试只撤销 IPv6 默认路由、切换至纯 IPv4 网卡、恢复双栈。失去出口后即使仍有局域网 IPv6 地址，TUN 也应撤下 IPv6 地址和策略路由，请求应回退到 IPv4。恢复后检查 IPv6 HTTPS 再次成功。检查全程 Mihomo PID、配置代和开关不变。短暂路由抖动后地址族未变时，网卡索引也应保持不变。最后关闭 TUN 并再次切网，确认不会自动开启，停止服务后核对监听进程已退出。

DNS 查询对照使用隔离环境的 `localhost` 映射。系统解析应返回 `127.0.0.1`。测试配置指定非默认的虚拟地址段，关闭 Mihomo 自身的 hosts 读取，并用回环 UDP 服务回答 `203.0.113.77`。用户实例开启 TUN 前仅查询系统。开启后分别在用户和系统实例验证两份结果，避免把 hosts 映射误认为内核回答。

脚本在用户实例上分别使用显式 `inet6-address: []` 和自动地址，关闭再开启全局 IPv6。检查保存值、控制接口回读、进程身份、路由和 DNS 响应。全局关闭时 AAAA 应答为空。全局开启时，即使 TUN 只接管 IPv4，也应收到测试 DNS 的 AAAA 记录。

```sh
./scripts/service-scopes-e2e.sh "$VM" /absolute/packaged/lazyclash /absolute/vm/mihomo
```

在命令末尾加 `--geodata-only` 可单独验证用户和系统实例的 GeoData。此场景无需启用 TUN，仍须使用一次性 VM。脚本使用回环地址提供数据库和校验和，核对管理页的来源、就绪数、停机补齐、运行中更新和失败回滚。

- 核对跨地址复用、缺分类时补库，以及校验未选中订阅时不改运行目录。使用兼容库时，选用订阅和增删全局覆写 `geox-url: null` 均保持原来的分流和内核 PID。
- 撤掉互不兼容的两份 GeoSite 下载资源后，往返切换 7 次。再开启 Fake-IP，分别使用 `memconservative` 和 `standard` 同时切换 GeoSite 与 GeoIP DAT，各切换 4 次。检查原始下载源零请求、文件内容和权限、内核 PID，以及四个域名和四个 IP 的实际分流。
- 已有 CONNECT 隧道持续收发，其中一条经过只在订阅 A 中定义的 HTTP 代理。切到 B 后检查新请求不再使用这个节点。另保留同一个 SOCKS5 UDP 会话，每次换库或原进程回滚后检查双向收发，以及目标端看到的出口地址和端口。
- 让 GeoSite 写入成功而 GeoIP 写入失败，确认原进程和隧道保留，原库和原分流恢复。在加载正式配置期间改写文件，分别检查写入不同内容时的原进程回滚和写回旧内容时的重启恢复。强制终止管理程序后，检查下次调用可以离线恢复。需重启的场景单独验证就绪失败与中断恢复。

### 无 systemd 的内置托管

在 `lc-test root` 容器中运行 `./mihomo.test -test.run '^Test(RootCopyValidationAssets|CopyValidationAssets)' -test.v`，检查校验副本的文件归属、权限、缓存过滤、符号链接与取消。确认进程切换到专用身份后无法读取仅 root 可读的文件，并检查父进程身份不变。

在 `lc-test root` 或专用非 systemd VM 中，可先对编译好的 `internal/service` 测试程序运行 `LAZYCLASH_TEST_BUILTIN_SANDBOX=1 ./service.test -test.run '^Test(UserCoreDropsInheritedCapabilities|SystemCoreSandbox)$' -test.v`，检查用户内核清空继承能力和系统内核的文件隔离。

使用未由 systemd 引导的专用 Linux VM，验证每实例监护、SSH 断开后的运行状态、异常重启、用户与 root 实例并存、TUN 授权及撤权。脚本在回环 SSH 会话中使用一次性账号。先删除该账号加载过的合成 GeoSite 数据库。在 sudo 提示处检查私有候选目录及运行目录，再按 Ctrl+C，确认两个 PID、配置代及权限未变，数据库也没有提前发布。随后使用随机测试密码批准，核对运行目录中的数据库与测试来源一致。密码只通过终端输入，不记录在证据中。

环境需要 iproute2、sudo、Python 3、OpenSSH、带密码验证的 sudo 管理组（Debian 使用 `sudo`，Alpine 使用 `wheel`），以及可供非 root 账号读写的 `/dev/net/tun`。检查 `ip -j link show` 能返回 JSON。脚本只在 `/usr/sbin`、`/sbin`、`/usr/bin` 和 `/bin` 中查找 `ip`。测试不会安装额外的 sudoers 规则或网络辅助程序。

将仓库 `scripts/` 放在 VM 中，并把匹配该机架构的 `lazyclash`、`lazyclash-fixture` 和官方 `mihomo` 放在同一目录。添加旧版 `mihomo-old` 可验证已授权内核更换时重新批准、切换进程和恢复原策略。

```sh
sudo python3 scripts/builtin-e2e.py /absolute/path/to/test-binaries --evidence /tmp/lazyclash-builtin-evidence
```

再加入 `mihomo-middle`，用 `mihomo-old`、`mihomo-middle` 和 `mihomo` 分别提供 v1.19.34、v1.19.35 和 v1.19.36。下面的独立场景让两个临时普通账号与系统实例同时恢复已保存的开关。核对三个普通代理均就绪、仅一个实例接管，另两个代理的出站连接由当前持有者转发。顺次交接后复查 PID、版本、授权和 ACL，另一账号不能执行受保护内核。最后在系统实例切换期间打断管理命令，验证准备中的归属可以阻止另一个账号接管。该用例需要 Python 提供 `os.pidfd_open` 和 `signal.pidfd_send_signal`，用于精确暂停和恢复测试进程。

```sh
sudo python3 scripts/builtin-e2e.py /absolute/path/to/test-binaries --handoff-only
```

### Linux amd64 隔离验收

在 GitHub Actions 的 **Linux amd64 acceptance** 中选择 `master` 手动运行。推送到 `master` 时，修改该工作流、`scripts/verify-amd64.sh` 或 `scripts/service-scopes-e2e.py` 也会触发验收。

工作流在支持 KVM 的 x86_64 主机上生成并校验两个本地快照，按固定 SHA-256 校验 Mihomo v1.19.34，随后启动没有外网网卡的 Debian 12 虚拟机。虚拟机用模拟网卡和本地 HTTP、DNS 服务验证双栈路由，整机 TUN 只影响虚拟机。版本快照用于系统安装和 Bash、Zsh、Fish 启动测试，开发快照用于 systemd 双实例验收，覆盖普通用户和系统实例的整机 TUN、互斥和撤权。正式版本首次授权所需的公开摘要须在发布后另行验证。工作流不会创建标签或发布附件。

### 两个独立网络命名空间

在一次性非 systemd VM 中，使用 `unshare --net --mount --propagation private` 各启动一个测试环境。两边共享受保护的安装和归属目录，分别为测试网络挂载 sysfs、建立独立出口和回环 HTTP、DNS 测试服务。保留一个来自父命名空间的管理终端。

1. 两边分别建立普通账号和系统实例，选用相同服务名、设备名、路由表和代理端口。启动后，核对两边当前网络命名空间与各自的 Mihomo 一致。确认各自只有一条有效的 `TUNOwner` 记录，查询 DNS 并从另一账号发出 HTTP 请求。
2. 只在普通用户侧关闭 TUN。核对这一侧的网卡、策略与归属已释放，系统实例的归属、网卡和 HTTP 访问均保持原状。再次开启普通用户侧的 TUN，核对两边的 Mihomo PID 未变化。
3. 在各自命名空间中正常卸载，确认均已释放网络资源。最后从父命名空间确认这里没有创建过测试网卡。

### systemd 双实例随系统冷启动

只在可丢弃的独立 VM 内进行。预先保留控制台，确认用户启用了 linger，两个作用域均没有同名服务、受保护内核或待恢复事务。为测试管理链路配置明确的排除网段，避免失去登录连接。

1. 用 `scripts/fixture` 为普通用户和系统实例指定相同的专用服务名及各自的数据目录。安装两份不同版本的官方内核，配置不同的代理端口、网卡名称和策略路由表。配置文件中的 `tun.enable` 均设为 `false`。
2. 在停机状态对双方分别执行夹具的 `tun grant` 和 `cli core enable`。核对 user 和 system 两份单元均为 enabled、inactive。两边的 `TUN` 和 `Capabilities.tun_authorized` 为真，两个接口均不存在。记录 VM 的 `/proc/sys/kernel/random/boot_id`。
3. 重启这台 VM，先从控制台观察引导，让两个单元自行就绪。首次 SSH 登录后核对引导 ID 已变化。分别读取两个作用域的 `ActiveEnterTimestampMonotonic`、`NRestarts`。确认进入 active 的时间均早于本次登录会话的 `TimestampMonotonic`，重启计数均为零，再检查两边的 `cli status --json`。两个进程的有效能力均只有 `CAP_NET_ADMIN`，PID 不同，版本与各自安装版本一致。两边报告相同的 `TUNOwner`，其中一边 `TUNActual` 为真，另一边 `TUNOccupied` 为真。核对实际接口索引，通过两个普通代理分别访问测试 HTTP 服务。
4. 对持有方执行夹具的 `tun off`，核对设备和策略释放，再对等待方执行 `tun on --scope host --confirm-host`。确认归属互换，进程和授权不变，两个代理仍可用。
5. 保持交接后的状态再次重启，复核两个单元的启动时间。确认持有方自动恢复接管，之前关闭的一方仍为关闭。核对开关、授权、设备索引、归属和路由表，重新向两个普通代理发出请求。
6. 依次停用自启、卸载两个测试内核，检查单元、受保护文件、用户归属目录和网卡已移除。

### 原生 TUN 事务附加检查

先用 `./scripts/project-go test ./internal/app ./internal/mihomo -run 'TestTUN(Restore|CanBeDisabledWithoutPinnedInputs)'` 复核缺失构建记录时的应急开关。两种情况下分别比对关闭前后的普通配置。一种由 TUN 临时开启 DNS 和写入空 IPv6 地址列表，另一种由用户主动设置相同的值。切换和编辑订阅也应保留这个差异。

对双栈 HTTP 测试使用与 DNS 应答不同的目标地址。Mihomo 的 `redir-host` 可以记住应答对应的域名，重新加载配置后仍可能将该 IP 的 CONNECT 请求发往域名。核对时应只检查这次请求之后的记录，避免沿用上一次访问的结果。

内置托管脚本会占用一个随机测试网卡名。在 SSH 终端打开虚拟网卡设置，直接在网卡名称输入框填入该名称。检查变更确认默认聚焦返回编辑，并从共享用例读回保存的实例设置。在已运行的普通代理上发起首次授权。验证错误指明冲突接口，原接口索引保持不变，普通代理恢复原配置代和无能力的可执行文件。检查 `cores/<uid>`、`owners/<uid>` 及本地待处理事务都已清理。移除该测试接口，在设置页清空网卡名称并保存。检查原有开关、内核 PID 和监护进程 PID 不变，网卡名称恢复自动，其他字段保持原值。随后重复正常授权、升级和撤销流程。

运行期间另做一次授权失效检查。只对测试登录账号使用的受保护文件操作，先核对审批摘要、文件属主、硬链接数和运行进程的实际可执行文件，再经文件描述符移除能力。检查查询区分运行中的 TUN 与失效的文件授权，普通开关操作不得补回能力。通过控制终端显式重新授权后，验证新进程、可执行文件、能力和摘要。

提供 `mihomo-old` 时，脚本也会在已授权内核换版中验证回滚。它等到独立测试 UID 的受保护事务出现，在新的文件描述符上核对文件身份、审批摘要和能力，模拟候选内核丢失文件能力。确认原 inode、ACL、能力、审批记录、配置代与实际 TUN 都恢复后，再次换版。这项测试只能用于没有其他用户数据的专用 VM。

在线升级另用一台能访问官方发布源的隔离 VM。让普通账号保持已授权的旧版内核正在接管，使用独立的订阅、固定设备名和 MTU，排除管理网段。记录实际内核、监护进程、配置代、受保护文件的 inode、批准记录、ACL 和文件能力。

1. 执行 `lazyclash core upgrade --check`，确认 `networkAuthorized` 为真，版本信息正确，以上状态未变。
2. 执行 `lazyclash core upgrade --yes`，检查权限警告，在本次 sudo 提示时取消。确认旧版仍可转发，运行中进程、配置与授权均未变。用独立登录会话验证，避免 sudo 缓存影响观察。
3. 再次运行并批准换版。确认新进程、API 版本、内核及批准摘要一致，设备名称、MTU 和开关保持，索引与新归属记录一致。热关闭后 PID 不变。撤权后核对普通路径、文件及进程能力和受保护目录清理。每次换版尝试后分别核实实际 TUN 流量与普通代理请求。
4. 如测试网络需要代理，所有命令都显式指定同一下载方式。上面的检查使用不含凭据的回环下载代理，通过 `--download-method proxy --download-proxy` 指定。独立发布摘要检查不继承下载代理。

在隔离 VM 的原用户实例中，分别在首次授权、换版、撤权的原子目录切换后中止一次性审批进程。下一次普通状态查询应保留两侧记录，拒绝自动提权。执行 `lazyclash doctor --recover-permission` 后核对原始代际、内核摘要、授权记录和启动状态。不要用进程名批量终止程序或直接删除归属文件。切换过程中如果是客户端退出，应由前台授权进程收到 EOF 后自动回滚。

还可在全新的网络和挂载命名空间内开启 `auto-redirect`，先放入一条无关的策略规则和空的 nftables 测试表。记录每次启停前后的表、规则和归属。正常热关闭应恢复原状。再次开启并强制终止已核对身份的测试内核，确认普通代理可用。若原生防火墙表遗留，即使管理员已经移除经核对的测试路由规则，原始归属仍应阻止接管。停止替代进程也不能据此确认上次退出成功。仅在确认网络恢复到实验前的状态、持有进程已退出且记录未变时，才由管理员清理本次实验的归属记录。保留无关的表和规则。

纯软件模拟器可设置 `LAZYCLASH_VM_TEST_TIMEOUT=4h` 延长 `verify-linux.sh` 的单包时限，默认仍为 15 分钟。

## 结果和证据

当前重构的实测环境、检查结果与限制见[Linux 原生 TUN 验收记录](linux-native-tun-validation.md)。

以下历史结果对应各自日期的代码。旧版单 UID 和网络辅助程序的验收不适用于当前原生整机 TUN。

经统一记录器运行的测试将最近一次摘要写入 `.test-artifacts/managed/summaries/`。失败材料保存在 `.test-artifacts/managed/failures/`，共用 2 GB 预算。支持截图的 PTY 脚本可加 `--png --keep-artifacts --output 目录` 导出画面。顶层导出目录自动保留 7 天，并共用 2 GB 预算。需要长期保留的导出目录可在目录根部放置 `.keep` 文件。也可以运行 `make clean-test-artifacts` 立即执行同一套清理。`scripts/project-go` 会在最后一个并发构建退出后将项目 Go 缓存限制在 2 GB 左右。向他人分享前应检查订阅地址、API 密钥和原始配置是否已脱敏。

2026 年 12 月 30 日，在 Debian 13/amd64 隔离容器中验证原地升级。

- 用官方 v0.1.0、v0.2.0、v0.3.0 分别创建用户和系统实例。systemd 与内置监护下的普通代理均复用原内核，配置内容、订阅和节点选择保持一致。另测了关闭自启、服务已停止、重复调用、并发首次运行，以及升级后的重启和卸载。
- 单用户 TUN 和系统 TUN 均验证了拒绝、取消、无交互调用和确认。单用户授权还验证了 sudo 失败后恢复原服务，以及撤权成功但客户端未收到回复时重新运行。整个过程未授予整机 TUN。容器的 systemd 额外继承了 `CAP_NET_ADMIN`，启动旧版 TUN 辅助程序时先清空其可继承和 ambient 集，保留原版权限检查。
- 在写入恢复记录、更换实例身份、切换配置和更换启动单元后分别强制结束客户端。重试时能恢复并完成升级。外部修改的服务单元和带有额外硬链接的 Mihomo 会阻止升级。

以下为同日在 Debian 13.8/amd64 上对早期候选提交 `97a95872` 的历史验收。该提交尚未包含原地升级。当前升级操作见[升级与恢复](permissions.md#升级到-v040)。

- 从官方 v0.1.0、v0.2.0、v0.3.0 分别升级用户和系统实例。v0.1.0、v0.2.0 使用官网安装脚本，v0.3.0 使用内置更新。通过隔离 HTTPS 测试源提供候选包，验证错误校验值不会替换客户端，旧版卸载内核后订阅保留，重装可用。另测了 v0.3.0 单用户 TUN 关闭和撤权、系统 TUN 关闭，以及未授权实例直接升级后的旧版清理。
- Plasma 6.3.6 Wayland 本地图形终端验证系统代理开关。Qt 和 KIO 应用通过真实 Mihomo 连接记录核对端口切换、订阅重载、例外和关闭后的直连。首次创建 `kioslaverc` 时，已在文件缺失期间联网的应用可能仍直连，重开后恢复跟随。相关限制见[桌面验收](desktop-proxy.md#重跑验收)。
- 在 systemd 257 用户管理器带有额外可继承能力的环境中，验证普通代理、首次 TUN 授权和撤权后的实际进程权限。用户和系统服务均通过 IPv4 单栈、双栈、跨实例交接和连续 20 轮热切换检查，使用隔离网络和本地测试流量。

2026 年 12 月 25 日，在 Debian 12/arm64 的 systemd 用户和系统实例中，Mihomo v1.19.35、v1.19.36 分别通过上述 GeoData 验收。两份不兼容的库已缓存后，每组切换 15 次，合计 60 次。全程未访问原始下载源，PID 保持不变，原 TCP 隧道持续收发。双库切换还验证了 SOCKS5 UDP 会话保留、实际分流及故障回滚。此项测试未开启 TUN。

2026 年 12 月 18 日，Debian 12/arm64 通过 Linux 测试、真实终端、系统安装、交互式 Shell 和 systemd 双实例验收。Debian 与 Alpine 3.22/arm64 均通过真实 Mihomo 的用户和整机 TUN 验收。Alpine 使用内置监护进程，管理员预装了相同构建的辅助程序。

2026 年 12 月 14 日，用户与整机 TUN 在 Debian 12/arm64 的 systemd 和 Alpine 3.22.8/arm64 的内置托管中通过验收。Debian 另行验证了用户服务随系统冷启动恢复。Alpine 用 Mihomo v1.19.33 到 v1.19.34 验证更换内核和复用授权。当时 Linux/amd64 仅验证打包。

2026 年 12 月 2 日的端到端验收覆盖 Debian 12/arm64 的 systemd 后端和 Alpine 3.23.8/arm64 的内置后端，使用 Mihomo v1.19.33。两个发行架构均已验证打包。上述服务、SSH 和 TUN 运行结果来自 arm64。历史逐次记录可在本文件的 Git 历史中查阅。
