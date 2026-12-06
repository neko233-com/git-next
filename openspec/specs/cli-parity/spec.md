# cli-parity

## Requirement: Go 唯一实现，无系统运行时依赖

Go 1.27.3 是独立客户端、验收器、构建与发布编排的唯一语言。仓库内禁止 Rust（`Cargo.toml`、
`*.rs`、`accept-runner/`、`cargo`/`rustc` 调用）。产品与工具链 CGO_ENABLED=0，禁止 `import "C"`、
`#cgo`。运行时绝不回退到系统 Git 或 OpenSSH。第三方依赖只允许 go.mod 中的成熟模块
（如 go-git v6、go-billy），禁止依赖系统级外部程序。

### Scenario: 不依赖系统第三方插件
- Given PATH 为空且未安装系统 git/ssh
- When 运行 git-next 任意命令
- Then 命令正常工作，不调用任何外部程序（用户显式配置的 hook/filter 除外）

## Requirement: 行为对齐以真实参考 Git 验收

`cli-accept --tier l0`（39 例）是合并/tag 门禁，`--tier full`（100 例，含 SHA-1 与 SHA-256 仓库）
是发布门禁。失败用例必须进入 JSON，不得静默跳过。当前状态：l0 39/39、full 100/100。

## Requirement: 未知语义清晰失败

未知命令和不支持的语义必须清晰报错，不得静默忽略选项或修改仓库。保持 `.git` 兼容、ref/index
原子更新、主机密钥校验和已有凭据，改动在临时仓库验证。

## Requirement: 迁移状态如实

`docs/GO_IMPLEMENTATION.md` 与 `docs/PARITY_ROADMAP.md` 逐项标记通过 L0/full 的命令；未通过保持
partial/planned。`complete_git_parity` 在全部行 accepted 前保持 false，安装替换保持阻断。
`--package-validation-policy` 只允许 `msi-user`/`msi-machine` 标记 `waived`，不得标记为运行通过，
且必须绑定精确 matrix 与实际行为探针；无该策略时保留全部原门禁。
