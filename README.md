<p align="center">
  <a href="https://lazyclash.pages.dev/">
    <img src="docs/images/logo.svg" width="156" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>Linux 终端里的 <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a> 客户端</strong><br>
  通过 SSH 也能用鼠标切换节点、管理订阅、查看连接。
</p>

<p align="center">
  <a href="https://lazyclash.pages.dev/#demo">在线体验</a> ·
  <a href="https://lazyclash.pages.dev/guide/">使用文档</a> ·
  <a href="CHANGELOG.md">更新日志</a> ·
  <a href="README.en.md">English</a>
</p>

## 快速开始

在 Linux（amd64 或 arm64）上运行以下命令。远程安装时，先用 `ssh user@host` 登录服务器。

```sh
curl -fsSL https://lazyclash.pages.dev/install.sh | sh
```

1. 运行 `lazyclash`，按提示安装 Mihomo。
2. 选择「导入配置」，输入订阅链接或 YAML 文件路径，按 `Enter`。
3. 按 `1` 回到「概览」，选择「终端代理」→「启动并开启」→「立即启用」。

你会进入已开启代理的新 Shell。输入 `exit` 返回原会话。

<details>
<summary>其他安装方式（镜像、npm、Homebrew、离线）</summary>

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

从 [Releases](https://github.com/lazyclash/lazyclash/releases) 下载一个匹配架构的 `.gz` 文件和同版本的 `*_SHA256SUMS`，放入同一个空目录。确认目标路径没有符号链接或其他渠道安装的程序后，在该目录执行以下命令。

```sh
(
  set -- lazyclash_v*_linux_*64.gz
  [ "$#" -eq 1 ] && [ -f "$1" ] &&
    awk -v name="$1" '$2 == name { print }' "${1%_linux_*}_SHA256SUMS" | sha256sum --check - &&
    gzip -dc -- "$1" > lazyclash &&
    install -Dm 0755 -- ./lazyclash "$HOME/.local/bin/lazyclash"
)
```

安装后找不到命令时，可直接运行 `~/.local/bin/lazyclash`。[安装与 PATH 设置](https://lazyclash.pages.dev/guide/start/#安装位置与-path)

</details>

[![lazyclash 概览，显示代理开关、站点延迟和实时流量](.github/assets/terminal-zh-CN.png)](https://lazyclash.pages.dev/#demo)

## 常用操作

- **[切换节点](https://lazyclash.pages.dev/guide/nodes/)**　按 `2` 打开「代理」。在「手动选择」组里，点卡片切换节点，点卡片右上角测延迟。
- **[终端代理](docs/shell-integration.md)**　在 Bash、Zsh 或 Fish 中用 `lazyclash on` 开启。`lazyclash off` 会清除当前终端的代理地址，包括手动设置的地址。
- **[远程管理](https://lazyclash.pages.dev/guide/ssh/)**　用 `ssh -t user@host lazyclash` 直接打开服务器上的界面，按 `q` 返回本机。

[系统代理](docs/desktop-proxy.md) · [整机 TUN 授权](docs/permissions.md) · [从旧版升级](docs/permissions.md#升级到-v040)

---

<p align="center">
  <a href="https://github.com/lazyclash/lazyclash/issues">问题反馈</a> ·
  <a href="https://github.com/lazyclash/lazyclash/releases">版本发布</a> ·
  <a href="https://linux.do/">LINUX DO</a>
</p>
