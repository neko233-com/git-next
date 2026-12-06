# windows-packaging

## Requirement: Windows 只交付一个安装包

只交付 `package-windows` 产出的 per-machine MSI。禁止 user 级 MSI、禁止第二个 EXE/MSI 变体、
不做代码签名（未签名是预期状态，不得描述成已签名发布物）。payload 只有 Go CLI 本身
（`bin/git.exe` 单个 File 行），禁止捆绑 MSYS/PortableGit、原生 C 引擎、终端/GUI、LFS 辅助、
更新器或语言运行时。git-next 就是 git 的纯命令行。

## Requirement: 安装只做全局（per-machine）

安装位置固定 `Program Files\git-next\bin`；只写 HKLM，系统 PATH 末尾追加该目录；卸载必须移除这些
写入。不提供用户级安装选项。

## Requirement: 打包自检与预算

`package-windows` 从二进制自报 `version --json` 取版本，核对 PE 架构、perMachine/ALLUSERS、单
File 行、Program Files 目录、唯一 PATH 表项；MSI 超过 `cliMSIBudget`（12 MiB）直接失败。
包体目标 < 20 MB，当前约 3.8 MB。

### Scenario: 超预算即失败
- Given 构建出的 MSI 超过 12 MiB
- When 执行 `package-windows`
- Then 命令失败且不产出发布物

## Requirement: 历史工具不得产出 Windows 交付物

`build-msi`/`native-msi`/`prepare-native-release` 仅保留为历史工具。旧完整运行时的自定义动作规则
只适用于历史 MSI，不得套用到精简安装包。
