#!/bin/sh
# Runs the project's checks: gofmt, go vet, go test.
# Finds the Go toolchain even when it is not on PATH, and installs Go 1.23
# into /usr/local/go (or $HOME/.local/go) when it is missing entirely.
set -eu

GO_VERSION=1.23.4
PATH="$PATH:/usr/local/go/bin:$HOME/.local/go/bin:$HOME/go/bin"
export PATH

if ! command -v go >/dev/null 2>&1; then
  arch=$(uname -m)
  case "$arch" in
    x86_64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
  esac
  tgz="/tmp/go${GO_VERSION}.tgz"
  echo "Go not found; installing go${GO_VERSION} (${arch})..." >&2
  curl -fsSL -o "$tgz" "https://go.dev/dl/go${GO_VERSION}.linux-${arch}.tar.gz"
  if command -v sudo >/dev/null 2>&1 && sudo -n true 2>/dev/null; then
    sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf "$tgz"
  else
    mkdir -p "$HOME/.local" && rm -rf "$HOME/.local/go" && tar -C "$HOME/.local" -xzf "$tgz"
  fi
  rm -f "$tgz"
fi

cd "$(dirname "$0")/.."

mode=${1:-check}
if [ "$mode" = "check" ]; then
  unformatted=$(gofmt -l cmd internal)
  if [ -n "$unformatted" ]; then
    echo "gofmt needed on:" >&2
    echo "$unformatted" >&2
    exit 1
  fi
  go vet ./...
fi
go test ./...
