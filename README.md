<p align="center">
  <a href="https://nelvko.github.io/lazyclash/en/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>A terminal client for <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a></strong><br>
  Bring a familiar <strong>GUI</strong> experience to your terminal.
</p>

<p align="center">
  <a href="https://nelvko.github.io/lazyclash/en/#demo">Try the demo</a> ·
  <a href="https://nelvko.github.io/lazyclash/en/guide/start/">Get started</a> ·
  <a href="README.zh-CN.md">简体中文</a>
</p>

[![lazyclash running in a terminal window — open the interactive demo](.github/assets/terminal-en.png)](https://nelvko.github.io/lazyclash/en/#demo)

## Install on Linux

Use an amd64 or arm64 machine. Before the first stable release, build from
source with Git, Go 1.26+, Python 3 and Make.

```sh
git clone https://github.com/nelvko/lazyclash.git
cd lazyclash
make build
./bin/lazyclash --lang en
```

Once a [stable release](https://github.com/nelvko/lazyclash/releases/latest) is available, you can use the [installer](https://nelvko.github.io/lazyclash/install.sh).

```sh
curl -fsSL https://nelvko.github.io/lazyclash/install.sh | sh
```

Run `~/.local/bin/lazyclash` as your regular user. Install Mihomo, import
a subscription URL or local YAML and start the core. Quitting the interface
leaves the core running. TUN is optional. [Root manages a separate instance](https://nelvko.github.io/lazyclash/en/guide/permissions/).

## Remove

Turn off the proxies you enabled and revoke any TUN authorization in Settings.
Disable autostart if enabled, then run `lazyclash core stop` and
`lazyclash core uninstall`. Saved profiles and general settings are retained.
Remove the client at `~/.local/bin/lazyclash` for a user install.
For a source build, use `./bin/lazyclash` throughout.

[Troubleshooting](https://nelvko.github.io/lazyclash/en/guide/troubleshoot/) ·
[Security](https://github.com/nelvko/lazyclash/security/policy) ·
[MIT license](LICENSE) for lazyclash. Mihomo is installed separately under its own license.
