# git-next

**History reset (2026-12-06).** All earlier tags and GitHub Releases (`v0.1.0`, `v0.2.0`, `v0.3.0`, `v1.0.0`, `v1.0.1`, `v1.0.3`, `v1.0.4`, `v1.0.5`) were removed. The Windows deliverable is now exactly one unsigned per-machine MSI built from the pure Go CLI:

- `git-next-0.4.0-go-windows-x64.msi` — about **3.93 MiB**, payload is only `git.exe` (11.5 MiB uncompressed).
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

## One-click install

```powershell
irm https://raw.githubusercontent.com/neko233-com/git-next/main/install.ps1 | iex   # Windows, elevates for per-machine install
curl -fsSL https://raw.githubusercontent.com/neko233-com/git-next/main/install.sh | sh   # Linux/macOS
```

Both scripts resolve the latest release through the GitHub API, fall back to the release redirect and
then to a pinned tag, benchmark every mirror (`direct`, `gh-proxy.com`, `ghfast.top`,
`mirror.ghproxy.com`) with a ranged GET, download from the fastest one, compare the SHA-256 against the
published `SHA256SUMS`, and only then install. `-Uninstall` / `--uninstall` enumerates the registered
`git-next` product, so it keeps working across versions. Pin a release with `-Version vX.Y.Z` /
`--version vX.Y.Z`; skip the install step with `-SkipInstall`.

## Tooling and gates

Go 1.27.3 owns the client, acceptance runner, build, packaging, documentation, fixtures, benchmarks and release tooling, including the `git-p4` helper. `Taskfile.yml` is the local entry point; `task verify` aggregates formatting, vet, CGO=0/no-cgo guards, shuffled tests, locale and contract checks, the build and L0 acceptance.

No Rust sources, Cargo files or vendored Rust crates are part of the product. No GitHub Actions are used for packaging or verification. Unconfigured text is LF.

`package-windows` reads the version from the binary's own `version --json`, checks the PE architecture, `ALLUSERS=1`, the single `File` row, the Program Files target and the single system `PATH` row, and refuses an MSI above `cliMSIBudget` (12 MiB). Current output is about 3.93 MiB with a `NotSigned` signature; the adjacent receipt carries the exact byte count and SHA-256.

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

## Legacy purge

The former native C engine, MSYS runtime, git-terminal, GCM credential helper, takeover/updater
scripts and the four-MSI matrix are fully deleted - they exist only in Git history and must not be
republished. The repository now contains the pure-Go CLI, its gates and its packaging tools, nothing
else. `docs/benchmarks/` keeps the historical measurement records behind `docs/WHY-GIT-NEXT.md`.
