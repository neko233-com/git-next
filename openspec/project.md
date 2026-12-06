# git-next — OpenSpec 项目说明

git-next 是替换用户 Windows Git 的纯命令行 Git 客户端（Go 1.27 唯一实现，cgo=0）。
所有需求以 OpenSpec 驱动：先写/改 `openspec/specs/<capability>/spec.md`，再改实现，最后用真实门禁验收。

## 能力目录

| capability | 职责 | 验收门禁 |
|---|---|---|
| `process-safety` | 进程派生、桥接转发、守护进程回收、测试资源上限 | `verify-repo-contract`、`verify-freestanding-bridge` |
| `runtime-defaults` | 运行时默认值单源、长路径、行为实测 | `check-runtime-defaults`、`docs/DEFAULTS.md` |
| `windows-packaging` | 单一 per-machine 未签名 MSI、预算、卸载清理 | `package-windows` 自检、回执 JSON |
| `cli-parity` | Git 命令行为对齐（含 SHA-1/SHA-256 仓库） | `cli-accept --tier l0/full` |
| `release` | 打包、校验和、一键下载、GitHub Release | `task verify`、`install.ps1`/`install.sh` 测速下载 |

## 工作流

1. 需求变更先落 `openspec/specs/<capability>/spec.md` 的 Requirement/Scenario。
2. 实现变更必须同步 `AGENTS.md` 硬约束与 `tools/devtool/contract.go`（只写文档的约束不会被遵守）。
3. 验收只认真实门禁输出（`cli-accept`、`task verify`、打包回执），"感觉没问题"不算通过。
