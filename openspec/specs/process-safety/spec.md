# process-safety

一次调用曾产生 54,914 个 `git.exe` 耗尽机器。本 spec 的每条都来自那次事故。

## Requirement: 桥接转发按文件身份比较并有跳数上限

入口转发器比较文件身份（卷序列号 + 文件索引），不比较路径字符串。转发必须有跳数上限
（`GIT_NEXT_BRIDGE_DEPTH`，上限 4）。拒绝转发时退出 127 并说明修复工具，绝不启动子进程。
安装程序写入桥接注册前必须拒绝"目标即自身"的映射。

### Scenario: 互相指向的两个文件被截断
- Given 两个转发器互相指向对方
- When 任一被调用
- Then 跳数上限截断转发并退出 127，不产生子进程

## Requirement: CRT-free 桥接保持完整 /O2

`native-core/launcher/freestanding-memory.c` 提供 `memcpy/memset/memmove/memcmp`，四个函数体必须
关闭优化。不得改用 `/Ob1`。打包前必须重编桥接，`assemble-native-windows` 只接受带当前
`freestanding-memory.c` 哈希、`optimizer=O2`、`ob1_workaround=false`、导入表仅
`kernel32`/`advapi32`（GUI 另加 `user32`）的回执。

## Requirement: 无常驻守护进程默认值，测试有进程上限

`core.fsmonitor` 不是默认值（实测每仓库 12.1 MB，且仓库删除后守护进程仍存活）。打开者必须提供
回收手段（`git-process-watchdog --daemons`）。测试必须有硬上限：容器 `--pids-limit 128 --memory 2g`，
Windows 作业对象限制 64 进程。无限派生的测试必须死在容器里。
