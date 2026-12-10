# git-next agent contract（OpenSpec 驱动）

这是替换用户 Windows Git 的产品仓库：**纯命令行、Go 唯一实现、cgo=0、无任何系统运行时依赖**。
需求与验收规范在 [`openspec/`](openspec/project.md)：改动行为前先读/写对应 capability spec，
实现后用真实门禁验收。本文件只保留**硬约束**；新增硬约束必须同时更新本文件、对应
`openspec/specs/<capability>/spec.md` 和 `tools/devtool/contract.go`——只写在文档里的约束不会被遵守。
legacy 栈（native C 引擎、MSYS/PortableGit 运行时、git-terminal、GCM、takeover/更新器、旧 MSI 矩阵
与其工具链）已整体废弃并删除，只存在于 Git 历史，禁止复活。

## 门禁速查

```text
task verify                 # fmt/vet/CGO=0 校验/测试/locales/契约/构建/L0（最低门禁）
go -C tools/devtool run . cli-accept --tier full    # 100 例发布门禁（SHA-1 + SHA-256）
go -C tools/devtool run . verify-repo-contract      # 源码契约
go -C tools/devtool run . check-runtime-defaults    # 默认值单源 + 真实二进制行为取证
go -C tools/devtool run . check-locales             # 接口语言
go -C tools/devtool run . perf-demo --size-mb 24 --reference   # 游戏仓库性能 demo
go -C tools/devtool run . msi-lifecycle --package <msi> ... # MSI 安装/修复/升级/卸载生命周期
```

## 进程安全（openspec/specs/process-safety）

一次调用曾产生 54,914 个 `git.exe` 耗尽机器。以下每条都是那次事故的直接产物：

- 一个 Git 进程不允许产生另一个 Git 进程；运行时绝不回退系统 Git/OpenSSH（用户显式配置的
  hook/filter 除外，且必须有界、随父进程退出回收）。拒绝时清晰失败，绝不静默启动子进程。
- `core.fsmonitor` 不是默认值（每仓库 12.1 MB 且仓库删除后守护进程仍存活）；谁打开谁提供回收
  （`git-process-watchdog --daemons`）。
- 测试必须有硬上限：devtool 子进程全部带超时、`WaitDelay` 与 Windows 作业对象（ACTIVE_PROCESS
  上限、KILL_ON_JOB_CLOSE），无限派生的测试必须死在上限里而不是耗尽机器。

## 运行时默认值（openspec/specs/runtime-defaults）

- 默认值唯一来源 `packaging/runtime-defaults/gitconfig`；`install-runtime-defaults`、`docs/DEFAULTS.md`
  与行为取证都从它渲染或逐字比对，持有副本非法。
- 每项默认值在 `docs/DEFAULTS.md` 写明理由与实测代价，由 `check-runtime-defaults` 在真实二进制上
  证明行为改变。行为取证按二进制能力切分：被测二进制未实现的行为面（如精简 CLI 无 manifest 绑定
  bundled helper）记为显式 `skip` 并写明原因，禁止静默跳过或假通过。改动后 `install-runtime-defaults`
  让本机生效。
- 长路径默认开启（规范化之后追加 `\\?\`、`core.longpaths=true`）；机器策略 `LongPathsEnabled` 只报告不代设。

## 产品行为

- 独立公开仓库，不改父项目 GitSSS。新仓库默认 `main`；保持 `.git` 兼容、ref/index 原子更新、
  主机密钥校验与已有凭据；改动在临时仓库验证。
- 未知命令和不支持语义必须清晰失败，不静默忽略选项或改仓库。不把凭据、私有部署标识写进源码、
  夹具、基准或报告。未配置文本一律 LF。
- 安装命令是 `git`。替换 Windows Git 已授权，但 `complete_git_parity` 为真且
  `docs/PARITY_ROADMAP.md` 各项验收前保持阻断。

## Go 唯一实现（openspec/specs/cli-parity）

- 本仓库只有 Go：禁止 Rust（`Cargo.toml`/`Cargo.lock`/`build.rs`/`*.rs`/`cargo`/`rustc` 调用）、
  禁止 Python、禁止 `import "C"`、`#cgo`、`CGO_ENABLED=1`；race detector 依赖 cgo，不属本仓库门禁。
- Go 1.27.3 是客户端、验收器、构建与发布编排唯一语言。入口 `cmd/git-next`，公共代码 `internal/**`，
  根 `go.mod` 锁定依赖；统一 `-mod=mod`。第三方只用 go.mod 成熟模块（go-git v6 等），
  禁止依赖系统级外部程序。
- 可复现构建：`CGO_ENABLED=0 GOTOOLCHAIN=go1.27.3 go build -mod=mod -trimpath -ldflags "-s -w" -o target/release/git ./cmd/git-next`（Windows 加 `.exe`）。
- `Taskfile.yml` 是日常开发唯一入口；`task verify` 聚合格式、vet、CGO=0 校验、测试、语言、契约、构建与 L0。
- 接口语言 `locales/<code>.json` + `go:embed`；英语源语言，缺失回退英语，部分翻译合法；语言改动过
  `check-locales`；不翻译产品标识、命令与选项名、机器可读输出与用户数据。

## 性能（openspec/specs/performance）

- 用户仓库是游戏工程（大二进制 + 海量小文件 + 深目录 + LFS 指针），绝对耗时决定能否替换
  Git。`git add -A` 曾是 270 秒、`git diff --stat` 34 秒，这类回归视为缺陷。
- 仓库访问统一走 `fastFS`（`internal/gitx/fastfs.go`），禁止回退 go-billy `BoundOS`（每个
  syscall 打开根目录句柄）；`Rename`/`TempFile` 必须自建父目录，go-git 的 dotgit 依赖该行为。
- 暂存走 `internal/gitx/fastadd.go`：单次遍历、并行哈希与落盘、loose object 直接写最终路径、
  index stat 快路（size/mode/mtime 全等 + 2 秒 racy 保护）。禁止回到
  `Worktree.AddWithOptions`（Status 全量构造 + 每 blob temp+rename）。
- 预算（`perf-demo` 24 MB / ~5.3k 文件，同机对比系统 Git）：`add -A` ≤ 60 s（Git 63–72 s）、
  二次 `add -A` ≤ 3 s、`commit` ≤ 10 s（Git 67–103 s）、`diff --stat` ≤ 5 s。夹具上限 100 MB。
- 报告只引用 `docs/benchmarks/` 的数字并写明机器、规模、日期；`perf-demo` 夹具必须确定性
  （固定种子），不得依赖系统 Git 才能运行（`--reference` 仅用于对比）。

## Windows 安装包（openspec/specs/windows-packaging）

- Windows 只交付 `package:windows` 产出的 per-machine 未签名 MSI；禁止 user 级 MSI、第二个 EXE/MSI
  变体、代码签名（未签名是预期状态）。payload 只有 `bin/git.exe` 单 File 行，禁止捆绑任何运行时、
  辅助器、终端/GUI 或更新器。git-next 就是 git 的纯命令行。
- 安装体验一流：MSI 带 WixUI 完整向导（欢迎/路径/进度/完成），支持修复/卸载入口，Major Upgrade 可用；
  UI 不改变 payload、范围与签名约束。
- 安装只做全局：固定 `Program Files\git-next\bin`，只写 HKLM 并在系统 PATH 末尾追加该目录；卸载移除
  这些写入。不提供用户级安装。
- `package:windows` 从二进制 `version --json` 取版本，核对 PE 架构、perMachine/ALLUSERS、单 File 行、
  Program Files 目录、唯一 PATH 表项；超过 12 MiB 预算直接失败。包体目标 < 20 MB。

## 文档

- `docs/GIT-GUIDE.md` 白话手册每条命令必须是二进制真实接受的；`docs/WHY-GIT-NEXT.md` 数字来自
  `docs/benchmarks/`，写明作用域（机器/规模/日期），局限与收益一样直白。
- GitHub 文档站 `github-docs/`（React 19 + vite-plus），默认落地 `#/download`，`base` 必须 `/git-next/`，
  `task docs:react:verify` 过 check/test/build；面向非技术用户的教程不得列出当前 Go 实现不支持的命令。
- 旧手册由 `task docs` 重生成到 `docs/site/`，HTML 过期是缺陷；`task docs:publish:react` 发布到 `gh-pages`
  （临时索引构建分支，不碰工作区）；预览包明确标注，不得冒充 Release 正式资产。

## 验证与发布（openspec/specs/release）

- 主体、验收器、构建、打包、文档、发布编排全部 Go。`task verify` 是最低门禁；合并/tag 过 L0（40 例），
  发布分支过 full（100 例，含 SHA-1/SHA-256 仓库）。失败用例必须进 JSON，不得静默跳过。
- Harness 隔离 HOME/USERPROFILE/XDG/SSH，空 PATH/GIT_EXEC_PATH，子进程超时，退出回收；参考 Git
  只用于验收夹具，不得作为运行时回退。
- 一键下载 `install.ps1`（Windows）/`install.sh`（POSIX）：GitHub 直连+镜像加速（gh-proxy.com/
  ghfast.top/mirror.ghproxy.com）测速选快、SHA-256 对账 SHA256SUMS、per-machine 全局安装、`--uninstall`；
  不得要求系统 git/ssh/cargo。
- 禁止 GitHub Actions 打包或把 CI 状态当发布闸门；格式化、vet、CGO=0 测试、打包、校验和全部本机运行。
  Conventional Commits + `Assisted-by:` 尾注；禁止 force push、amend、squash、自动 sign-off。
- 禁止逐特性增量版本；完整需求范围逐条验证后创建整合标签与包版本。同一时刻只保留一个当前 Release，
  新整合版本发布后删除旧 tag/Release。Windows 只发布一个未签名 machine MSI，POSIX 发布四个纯 Go tar.gz
  （`package:archives`，`bin/git` 布局），`task checksums` 生成 SHA256SUMS。
- MSI 真实生命周期（安装/修复/升级/卸载/重装）必须用 `msi-lifecycle` 或 UAC 提权矩阵实测通过后才可发布；
  打包自检不算安装验证。

## 并行开发与 OpenSpec 持续维护

- 开发统一用 **20 个以上 sub agent 并行**推进，目的是超快做完：主 agent 只做拆解、派发、合并与门禁复跑，
  按 capability 切片（进程安全 / 默认值 / 打包 MSI / CLI 行为 / 发布脚本 / 文档），切片之间不共享文件；
  `contract.go`、`Taskfile.yml`、`AGENTS.md`、spec 这类共享文件由主 agent 串行收口。
- 每个 sub agent 必须拿到目标文件清单、验收命令、禁止触碰的文件，以及完成后必须自跑的门禁；
  合并后由主 agent 串行跑 `task verify`、`cli-accept --tier full`、`check-runtime-defaults`、`msi-lifecycle`，
  任何一项红即整体回退，禁止用"局部绿"当交付。并行不降低门槛。
- OpenSpec 是活文档：每次发布后回写变更行为与 `docs/PARITY_ROADMAP.md` 缺口行；spec 与实现不一致视为缺陷。

改变产品行为约束：先更新本文件、`tools/devtool/contract.go` 与对应 openspec spec，再改实现。
