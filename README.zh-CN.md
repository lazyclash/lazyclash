<p align="center">
  <a href="https://nelvko.github.io/lazyclash/zh/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>终端里的 <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a> 客户端</strong><br>
  将熟悉的 <strong>GUI</strong> 操作体验，带入你的终端。
</p>

<p align="center">
  <a href="https://nelvko.github.io/lazyclash/zh/#demo">在线体验</a> ·
  <a href="https://nelvko.github.io/lazyclash/zh/guide/start/">快速开始</a> ·
  <a href="README.md">English</a>
</p>

[![终端窗口中的 lazyclash 概览，点击进入官网交互演示](.github/assets/terminal-zh-CN.png)](https://nelvko.github.io/lazyclash/zh/#demo)

## 在 Linux 上安装

支持 amd64 和 arm64。首个稳定版发布前，请使用 Git、Go 1.26 或更高版本、Python 3 和 Make 从源码构建。

```sh
git clone https://github.com/nelvko/lazyclash.git
cd lazyclash
make build
./bin/lazyclash --lang zh-Hans
```

[稳定版](https://github.com/nelvko/lazyclash/releases/latest)发布后，也可以使用[在线安装脚本](https://nelvko.github.io/lazyclash/install.sh)。

```sh
curl -fsSL https://nelvko.github.io/lazyclash/install.sh | sh
```

以普通用户运行 `~/.local/bin/lazyclash`，安装 Mihomo，导入订阅链接或本地 YAML，然后启动内核。退出界面后内核继续运行。TUN 可按需开启。[root 管理独立的系统实例](https://nelvko.github.io/lazyclash/zh/guide/permissions/)。

## 卸载

先关闭已启用的代理，在设置中撤销已授予的 TUN 权限。如已开启自启，请先关闭。依次执行 `lazyclash core stop` 和 `lazyclash core uninstall`，订阅和通用设置会保留。普通用户安装的客户端可最后删除 `~/.local/bin/lazyclash`。源码构建时，以上命令中的程序路径都用 `./bin/lazyclash`。

[故障排查](https://nelvko.github.io/lazyclash/zh/guide/troubleshoot/) ·
[安全报告](https://github.com/nelvko/lazyclash/security/policy) ·
lazyclash 使用 [MIT 许可证](LICENSE)。Mihomo 单独安装，遵循其自身许可。
