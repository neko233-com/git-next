# Windows CLI package

Windows ships exactly one installer: an unsigned per-machine MSI built from the pure Go CLI. There is no user-scope MSI, no EXE variant, no signing step, no terminal/GUI, no MSYS/PortableGit payload and no update task.

## Output

```text
target/release-assets/
  git-next-0.4.0-go-windows-x64.msi          about 3.93 MiB
  git-next-0.4.0-go-windows-x64.receipt.json
```

The payload is the single `git.exe` produced by `build-go-client` (about 11.5 MiB, `CGO_ENABLED=0`). The MSI installs it to `Program Files\git-next\bin`, appends that directory to the machine `PATH` and writes only HKLM. Uninstall removes the directory, the PATH entry and the registry values.

## Build

Requirements: Windows, Go 1.27.3 and WiX 5.0.2. The WiX CLI is portable; no .NET runtime install is needed.

```powershell
# one-time: fetch WiX 5.0.2 without installing it
$dir = "$env:LOCALAPPDATA\git-next-tools\wix5"
New-Item -ItemType Directory -Force -Path $dir | Out-Null
Invoke-WebRequest 'https://github.com/wixtoolset/wix/releases/download/v5.0.2/wix-cli-x64.msi' -OutFile "$dir\wix-cli-x64.msi"
Start-Process msiexec.exe -ArgumentList @('/a', "`"$dir\wix-cli-x64.msi`"", '/qn', "TARGETDIR=`"$dir\extracted`"") -Wait
$env:WIX_EXE = "$dir\extracted\PFiles64\WiX Toolset v5.0\bin\wix.exe"

# build the client and the single installer
$env:GOTOOLCHAIN = 'go1.27.3'
$env:CGO_ENABLED = '0'
go -C tools/devtool run . build-go-client
go -C tools/devtool run . package-windows --binary target/release/git.exe `
  --wix "$env:WIX_EXE" --output-dir target/release-assets
```

`task package:windows` and `task package:release` run the same commands and read `WIX_EXE` from the environment.

`package-windows` refuses to overwrite an existing MSI or receipt. Delete the old pair first when rebuilding the same version.

## What the command verifies

- The binary reports `product: git-next`, `implementation: go`, no external Git/SSH fallback and no linked native Git.
- The PE machine is x64.
- The MSI contains exactly one `File` row named `git.exe` with the exact byte size.
- `ALLUSERS=1` (per-machine), `INSTALLFOLDER` under `ProgramFiles64Folder`, and one system `PATH` row pointing at `[BINDIR]`.
- The compiled MSI is at most `cliMSIBudget` (12 MiB); the current output is about 3.93 MiB, leaving room for Go growth but failing closed if the old runtime is bundled again.
- The recipe hash is unchanged across compilation.

The receipt records SHA-256, size, version, product/upgrade codes, WiX version and `installation_runtime_accepted: false`.

## Install and remove

Run from an elevated shell (machine scope):

```powershell
msiexec /i .\git-next-0.4.0-go-windows-x64.msi /qn /l*v install.log
git --version
msiexec /x .\git-next-0.4.0-go-windows-x64.msi /qn /l*v uninstall.log
```

Signature status is `NotSigned` by design; integrity is the SHA-256 in the receipt. `complete_git_parity` remains false, so this installer is a CLI preview, not a claim of full Git replacement.
