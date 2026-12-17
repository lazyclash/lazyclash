---
title: 后台运行
description: 退出界面后 Mihomo 继续运行。了解内核由谁托管，如何停止和开机自启，以及什么时候需要 linger。
---

按 `q` 退出界面不会停止 Mihomo。未启用 linger 时，如果关闭终端或断开 SSH 结束了当前账号的最后一个登录会话，systemd 可能停止用户服务。重新打开界面也不会自动启动已经停止的内核。

本页的命令假设 `lazyclash` 已在 `PATH` 中。从源码构建时使用 `./bin/lazyclash`。

## 内核由谁托管

| 主机 | 托管方式 |
| --- | --- |
| 由 systemd 引导 | Mihomo 作为当前用户的 systemd 服务运行，服务名为 `lazyclash-mihomo` |
| 没有 systemd | lazyclash 在启动内核时运行监护进程 `lazyclash-watch`，停止内核时它一同退出 |

托管方式在首次安装内核时确定。两种方式下，内核异常退出后都会自动重试。

## 注销后继续运行

在「设置 → 内核管理」打开「开机自启」，Mihomo 就能在登录前启动。如果当前账号尚未启用 linger，界面会先说明影响。选择「授权并开启」，按系统提示验证身份。取消或授权失败时，自启设置保持不变。

linger 允许当前账号的所有用户服务在注销或断开 SSH 后继续运行。关闭 Mihomo 自启会保留 linger。如果后来单独停用 linger，已开启自启的 Mihomo 通常要等登录后才启动。可以关闭再重新打开自启开关来请求授权。

如果只想在注销后继续运行，不希望 Mihomo 随系统启动，可以单独启用 linger，再手动启动内核。没有 systemd 的主机可跳过这一步。

```sh
loginctl enable-linger "$(id -un)"
```

## 停止、重启和自启

| 目的 | 在界面里 | 在命令行里 |
| --- | --- | --- |
| 停止内核 | 在「概览」点击「停止」 | `lazyclash core stop` |
| 启动内核 | 在「概览」或「设置 → 内核管理」点击「启动」 | `lazyclash core start` |
| 重启内核 | 「设置 → 内核管理」中的「重启」 | `lazyclash core restart` |
| 开机自启 | 「设置 → 内核管理」中的「开机自启」 | `lazyclash core enable` 或 `lazyclash core disable` |

- 重启会中断活动连接。
- 手动停止后，内核保持停止，直到你再次启动。开机自启开着时，下次开机它仍会启动。
- 开机自启只在 systemd 托管时可用，切换它不改变内核当前的运行状态。
- 如果用户服务的这项设置显示为「自动启动」，说明未启用 linger 或无法确认其状态。此时无法保证 Mihomo 在登录前启动。

## 查看状态

```sh
lazyclash status           # 内核、终端代理、当前订阅和代理地址
lazyclash status --json    # 同样的内容，供脚本读取
lazyclash doctor           # 诊断服务和控制 API
```

systemd 托管的内核在一分钟内连续五次启动失败后，会停止重试并显示失败。排除原因后清除失败状态，再启动。

```sh
systemctl --user reset-failed lazyclash-mihomo.service
lazyclash core start
```

## 卸载内核

停止内核并关闭已启用的开机自启后，运行 `lazyclash core uninstall`，或在「设置 → 内核管理 → 内核版本」选择「卸载 Mihomo…」。它会移除 Mihomo、服务注册和内核运行设置，保留订阅和通用设置。
