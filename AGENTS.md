# git-next agent contract（OpenSpec 驱动）

这是替换用户 Windows Git 的产品仓库。需求与验收规范在 [`openspec/`](openspec/project.md)：
改动行为前先读/写对应 capability spec，实现后用真实门禁验收。本文件只保留**硬约束**；
新增硬约束必须同时更新本文件、对应 `openspec/specs/<capability>/spec.md` 和
`tools/devtool/contract.go`——只写在文档里的约束不会被遵守。

## 门禁速查

```text
task verify                 # fmt/vet/CGO=0 校验/测试/locales/契约/构建/L0（最低门禁）
go -C tools/devtool run . cli-accept --tier full    # 100 例发布门禁（SHA-1 + SHA-256）
go -C tools/devtool run . verify-repo-contract      # 源码契约
go -C tools/devtool run . verify-freestanding-bridge # 桥接回执
go -C tools/devtool run . check-runtime-defaults    # 默认值行为实测
go -C tools/devtool run . check-locales             # 接口语言
```

## 进程安全（openspec/specs/process-safety）

一次调用曾产生 54,914 个 `git.exe` 耗尽机器。以下每条都是那次事故的直接产物：

- 一个 Git 进程不允许产生另一个 Git 进程，除非是它自己的、有界的子进程。桥接转发比较**文件身份**（卷序列号+文件索引），不比较字符串；跳数上限 `GIT_NEXT_BRIDGE_DEPTH`≤4；拒绝转发退出 127 并说明修复工具，绝不启动子进程；安装程序拒绝"目标即自身"的映射。
- CRT-free 桥接保持完整 `/O2`，`freestanding-memory.c` 四个函数体关闭优化，不得改用 `/Ob1`；打包前必须重编桥接，`assemble-native-windows` 只认带当前哈希、`optimizer=O2`、`ob1_workaround=false`、导入表仅 `kernel32`/`advapi32`（GUI 加 `user32`）的回执。
- `core.fsmonitor` 不是默认值（每仓库 12.1 MB 且仓库删除后守护进程仍存活）；谁打开谁提供回收（`git-process-watchdog --daemons`）。
- 测试必须有硬上限（容器 `--pids-limit 128 --memory 2g`，Windows 作业对象 64 进程），无限派生的测试必须死在容器里。

## 运行时默认值（openspec/specs/runtime-defaults）

- 默认值唯一来源 `packaging/runtime-defaults/gitconfig`；载荷配置、迁移覆盖（`Takeover.Core.psm1` 字面量逐字比对）、证据复用校验（`native-msi-evidence`）必须渲染或逐字比对，持有副本非法。
- 每项默认值在 `docs/DEFAULTS.md` 写明理由与实测代价，由 `check-runtime-defaults` 在真实二进制上证明行为改变。行为取证按二进制能力切分：被测二进制未实现的行为面（如精简 CLI 无 manifest 绑定 bundled helper）记为显式 `skip` 并写明原因，禁止静默跳过或假通过。改动后 `install-runtime-defaults` 让本机生效。
- 长路径默认开启（规范化之后追加 `\\?\`、`core.longpaths=true`）；机器策略 `LongPathsEnabled` 只报告不代设。

## 产品行为

- 独立公开仓库，不改父项目 GitSSS。新仓库默认 `main`；保持 `.git` 兼容、ref/index 原子更新、主机密钥校验与已有凭据；改动在临时仓库验证。
- 绝不在运行时回退系统 Git/OpenSSH（用户显式配置的 hook/filter 与验收夹具除外）；未知命令和不支持语义必须清晰失败，不静默忽略选项或改仓库。
- 不把凭据、私有部署标识写进源码、夹具、基准或报告。未配置文本一律 LF；`docs/benchmarks/`、`packaging/` 锁定文件是字节级证据。
- 安装命令是 `git`。替换 Windows Git 已授权，但 `complete_git_parity` 为真且 `docs/PARITY_ROADMAP.md` 各项验收前保持阻断。

## Go 唯一实现（openspec/specs/cli-parity）

- 本仓库禁止 Rust（`Cargo.toml`/`Cargo.lock`/`build.rs`/`*.rs`/`accept-runner/`/Rust vendor、`cargo`/`rustc` 调用）。Go 1.27.3 是客户端、验收器、构建与发布编排唯一语言；native C/MSI 运行时与 PowerShell/POSIX 脚本保留，不算违反。
- 入口 `cmd/git-next`，公共代码 `internal/**`，根 `go.mod` 锁定依赖；统一 `-mod=mod`，`go mod vendor` 不是构建步骤。第三方只用 go.mod 成熟模块（go-git v6 等），禁止依赖系统级外部程序。
- 可复现构建：`CGO_ENABLED=0 GOTOOLCHAIN=go1.27.3 go build -mod=mod -trimpath -ldflags "-s -w" -o target/release/git ./cmd/git-next`（Windows 加 `.exe`）。
- `Taskfile.yml` 是日常开发唯一入口；`task verify` 聚合格式、vet、CGO=0 校验、测试、语言、契约、构建与 L0。禁止 `import "C"`、`#cgo`、`CGO_ENABLED=1`；race detector 依赖 cgo，不属本仓库门禁。
- 接口语言 `locales/<code>.json` + `go:embed`；英语源语言，缺失回退英语，部分翻译合法；语言改动过 `check-locales`；不翻译产品标识、命令与选项名、机器可读输出与用户数据。

## Windows 安装包（openspec/specs/windows-packaging）

- Windows 只交付 `package-windows` 产出的 per-machine 未签名 MSI；禁止 user 级 MSI、第二个 EXE/MSI 变体、代码签名（未签名是预期状态）。payload 只有 `bin/git.exe` 单 File 行，禁止捆绑 MSYS/PortableGit、原生 C 引擎、终端/GUI、LFS 辅助、更新器、语言运行时。
- 安装只做全局：固定 `Program Files\git-next\bin`，只写 HKLM 并在系统 PATH 末尾追加该目录；卸载移除这些写入。
- `package-windows` 从二进制 `version --json` 取版本，核对 PE 架构、perMachine/ALLUSERS、单 File 行、Program Files 目录、唯一 PATH 表项；超过 12 MiB 预算直接失败。`build-msi`/`native-msi`/`prepare-native-release` 仅历史工具，不得产出 Windows 交付物。

## 文档

- `docs/GIT-GUIDE.md` 白话手册每条命令必须是二进制真实接受的；`docs/WHY-GIT-NEXT.md` 数字来自 `docs/benchmarks/`，写明作用域（机器/规模/日期），局限与收益一样直白。
- GitHub 文档站 `github-docs/`（React 19 + vite-plus），默认落地 `#/download`，`base` 必须 `/git-next/`，`task docs:react:verify` 过 check/test/build；面向非技术用户的教程不得列出当前 Go 实现不支持的命令。
- 旧手册由 `task docs` 重生成到 `docs/site/`，HTML 过期是缺陷；`task docs:publish:react` 发布到 `gh-pages`（临时索引构建分支，不碰工作区）；预览包明确标注，不得冒充 Release 正式资产。

## 验证与发布（openspec/specs/release）

- 主体、验收器、构建、打包、文档、发布编排、夹具全部 Go；不新增 Python。`task verify` 是最低门禁；合并/tag 过 L0（39 例），发布分支过 full（100 例，含 SHA-1/SHA-256 仓库）。失败用例必须进 JSON，不得静默跳过。
- Harness 隔离 HOME/USERPROFILE/XDG/SSH，空 PATH/GIT_EXEC_PATH，子进程超时，退出回收；参考 Git 只用于验收夹具，不得作为运行时回退。
- 一键下载 `install.ps1`（Windows）/`install.sh`（POSIX）：GitHub 直连+镜像加速（gh-proxy.com/ghfast.top/mirror.ghproxy.com）测速选快、SHA-256 对账 SHA256SUMS、per-machine 全局安装、`--uninstall`；不得要求系统 git/ssh/cargo。
- 禁止 GitHub Actions 打包或把 CI 状态当发布闸门；格式化、vet、CGO=0 测试、打包、校验和全部本机运行。Conventional Commits + `Assisted-by:` 尾注；禁止 force push、amend、squash、自动 sign-off。
- 禁止逐特性增量版本；完整需求范围逐条验证后创建整合标签与包版本。Windows 只发布一个未签名 machine MSI。
- 用户明确选择 Docker、交叉编译和安装包验证、免除完整宿主安装生命周期时，可用独立 `--package-validation-policy` 记录该授权；只允许 `msi-user`/`msi-machine` 标 `waived`，必须绑定精确 matrix、五平台归档、四个 MSI、清单及实际静态包/隔离迁移/六项资源行为探针。无该策略时保留全部原门禁；未知豁免、缺授权、探针失败、输入变更一律拒绝发布。

改变产品行为约束：先更新本文件、`tools/devtool/contract.go` 与对应 openspec spec，再改实现。
