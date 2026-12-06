# Acceptance

Acceptance is the isolated `cli-accept` harness: it runs the built `git` binary against real
reference Git fixtures in disposable repositories with HOME/USERPROFILE/XDG/SSH isolated, an empty
PATH and `GIT_EXEC_PATH`, hard deadlines and child-process reaping (Windows job objects).

| Tier | Cases | Gate |
|---|---|---|
| `l0` | 39 | every merge/tag |
| `full` | 100 (SHA-1 + SHA-256 repositories) | every release |
| `network` | 35 | smart-HTTP/SSH transport cases |

```sh
go -C tools/devtool run . cli-accept --tier l0   --json target/cli-accept-l0.json
go -C tools/devtool run . cli-accept --tier full --json target/cli-accept-full.json
```

Failures land in the JSON report; the command exits non-zero. Reference Git is fixture tooling
only - the product never falls back to it at runtime. MSI installation/repair/upgrade/uninstall is
verified separately by `msi-lifecycle` and a UAC-elevated `msiexec` matrix; packaging self-checks do
not count as installation proof.
