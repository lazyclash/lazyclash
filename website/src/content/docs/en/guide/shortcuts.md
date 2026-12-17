---
title: Shortcuts and CLI
description: Navigate the terminal, test proxy groups and manage Mihomo from the command line.
---

Use number keys to open pages. Move between controls with `Tab` and `Shift+Tab`, navigate with the arrow keys, confirm with `Enter` and go back with `Esc`. When editing text, press `Esc` before using page shortcuts.

Click the **lazyClash** logo at the top of the sidebar to see the client version and project link. On narrow screens, open the menu first. You can also press **A** with navigation focused. In **About**, press **U** or choose **Check for updates** to check manually. Press **Q** or **Esc** to return. To update Mihomo, open **Settings → Core Management → Core Version**.

Choose a direct connection, GitHub acceleration or a proxy in **Settings → General → Resource Downloads**. Client update checks, core downloads and setup of missing default GEO files use this preference. Use **Subscription Downloads** in the same section to set the default User-Agent and timeout for subscriptions.

## Page reference

| Key | Page | Common actions |
| --- | --- | --- |
| `1` | Overview | Start or stop the core, change routing mode and check Live Traffic. |
| `2` | Proxies | `/` searches, `t` tests one node, `Shift+T` tests the group and `s` changes the sort order. |
| `3` | Profiles | Press `m` on a card for the menu or `Enter` for profile settings. |
| `4` | Connections | `/` searches, `p` pauses the display and `v` switches between active and closed connections. |
| `5` | Rules | `/` filters rules and `→` opens the target proxy group. |
| `6` | Logs | `/` searches, `f` pauses or resumes and `End` goes to the latest entry. |
| `7` | Settings | Configure ports, DNS, language and theme. |

Scroll down in Overview with the mouse wheel or `PgDn`. To jump to **Live Traffic** from the navigation, press `Tab` and then `End`. The graph shows the last 60 seconds. Each reading sits below its label unless the card itself is too large to fit in the viewport.

**↑ Upload** and **↓ Download** show current rates. Session totals reset when Mihomo restarts. The provider supplies the usage on the profile card separately.

Before installing the core for the first time, press `L` on the install card or click the language name in the bottom bar. `L` still works when the bar is hidden. After installation, change the language in **Settings → General → Language**.

Press `S` to switch between day and night or `Z` to pet the cat. Both keys also work in **About**, `lazyclash about` and `lazyclash cat`. During setup, press `M` for the minimal view or `D` for file details during a download.

Lowercase letters work for all these shortcuts. When editing a path or version, letters go into the field. You can still click the language name in the bottom bar.

The bottom bar shows shortcuts for the focused control. Press `Ctrl+T` to hide or show it, or toggle **Settings → General → Shortcut Hints**.

## Choose a node by latency

To switch nodes, click a node card in a manual group or test latency first and select a node with the keyboard. Set the test URL and per-node timeout in **Settings → General → Proxy Latency Test**. These settings apply to manual node and group tests only.

[Try testing and switching nodes](../../#demo/nodes)

Press `2` for **Proxies**. Press `Shift+T` on a manual group of type `Selector`. Wait for results, then press `s` until the sort mode is `ms`. Move to a suitable node with the arrow keys and press `Enter`. Use `f` to find the current selection.

![PROXY group results showing 38 ms for HK 02 and a timeout for SG 01](../../../../assets/guides/shortcuts-en.png)

## Status and diagnostics

After [installation](../start/), use `lazyclash` if it is in your `PATH`. If your shell cannot find the command, use `~/.local/bin/lazyclash` for a user install, `/usr/local/bin/lazyclash` for a system install or `./bin/lazyclash` from the project directory for a source build.

Use [the terminal proxy commands](../proxy/) to enable the proxy in this shell with `lazyclash on` and clear the proxy addresses set by lazyclash with `lazyclash off`.

```sh
lazyclash status                # Core, active profile and proxy address
lazyclash status --json         # JSON for scripts
lazyclash doctor                # Check the service and control API
lazyclash core upgrade --check  # Check for Mihomo updates
lazyclash --help                # List commands
```

## Start and stop the core

Press `q` to exit the interface while the core keeps running. To stop it, select **Stop** in Overview or run `lazyclash core stop`. Use `lazyclash core start` to start it and `lazyclash core restart` to restart it. Restarting interrupts active connections.
