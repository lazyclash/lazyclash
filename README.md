<p align="center">
  <a href="https://lazyclash.pages.dev/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>终端里的 <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a> 客户端</strong><br>
  将熟悉的 <strong>GUI</strong> 操作体验带入终端。
</p>

<p align="center">
  <a href="https://lazyclash.pages.dev/#demo">在线体验</a> ·
  <a href="https://lazyclash.pages.dev/guide/start/">快速开始</a> ·
  <a href="CHANGELOG.md">更新日志</a> ·
  <a href="README.en.md">English</a>
</p>

[![lazyclash 概览，显示代理设置、站点延迟和实时流量。点击体验在线演示](.github/assets/terminal-zh-CN.png)](https://lazyclash.pages.dev/#demo)

## 安装

目前支持 Linux（amd64 和 arm64）。任选一种方式安装即可。

### 在线安装

仅供当前用户使用（包括用户级 TUN）时，以普通用户安装到 `~/.local/bin/lazyclash`：

```sh
curl -fsSL https://lazyclash.pages.dev/install.sh | sh
```

如果还要管理全机 TUN 或接管系统 DNS，建议改用系统级安装。下载并检查[安装脚本](https://lazyclash.pages.dev/install.sh)后，在脚本所在目录运行 `sudo sh ./install.sh`，安装到 `/usr/local/bin/lazyclash`。两种方式选一种即可。

同一份客户端可管理两个独立实例：`lazyclash` 管理个人实例，`sudo lazyclash` 管理系统实例。两者不共享订阅和配置。已有个人安装？请先看[切换安装位置](docs/service-scopes.md#切换安装位置)。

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

## 首次启动

1. 个人实例运行 `lazyclash`，系统实例运行 `sudo lazyclash`。若找不到命令，个人安装可用 `~/.local/bin/lazyclash`，系统级安装管理整机时可用 `sudo /usr/local/bin/lazyclash`。
2. 按向导安装 Mihomo，然后导入订阅链接或本地 YAML 配置。
3. 回到「概览」，在「内核状态」中选择「启动」。

---

<p align="center">
  <a href="https://github.com/lazyclash/lazyclash/issues">问题反馈</a> ·
  <a href="https://github.com/lazyclash/lazyclash/releases">版本发布</a> ·
  <a href="https://linux.do/">LINUX DO</a>
</p>
