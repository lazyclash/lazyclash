# lazyclash

Go 1.26+ 的 Mihomo 管理器，以 TUI 为主。允许为明确需求重构。除下述一次性升级外，不维护旧版兼容或自动迁移逻辑。

## v0.4.0 一次性升级

- 从 v0.1.0 至 v0.3.0 升级时，按实例识别并验证旧安装。普通代理自动原地升级，复用已核验的 Mihomo，无需用户手动卸载或重新下载。保留订阅、设置、策略选择、系统代理、自启和运行状态，必要时仅短暂重启原本运行的服务。
- 涉及 TUN 权限变更时先说明影响并取得明确确认。旧授权不得自动转为整机授权。拒绝、取消或无法交互时保留原状态，提示后续操作。
- 迁移须可重复执行。先备份，变更后验证，失败回滚，中断后可恢复。无法核实归属或完整性时停止并提供恢复指引。迁移完成后统一使用新版逻辑。

## 开发边界

- Cobra CLI 和 Bubble Tea TUI 共用 `internal/app` 用例，TUI 不调用 CLI。数据和协议逻辑归各业务包。包职责见[架构说明](docs/architecture.md)和[依赖检查](internal/architecture_test.go)。
- 页面负责局部交互和渲染，根 TUI 协调导航、共享运行状态和弹窗。优先复用 Charm Bubbles v2，遵循[操作按钮顺序与焦点规则](docs/tui-modals.md#操作按钮顺序)，危险确认默认聚焦安全退出项。
- 用户实例和 root 系统实例相互独立，`sudo lazyclash` 不复制或切换用户数据。系统实例用专用非 root 身份运行 Mihomo。未授权的普通代理无额外权限。Linux 用户和系统实例均须明确确认整机 TUN，授权后只授予 `CAP_NET_ADMIN`。关闭 TUN 保留权限，撤权和更换已授权内核需管理员确认。
- Linux 由 systemd 引导时使用 systemd，否则由每个实例的内置监护进程托管。管理事务中断后，在下次调用时恢复。详见[权限边界](docs/permissions.md)和[运行生命周期](docs/runtime-lifecycle.md)。
- 运行实验使用隔离数据目录和专用服务名。切勿提交订阅凭据、API 密钥、原始配置或未脱敏日志。

## 分支与合并

- 从最新的 `master` 创建短期分支，完成本机和 tx 分工验证后推送分支，向 `master` 提交 PR。除非用户针对本次操作明确授权，不得直接推送 `master`。
- 合并前确认 PR 最新提交的 CI 和所有必需检查通过。涉及系统服务、权限或打包的改动还要通过 Linux amd64 验收。检查失败时在原分支修复并复测，未触发的检查不能视为通过。
- 自己的零散修复可用 Squash 合并。保留他人的贡献记录。合并后确认没有独有改动，再清理本次临时分支。`dev` 和 `codex/gta6-theme` 仅作历史存档，原样保留。
- 发版时从已验证的 `master` 提交打标签并生成发行草稿。正式发布需用户另行确认。

## 验证与交付

- 按改动验证实际行为。`make check` 对主模块和固定的 Ultraviolet 依赖运行测试与 vet，竞态检查用 `make race`。脚本测试用 `python3 -m unittest discover -s scripts -p 'test_*.py'`。
- Linux 验证先读[验证指南](docs/verification.md#tx-隔离测试)。完整套件可按包分配。本机优先承担编译、`go vet`、纯单测、脚本单测、模拟终端测试和 Ultraviolet 等高内存竞态检查。使用独立临时目录，避免读写已有实例。清理旧配置代的测试用支持文件租约的本地磁盘。分开记录两台机器的结果和待补测项。
- 当前工作机缺少 `pidfd`。依赖新内核的用例和真实安装、服务、权限、网络及 TUN 测试在 `tx` 的 `lc-test` 容器内运行。先用 `ssh tx lc-test check` 自检，再按需选择 `user`、`root` 或 `system`。范围不明时用容器。自检和交叉编译不能替代验收。
- 禁止直接在 `tx` 宿主机安装、启停或替换 lazyclash、Mihomo，禁止改动宿主网络、DNS、服务及已有实例数据。隔离入口不可用时，不得把容器测试移到宿主机。
- 容器无法覆盖的场景使用专用 VM。按指南运行 `./scripts/verify-linux.sh "$VM"`，涉及用户服务或真实终端时运行 `./scripts/e2e.sh "$VM"`，双作用域或 host TUN 运行 `service-scopes-e2e.sh`。不得将 `tx` 作为这些脚本的 `$VM`。
- 使用 Conventional Commits。同步更新受影响的文档，PR 说明验证结果与限制，TUI 改动附终端截图和测试尺寸。
