# git-next

**历史重置（2026-12-06）。** 此前的全部 tags 与 GitHub Release（`v0.1.0`、`v0.2.0`、`v0.3.0`、`v1.0.0`、`v1.0.1`、`v1.0.3`、`v1.0.4`、`v1.0.5`）已删除。Windows 现在只交付一个未签名的全局 MSI，由纯 Go CLI 构建：

- `git-next-0.4.0-go-windows-x64.msi` —— 约 **3.93 MiB**，载荷只有 `git.exe`（未压缩 11.5 MiB）。
- 安装到 `Program Files\git-next\bin`，把该目录追加到系统 `PATH`，只写 HKLM。
- 没有用户级 MSI、没有第二个 EXE/MSI、没有终端/GUI、不捆绑 MSYS/PortableGit 或原生运行时、没有更新服务、不做代码签名。

二进制是纯 Go，`CGO_ENABLED=0`，不回退到外部 Git 或 OpenSSH。`complete_git_parity` 仍为 false：这是 CLI 预览版，不是完成的 Git 替代品。构建与验证见 [docs/CLI_PACKAGE.md](docs/CLI_PACKAGE.md)。

```powershell
$env:GOTOOLCHAIN = 'go1.27.3'
$env:CGO_ENABLED = '0'
go -C tools/devtool run . build-go-client
go -C tools/devtool run . package-windows --binary target/release/git.exe `
  --wix <wix.exe 5.0.2> --output-dir target/release-assets
```

[English](README.md) · [Git 指南](docs/GIT-GUIDE.md) · [HTML 手册](docs/site/index.html) · [为什么选 git-next](docs/WHY-GIT-NEXT.md) · [文档站](https://neko233-com.github.io/git-next/)

## 一键下载安装

```powershell
irm https://raw.githubusercontent.com/neko233-com/git-next/main/install.ps1 | iex   # Windows，自动提权做全局安装
curl -fsSL https://raw.githubusercontent.com/neko233-com/git-next/main/install.sh | sh   # Linux/macOS
```

两个脚本都先经 GitHub API 解析最新版本，失败时回退到 release 重定向，最后才用固定 tag；对每个镜像（`direct`、`gh-proxy.com`、`ghfast.top`、`mirror.ghproxy.com`）做分段 GET 测速，取最快者下载，再与已发布的 `SHA256SUMS` 比对 SHA-256，通过后才安装。`-Uninstall` / `--uninstall` 通过注册表枚举 `git-next` 产品，跨版本有效。用 `-Version vX.Y.Z` / `--version vX.Y.Z` 指定版本，`-SkipInstall` 只下载不安装。

## 工具链与门禁

Go 1.27.3 是客户端、验收器、构建、打包、文档、夹具、基准与发布工具（含 `git-p4` helper）的唯一实现语言。`Taskfile.yml` 是本地入口；`task verify` 聚合格式、vet、CGO=0/no-cgo 守卫、随机顺序测试、语言与契约检查、构建与 L0 验收。

产品不含 Rust 源码、Cargo 文件或 vendored Rust crate。打包与验证不使用 GitHub Actions。未配置的文本一律 LF。

`package-windows` 从二进制自己的 `version --json` 取版本，核对 PE 架构、`ALLUSERS=1`、单条 `File` 行、Program Files 目录和唯一系统 `PATH` 行；超过 `cliMSIBudget`（12 MiB）直接失败。当前产物约 3.6 MiB，签名状态 `NotSigned`；精确字节数与 SHA-256 见同目录回执。

## 命令

```sh
git --version
git version --json
git language get
git language set chinese
git --language english status
git update check
```

`git --version` 标识 git-next 及其兼容基线。常规 Git 命令使用 Go 引擎；用户配置的 hook、filter 与 helper 保持原 Git 行为。[兼容性](docs/COMPATIBILITY.md) · [默认值](docs/DEFAULTS.md) · [安装](docs/INSTALLATION.md)。

## legacy 已清仓

原 native C 引擎、自有 MSYS 运行时、git-terminal、GCM 凭据器、takeover/更新脚本与四 MSI 矩阵已全部删除，只存在于 Git 历史，禁止复活或重新发布。现在仓库里只有纯 Go 命令行、门禁与打包工具。

`docs/benchmarks/` 保留 `docs/WHY-GIT-NEXT.md` 引用的历史实测数据。
