---
title: Permissions and instances
description: Understand the user and system instances, when TUN needs authorization and how to revoke access.
---

The account that [installs lazyclash](../start/) determines the binary location. The account that runs it determines the instance. For example, a regular user running the system-wide `/usr/local/bin/lazyclash` still opens their own profiles and settings.

| | User instance | System instance |
| --- | --- | --- |
| Open | `lazyclash` | `sudo /usr/local/bin/lazyclash` |
| Data directory | `~/.local/share/lazyclash` | `/var/lib/lazyclash/lazyclash-mihomo` |
| Mihomo runs as | The current user | A dedicated non-root account with no login shell |
| Local HTTP and SOCKS proxies | Supported | Supported |
| TUN Mode / Host TUN | Local traffic from the authorized user | Local traffic across the host after explicit confirmation |

## User instance

- Ordinary proxy use and core updates need no sudo. Mihomo runs with regular user privileges.
- Your profiles, settings and core live under your home directory.
- The HTTP and SOCKS proxies share port 7897 and listen on the local host by default.

Other users on the same host can also connect to a local proxy port. On a shared machine, restrict access under **Settings → Core Settings → Ports & Access → User Authentication**.

## System instance

`sudo /usr/local/bin/lazyclash` opens root's separate data and service. It leaves your regular user's subscriptions and settings untouched. Install the core and import a profile separately for the system instance.

- Both instances can coexist if they use different ports.
- The system instance runs Mihomo as a dedicated non-root user with read access to its configuration and write access to its runtime directory.
- The lazyclash process running as root handles downloads, configuration and deployment. Install the program in a protected location such as `/usr/local/bin` before running it with sudo.

## TUN

For a terminal or desktop app you can use the [terminal or system proxy](../proxy/). To route new local connections from your account, enable the virtual network interface (TUN).

### Enable user TUN

1. Run `lazyclash` and turn on **TUN Mode** under **Overview → Proxy Settings**.
2. Review the scope and choose **Install, authorize and enable**. If the helper is already installed, choose **Authorize and enable**. Enter your password only at the system sudo prompt.
3. Check the actual status in Overview. Later toggles, restarts and core updates can reuse the authorization. Your user service and profiles stay in place.

With the default installation at `~/.local/bin/lazyclash`, one sudo authorization installs the helper and grants access for your user. You can do this from the user instance. Make sure you trust the running build first.

Release builds use the system curl to fetch the matching checksum from GitHub. A failed download or a checksum mismatch stops installation. Development builds have no official checksum, so use only trusted builds. On offline machines or systems with limited sudo access, an administrator can [preinstall the helper](https://github.com/nelvko/lazyclash/blob/HEAD/docs/permissions.md#普通用户首次开启).

While TUN is active, the network helper manages the interface, routes and filtering rules. It exits when you turn TUN off. The host needs dual-stack networking, `/dev/net/tun`, iproute2, nftables and pidfd support.

Turning TUN off keeps the authorization for later use. To remove it, open **Settings → Proxy Settings → TUN Mode** and choose **Revoke access**. Revoke access before uninstalling. A fresh installation needs authorization again.

### Enable host TUN as root

Run a protected installation with `sudo /usr/local/bin/lazyclash`. Enable **Host TUN** under **Overview → Proxy Settings** and confirm the impact on other accounts and system services. Outbound traffic from the dedicated Mihomo account keeps its original route. Only one instance can own TUN. Turn it off in the original instance before switching.

### Verify and troubleshoot

- With the core running, changes apply immediately. Disabling TUN can interrupt existing connections. When the core is stopped, changes apply on the next start.
- An existing TUN in the network namespace, conflicting managed routes or firewall conntrack zones can prevent activation. Check existing VPN and firewall settings first.
- Mihomo handles port 53 DNS requests that enter TUN. System DNS settings stay unchanged. A separate resolver may send queries under a different user.
- Setting `tun.enable` in a subscription does not grant permission. If TUN is inactive, open its details for the reason. Run `lazyclash doctor` for the user instance. To check the system instance, run the protected installation as root.
