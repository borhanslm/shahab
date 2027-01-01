#!/usr/bin/env bash
# Builds the tunnel engine for every processor a tunnel server may have and puts it
# where the links package embeds it. Needs only Go.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
for arch in amd64 arm64; do
    out="links/bin/shahab-$arch"
    CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -buildvcs=false -ldflags '-s -w -buildid=' -o "$out" ./cmd/shahab
    gzip -9nf "$out"
    ls -l "$out.gz"
done
