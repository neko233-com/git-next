# release

## Requirement: 发布物与校验

`task package:release` 用 CGO_ENABLED=0 生成本地归档与 SHA256SUMS。Windows 发布物只有一个未签名
per-machine MSI。哈希一致不等于发布者签名。校验和资产必须保留"未执行安装生命周期"的事实，
不得把打包检查冒充真实安装。`--package-validation-policy` 记录的授权只允许把
`msi-user`/`msi-machine` 标为 `waived`；未知豁免项、缺少明确用户授权、探针失败一律拒绝发布。

## Requirement: 一键下载（GitHub + 镜像加速 + 测速）

`install.ps1`（Windows）与 `install.sh`（Linux/macOS）提供全自动一键下载：

1. 解析最新 Release 版本（GitHub API，失败时回退已知版本）。
2. 镜像列表：GitHub 直连 + 公共加速前缀（gh-proxy.com、ghfast.top、mirror.ghproxy.com），可 `--mirror` 追加。
3. 对每个镜像做 256 KiB 范围测速，自动选最快镜像。
4. 下载后计算 SHA-256 与发布 SHA256SUMS 比对；SUMS 不可达时明示未校验（MSI 本就不签名）。
5. Windows 走 msiexec per-machine 全局安装（自动提权）；POSIX 解包安装到 `/usr/local/bin`（或 `--prefix`）。
6. 支持 `--uninstall`；安装脚本不得要求系统 git/ssh/cargo 等任何第三方工具。

### Scenario: 镜像测速后选择最快源
- Given GitHub 直连慢、gh-proxy 快
- When 运行一键安装
- Then 脚本报告各镜像测速结果并从 gh-proxy 下载

## Requirement: 发布纪律

禁止 GitHub Actions 打包与把 CI 状态当发布闸门；格式化、vet、CGO=0 测试、打包、校验和全部本机运行。
使用 Conventional Commits + `Assisted-by:` 尾注；禁止 force push、amend、squash 和自动 sign-off。
禁止逐特性增量版本；完成完整需求范围并逐条验证后创建整合标签与包版本。Windows 只发布一个未签名
machine MSI，不发布 user MSI、ARM64 MSI 或完整运行时安装包。
