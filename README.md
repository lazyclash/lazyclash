<p align="center">
  <a href="https://lazyclash.pages.dev/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>终端里的 <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a> 客户端</strong><br>
  在本机或通过 SSH 管理代理。没有桌面环境，也有 GUI 般的操作体验。
</p>

<p align="center">
  <a href="#安装">立即安装</a> ·
  <a href="https://lazyclash.pages.dev/#demo">在线体验</a> ·
  <a href="#通过-ssh-管理服务器上的代理">SSH 连接服务器</a> ·
  <a href="CHANGELOG.md">更新日志</a> ·
  <a href="README.en.md">English</a>
</p>

[![lazyclash 概览，显示代理设置、站点延迟和实时流量。点击体验在线演示](.github/assets/terminal-zh-CN.png)](https://lazyclash.pages.dev/#demo)

在 Linux 本机的终端里运行 `lazyclash`，就能用鼠标或键盘切换节点、更新订阅、查看连接。[快速开始](https://lazyclash.pages.dev/guide/start/)

## 通过 SSH 管理服务器上的代理

无论用 Windows、macOS 还是 Linux，**本机只需 SSH 客户端**。lazyclash 和 Mihomo 都在 Linux 服务器上运行，不会改动本机的代理设置。服务器无需桌面环境，也不必另搭 Web 面板或对外开放 Mihomo 控制端口。

**首次使用时**，从本机终端登录服务器。把 `my-server` 换成你的 SSH 别名或 `用户名@服务器地址`。

```sh
ssh my-server
```

登录后，在**服务器上**[安装 lazyclash](#安装)，再按[首次启动](#首次启动)的步骤安装 Mihomo、导入订阅并启动内核。

**下次连接时**，在本机终端运行这条命令就能直接打开远端界面。`-t` 为交互界面分配终端。

```sh
ssh -t my-server lazyclash
```

如果远端找不到 `lazyclash`，而程序装在 `~/.local/bin`，请直接指定路径。

```sh
ssh -t my-server "~/.local/bin/lazyclash"
```

用 `ssh -t` 直接打开界面时，按 `q` 会回到本机。断开 SSH 后，Mihomo 能否继续运行取决于[服务配置](https://lazyclash.pages.dev/guide/ssh/#断开后检查服务)。

要让服务器上的 `curl` 等命令使用代理，请用 `ssh my-server` 登录，在远端 Shell 中运行 [`lazyclash on`](#终端代理)。[查看 SSH 指南](https://lazyclash.pages.dev/guide/ssh/)

## 安装

在 Linux 主机（amd64 或 arm64）上任选一种方式安装，然后[配置 Mihomo](#首次启动)。通过 SSH 使用时，请在服务器上执行安装命令。

从 **v0.1.0 至 v0.3.0** 升级时，请保留已安装的 Mihomo，先阅读[升级说明](#从旧版升级)。

### 在线安装

```sh
curl -fsSL https://lazyclash.pages.dev/install.sh | sh
```

### 加速安装

```sh
curl -fsSL https://lazyclash.pages.dev/install.sh | sh -s -- --mirror https://gh-proxy.org/
```

### npm

```sh
npm install -g lazyclash
```

### Homebrew

```sh
brew install --cask nelvko/tap/lazyclash
```

### 离线安装

从 [GitHub Releases](https://github.com/lazyclash/lazyclash/releases) 下载对应架构的一份 `.gz` 和同版本的 SHA256SUMS，放进同一个空目录。确认目标路径没有其他渠道管理的程序或符号链接后，在该目录执行以下命令。

```sh
(
  set -- lazyclash_v*_linux_*64.gz
  [ "$#" -eq 1 ] && [ -f "$1" ] &&
    awk -v name="$1" '$2 == name { print }' "${1%_linux_*}_SHA256SUMS" | sha256sum --check - &&
    gzip -dc -- "$1" > lazyclash &&
    install -Dm 0755 -- ./lazyclash "$HOME/.local/bin/lazyclash"
)
```

系统安装及旧版 `.tar.gz` 的解压方法见[离线安装指南](https://lazyclash.pages.dev/guide/start/#离线安装)。

## 首次启动

1. 运行 `lazyclash`。若为当前用户安装后提示找不到命令，可直接运行 `~/.local/bin/lazyclash`。
2. 按向导安装 Mihomo，然后导入订阅链接或 YAML 配置文件。通过 SSH 导入文件时，请填写服务器上的路径。
3. 回到「概览」，在「内核状态」中选择「启动」。

按 `2` 打开「代理」，将鼠标移到节点卡片上，点击右上角的闪电或已有读数测试延迟，点击卡片主体切换节点。也可以用方向键聚焦节点，按 `t` 测试延迟，按 `Enter` 切换。

## 按需选择代理范围

### 终端代理

在 Linux 的交互式 Bash、Zsh 或 Fish 中运行 `lazyclash on`。若提示激活，请在同一终端执行给出的 `source` 命令。提示符重新出现时，六个代理环境变量在当前终端生效，不影响其他 SSH 会话。

已加载集成时，**`lazyclash off` 会清除全部六个代理地址**，包括继承和手改的地址，并还原未被手改的绕过列表。默认保持内核运行，`lazyclash off --stop` 会同时停机。

点击「终端代理」旁的齿轮可复制当前 Shell 的环境命令或设置新终端默认值。混合端口在「内核配置 → 代理端口」管理。详见[终端代理与 Shell 集成](docs/shell-integration.md)。

### 系统代理

在 KDE Plasma、GNOME 等 Linux 桌面的本地终端，打开[系统代理](docs/desktop-proxy.md)即可让遵循桌面设置的应用使用 Mihomo。开启时会替换当前代理，关闭后不会恢复原设置。无需安装 Python 或 Qt 绑定。SSH 会话中无法使用此开关。

### 虚拟网卡（TUN）

**Linux 虚拟网卡默认关闭。** 普通代理无需 sudo。首次开启虚拟网卡会请求管理员批准，Mihomo 可接管整台主机的网络，包括其他账号和系统服务。日常开关保留内核 PID 和网络权限。要移除权限，请在虚拟网卡设置中选择「撤销授权」。[权限边界](docs/permissions.md) · [参数与优先级](docs/settings.md#虚拟网卡)

## 从旧版升级

**从 v0.1.0 至 v0.3.0 升级时，请直接更新客户端，保留已安装的 Mihomo。** 首次用原账号运行 `lazyclash` 即可核验并升级普通代理。订阅、设置、节点选择、系统代理、自启和运行状态都会保留。使用内置监护的运行中实例会短暂重启。管理员可单独运行 `sudo lazyclash` 升级系统实例。

**旧 TUN 授权不会转为整机授权。** 如果当前已开启 TUN 或仍有单用户授权，请在终端确认切回普通代理。撤销单用户授权需要 sudo。取消或无法交互时保留原状态。再次开启 TUN 需另行授权，影响其他用户和系统服务。详见[升级与恢复](docs/permissions.md#升级到-v040)。

从 **v0.2.0 或更早版本**升级，请按[原安装渠道](https://lazyclash.pages.dev/guide/updates/)手动更新一次。旧版客户端无法自行安装单文件 `.gz`。

---

<p align="center">
  <a href="https://github.com/lazyclash/lazyclash/issues">问题反馈</a> ·
  <a href="https://github.com/lazyclash/lazyclash/releases">版本发布</a> ·
  <a href="https://linux.do/">LINUX DO</a>
</p>
