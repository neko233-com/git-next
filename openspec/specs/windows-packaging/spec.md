# windows-packaging

## Requirement: Windows 只交付一个安装包

只交付 `package-windows` 产出的 per-machine MSI。禁止 user 级 MSI、禁止第二个 EXE/MSI 变体、
不做代码签名（未签名是预期状态，不得描述成已签名发布物）。payload 只有 Go CLI 本身
（`bin/git.exe` 单个 File 行），禁止捆绑 MSYS/PortableGit、原生 C 引擎、终端/GUI、LFS 辅助、
更新器或语言运行时。git-next 就是 git 的纯命令行。

## Requirement: 安装只做全局（per-machine）

安装位置固定 `Program Files\git-next\bin`；只写 HKLM，系统 PATH 末尾追加该目录；卸载必须移除这些
写入。不提供用户级安装选项。

## Requirement: 安装体验是一流的

MSI 必须带完整安装 UI（WiX 顶级开源框架 + WixUI_Minimal：欢迎/许可/进度/完成），并在维护模式提供
修复与移除入口；双击安装、`msiexec /i`、`/f` 修复、Major Upgrade 升级、`/x` 卸载全部真实可用。
安装路径固定 `Program Files\git-next\bin` 不可改，UI 只是体验层，不改变 payload、范围或签名约束。

### Scenario: 双击安装走完整 UI
- Given 双击 MSI
- When 用户完成向导
- Then 仅全局安装单个 `bin/git.exe`，结束后可在系统 PATH 中直接使用 `git`

## Requirement: 打包自检与预算

`package-windows` 从二进制自报 `version --json` 取版本，核对 PE 架构、perMachine/ALLUSERS、单
File 行、Program Files 目录、唯一 PATH 表项；MSI 超过 `cliMSIBudget`（12 MiB）直接失败。
包体目标 < 20 MB，当前约 3.8 MB。

### Scenario: 超预算即失败
- Given 构建出的 MSI 超过 12 MiB
- When 执行 `package-windows`
- Then 命令失败且不产出发布物
