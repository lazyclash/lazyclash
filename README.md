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

[![终端窗口中的 lazyclash 概览，点击进入官网交互演示](.github/assets/terminal-zh-CN.png)](https://lazyclash.pages.dev/#demo)

## 在线安装

支持 Linux（amd64 和 arm64）。

```sh
curl -fsSL https://lazyclash.pages.dev/install.sh | sh
```

**从 v0.1.0 升级** · 仓库迁移后，旧版可能无法检查更新。脚本安装的用户请用原账号重新运行上面的命令。通过 npm 或 Homebrew 安装的用户请用原包管理器升级。

## 加速安装

```sh
curl -fsSL https://gh-proxy.org/https://raw.githubusercontent.com/lazyclash/lazyclash.github.io/HEAD/scripts/install.sh | sh -s -- --lang zh-Hans --mirror https://gh-proxy.org/
```

安装完成后运行 `lazyclash`。若提示找不到命令，请运行 `~/.local/bin/lazyclash`。

首次安装 Mihomo 时，向导默认沿用加速安装时选定的镜像，可切回直连或更换镜像。已有的下载设置优先。
