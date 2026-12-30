<p align="center">
  <a href="https://lazyclash.pages.dev/en/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>A Linux terminal client for <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a></strong><br>
  Use your mouse or keyboard to manage profiles, switch nodes and inspect connections locally or over <a href="#manage-a-server-over-ssh">SSH</a>.
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="https://lazyclash.pages.dev/en/#demo">Try the demo</a> ·
  <a href="https://lazyclash.pages.dev/en/guide/start/">User guide</a> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="README.md">简体中文</a>
</p>

[![lazyclash overview showing proxy settings, site latency and live traffic. Click to try the demo](.github/assets/terminal-en.png)](https://lazyclash.pages.dev/en/#demo)

## Quick start

Install on the Linux machine (amd64 or arm64) that will run the proxy. For a remote server, sign in with `ssh user@host` first.

```sh
curl -fsSL https://lazyclash.pages.dev/en/install.sh | sh
```

<details>
<summary>Other installation methods (mirror, npm, Homebrew or offline)</summary>

**Download via a mirror**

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

Download one `.gz` file for your architecture and the matching `*_SHA256SUMS` file from [GitHub Releases](https://github.com/lazyclash/lazyclash/releases) into an empty directory. Check that the destination is neither a symlink nor managed by another installer. Run these commands in the download directory.

```sh
(
  set -- lazyclash_v*_linux_*64.gz
  [ "$#" -eq 1 ] && [ -f "$1" ] &&
    awk -v name="$1" '$2 == name { print }' "${1%_linux_*}_SHA256SUMS" | sha256sum --check - &&
    gzip -dc -- "$1" > lazyclash &&
    install -Dm 0755 -- ./lazyclash "$HOME/.local/bin/lazyclash"
)
```

See the [offline installation guide](https://lazyclash.pages.dev/en/guide/start/#offline-installation) for system-wide installs and older `.tar.gz` releases.

</details>

<details>
<summary>Upgrading from v0.1.0 through v0.3.0</summary>

Keep Mihomo installed when you update lazyclash. On v0.2.0 or earlier, update manually once through your [original installation channel](https://lazyclash.pages.dev/en/guide/updates/).

Run `lazyclash` as the original user. After verification, ordinary proxies upgrade automatically and keep their profiles, settings, node selections, system proxy, autostart and running state. Running services under the built-in supervisor restart briefly. Administrators upgrade system instances separately.

If TUN is active or a per-user grant remains, confirm the switch back to ordinary proxy mode. Revoking a per-user grant requires `sudo`. Canceling or running without an interactive terminal leaves the installation unchanged. **Host-wide TUN requires separate approval.** [Upgrade and recovery (Chinese)](docs/permissions.md#升级到-v040)

</details>

1. Run `lazyclash` and follow the wizard to install Mihomo. If the command isn't found, try `~/.local/bin/lazyclash`.
2. Select **Import config**, enter a subscription URL or the path to a YAML file and press `Enter`.
3. Press `1` to return to **Overview** and select **Start** under **Core Status**.
4. Press `2` to open **Proxies**. In a **Selector** group, click a node card or press `Enter` to switch nodes. Click the card’s top right corner or press `t` to test latency.

## Use the proxy

Choose what to proxy under **Overview → Proxy Settings**. Only TUN requires administrator approval.

| Switch | Scope | Notes |
| --- | --- | --- |
| [Terminal Proxy](docs/shell-integration.md) | Current shell | Turning it off clears proxy addresses, including inherited and manually set values |
| [System Proxy](docs/desktop-proxy.md) | Apps that follow desktop proxy settings (unavailable over SSH) | Replaces the previous proxy. Turning it off leaves that proxy disabled |
| [Host TUN](docs/permissions.md) | The entire host, including other users and system services | Turning it off keeps the permission granted on first use. Select **Revoke access** in settings to remove it |

In Bash, Zsh or Fish, you can also press `q` to exit the interface and run `lazyclash on`. If prompted, run the suggested `source` command in the same shell.

`lazyclash off` disables the proxy in this shell. Use `lazyclash off --stop` to stop Mihomo as well.

## Manage a server over SSH

After installing lazyclash on the server, open the remote interface from a Windows, macOS or Linux terminal. You can keep the Mihomo control port private.

```sh
ssh -t user@host lazyclash
```

Press `q` to return to your local terminal. Proxy settings apply only on the server. [SSH guide and troubleshooting](https://lazyclash.pages.dev/en/guide/ssh/)

---

<p align="center">
  <a href="https://github.com/lazyclash/lazyclash/issues">Report an issue</a> ·
  <a href="https://github.com/lazyclash/lazyclash/releases">Releases</a> ·
  <a href="https://linux.do/">LINUX DO</a>
</p>
