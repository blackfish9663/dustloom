#!/bin/sh
# Installs the latest Dustloom release on macOS or Linux:
#
#   curl -fsSL https://raw.githubusercontent.com/blackfish9663/dustloom/main/install.sh | sh
#
# Environment variables:
#   DUSTLOOM_VERSION      release to install, such as v0.1.0 (default: the latest)
#   DUSTLOOM_INSTALL_DIR  directory for the binary (default: ~/.local/bin)
#   DUSTLOOM_DOWNLOAD_URL base URL to download from, for mirrors (default: GitHub Releases)
set -eu

repo=blackfish9663/dustloom

fail() {
  echo "dustloom install: $*" >&2
  exit 1
}

case $(uname -s) in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) fail "unsupported system $(uname -s); download a binary from https://github.com/$repo/releases" ;;
esac
case $(uname -m) in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) fail "unsupported processor $(uname -m); download a binary from https://github.com/$repo/releases" ;;
esac

version=${DUSTLOOM_VERSION:-latest}
if [ -n "${DUSTLOOM_DOWNLOAD_URL:-}" ]; then
  base=$DUSTLOOM_DOWNLOAD_URL
elif [ "$version" = latest ]; then
  base=https://github.com/$repo/releases/latest/download
else
  base=https://github.com/$repo/releases/download/$version
fi
dir=${DUSTLOOM_INSTALL_DIR:-$HOME/.local/bin}
asset=dustloom_${os}_${arch}.tar.gz

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL -o "$2" "$1" || fail "could not download $1"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$2" "$1" || fail "could not download $1"
  else
    fail "curl or wget is required"
  fi
}

echo "Downloading $asset ($version)"
fetch "$base/$asset" "$tmp/$asset"
fetch "$base/checksums.txt" "$tmp/checksums.txt"

expected=$(awk -v f="$asset" '$2 == f { print $1 }' "$tmp/checksums.txt")
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$tmp/$asset" | awk '{ print $1 }')
else
  actual=$(shasum -a 256 "$tmp/$asset" | awk '{ print $1 }')
fi
[ -n "$expected" ] || fail "$asset is not listed in checksums.txt"
[ "$expected" = "$actual" ] || fail "checksum mismatch for $asset"

tar -xzf "$tmp/$asset" -C "$tmp"
mkdir -p "$dir"
cp "$tmp/dustloom" "$dir/dustloom"
chmod 0755 "$dir/dustloom"

echo "Installed $("$dir/dustloom" version | head -n 1) to $dir/dustloom"
case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "Add $dir to your PATH, for example: export PATH=\"$dir:\$PATH\"" ;;
esac
