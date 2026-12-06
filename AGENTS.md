# git-next agent contract

这是替换用户 Windows Git 的产品仓库，不是只改文档或只加测试的仓库。所有 Agent 修改必须保持以下硬约束。

## 强制进程安全

一次调用导致本机产生 54,914 个 `git.exe`，内存和 CPU 被耗尽。原因是入口转发器把注册表里指向自身的路径当成"另一个文件"。本节的每一条都是那次事故的直接产物，不是风格偏好。

- 一个 Git 进程不允许产生另一个 Git 进程，除非那是它自己的、有界的子进程。入口转发器比较**文件身份**（卷序列号 + 文件索引），不比较字符串：`C:\Git\\cmd\git.exe` 和 `C:\Git\cmd\git.exe` 是同一个文件。
- 转发必须有跳数上限（`GIT_NEXT_BRIDGE_DEPTH`，上限 4）。两个互相指向的文件会被这个上限截断，而不是被"看起来不同"绕过去。
- 拒绝转发时退出 127 并说明修复工具，**绝不启动子进程**。
- 安装程序写入桥接注册前必须拒绝"目标即自身"的映射。
- CRT-free 桥接保持完整 `/O2`。MSVC 14.44 会为结构复制发出 `memcpy`、`memset`、`memmove` 和 `memcmp`；这些符号由 `native-core/launcher/freestanding-memory.c` 提供。不要改用 `/Ob1`，那会关掉转发器自身的内联。四个函数体必须关闭优化，否则编译器会把实现改写成对自身的调用。
- 下次打包前必须重编桥接。`go -C tools/devtool run . assemble-native-windows` 只接受带当前 `freestanding-memory.c` 哈希、`optimizer` 为 `O2`、`ob1_workaround` 为 false，且导入表只有 `kernel32`/`advapi32`（GUI 另加 `user32`）的回执。旧的 `native-core/receipts` 二进制哈希不能当作这次桥接的验收。
- 每个仓库一个常驻进程的默认值是不允许的。`core.fsmonitor` 因此不是默认值：实测每仓库 12.1 MB，且守护进程**在仓库被删除后仍然存活**。谁打开它，谁必须同时提供回收手段（`go -C tools/devtool run . git-process-watchdog --daemons`）。
- 测试必须有进程上限，不能靠信任被测代码。`docker/tests/run.sh` 用 `--pids-limit 128 --memory 2g`；Windows 行为用作业对象限制 64 个进程。一个会无限派生的测试必须死在容器里，而不是死在工作站上。

## 强制运行时默认值

- 默认值只写在一处：`packaging/runtime-defaults/gitconfig`。三处消费者——载荷配置（`go -C tools/devtool run . assemble-native-windows`）、迁移覆盖（`packaging/windows/Takeover.Core.psm1`）、证据复用校验（`go -C tools/devtool run . native-msi-evidence`）——必须全部由它渲染，或与它逐字比对。持有副本是非法的。
- 迁移模块因为语言限制必须保存字面量，所以该字面量与渲染结果逐字比对，漂移即失败。
- 每一项默认值都必须在 `docs/DEFAULTS.md` 里写明理由和实测代价，并由 `go -C tools/devtool run . check-runtime-defaults` 在真实二进制上验证行为。只被"接受"不算生效，必须被证明改变了行为。
- 长路径默认开启：转发器用扩展长度标记 `\\?\`（且必须在规范化之后追加）、`core.longpaths = true`、并报告机器策略 `LongPathsEnabled`。机器策略是管理员设置，产品只报告不代设。
- 改动默认值后运行 `go -C tools/devtool run . install-runtime-defaults` 让本机生效；它会先试系统级配置，被拒则落到用户全局配置，并逐项问 Git 实际解析出什么。

## 强制产品行为

- 这是独立公开仓库。不要编辑父项目 GitSSS 的实现或生产配置。
- 新仓库默认 `main`；已有分支名和对象格式保持不变。
- 绝不在运行时回退到 Git 或 OpenSSH。用户显式配置的 hook/filter 和基于 Git 的验收夹具，必须与运行时回退区分开。
- 未知命令和不支持的语义必须清晰失败，不得静默忽略选项或修改仓库。
- 保持 `.git` 兼容、ref/index 原子更新、主机密钥校验和已有凭据。改动在临时仓库里验证。
- 不得把凭据或私有部署标识写进源码、夹具、基准或报告。
- 安装命令是 `git`。替换用户 Windows Git 是授权的，但在 `compatibility.json` 的 `complete_git_parity` 为真且 `docs/PARITY_ROADMAP.md` 中各项已验收之前必须保持阻断。Go 1.27 实现对照 Git 官方文档，不链接原生 Git，也不在运行时调用系统 `git`/`ssh`。保留回滚元数据，不得接入生产 Git 服务器。
- 未配置的文本一律 LF。`docs/benchmarks/` 与 `packaging/` 下的锁定文件是字节级证据，不得为了换行规范重写它们。

## 强制 Go 唯一实现

- 本仓库不得存在 Rust 实现：禁止 `Cargo.toml`、`Cargo.lock`、`build.rs`、`rust-toolchain.toml`、`*.rs`、`accept-runner/`、`vendor/` 的 Rust crate，以及任何 `cargo`/`rustc` 调用。Go 1.27.3 是独立客户端、验收器、构建与发布编排的唯一语言。native C/MSI 运行时和 PowerShell/POSIX 平台脚本继续保留，它们不是 Rust。
- 客户端入口在 `cmd/git-next`，公共代码在 `internal/**`，根 `go.mod` 锁定依赖。因为历史 `vendor/` 已删除，Go 命令统一使用 `-mod=mod`；`go mod vendor` 不是本仓库的构建步骤。
- 构建必须可复现：`CGO_ENABLED=0 GOTOOLCHAIN=go1.27.3 go build -mod=mod -trimpath -ldflags "-s -w" -o target/release/git ./cmd/git-next`，产物写 `target/release/git`（Windows 加 `.exe`），CLI 验收器只接收该路径。
- CLI 行为验收器本身用 Go 实现（`tools/devtool` 的 `cli-accept` 命令），只接收产物路径；L0 是合并/tag 门禁，full 是发布分支门禁。失败用例必须进入 JSON，不得静默跳过。
- `Taskfile.yml` 是所有日常开发的唯一入口：`task verify` 必须聚合格式、vet、CGO=0 校验、测试、语言、契约、构建与 L0。产品与工具链不含 cgo：禁止 `import "C"`、`#cgo` 与 `CGO_ENABLED=1` 构建；race detector 依赖 cgo，因此不属于本仓库门禁。
- 接口语言仍是 `locales/<code>.json`，Go 侧用 `go:embed` 内嵌；语言校验器从 Go 源码提取消息与命令名，不再依赖任何 Rust 文件。
- 迁移状态以 `docs/GO_IMPLEMENTATION.md` 和 `docs/PARITY_ROADMAP.md` 为准：通过 L0/full 的命令逐项标记，未通过项保持 partial/planned；`complete_git_parity` 在全部行 accepted 前保持 false。

## 强制接口语言

- 一种语言是一份文档：`locales/<code>.json`。Go 用 `go:embed` 内嵌每份文档，因此加语言不需要碰 Go 代码、注册表、别名表或测试夹具。
- 英语是源语言。代码字符串是键；文档只列出它要覆盖的消息，缺失的按消息回退到英语。部分翻译是合法的，且优于错误的翻译。
- 语言在文档加入时验证一次。不要把按语言的回归用例加进测试矩阵：测试矩阵验证行为，不验证措辞。
- 每次语言改动必须通过 `go -C tools/devtool run . check-locales` 或 `task locales`。它对不可读文档、重复键、源已不再产生的键、丢失的命名占位符、与源不一致的尾随换行、以及未排序的键报错。`--fix` 排序，`--coverage` 报告覆盖率。
- 校验器检查的是配置，不是文采。不要加翻译服务、网络查询或黄金文本比对。
- 永不翻译产品标识、命令与选项名、机器可读输出，以及用户数据（路径、引用、哈希、提交信息）。

## 强制 Windows 安装程序

- Windows 只交付一个安装包：`package-windows` 产出的 per-machine MSI。禁止 user 级 MSI、禁止第二个 EXE/MSI 变体；不做代码签名，未签名是预期状态。
- payload 只有 Go CLI 本身（`bin/git.exe` 的单个 File 行）。禁止捆绑 MSYS/PortableGit、原生 C 引擎、终端/GUI、LFS 辅助、更新器、语言运行时或对应源码。`git-next 就是 git 的纯命令行`。
- 安装位置固定为 `Program Files\git-next\bin`；只写 HKLM，并在系统 PATH 末尾追加该目录；卸载必须移除这些写入。
- `package-windows` 从二进制自报的 `version --json` 取版本，核对 PE 架构、perMachine/ALLUSERS、单 File 行、Program Files 目录和唯一 PATH 表项；MSI 超过 `cliMSIBudget`（12 MiB）直接失败。
- 哈希一致不等于发布者签名。不得把未签名 MSI 描述成已签名发布物。
- `build-msi`/`native-msi`/`prepare-native-release` 仅保留为历史工具，不再面向发布；不得用它们产出 Windows 交付物。
- 旧完整运行时的自定义动作规则（幂等、失败日志、`git install verify`、接管守卫、`msi-lifecycle`）只适用于历史 MSI，不得套用到精简安装包。

## 强制文档

- `docs/GIT-GUIDE.md` 是取代官方 Git 文档的白话手册，任务优先：没用过 Git 的人要能从头跟到底。它展示的每条命令都必须是二进制真正接受的，有疑问就查 `--help`。
- `docs/WHY-GIT-NEXT.md` 记录实测的加速工作和 Git 命令集之外的检查。数字必须来自 `docs/benchmarks/` 下的基准报告，带报告日期，并且把局限讲得和收益一样直白。
- `docs/LANGUAGE.md` 描述语言文档与设备语言解析。`docs/DOCUMENTATION_SITE.md` 描述站点如何渲染与发布。`docs/DEFAULTS.md` 记录每一项运行时默认值及其背后的实测。
- 性能或行为声明必须写明作用域：机器、仓库规模、日期。没有作用域的数字不是证据，没有实测的默认值不是决策。
- GitHub 文档站是 `github-docs/` 下的 React 19 + vite-plus 应用，默认落地页是 `#/download` 官网下载中心，面向不懂技术的美术与运营。`task docs:react:verify` 必须通过 check、test 与 build；产物写 `github-docs/dist/`，`base` 必须是 `/git-next/`。面向非技术用户的教程不得列出当前 Go 实现不支持的命令。
- `task package:release` 用 `CGO_ENABLED=0` 生成本地归档与 SHA256SUMS；`task docs:publish:react` 会把它暂存到 `/git-next/downloads/` 作为明确标注的预览包。不得把它冒充 GitHub Release 正式资产，也不得因此绕过 full 验收与 tag 契约。
- 旧 Markdown 手册仍由 `task docs` / `go -C tools/devtool run . render-docs` 重新生成到 `docs/site/`；HTML 受版本控制，页面过期是缺陷。
- 用 `task docs:publish:react`（或 `go -C tools/devtool run . publish-docs --dist github-docs/dist`）发布 React 文档到 `gh-pages`。不带 `--dist` 时仍可发布旧手册。发布通过临时索引构建分支，不碰工作区；推送是快进。

## 强制验证

- 产品主体、验收器、构建、打包、文档、发布编排与夹具全部用 Go 1.27；不再新增 Python 文件或 Python wrapper。保留 native C/MSI/迁移能力与平台脚本不得删除能力来宣称完成。范围与证据边界见 `docs/GO_TOOLING.md`；`migration-audit --require-complete` 必须如实报告剩余 Python。
- `task verify` 是最低本地门禁：`CGO_ENABLED=0`、gofmt 无差异、`go vet ./...`、`go test -shuffle=on -count=1 ./...`、`check-locales`、`verify-repo-contract`、`no-cgo`、`build-go-client` 与 `cli-accept --tier l0` 全部通过。

Windows 安装包用 `go -C tools/devtool run . package-windows --binary target/release/git.exe --wix <wix.exe 5.0.2> --output-dir target/release-assets` 构建（Taskfile 通过 `WIX_EXE` 传入编译器路径）；命令自检 perMachine、单 File 行、Program Files 目录、唯一 PATH 表项与 12 MiB 预算。

CLI 合并/tag 门禁：

- Go 客户端的 CLI 行为只用 `go -C tools/devtool run . cli-accept --tier l0` 验收；合并和打 tag 必须通过 L0，发布分支还必须通过 `--tier full`。验收器只接收产物路径；macOS/Windows 使用同一命令，`target/release/git` 在 Windows 自动解析 `.exe`。
- 历史 Python CLI 套件保留在 Git commit `3609553`，当前树不得恢复。HTTP/LFS/SSH 夹具已迁 Go；不得增加 Python CLI 用例。`go -C tools/devtool run . product-batch` 仅兼容 `--native-packages` 的独立产品批次。
- `--tier network` 是显式可选层；跳过项必须进入 JSON，不能作为已通过用例。HTTPS/SSH/LFS transfer、native/MSI/GUI 和完整 Git parity 只按各自真实证据验收，不由 Go L0/full 推定。
- Harness 隔离 HOME/USERPROFILE/XDG/SSH 配置；客户端使用空 PATH/GIT_EXEC_PATH，每次子进程有超时，Windows 作业对象限制 64 个进程，退出时回收子进程和临时目录。不得把参考 Git 作为运行时回退。
- 生产构建统一 `CGO_ENABLED=0`，所有 Go 源码必须无 `import "C"` 与 `#cgo` 指令；`no-cgo` 守卫失败即阻断提交。跨编译与发布产物必须在此模式下重建并校验。

以下工具按打包、默认值、语言或文档变更使用，不代替 CLI 门禁；Windows 产物诊断使用 Go 的 `fast-verify`。

```text
go -C tools/devtool run . package-go --platform windows-x64
go -C tools/devtool run . verify-repo-contract
go -C tools/devtool run . verify-freestanding-bridge
go -C tools/devtool run . check-runtime-defaults
go -C tools/devtool run . check-locales
go -C tools/devtool run . render-docs
```

Go 的 `verify-repo-contract` 检查的是本文件写下的规则，而不是某个工具恰好会做的事：默认值只有一处、桥接比较文件身份且有跳数上限、看门狗有上限且能回收守护进程、容器有进程与内存上限、没有 GitHub Actions、提交信息符合约定、受版本控制的文件用 LF、Go 模块与入口存在且不回退到系统 Git、Go 验收器与 Taskfile 存在、仓库内无 Rust 入口、Python CLI 入口已退役。它是源码契约检查，不代替 CLI 行为门禁。新增硬约束时必须同时更新本文件和 `tools/devtool/contract.go`——只写在文档里的约束不会被遵守。

## 发布策略

- 禁止使用 GitHub Actions 打包或消耗 Actions 构建额度。格式化、vet、CGO=0 测试、打包与校验和全部在本机运行。
- 不得把 GitHub CI 状态当作发布闸门。
- 使用 Conventional Commits 和 `Assisted-by:` 尾注。禁止 force push、amend、squash 和自动 sign-off——sign-off 必须由人完成。
- 禁止发布逐特性的增量版本。完成完整需求范围并逐条验证后，再创建一个整合的标签与包版本。Windows 只发布一个未签名 machine MSI；不再发布 user MSI、ARM64 MSI 或完整运行时安装包。
- 用户明确选择 Docker、交叉编译和安装包验证、免除完整宿主安装生命周期时，可用独立 `--package-validation-policy` 记录该授权。此策略只允许 `msi-user`、`msi-machine` 标记为 `waived`，不得标记为运行通过；必须绑定精确 matrix、五平台归档、四个 MSI、清单及实际静态包/隔离迁移/六项资源行为探针。其它正确性、Mac CLI、Docker、CGO=0、校验和与性能门禁不变。终端豁免仍是另一份仅限两项终端检查的授权。
- 无安装包验证策略时保留全部原门禁；未知豁免项、缺少明确用户授权、探针失败、输入或授权文件变更一律拒绝发布。发布证明和校验和资产必须保留策略、探针与未执行安装生命周期的事实，不得把打包检查冒充真实安装。范围、兼容性与回滚见 `docs/GO_TOOLING.md`。

如果产品行为需要改变这些约束，先更新本文件、`tools/devtool/contract.go` 和 README，再改实现。
