# Go tooling

`tools/devtool` is one Go module holding every gate and packaging entry point. Daily work runs
through `Taskfile.yml`; nothing shells out to system git, ssh or any interpreter.

| Command | Purpose |
|---|---|
| `build-go-client` | Reproducible CGO-free client build into `target/release` |
| `cli-accept` | Isolated acceptance harness (`--tier l0/full/network`) |
| `package-windows` | Single unsigned per-machine MSI (WiX 5 + WixUI) + receipt |
| `package-archives` | Four pure-Go `bin/git` tar.gz release archives |
| `msi-inspect` | Read MSI properties, directories and file tables |
| `msi-lifecycle` | Install/repair/upgrade/remove in an isolated root |
| `check-runtime-defaults` | Defaults single-source + per-binary behavior proof |
| `install-runtime-defaults` | Apply the defaults locally with readback |
| `verify-repo-contract` | Every hard rule in `AGENTS.md` |
| `check-locales` | Locale document structure, keys and placeholders |
| `check-no-cgo` / `check-no-rust` | Language guardrails |
| `render-docs` / `publish-docs` | Manual site generation and gh-pages publish |
| `git-process-watchdog` | Report or reap excess/orphan Git processes |

Acceptance output is JSON (`target/cli-accept-*.json`); every failure is recorded there, never
skipped silently. `installation_runtime_accepted` stays `false` in build receipts until the real
MSI lifecycle matrix has been exercised on a machine.
