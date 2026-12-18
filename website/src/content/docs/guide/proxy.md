---
title: Use a proxy
description: Enable a terminal or desktop proxy on Linux, verify a request with curl and troubleshoot connections that still go directly.
---

On a new installation, [set up Mihomo](../start/) first.

## Current shell

In interactive Bash, Zsh or Fish, run `lazyclash on`. It starts Mihomo if needed and checks the local mixed port before enabling the proxy. On first use, lazyclash may install Shell Integration. If you see a `source` command, run it in **the same shell**.

Wait for the next prompt before running `curl` or `lazyclash status`. Chaining commands with `lazyclash on && curl …` would use the previous environment.

Run `lazyclash core start` to start Mihomo without changing this shell’s proxy settings.

[Try enabling the terminal proxy](../../#demo/shell)

You can also enable the terminal proxy in the interface.

1. Run lazyclash directly from an interactive Bash, Zsh or Fish shell.
2. Turn on **Terminal Proxy** under **Overview → Proxy Settings**. If Mihomo is stopped, choose **Start and enable**. Until you leave the interface, toggling it again cancels the request.
3. If activation is needed, select **Copy and quit**, then paste and run the `source` command in **the same shell**. You can also press `q` and use the command printed on exit. If integration is already loaded, press `q` to return to the prompt.

![Overview with Proxy Settings highlighted. Terminal Proxy is the first switch, independent of System Proxy.](../../../assets/guides/proxy-en.png)

Over SSH the switch affects the current shell on the remote host. Your local terminal and other SSH sessions keep their own settings. To enable the proxy in new terminals by default, open **Settings → Proxy Settings → Terminal Proxy**, enable the default for new terminals and save.

### Turn off the shell proxy

To stop proxy use in **this shell**, run `lazyclash off`. Mihomo keeps running for other terminals and apps.

This clears the proxy addresses set by lazyclash and restores your bypass lists. Earlier proxy addresses stay cleared. Later manual edits are preserved. You can also run the command after Mihomo has stopped.

To stop the core as well, use `lazyclash off --stop`. This interrupts every terminal and app using this instance.

## Verify a request

Run this command in the same terminal to see which address curl connects to.

```sh
curl -sS -o /dev/null -w '%{remote_ip}:%{remote_port}\n' https://example.com
```

The default is `127.0.0.1:7897`. If you changed the mixed port at startup, expect that port instead.

**Overview → Exit IP** shows the public IP, location, ISP and autonomous system number (ASN) that `ipwho.is` sees through Mihomo. Click ↻ to refresh. In rule mode, other sites can take different routes.

To see the actual route, open lazyclash in a second terminal and press `4` for **Connections**. Send the request from the original shell. Press `/` to search for the domain and `Enter` to inspect the matching rule and proxy chain. A short request can finish between samples.

## Desktop apps

In a supported local graphical session, turn on **System Proxy** under **Overview → Proxy Settings**. This applies to new connections from apps that follow the current user's desktop proxy settings. In SSH sessions the switch is unavailable. You can still edit and save rules under **Settings → Proxy Settings → Bypass Rules**.

**Shared rules** apply to both proxies. Expand **Terminal proxy only** or **System proxy only** to add exceptions for one proxy. Separate hosts, domain suffixes, IPs or CIDRs with commas or new lines. Check the merged preview before saving.

The terminal and system proxies share a mixed port and have independent switches. To change the mixed port, open **Settings → Core Settings → Ports & Access → Proxy Ports**.

## Common questions

### Why does curl still connect directly?

If the proxy is not working after you enabled it in the interface, press `q` to return to the prompt. Run `lazyclash status` in the same terminal to check the core and the terminal proxy. If activation is pending, run the `source` command shown below the status. If the core is stopped, run `lazyclash on`. If you see **Bypass all**, check `no_proxy`, `NO_PROXY` and the terminal bypass list for `*`. You can also check the destination under **Settings → Proxy Settings → Bypass Rules → Terminal proxy only**.

### What if the port is in use?

Choose the free port suggested at startup, or select the manual option and enter a different port. Update the proxy address in any apps you configured manually.

### Does TUN affect other users?

User TUN handles new local connections from the authorized account. Host TUN requires separate confirmation by root in the system instance. Only one scope can be active at a time. See [TUN authorization and revocation](../permissions/#tun).

If you still cannot connect, [run diagnostics](../shortcuts/#status-and-diagnostics) to check the core and control API.
