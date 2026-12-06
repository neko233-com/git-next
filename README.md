# git-next

**History reset (2026-12-06).** All earlier tags and GitHub Releases (`v0.3.0`, `v1.0.0`, `v1.0.1`, `v1.0.3`, `v1.0.4`, `v1.0.5`) were removed. The Windows deliverable is now exactly one unsigned per-machine MSI built from the pure Go CLI:

- `git-next-0.1.0-go-windows-x64.msi` — about **3.6 MiB**, payload is only `git.exe` (10.8 MiB uncompressed).
- Installs to `Program Files\git-next\bin`, appends that directory to the machine `PATH`, writes only HKLM.
- No user-scope MSI, no second EXE/MSI variant, no terminal/GUI, no bundled MSYS/PortableGit or native runtime, no update service, no code signing.

The binary is pure Go, `CGO_ENABLED=0`, no external Git or OpenSSH fallback. `complete_git_parity` is still false: this is a CLI preview, not a finished Git replacement. Build and verify the installer with [docs/CLI_PACKAGE.md](docs/CLI_PACKAGE.md).

```powershell
$env:GOTOOLCHAIN = 'go1.27.3'
$env:CGO_ENABLED = '0'
go -C tools/devtool run . build-go-client
go -C tools/devtool run . package-windows --binary target/release/git.exe `
  --wix <wix.exe 5.0.2> --output-dir target/release-assets
```

[简体中文](README.zh-CN.md) · [Git guide](docs/GIT-GUIDE.md) · [Manual](docs/site/index.html) · [Why git-next](docs/WHY-GIT-NEXT.md) · [Documentation site](https://neko233-com.github.io/git-next/)

## Tooling and gates

Go 1.27.3 owns the client, acceptance runner, build, packaging, documentation, fixtures, benchmarks and release tooling, including the `git-p4` helper. `Taskfile.yml` is the local entry point; `task verify` aggregates formatting, vet, CGO=0/no-cgo guards, shuffled tests, locale and contract checks, the build and L0 acceptance.

No Rust sources, Cargo files or vendored Rust crates are part of the product. No GitHub Actions are used for packaging or verification. Unconfigured text is LF.

`package-windows` reads the version from the binary's own `version --json`, checks the PE architecture, `ALLUSERS=1`, the single `File` row, the Program Files target and the single system `PATH` row, and refuses an MSI above `cliMSIBudget` (12 MiB). Current output is about 3.6 MiB with a `NotSigned` signature; the adjacent receipt carries the exact byte count and SHA-256.

## Commands

```sh
git --version
git version --json
git language get
git language set chinese
git --language english status
git update check
```

`git --version` identifies git-next and its compatibility baseline. Normal Git commands use the Go engine. User-configured hooks, filters and helper programs keep their normal Git behavior. [Compatibility](docs/COMPATIBILITY.md) · [Defaults](docs/DEFAULTS.md) · [Installation](docs/INSTALLATION.md).

## Historical native pipeline

The native C engine, owned MSYS runtime, four-MSI matrix and five-platform archives remain in the tree as historical tooling and evidence only. They are no longer the Windows release path and must not be republished. Their `docs/DELIVERY_STATUS.json` and `docs/benchmarks/` records describe earlier artifacts whose tags and releases no longer exist.

The native core is GPL-2.0-only with declared dependency licenses and corresponding source bundles. [Source/license delivery](docs/CORRESPONDING_SOURCES.md).
