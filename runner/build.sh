#!/bin/bash
# Build fp4run, the PC-side runner, with the current probe image built in.
#
#   shim/build.sh && runner/build.sh
#
# Needs Go 1.21 or newer (sudo apt install golang-go). Go cross-compiles on its
# own, so the Windows program is built on Linux too.
#   out/fp4run.exe   Windows, 64-bit
#   out/fp4run       Linux, 64-bit
set -euo pipefail
cd "$(dirname "$0")"
[ -f ../shim/out/fp4-probe.img ] || { echo "run shim/build.sh first" >&2; exit 1; }
cp ../shim/out/fp4-probe.img fp4-probe.img
go vet ./...
GOOS=windows GOARCH=amd64 go vet ./...
go test ./...
mkdir -p out
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o out/fp4run.exe .
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o out/fp4run .
ls -l out/
