<p align="center">
  <a href="https://lazyclash.pages.dev/en/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>A terminal client for <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a></strong><br>
  A desktop feel, even over SSH.
</p>

<p align="center">
  <a href="https://lazyclash.pages.dev/en/#demo">Try the demo</a> ·
  <a href="https://lazyclash.pages.dev/en/guide/start/">Get started</a> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="README.md">简体中文</a>
</p>

[![lazyclash overview showing proxy settings, site latency, and live traffic. Click to try the interactive demo](.github/assets/terminal-en.png)](https://lazyclash.pages.dev/en/#demo)

Manage proxies on your Linux machine or [connect over SSH](https://lazyclash.pages.dev/en/guide/ssh/) from a Mac, Windows PC or another Linux machine. When you connect remotely, both lazyclash and Mihomo run on the Linux server. No desktop environment is required.

On KDE Plasma, GNOME and other supported Linux desktops, use the [system proxy](docs/desktop-proxy.md) switch in a local terminal to send desktop-aware apps through Mihomo. Turning it on replaces the current proxy. Turning it off leaves the desktop proxy off. No Python or Qt bindings are required.

Open **Proxies** and hover over a node card. Click the lightning bolt or latency reading in the upper right to test latency. Click the card body to switch nodes. With the keyboard, use the arrow keys to focus a node, `t` to test latency, and `Enter` to switch.

## Installation

Choose one of the following methods to install lazyclash on Linux (amd64 or arm64).

**Upgrading from v0.1.0 through v0.3.0?** Update the client and run `lazyclash` as the original user. The first run verifies and reuses the installed Mihomo. Ordinary proxies retain profiles, settings, selected nodes, system proxy, autostart and running state. A running built-in supervisor restarts briefly. Administrators can upgrade a separate system instance with `sudo lazyclash`.

**Old TUN grants never become host-wide grants.** If TUN is enabled or a per-user grant remains, confirm the switch to ordinary proxy mode in a terminal. Revocation requires sudo. Canceling or running without a terminal preserves the previous state. Enabling TUN later requires separate approval and affects other users and system services. If verification fails, keep the installation and backups, check service ownership with the previous client and retry.

If you use **v0.2.0 or earlier**, update once through your [original installation channel](https://lazyclash.pages.dev/en/guide/updates/). Older clients cannot install single-file `.gz` releases themselves.

### Online installation

```sh
curl -fsSL https://lazyclash.pages.dev/en/install.sh | sh
```

### Install via a mirror

```sh
curl -fsSL https://lazyclash.pages.dev/en/install.sh | sh -s -- --mirror https://gh-proxy.org/
```

### npm

```sh
npm install -g lazyclash
```

### Homebrew

```sh
brew install --cask nelvko/tap/lazyclash
```

### Offline installation

Download one `.gz` file for your architecture and the matching SHA256SUMS file from [GitHub Releases](https://github.com/lazyclash/lazyclash/releases) into an empty directory. Check that the destination is neither a symlink nor managed by a package manager. In the download directory, run the following commands.

```sh
(
  set -- lazyclash_v*_linux_*64.gz
  [ "$#" -eq 1 ] && [ -f "$1" ] &&
    awk -v name="$1" '$2 == name { print }' "${1%_linux_*}_SHA256SUMS" | sha256sum --check - &&
    gzip -dc -- "$1" > lazyclash &&
    install -Dm 0755 -- ./lazyclash "$HOME/.local/bin/lazyclash"
)
```

See the [offline installation guide](https://lazyclash.pages.dev/en/guide/start/#offline-installation) for system-wide installation and older `.tar.gz` releases.

## First launch

1. Run `lazyclash`. If your shell can't find a user installation, run `~/.local/bin/lazyclash`.
2. Follow the wizard to install Mihomo, then import a subscription URL or a local YAML file.
3. Return to **Overview** and select **Start** under **Core Status**.

**Host TUN is off by default on Linux.** Ordinary proxy use requires no sudo. First activation asks for administrator approval to let Mihomo manage traffic for the entire host, including other users and system services. Subsequent toggles keep the same process and network permission. Choose **Revoke access** in TUN settings to remove the permission. [Permission model (Chinese)](docs/permissions.md)

## Terminal proxy

In interactive Bash, Zsh or Fish on Linux, run `lazyclash on` and follow the activation prompt if shown. Each `on` writes all six HTTP, HTTPS and ALL proxy variables at the next prompt. With Shell Integration loaded, **`lazyclash off` clears all six addresses**, including inherited or manually edited ones. It restores untouched bypass lists and leaves Mihomo running. Use `lazyclash off --stop` to stop Mihomo too.

Open the gear beside **Terminal Proxy** to copy commands for your shell or set the default for new terminals. Change the mixed port under **Core Settings → Proxy Ports**.
