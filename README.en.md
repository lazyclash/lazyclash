<p align="center">
  <a href="https://lazyclash.pages.dev/en/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>A terminal client for <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a></strong><br>
  Bring a familiar <strong>GUI</strong> experience to your terminal.
</p>

<p align="center">
  <a href="https://lazyclash.pages.dev/en/#demo">Try the demo</a> ·
  <a href="https://lazyclash.pages.dev/en/guide/start/">Get started</a> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="README.md">简体中文</a>
</p>

[![lazyclash running in a terminal window — open the interactive demo](.github/assets/terminal-en.png)](https://lazyclash.pages.dev/en/#demo)

## Online installation

Supports Linux on amd64 and arm64.

```sh
curl -fsSL https://lazyclash.pages.dev/en/install.sh | sh
```

**Upgrading from v0.1.0** · The old client may fail to check for updates after the repository transfer. If you installed it with the script, rerun the command above as the same user. If you installed with npm or Homebrew, use the same package manager to upgrade.

## Accelerated installation

```sh
curl -fsSL https://gh-proxy.org/https://raw.githubusercontent.com/lazyclash/lazyclash.github.io/HEAD/scripts/install.sh | sh -s -- --lang en --mirror https://gh-proxy.org/
```

After installation, run `lazyclash`. If your shell can't find the command, run `~/.local/bin/lazyclash`.

When you first install Mihomo, the installer selects the same mirror unless you already have saved download settings. You can switch mirrors or connect directly.
