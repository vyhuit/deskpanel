#!/bin/sh
# Vet, test and build dist/deskpanel (static binary). Needs Go as in go.mod.
set -eu
cd "$(dirname "$0")/.."
go vet ./...
go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}" -o dist/deskpanel ./cmd/deskpanel
ls -l dist/deskpanel
