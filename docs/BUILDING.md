# Builds

Everything is Go 1.27.3 with `CGO_ENABLED=0`. No C toolchain, no MSYS, no interpreter.

```sh
task build                     # go -C tools/devtool run . build-go-client -> target/release/git(.exe)
task package:windows           # single unsigned per-machine MSI (WiX 5 + WixUI)
task package:archives          # four pure-Go tar.gz (linux x64/arm64, macOS x64/arm64)
task checksums                 # SHA256SUMS over target/release-assets
```

The reproducible client build is exactly:

```sh
CGO_ENABLED=0 GOTOOLCHAIN=go1.27.3 go build -mod=mod -trimpath -ldflags "-s -w" -o target/release/git ./cmd/git-next
```

`package:windows` reads the version from the binary's `version --json`, checks the PE architecture,
the per-machine scope, the single `bin/git.exe` File row and the 12 MiB budget, and writes a receipt
JSON next to the MSI. POSIX archives embed `bin/git` plus README/LICENSE only.
