# Installation

## Windows (one MSI, global only)

```powershell
irm https://raw.githubusercontent.com/neko233-com/git-next/main/install.ps1 | iex
```

The script tests GitHub direct plus public mirrors (gh-proxy.com, ghfast.top, mirror.ghproxy.com),
picks the fastest, verifies the MSI against `SHA256SUMS` and installs per-machine to
`C:\Program Files\git-next\bin`, appending that directory to the system PATH. A full WixUI wizard
(Welcome / path / progress / finish) runs on double-click; Repair and Uninstall are available in
Apps & features. `install.ps1 -Uninstall` removes everything the installer wrote. There is no
user-level install option.

```powershell
# manual equivalents
msiexec /i git-next-<version>-go-windows-x64.msi          # install (UAC)
msiexec /f git-next-<version>-go-windows-x64.msi          # repair
msiexec /x git-next-<version>-go-windows-x64.msi          # uninstall
```

The MSI is intentionally unsigned; verify the SHA-256 instead.

## Linux / macOS

```sh
curl -fsSL https://raw.githubusercontent.com/neko233-com/git-next/main/install.sh | sh
```

Same mirror speed test and SHA256SUMS verification; installs `bin/git` to `/usr/local/bin`
(or `--prefix`). `--uninstall` removes it. No system git/ssh/cargo is required at any point.
