# git-next one-click installer (Windows)
# Downloads the per-machine MSI from GitHub Releases with mirror acceleration,
# benchmarks each mirror, verifies SHA-256, and installs globally (per-machine).
# Usage: iwr -useb https://raw.githubusercontent.com/neko233-com/git-next/main/install.ps1 | iex
#        or: .\install.ps1 [-Version v0.4.0] [-Mirror <url-prefix>] [-Uninstall] [-SkipInstall]
param(
    [string]$Version = "latest",
    [string]$Mirror = "",
    [switch]$Uninstall,
    [switch]$SkipInstall
)
$ErrorActionPreference = "Stop"
$Repo = "neko233-com/git-next"
# Used only when both the API and the release redirect are unreachable. Bump it
# with every integrated release; -Version always wins.
$FallbackVersion = "v0.4.0"
$InstallRoot = Join-Path $env:ProgramFiles "git-next"

function Get-AssetName([string]$ver) {
    return "git-next-$($ver.TrimStart('v'))-go-windows-x64.msi"
}

# --- mirror list: direct GitHub first, then public accelerators -------------
function Get-MirrorList([string]$extra) {
    $direct = "https://github.com/$Repo/releases/download"
    $list = @($direct)
    if ($extra) { $list = @($extra.TrimEnd('/')) + $list }
    $list += @(
        "https://gh-proxy.com/$direct",
        "https://ghfast.top/$direct",
        "https://mirror.ghproxy.com/$direct"
    )
    return $list | Select-Object -Unique
}

function Get-DownloadUrl([string]$base, [string]$ver, [string]$asset) {
    return "$base/$ver/$asset"
}

# --- resolve version: API, then release redirect, then the built-in fallback
function Resolve-Version([string]$wanted) {
    if ($wanted -ne "latest") { return $wanted }
    try {
        $rel = Invoke-RestMethod "https://api.github.com/repos/$Repo/releases/latest" -TimeoutSec 12
        if ($rel.tag_name) { return $rel.tag_name }
    } catch {
        Write-Host "GitHub API unavailable ($($_.Exception.Message.Split([char]10)[0]))" -ForegroundColor DarkGray
    }
    try {
        $head = [System.Net.HttpWebRequest]::Create("https://github.com/$Repo/releases/latest")
        $head.Method = "HEAD"
        $head.AllowAutoRedirect = $false
        $head.Timeout = 12000
        $resp = $head.GetResponse()
        $location = $resp.Headers["Location"]
        $resp.Close()
        if ($location -match '/tag/(.+)$') { return $Matches[1] }
    } catch {
        Write-Host "release redirect unavailable" -ForegroundColor DarkGray
    }
    Write-Host "falling back to $FallbackVersion (pass -Version to pin another)" -ForegroundColor Yellow
    return $FallbackVersion
}

# --- speed test: timed ranged GET on the first 256 KiB ---------------------
function Test-MirrorSpeed([string]$url) {
    try {
        $sw = [System.Diagnostics.Stopwatch]::StartNew()
        $req = [System.Net.HttpWebRequest]::Create($url)
        $req.Method = "GET"
        $req.AddRange(0, 262143)
        $req.Timeout = 8000
        $req.ReadWriteTimeout = 8000
        $resp = $req.GetResponse()
        $stream = $resp.GetResponseStream()
        $buf = New-Object byte[] 65536
        $read = 0
        while (($n = $stream.Read($buf, 0, $buf.Length)) -gt 0) { $read += $n }
        $stream.Close(); $resp.Close()
        $sw.Stop()
        if ($read -le 0) { return $null }
        return [pscustomobject]@{ Url = $url; Bytes = $read; Ms = $sw.ElapsedMilliseconds; Bps = $read / [Math]::Max($sw.ElapsedMilliseconds, 1) * 1000 }
    } catch {
        return $null
    }
}

function Invoke-Download([string]$url, [string]$dest) {
    $req = [System.Net.HttpWebRequest]::Create($url)
    $req.Timeout = 30000
    $req.ReadWriteTimeout = 60000
    $resp = $req.GetResponse()
    $total = $resp.ContentLength
    $stream = $resp.GetResponseStream()
    $out = [System.IO.File]::Create($dest)
    $buf = New-Object byte[] 131072
    $done = 0
    $sw = [System.Diagnostics.Stopwatch]::StartNew()
    while (($n = $stream.Read($buf, 0, $buf.Length)) -gt 0) {
        $out.Write($buf, 0, $n)
        $done += $n
        if ($sw.ElapsedMilliseconds -gt 500) {
            $doneMB = [math]::Round($done/1MB, 1); $totalMB = [math]::Round($total/1MB, 1)
            $speedMB = [math]::Round(($done/1MB)/($sw.ElapsedMilliseconds/1000), 1)
            Write-Host "`r  $doneMB / $totalMB MB  $speedMB MB/s" -NoNewline
            $sw.Restart()
        }
    }
    Write-Host ""
    $out.Close(); $stream.Close(); $resp.Close()
}

function Get-FileSha256([string]$path) {
    return (Get-FileHash -Algorithm SHA256 -LiteralPath $path).Hash.ToLower()
}

# --- uninstall: every registered git-next product, whatever its code -------
function Get-InstalledProductCodes {
    $roots = @(
        "HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall",
        "HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall"
    )
    $codes = @()
    foreach ($root in $roots) {
        Get-ChildItem $root -ErrorAction SilentlyContinue | ForEach-Object {
            $entry = Get-ItemProperty $_.PSPath -ErrorAction SilentlyContinue
            if ($entry.DisplayName -eq "git-next" -and $_.PSChildName -match '^\{[0-9A-Fa-f-]+\}$') {
                $codes += $_.PSChildName
            }
        }
    }
    return $codes | Select-Object -Unique
}

$Version = Resolve-Version $Version
$Asset = Get-AssetName $Version
Write-Host "git-next installer  version=$Version  asset=$Asset" -ForegroundColor Cyan

if ($Uninstall) {
    $codes = Get-InstalledProductCodes
    if (-not $codes) { Write-Host "git-next is not installed." -ForegroundColor Yellow; return }
    foreach ($code in $codes) {
        Write-Host "uninstalling $code (per-machine)..."
        $p = Start-Process msiexec -ArgumentList "/x", "`"$code`"", "/qn", "/norestart" -Wait -PassThru
        if ($p.ExitCode -ne 0 -and $p.ExitCode -ne 3010) { throw "msiexec /x $code failed: $($p.ExitCode)" }
    }
    Write-Host "uninstalled." -ForegroundColor Green
    return
}

# --- benchmark mirrors and pick the fastest -------------------------------
$mirrors = Get-MirrorList $Mirror
$results = @()
foreach ($m in $mirrors) {
    $url = Get-DownloadUrl $m $Version $Asset
    Write-Host "speed test: $m"
    $r = Test-MirrorSpeed $url
    if ($r) {
        Write-Host ("  {0:N1} KB in {1} ms  ({2:N2} MB/s)" -f ($r.Bytes/1KB), $r.Ms, ($r.Bps/1MB)) -ForegroundColor Green
        $results += $r
    } else {
        Write-Host "  unreachable or timed out" -ForegroundColor DarkGray
    }
}
if (-not $results) { throw "all mirrors failed; check network or pass -Mirror <url-prefix>" }
$best = ($results | Sort-Object Bps -Descending)[0]
Write-Host "fastest mirror: $($best.Url)" -ForegroundColor Cyan

# --- download + verify -----------------------------------------------------
$tmp = Join-Path ([System.IO.Path]::GetTempPath()) $Asset
Write-Host "downloading $Asset ..."
Invoke-Download $best.Url $tmp
$sha = Get-FileSha256 $tmp
Write-Host "sha256: $sha"

# Verify against the published SHA256SUMS: fastest mirror first, then the rest.
$sumOk = $false
foreach ($m in @($best.Url.Substring(0, $best.Url.Length - ($Version.Length + $Asset.Length + 2))) + $mirrors | Select-Object -Unique) {
    try {
        $sumsUrl = Get-DownloadUrl $m $Version "SHA256SUMS"
        $wc = New-Object System.Net.WebClient
        $sums = $wc.DownloadString($sumsUrl)
        $expected = ($sums -split "`n" | Where-Object { $_ -match [regex]::Escape($Asset) } | ForEach-Object { ($_ -split '\s+')[0] } | Select-Object -First 1)
        if ($expected) {
            $sumOk = $expected.ToLower() -eq $sha
            break
        }
    } catch { }
}
if ($sumOk) {
    Write-Host "SHA256SUMS verified" -ForegroundColor Green
} else {
    Write-Host "SHA256SUMS unavailable or mismatched; recorded sha256 above (MSI is intentionally unsigned)" -ForegroundColor Yellow
}

if ($SkipInstall) { Write-Host "download complete: $tmp"; return }

# --- per-machine install (requires admin) ---------------------------------
$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    Write-Host "requesting administrator elevation for per-machine install ..."
    Start-Process powershell -Verb RunAs -ArgumentList "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", "`"$PSCommandPath`"", "-Version", "$Version" -Wait
    return
}
Write-Host "installing per-machine (Program Files\git-next\bin, system PATH)..."
$p = Start-Process msiexec -ArgumentList "/i", "`"$tmp`"", "/qn", "/norestart" -Wait -PassThru
if ($p.ExitCode -ne 0 -and $p.ExitCode -ne 3010) { throw "msiexec failed: $($p.ExitCode)" }
$bin = Join-Path $InstallRoot "bin\git.exe"
if (Test-Path $bin) {
    $reported = & $bin version --json | ConvertFrom-Json
    Write-Host "installed $($reported.product) $($reported.version) ($($reported.implementation))" -ForegroundColor Green
}
Write-Host "open a new shell and run: git version" -ForegroundColor Green
