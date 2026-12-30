<p align="center">
  <a href="https://lazyclash.pages.dev/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>终端里的 <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a> 客户端</strong><br>
  即使通过 SSH，也有熟悉的 GUI 体验。
</p>

<p align="center">
  <a href="https://lazyclash.pages.dev/#demo">在线体验</a> ·
  <a href="https://lazyclash.pages.dev/guide/start/">快速开始</a> ·
  <a href="CHANGELOG.md">更新日志</a> ·
  <a href="README.en.md">English</a>
</p>

[![lazyclash 概览，显示代理设置、站点延迟和实时流量。点击体验在线演示](.github/assets/terminal-zh-CN.png)](https://lazyclash.pages.dev/#demo)

你可以直接在 Linux 本机管理代理，也可以从 Mac、Windows 或 Linux 的终端[通过 SSH 登录服务器](https://lazyclash.pages.dev/guide/ssh/)。远程使用时，lazyclash 和 Mihomo 都运行在 Linux 服务器上，服务器无需安装桌面环境。

在 KDE Plasma、GNOME 等 Linux 桌面的本地终端，打开[系统代理](docs/desktop-proxy.md)即可让遵循桌面设置的应用使用 Mihomo。开启会替换当前代理，关闭后保持关闭。无需安装 Python 或 Qt 绑定。

打开「代理」页，将鼠标移到节点卡片上，点击右上角的闪电或已有读数测试延迟，点击卡片主体切换节点。也可以用方向键聚焦节点，按 `t` 测试延迟，按 `Enter` 切换。

## 安装

目前支持 Linux（amd64 和 arm64）。任选一种方式安装即可。

**升级到 v0.4.0 前，请先用旧版卸载 Mihomo。** 卸载会中断代理，保留订阅和通用设置。请提前准备好安装包或直连网络。

1. 关闭系统代理和虚拟网卡。授权过单用户 TUN 的账号还需在「设置 → 代理设置 → 虚拟网卡」撤销授权。v0.1.0 需先停止内核并关闭自启。
2. 用旧版运行 `lazyclash core uninstall`。用户实例和系统实例需分别处理，未使用 TUN 的实例也需要卸载旧内核。
3. 更新客户端，重新安装 Mihomo，核对订阅、端口和自启。**新版 TUN 会影响整台主机**，旧授权不会迁移。只使用桌面代理无需授权 TUN。

如果已先更新客户端，请看[旧内核清理步骤](docs/permissions.md#升级到-v040)。

从 **v0.2.0 或更早版本**升级，请按[原安装渠道](https://lazyclash.pages.dev/guide/updates/)手动更新一次。旧版客户端无法自行安装单文件 `.gz`。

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
2. 按向导安装 Mihomo，然后导入订阅链接或本地 YAML 配置。
3. 回到「概览」，在「内核状态」中选择「启动」。

**Linux 虚拟网卡默认关闭。** 普通代理无需 sudo。首次开启虚拟网卡会请求管理员批准，Mihomo 可接管整台主机的网络，包括其他账号和系统服务。日常开关保留内核 PID 和网络权限。要移除权限，请在虚拟网卡设置中选择「撤销授权」。[权限边界](docs/permissions.md) · [参数与优先级](docs/settings.md#虚拟网卡)

## 终端代理

在 Linux 交互式 Bash、Zsh 或 Fish 中运行 `lazyclash on`，首次使用按提示激活。每次开启都会在返回提示符后写入六个代理地址。已加载集成时，**`lazyclash off` 会清除全部六个地址**，包括继承和手改的地址，并还原未被手改的绕过列表。默认保持内核运行，`lazyclash off --stop` 会同时停机。

点击「终端代理」旁的齿轮可复制当前 Shell 的环境命令或设置新终端默认值。混合端口在「内核配置 → 代理端口」管理。详见[终端代理与 Shell 集成](docs/shell-integration.md)。

---

<p align="center">
  <a href="https://github.com/lazyclash/lazyclash/issues">问题反馈</a> ·
  <a href="https://github.com/lazyclash/lazyclash/releases">版本发布</a> ·
  <a href="https://linux.do/">LINUX DO</a>
</p>
