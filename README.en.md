<p align="center">
  <a href="https://lazyclash.pages.dev/en/">
    <img src="docs/images/logo.svg" width="156" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>A <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a> client for the Linux terminal</strong><br>
  Use your mouse to switch nodes, manage profiles and inspect connections, even over SSH.
</p>

<p align="center">
  <a href="https://lazyclash.pages.dev/en/#demo">Try the demo</a> ·
  <a href="https://lazyclash.pages.dev/en/guide/">User guide</a> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="README.md">简体中文</a>
</p>

## Quick start

Run this command on Linux (amd64 or arm64). For a remote server, sign in with `ssh user@host` first.

```sh
curl -fsSL https://lazyclash.pages.dev/en/install.sh | sh
```

1. Run `lazyclash` and follow the prompts to install Mihomo.
2. Select **Import config**, enter a subscription URL or YAML file path and press `Enter`.
3. Press `1` to return to **Overview**. Select **Terminal Proxy** → **Start and enable** → **Enable now**.

A new shell opens with the proxy enabled. Type `exit` to return to your previous shell.

<details>
<summary>Other installation methods (mirror, npm, Homebrew or offline)</summary>

**Mirror**

```sh
curl -fsSL https://lazyclash.pages.dev/en/install.sh | sh -s -- --mirror https://gh-proxy.org/
```

**npm**

```sh
npm install -g lazyclash
```

**Homebrew**

```sh
brew install --cask nelvko/tap/lazyclash
```

**Offline installation**

Download one `.gz` file for your architecture and the matching `*_SHA256SUMS` file from [Releases](https://github.com/lazyclash/lazyclash/releases) into an empty directory. Check that the destination is neither a symlink nor managed by another installer. Run these commands in the download directory.

```sh
(
  set -- lazyclash_v*_linux_*64.gz
  [ "$#" -eq 1 ] && [ -f "$1" ] &&
    awk -v name="$1" '$2 == name { print }' "${1%_linux_*}_SHA256SUMS" | sha256sum --check - &&
    gzip -dc -- "$1" > lazyclash &&
    install -Dm 0755 -- ./lazyclash "$HOME/.local/bin/lazyclash"
)
```

If your shell can't find the command, try `~/.local/bin/lazyclash`. [Install location and PATH](https://lazyclash.pages.dev/en/guide/start/#install-location-and-path)

</details>

[![lazyclash overview showing proxy switches, site latency and live traffic](.github/assets/terminal-en.png)](https://lazyclash.pages.dev/en/#demo)

## Everyday use

- **[Switch nodes](https://lazyclash.pages.dev/en/guide/nodes/)** — Press `2` to open **Proxies**. In a **Selector** group, click a node to switch or the top right corner of its card to test latency.
- **[Terminal proxy](docs/shell-integration.md)** — In Bash, Zsh or Fish, run `lazyclash on` to enable the proxy. `lazyclash off` clears proxy addresses in the current shell, including any you set manually.
- **[Remote access](https://lazyclash.pages.dev/en/guide/ssh/)** — Run `ssh -t user@host lazyclash` to open the interface on the server. Press `q` to return to your local terminal.

[System proxy](https://lazyclash.pages.dev/en/guide/proxy/#desktop-apps) · [Host TUN permissions](docs/permissions.md) · [Upgrade notes](CHANGELOG.md#english)

---

<p align="center">
  <a href="https://github.com/lazyclash/lazyclash/issues">Report an issue</a> ·
  <a href="https://github.com/lazyclash/lazyclash/releases">Releases</a> ·
  <a href="https://linux.do/">LINUX DO</a>
</p>
