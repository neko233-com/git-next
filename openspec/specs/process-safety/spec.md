# process-safety

一次调用曾产生 54,914 个 `git.exe` 耗尽机器。本 spec 的每条都来自那次事故。

## Requirement: 一个 Git 进程不派生另一个 Git 进程

git-next 的任何命令不得启动系统 git、ssh 或任何第二个 Git 进程。唯一例外是用户显式配置的
hook/filter，且它们必须有界、随父进程退出被回收。拒绝执行时必须清晰失败并说明原因，
绝不静默启动子进程。

### Scenario: 无限派生被截断
- Given 某操作会导致 Git 进程递归派生
- When 操作被执行
- Then 派生在边界处被拒绝并清晰报错，机器上不残留进程树

## Requirement: 无常驻守护进程默认值，孤儿进程有回收

`core.fsmonitor` 不是默认值（实测每仓库 12.1 MB，且仓库删除后守护进程仍存活）。打开者必须提供
回收手段（`git-process-watchdog --daemons`）。devtool 启动的每个子进程都带超时、`WaitDelay` 与
Windows 作业对象（ACTIVE_PROCESS 上限、KILL_ON_JOB_CLOSE），异常时进程树整体终止。

## Requirement: 测试有硬上限

验收与测试的全部子进程包在作业对象（进程数上限 + 关闭即杀）或等价隔离内，并有墙钟超时；
无限派生的用例必须死在上限里，而不是耗尽机器。`cli-accept` 的夹具与参考 Git 子进程同样受限并被回收。
