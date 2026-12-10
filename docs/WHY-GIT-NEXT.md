# Why git-next

git-next replaces Git for Windows with one pure-Go command-line binary: no native
engine, no bundled MSYS/OpenSSH runtime, no shell wrapper, `cgo=0`. It installs as
`git` from a single unsigned per-machine MSI under `Program Files\git-next\bin`.
Read [the Git guide](GIT-GUIDE.md) first if you want to use it; this page is about
the engineering.

## One process, no fallbacks

Every command runs inside the same Go process. Ordinary Git commands never shell
out to a system `git`, `ssh` or helper; the only child processes git-next starts
are the user's own hooks and filters, which are bounded and die with the parent.
Ref and index updates are written atomically, and existing `.git` data, host-key
verification and stored credentials are reused rather than rebuilt.

The previous native C engine, the MSYS/PortableGit runtime, the terminal, GCM and
the takeover/updater stack were deleted rather than wrapped. `docs/benchmarks/`
still holds their measurements as history; those numbers describe software that
is no longer shipped and must not be read as current performance.

## Game repositories: where the time went

Game projects are the hard case: a few multi-megabyte binaries, hundreds of
16 KB textures, thousands of `.cs` files, deep directories, LFS pointers. Two hot
paths dominated everything until December 2026:

- go-billy's only OS filesystem (`BoundOS`) opens the root directory for every
  syscall. On Windows that costs milliseconds per call — 97% of `git add -A` sat
  inside `runtime.cgocall`. git-next now opens repositories through `fastFS`,
  which calls `os.*` directly while keeping go-git's storage semantics.
- `add` used to build a full worktree `Status` and then copy every blob through a
  temp file plus rename. `fastadd.go` walks the tree once, hashes and writes loose
  objects in parallel straight to their final path, stages small files from a
  single read, and skips untouched files via the index stat comparison.

## Current measurements · 2026-12-10

Windows 11 x64, local NVMe, Defender real-time scanning on. Fixture: 23.60 MB,
5,306 files (7 × 2 MB binaries, 384 × 16 KB textures, 2,400 scripts, 2,457 LFS
pointer files). Same machine, same fixture, system Git as reference:

| Operation | git-next | Git for Windows |
| --- | --- | --- |
| `init` | 0.48 s | 0.47 s |
| `add -A` (first) | 5.8 s | 52–72 s |
| `add -A` (unchanged tree) | 1.3 s | — |
| `commit` | 1.3 s | 67–103 s |
| `status --short` | 0.25 s | 0.25–0.32 s |
| `diff --stat` | 0.75 s | 0.24 s |

On the larger 54.78 MB / 5,022-file fixture the same rewrite moved `add -A` from
270 s to 5.8 s and `diff --stat` from 33.7 s to 0.75 s. `diff --stat` remains
about 3× slower than Git — an open gap, stated rather than hidden. Timings vary
by 2–6× between runs on the same machine depending on antivirus load.

`go -C tools/devtool run . perf-demo --size-mb 24 --reference` regenerates the
fixture deterministically (fixed seed, byte-identical blobs across runs) and
writes `target/perf-demo.json`. Copy the report into `docs/benchmarks/` when
quoting numbers, and always state machine, scale and date.

## Windows specifics

- Long paths are on by default: paths are normalized, `\\?\` is applied and
  `core.longpaths=true` is written by `init`. A 284-character nested asset path
  stages, commits and reads back with `status` clean, and system Git agrees on the
  same repository.
- `core.fsmonitor` is not a default. A per-repository daemon that survives the
  repository's own deletion is exactly the resident process this product refuses.
- Defaults come from one source, `packaging/runtime-defaults/gitconfig`, and
  `check-runtime-defaults` proves the resulting binary behaviour instead of
  trusting prose.

## Limits

- LFS support covers pointers, `track`, `clean`, `smudge`, `install` and the local
  object cache; batch transfer (`lfs fetch`/`push`) is not implemented.
- Loose objects are written individually; `gc`/repack compacts them, as with Git.
- Full Git parity is not claimed. Signing, sparse checkout, reftable, `bisect`,
  `blame`, `archive`, `bundle`, `notes`, `replace`, server-side
  `receive-pack`/`upload-pack` and some porcelain remain gaps, tracked in
  [the parity roadmap](PARITY_ROADMAP.md).
