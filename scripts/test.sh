#!/bin/sh
# Runs Scouty's tests in a throwaway Go container (Go is not installed on juneserver).
set -e
cd "$(dirname "$0")/.."
mkdir -p "$HOME/.cache/scouty-go"
exec docker run --rm -u "$(id -u):$(id -g)" -v "$PWD":/src -v "$HOME/.cache/scouty-go":/gocache -w /src \
  -e HOME=/tmp -e GOCACHE=/gocache/build -e GOMODCACHE=/gocache/mod golang:1.24-bookworm \
  sh -c "${*:-go vet ./... && go test -count=1 ./...}"
