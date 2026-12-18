#!/bin/sh
# Builds the Go version of the bridge into dist/: jvc2mqtt-arm (32-bit: an Echo with TECHO5, or a
# 32-bit Pi) and jvc2mqtt-arm64 (an Odroid C2, a 64-bit Pi). Go 1.24 or newer; nothing is downloaded.
set -e
cd "$(dirname "$0")"
mkdir -p dist
version=$(git describe --always --dirty 2> /dev/null || echo dev)
flags="-s -w -X main.version=$version"
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -mod=vendor -trimpath -ldflags "$flags" -o dist/jvc2mqtt-arm ./cmd/jvc2mqtt
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -mod=vendor -trimpath -ldflags "$flags" -o dist/jvc2mqtt-arm64 ./cmd/jvc2mqtt
ls -l dist
