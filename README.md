<p align="center">
  <a href="https://lazyclash.pages.dev/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>Linux 终端里的 <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a> 客户端</strong><br>
  在本机或 <a href="#通过-ssh-管理服务器">SSH</a> 会话中，用鼠标或键盘管理订阅、切换节点、查看连接。
</p>

<p align="center">
  <a href="#快速开始">快速开始</a> ·
  <a href="https://lazyclash.pages.dev/#demo">在线体验</a> ·
  <a href="https://lazyclash.pages.dev/guide/start/">使用文档</a> ·
  <a href="CHANGELOG.md">更新日志</a> ·
  <a href="README.en.md">English</a>
</p>

[![lazyclash 概览，显示代理设置、站点延迟和实时流量。点击体验在线演示](.github/assets/terminal-zh-CN.png)](https://lazyclash.pages.dev/#demo)

## 快速开始

在 Linux（amd64 或 arm64）上安装。远程使用时，先用 `ssh user@host` 登录服务器。

```sh
curl -fsSL https://lazyclash.pages.dev/install.sh | sh
```

<details>
<summary>其他安装方式（镜像、npm、Homebrew、离线安装）</summary>

**镜像加速**

```sh
curl -fsSL https://lazyclash.pages.dev/install.sh | sh -s -- --mirror https://gh-proxy.org/
```

**npm**

```sh
npm install -g lazyclash
```

**Homebrew**

```sh
brew install --cask nelvko/tap/lazyclash
```

**离线安装**

从 [GitHub Releases](https://github.com/lazyclash/lazyclash/releases) 下载匹配架构的一个 `.gz` 文件和同版本的 `*_SHA256SUMS`，放进同一个空目录。确认安装目标不是符号链接，也没有其他渠道安装的程序后，在该目录执行以下命令。

```sh
(
  set -- lazyclash_v*_linux_*64.gz
  [ "$#" -eq 1 ] && [ -f "$1" ] &&
    awk -v name="$1" '$2 == name { print }' "${1%_linux_*}_SHA256SUMS" | sha256sum --check - &&
    gzip -dc -- "$1" > lazyclash &&
    install -Dm 0755 -- ./lazyclash "$HOME/.local/bin/lazyclash"
)
```

系统安装和旧版 `.tar.gz` 解压方法见[离线安装指南](https://lazyclash.pages.dev/guide/start/#离线安装)。

</details>

<details>
<summary>旧版升级（v0.1.0 至 v0.3.0）</summary>

更新 lazyclash 时保留已安装的 Mihomo。v0.2.0 及更早版本需通过[原安装渠道](https://lazyclash.pages.dev/guide/updates/)手动更新一次。

用原账号运行 `lazyclash`。普通代理核验通过后自动升级，保留订阅、设置、节点选择、系统代理、自启和运行状态。内置监护下运行的服务会短暂重启。系统实例由管理员单独升级。

若已开启 TUN 或仍有单用户授权，升级前需确认切回普通代理。撤销旧授权需要 `sudo`，取消或无法交互时保留原状态。**整机 TUN 需另行授权。** [升级与恢复](docs/permissions.md#升级到-v040)

</details>

1. 运行 `lazyclash`，按向导安装 Mihomo。找不到命令时，试试 `~/.local/bin/lazyclash`。
2. 选择「导入配置」，输入订阅链接或 YAML 文件路径，按 `Enter` 确认。通过 SSH 导入时，用服务器上的路径。
3. 按 `1` 回到「概览」，在「内核状态」中选择「启动」。
4. 按 `2` 打开「代理」。在手动选择组里，点击节点卡片或按 `Enter` 切换节点，点击卡片右上角或按 `t` 测延迟。

## 使用代理

在「概览 → 代理设置」中选择代理范围。普通代理无需 `sudo`。

| 开关 | 生效范围 | 注意事项 |
| --- | --- | --- |
| [终端代理](docs/shell-integration.md) | 当前终端 | 关闭时清除代理地址，包括继承和手动设置的地址 |
| [系统代理](docs/desktop-proxy.md) | 遵循桌面代理设置的应用（SSH 下不可用） | 开启时替换原代理，关闭后不自动恢复 |
| [虚拟网卡（TUN）](docs/permissions.md) | 整台主机，包括其他用户和系统服务 | 首次开启需管理员授权。关闭后保留权限，可在设置中选择「撤销授权」 |

按 `q` 退出界面后，也可以在 Bash、Zsh 或 Fish 中运行 `lazyclash on`。若提示激活，在同一终端执行给出的 `source` 命令。等提示符重新出现后再运行其他命令。

`lazyclash off` 只关闭当前终端的代理，`lazyclash off --stop` 同时停止 Mihomo。

## 通过 SSH 管理服务器

本机（Windows、macOS 或 Linux）只需 SSH 客户端。lazyclash 和 Mihomo 都在服务器上运行，无需桌面环境，也无需开放控制端口。

```sh
ssh -t user@host lazyclash
```

按 `q` 返回本机。要让服务器上的 `curl` 等命令走代理，用 `ssh user@host` 登录后在远端运行 `lazyclash on`。本机的代理设置不变。

<details>
<summary>远端找不到命令，或断开 SSH 后代理停止</summary>

如果 lazyclash 装在 `~/.local/bin`，可以直接指定路径。

```sh
ssh -t user@host "~/.local/bin/lazyclash"
```

重新登录后运行 `lazyclash status`。如果 Mihomo 已停止，请[检查服务设置](https://lazyclash.pages.dev/guide/ssh/#断开后检查服务)。

</details>

---

<p align="center">
  <a href="https://github.com/lazyclash/lazyclash/issues">问题反馈</a> ·
  <a href="https://github.com/lazyclash/lazyclash/releases">版本发布</a> ·
  <a href="https://linux.do/">LINUX DO</a>
</p>
