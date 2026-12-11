# release

## Requirement: 发布物与校验

Windows 发布物只有一个未签名 per-machine MSI（`task package:windows`），POSIX 发布物是四个
纯 Go tar.gz（`task package:archives`，`bin/git` 布局）。`task checksums` 生成 SHA256SUMS。
哈希一致不等于发布者签名；回执必须保留"未执行安装生命周期"的事实，不得把打包检查冒充真实安装。
真实安装/修复/升级/卸载由 `msi-lifecycle` 与 UAC 提权矩阵单独验收并留存日志。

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
禁止逐特性增量版本；完成完整需求范围并逐条验证后创建整合标签与包版本。同一时刻只保留一个当前
Release：新整合版本发布后删除旧 tag 与旧 Release。Windows 只发布一个未签名 machine MSI。

## Requirement: 网站平台选包与教学

官网下载页根据浏览器提供的操作系统选中平台，并在架构可识别时突出显示对应包。
Windows x64 默认入口指向系统级 MSI。识别到没有原生包的 Windows 架构时，明示可用包的范围。
平台可以手动切换，安装包和 SHA256SUMS 必须来自同一正式发布。
官网导航提供独立的 Git 教学入口，覆盖首次提交、分支、远端和恢复操作，并保留可复制命令及链接。
