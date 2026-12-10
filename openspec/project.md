# git-next — OpenSpec 项目说明

git-next 是替换用户 Windows Git 的纯命令行 Git 客户端（Go 1.27 唯一实现，cgo=0）。
所有需求以 OpenSpec 驱动：先写/改 `openspec/specs/<capability>/spec.md`，再改实现，最后用真实门禁验收。

## 能力目录

| capability | 职责 | 验收门禁 |
|---|---|---|
| `process-safety` | 进程派生边界、守护进程回收、测试资源上限 | `verify-repo-contract`、`cli-accept` 作业对象隔离 |
| `runtime-defaults` | 运行时默认值单源、长路径、行为实测 | `check-runtime-defaults`、`docs/DEFAULTS.md` |
| `windows-packaging` | 单一 per-machine 未签名 MSI、一流安装体验、预算、卸载清理 | `package-windows` 自检、`msi-lifecycle`、回执 JSON |
| `cli-parity` | Git 命令行为对齐（含 SHA-1/SHA-256 仓库） | `cli-accept --tier l0/full` |
| `performance` | 大仓库/游戏工程热路径（fastFS、fastadd、stat 快路、diff 快照）与性能预算 | `perf-demo`、`fastadd_test.go`、`docs/benchmarks/` |
| `release` | 打包、校验和、一键下载、GitHub Release | `task verify`、`install.ps1`/`install.sh` 测速下载 |

## 工作流

1. 需求变更先落 `openspec/specs/<capability>/spec.md` 的 Requirement/Scenario。
2. 实现变更必须同步 `AGENTS.md` 硬约束与 `tools/devtool/contract.go`（只写文档的约束不会被遵守）。
3. 验收只认真实门禁输出（`cli-accept`、`task verify`、打包回执），"感觉没问题"不算通过。

## 并行开发（强制）

统一用 **20 个以上 sub agent 并行**推进，目的是把工作在一次会话内做完：

1. 主 agent 只做拆解、派发、合并与门禁复跑，不亲自写可并行的实现。
2. 按 capability 切片派发（进程安全、默认值、打包/MSI、CLI 行为、发布/下载脚本、文档）；切片之间不得共享同一文件。
   共享文件（`contract.go`、`Taskfile.yml`、`AGENTS.md`、spec）由主 agent 串行收口。
3. 每个 sub agent 必须拿到：目标文件清单、验收命令、禁止触碰的文件，以及完成后必须自跑的门禁。
4. 合并后由主 agent 串行跑 `task verify`、`cli-accept --tier full`、`check-runtime-defaults`、`msi-lifecycle`；
   任何一项红即整体回退，不允许用"局部绿"当交付。
5. 并行不降低门槛：spec 先行、契约同步、真实门禁验收三条对每个 sub agent 同样有效。

## 持续维护

OpenSpec 是活文档：每次发布后把新增/变更的行为回写到对应 spec，`docs/PARITY_ROADMAP.md` 的缺口行同步更新；
spec 与实现不一致视为缺陷，由 `verify-repo-contract` 与评审共同拦截。
