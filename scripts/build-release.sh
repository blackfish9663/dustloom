#!/bin/sh
# Builds release archives for every supported platform, plus checksums.txt.
#
#   scripts/build-release.sh <version> <out-dir>
#
# Dustloom has no cgo dependencies, so every platform builds from any machine.
set -eu

if [ $# -ne 2 ]; then
  echo "usage: $0 <version> <out-dir>" >&2
  exit 2
fi
version=$1
rm -rf "$2"
mkdir -p "$2"
out=$(cd "$2" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  os=${target%/*}
  arch=${target#*/}
  name=dustloom_${os}_${arch}
  dir=$work/$name
  bin=dustloom
  [ "$os" = windows ] && bin=dustloom.exe
  mkdir -p "$dir"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X main.version=$version" -o "$dir/$bin" ./cmd/dustloom
  cp README.md "$dir/"
  cp LICENSE NOTICE "$dir/"
  if [ "$os" = windows ]; then
    (cd "$dir" && zip -q "$out/$name.zip" ./*)
  else
    (cd "$dir" && tar -czf "$out/$name.tar.gz" *)
  fi
  echo "built $name"
done

cd "$out"
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum dustloom_* >checksums.txt
else
  shasum -a 256 dustloom_* >checksums.txt
fi
echo "wrote $out"
