#!/bin/sh
# Builds the Linux packages of the desktop app: linux.sh VERSION OUTPUT_FOLDER. Needs Go and nfpm.
set -eu
cd "$(dirname "$0")/../.."
VERSION="${1#v}" out="$2"
mkdir -p "$out"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
export VERSION ARCH BINARY
for ARCH in amd64 arm64; do
  BINARY="$work/chaski-client-$ARCH"
  CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" go build -trimpath -ldflags="-s -w -X main.version=v$VERSION" -o "$BINARY" ./cmd/chaski-client
  for kind in deb rpm; do
    nfpm package --config packaging/client/nfpm.yaml --packager "$kind" --target "$out/Chaski-linux-$ARCH.$kind"
  done
done
