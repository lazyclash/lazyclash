---
title: Background services
description: Keep Mihomo running after logout or SSH disconnects. Learn how the service starts, stops and restarts.
---

Pressing `q` leaves Mihomo running. If closing the terminal or disconnecting SSH ends your last login session, systemd may stop your user services unless lingering is enabled. Reopening the interface leaves a stopped core stopped.

These examples assume `lazyclash` is in your `PATH`. For a source build, use `./bin/lazyclash`.

## Who runs the core?

| Host | Supervisor |
| --- | --- |
| Booted with systemd | Mihomo runs as a user service named `lazyclash-mihomo`. |
| No systemd | lazyclash starts `lazyclash-watch` alongside the core. The supervisor exits when you stop the core. |

The first core installation determines the supervisor. Both supervisors retry if the core exits unexpectedly.

## Keep running after logout

Turn on **Start on Boot** in **Settings → Core Management** to start Mihomo before login. If lingering is off for your account, review the prompt, choose **Authorize** and authenticate if the system asks. Canceling or failing authorization leaves autostart unchanged.

Lingering lets all your user services keep running after logout or an SSH disconnect. Turning off autostart for Mihomo leaves lingering enabled. If you disable lingering separately, an enabled service normally starts at login. Turn autostart off and back on to request authorization again.

To keep Mihomo running after logout without starting it at boot, enable lingering separately and start the core manually. Skip this step on hosts without systemd.

```sh
loginctl enable-linger "$(id -un)"
```

## Stop, restart and autostart

| Action | In lazyclash | In a terminal |
| --- | --- | --- |
| Stop | Overview → Stop | `lazyclash core stop` |
| Start | Overview → Start or Settings → Core Management → Start | `lazyclash core start` |
| Restart | Settings → Core Management → Restart | `lazyclash core restart` |
| Start on Boot | Settings → Core Management → Start on Boot | `lazyclash core enable` / `lazyclash core disable` |

- Restarting interrupts active connections.
- After a manual stop the core stays stopped until you start it again. If **Start on Boot** is enabled, it starts at the next boot.
- **Start on Boot** requires systemd. Changing it leaves the current running state unchanged.
- For a user service, this setting reads **Autostart** if lingering is disabled or its status is unknown. Mihomo may wait until you log in to start.

## Check status

```sh
lazyclash status           # Core, terminal proxy, active profile and proxy address
lazyclash status --json    # The same information for scripts
lazyclash doctor           # Check the service and control API
```

If startup fails five times within a minute under systemd, the service enters a failed state. Fix the cause, then clear the failure and try again.

```sh
systemctl --user reset-failed lazyclash-mihomo.service
lazyclash core start
```

## Uninstall the core

Stop the core and turn off **Start on Boot** if enabled. Run `lazyclash core uninstall` or choose the uninstall option under **Settings → Core Management → Core Version**. This removes the core, its service registration and runtime settings. Profiles and general settings stay in place.
