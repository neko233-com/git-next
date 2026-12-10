# Performance（大仓库与游戏资产）

## 为什么单独成 spec

git-next 的直接对手是 Git for Windows。用户仓库是游戏工程：几十个 2 MB 二进制、上千张 16 KB
贴图、几千个 `.cs` 小文件、上百个 LFS 指针。在这类仓库上，命令的**绝对耗时**决定它能否替换
Git，任何"少几个百分点"的优化都不算交付。2026-12-10 之前的实现 `git add -A` 在这类仓库上
要 270 秒，`git diff --stat` 要 34 秒，这是不可接受的。

## 已实现的热路径

### 文件系统（`internal/gitx/fastfs.go`）

- go-billy 只有 `BoundOS` 一种 OS 实现，它每个系统调用都打开一次根目录句柄；Windows 上这是
  毫秒级开销，pprof 显示 97% 时间在 `runtime.cgocall`。git-next 用 `fastFS`（直连 `os.*`）
  打开仓库，保留 go-git 的算法与 storage 语义。
- `Rename` 必须为目标创建父目录：go-git 的 `dotgit` 依赖 go-billy 把 loose object / ref 直接
  `Rename` 进 fan-out 目录，裸 `os.Rename` 会以 ENOENT 失败（表现为 `fatal: entry not found`）。
- `TempFile` 同样保证父目录存在。`Join` 返回相对 root 的 slash 路径，否则 dotgit 会拼出
  带盘符的临时文件名。

### 暂存（`internal/gitx/fastadd.go`）

`git add` 不走 `Worktree.AddWithOptions`（它先构造整棵 Status，再对每个 blob 走
「临时文件 + rename」）：

- 单次遍历工作区，`os.ReadDir` 排序，`.gitignore` 逐层继承（`gitignore.ReadPatterns`）。
- 小文件（≤ 1 MiB）一次读入内存：二进制判定、CRLF 折叠、哈希、写对象都在同一份 buffer 上完成。
- 大文件流式两遍（计数 + 哈希），第三遍才压缩落盘，内存不随资产体积增长。
- 并行 2×CPU（上限 16）哈希与写对象；loose object 直接创建在最终路径（`O_EXCL`，已存在即跳过），
  不再有 temp+rename。
- 256 个 fan-out 目录每进程只建一次。
- **stat 快路**：index 里已有同名条目且 size/mode/mtime 全等、且条目 mtime 早于 index 文件
  2 秒以上（对齐 Git 的 racily-clean 规则）时，整文件跳过读取。重复 `git add -A` 因此接近零成本。
- `--renormalize` 关闭快路，强制重新哈希。
- 语义对齐：`-A`/`-u`/pathspec 删除处理、子模块 gitlink（读 submodule HEAD）、symlink（120000）、
  执行位、LFS 指针原样入库、index 按 Git 规则排序。
- index 通过 `Storer.SetIndex` 原子写入，与 go-git 慢路径产出的条目一致。

### diff（`internal/gitx/diff.go`）

- `snapshot` 懒加载：只有真的需要内容时才读 blob/工作区文件。
- `worktreeState` 用 index 的 `Size/ModifiedAt/Mode` 走 stat 快路，非 racy 时 0 次读取。
- 流式哈希 + CRLF 折叠（`crlfWriter`/`hashNormalizedFile`），二进制检测读前 8000 字节。
- `--stat/--shortstat/--numstat/--quiet/--reverse/--unified=N` 与 Git 布局对齐。

## 性能预算（Windows x64，默认门禁机器）

`perf-demo` 生成的夹具（默认 24 MB / 约 5.3k 文件；`--size-mb` 上限 100）：

| 操作 | 预算 | 参考 Git（同机实测） |
| --- | --- | --- |
| `add -A`（全量首次） | ≤ 60 s | 63–72 s |
| `add -A`（无改动） | ≤ 3 s | — |
| `commit` | ≤ 10 s | 67–103 s |
| `diff --stat` | ≤ 5 s | 0.24 s |
| `status --short` | ≤ 2 s | 0.25–0.32 s |

预算按"夹具规模 × 机器磁盘/杀软"解释，报告必须写明机器、规模、日期。`diff --stat` 当前比 Git
慢约 3×（0.75 s vs 0.25 s），是已知缺口；`add`/`commit` 快一个数量级。

## 证据与工具

- `go -C tools/devtool run . perf-demo --size-mb 24 --reference`：生成确定性夹具（种子固定，
  两次运行 blob 逐字节相同），分别跑 git-next 与系统 git，输出 `target/perf-demo.json`。
- 基准报告落在 `docs/benchmarks/`，`docs/WHY-GIT-NEXT.md` 只能引用那里的数字。
- 单元测试：`internal/gitx/fastadd_test.go`（CRLF 归一、二进制原样、ignore、pathspec 范围、
  删除入暂存、空调用报错）。
- 长路径：`core.longpaths=true` 是运行时默认值；>260 字符的嵌套路径必须能 add/commit/status，
  且系统 git 读同一仓库时状态一致。

## 缺口

- LFS 只有指针与本地缓存（clean/smudge/track/install），没有 batch 传输（fetch/push）。
- 未实现 pack 化写入：大量小对象仍以 loose 形式落在 `.git/objects`，需要 `gc` 才合并
  （与 Git 行为一致，但仓库体积暂时更大）。
