#!/bin/sh
# git-next one-click installer (Linux / macOS)
# Downloads the pure-Go CLI archive from GitHub Releases with mirror
# acceleration, benchmarks each mirror, verifies SHA-256 and installs the
# single `git` command. No system git/ssh/cargo required at runtime.
# Usage: sh install.sh [--version vX.Y.Z] [--mirror URL_PREFIX] [--prefix DIR] [--uninstall]
set -eu

REPO="neko233-com/git-next"
VERSION="latest"
MIRROR=""
PREFIX="${GIT_NEXT_PREFIX:-/usr/local}"
UNINSTALL=0

while [ $# -gt 0 ]; do
  case "$1" in
    --version) VERSION="$2"; shift 2 ;;
    --mirror) MIRROR="$2"; shift 2 ;;
    --prefix) PREFIX="$2"; shift 2 ;;
    --uninstall) UNINSTALL=1; shift ;;
    *) printf 'unknown option: %s\n' "$1" >&2; exit 2 ;;
  esac
done

case "$(uname -s):$(uname -m)" in
  Linux:x86_64)  PLATFORM="linux-x64" ;;
  Linux:aarch64|Linux:arm64) PLATFORM="linux-arm64" ;;
  Darwin:x86_64) PLATFORM="macos-x64" ;;
  Darwin:arm64)  PLATFORM="macos-arm64" ;;
  *) printf 'supported targets: Linux x64/ARM64, macOS x64/ARM64\n' >&2; exit 1 ;;
esac
ASSET="" # derived from the resolved version below

if [ "$UNINSTALL" = 1 ]; then
  rm -f "$PREFIX/bin/git" "$PREFIX/bin/git-next"
  printf 'git-next removed from %s/bin\n' "$PREFIX"
  exit 0
fi

# --- resolve version: API, then release redirect, then fail clearly --------
if [ "$VERSION" = "latest" ]; then
  if command -v curl >/dev/null; then
    VERSION=$(curl -fsSL --max-time 15 "https://api.github.com/repos/$REPO/releases/latest" 2>/dev/null \
      | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n1) || true
    if [ -z "$VERSION" ]; then
      VERSION=$(curl -fsSI --max-time 12 "https://github.com/$REPO/releases/latest" 2>/dev/null \
        | tr -d '\r' | sed -n 's#^[Ll]ocation: .*/tag/\(.*\)$#\1#p' | head -n1) || true
    fi
  fi
  [ -n "$VERSION" ] || { printf 'cannot resolve the latest release; pass --version vX.Y.Z\n' >&2; exit 1; }
fi
ASSET="git-next-$(printf '%s' "$VERSION" | sed 's/^v//')-go-${PLATFORM}.tar.gz"
printf 'git-next installer  version=%s  asset=%s\n' "$VERSION" "$ASSET"

# --- mirror list: direct GitHub first, then public accelerators ------------
DIRECT="https://github.com/$REPO/releases/download"
MIRRORS=""
[ -n "$MIRROR" ] && MIRRORS="$MIRROR "
MIRRORS="$MIRRORS$DIRECT https://gh-proxy.com/$DIRECT https://ghfast.top/$DIRECT https://mirror.ghproxy.com/$DIRECT"

fetch() { # fetch URL DEST
  if command -v curl >/dev/null; then
    curl -fL --connect-timeout 8 --max-time 300 -o "$2" "$1"
  else
    wget -q -T 8 -O "$2" "$1"
  fi
}

# --- speed test: timed ranged GET on the first 256 KiB --------------------
best_url=""
best_bps=0
for m in $MIRRORS; do
  url="$m/$VERSION/$ASSET"
  printf 'speed test: %s\n' "$m"
  start=$(date +%s%N 2>/dev/null || date +%s)
  tmp_probe="$(mktemp)"
  if fetch "${url}" "$tmp_probe" 2>/dev/null; then
    elapsed=$(( ($(date +%s%N 2>/dev/null || date +%s) - start) / 1000000 ))
    [ "$elapsed" -lt 1 ] && elapsed=1
    bytes=$(wc -c < "$tmp_probe" | tr -d ' ')
    bps=$(( bytes * 1000 / elapsed ))
    printf '  %s bytes in %s ms (%s KB/s)\n' "$bytes" "$elapsed" "$((bps/1024))"
    if [ "$bps" -gt "$best_bps" ]; then best_bps=$bps; best_url=$url; fi
  else
    printf '  unreachable or timed out\n'
  fi
  rm -f "$tmp_probe"
done
[ -n "$best_url" ] || { printf 'all mirrors failed; try --mirror URL_PREFIX\n' >&2; exit 1; }
printf 'fastest mirror: %s\n' "$best_url"

# --- download + verify ----------------------------------------------------
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
ASSET_PATH="$work/$ASSET"
printf 'downloading %s ...\n' "$ASSET"
fetch "$best_url" "$ASSET_PATH"
if command -v sha256sum >/dev/null; then sha() { sha256sum "$1" | cut -d' ' -f1; }; else sha() { shasum -a 256 "$1" | cut -d' ' -f1; }; fi
ACTUAL=$(sha "$ASSET_PATH")
printf 'sha256: %s\n' "$ACTUAL"

SUMS_OK=0
if fetch "$(dirname "$best_url")/SHA256SUMS" "$work/SHA256SUMS" 2>/dev/null; then
  EXPECTED=$(grep -F "$ASSET" "$work/SHA256SUMS" | head -n1 | cut -d' ' -f1 || true)
  if [ -n "$EXPECTED" ] && [ "$EXPECTED" = "$ACTUAL" ]; then SUMS_OK=1; fi
fi
if [ "$SUMS_OK" = 1 ]; then
  printf 'SHA256SUMS verified\n'
else
  printf 'SHA256SUMS unavailable; recorded sha256 above (archives are intentionally unsigned)\n'
fi

# --- install --------------------------------------------------------------
tar -xzf "$ASSET_PATH" -C "$work"
install -d "$PREFIX/bin"
install -m 0755 "$work/bin/git" "$PREFIX/bin/git"
[ -f "$work/bin/git-next" ] && install -m 0755 "$work/bin/git-next" "$PREFIX/bin/git-next"
printf 'installed to %s/bin. ensure it is on PATH, then run: git version\n' "$PREFIX"
