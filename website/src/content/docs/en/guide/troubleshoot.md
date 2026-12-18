---
title: Troubleshoot connections
description: Find out why a site is slow or unreachable by checking the matching rule, proxy chain, node latency and Mihomo logs.
---

## Cannot reach a site?

Confirm that Overview shows **Running**. If every site fails, [verify that requests reach the proxy](../proxy/#verify-a-request). If only one site fails, send another request from the affected app and follow the steps below.

## Check site latency

**Overview → Site Latency** lists GitHub, Google, Cloudflare and Bilibili by default. Click the lightning icon or the previous result below a site name to test it with the current routing.

Use **＋** on the card to add targets. Click **⚡︎** in the header to test all sites, including those outside the visible list. Hover over the icon or focus it with `Tab` to see the tooltip.

The measurement ends when the first HTTP response headers arrive. An HTTP error such as 403 or 500 still produces a time in milliseconds. To compare nodes against one URL, [test them in Proxies](#test-a-node).

## Trace a connection

[Try tracing a GitHub connection](../../#demo/trace)

1. Press `4` for **Connections**.
2. Press `/` and enter part of the domain, such as `github`. You can also search by IP, port, process name or rule.
3. Press `Enter` to return to the list and again to open the connection details.

The details show the matching rule and proxy chain. Follow the chain through the proxy groups to the final node.

![Connection details for api.github.com showing RuleSet(github) and the route through PROXY to HK 01](../../../../assets/guides/troubleshoot-en.png)

| Problem | What to try |
| --- | --- |
| The connection disappeared | Press `v` for **Closed** and search again. |
| The list changes too fast | Press `p` to pause the display. Press it again to resume. |
| Neither list shows the request | Retry the request and [check your terminal or system proxy](../proxy/). |

Closed history keeps up to 500 recent entries since the interface opened. Very short connections can end between samples.

## Check the matching rule

1. Press `5` for **Rules**. The first match from the top wins.
2. Press `/` to search by domain, rule type or target.
3. Press `→` on the rule to inspect its target group and active node. Press `Backspace` to return to the rule.

The Rules page is read-only. To route a domain through another group, prepend a rule in [profile overrides](../subscriptions/#customize-a-profile-with-overrides).

## Test a node

Press `2` for **Proxies**. Press `Shift+T` on a group to test all members or `t` on a single node. If a node times out, switch to another and retry.

## Read the logs

Press `6` to view logs from Mihomo.

- Press `/` to search for a domain.
- Press `l` to filter for warnings or errors.
- Press `f` to pause the display and `End` to return to the latest entry.

The interface collects logs only while open and keeps the last 200 entries. Subscription URLs and keys are masked. Review domains and addresses before sharing logs.

## The core will not start

Exit the interface and run the following checks.

```sh
lazyclash status
lazyclash doctor
```

`status` reports the core state, active profile and proxy address. `doctor` checks the service and control API. For a source build, use `./bin/lazyclash`. If Mihomo stops when you log out, see [Keep running after logout](../background/#keep-running-after-logout).

## Installation or authorization fails

- Check GitHub Releases for a stable build for your architecture. On restricted networks, try [offline installation](../start/#offline-installation). If verification fails, download the archive and matching checksums again.
- For a port conflict, use `ss -lntup` to identify the listener. Choose a free port in Settings and leave other instances running.
- On systemd hosts, run `systemctl --user status` as the client user. If the user manager is unavailable, check the login session and user bus. Hosts booted without systemd use the [built-in supervisor](../background/).
- If TUN authorization fails, check [permissions](../permissions/), `/dev/net/tun`, iproute2 and nftables. Ask an administrator to verify the helper version and permissions. You can still use the regular proxy.
