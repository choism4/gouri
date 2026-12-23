#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

# Fall back to a writable user cache if the default GOMODCACHE is a dangling symlink.
DEFAULT_MODCACHE="$(go env GOMODCACHE)"
if [ -L "$DEFAULT_MODCACHE" ] && [ ! -e "$DEFAULT_MODCACHE" ]; then
  export GOMODCACHE="${XDG_CACHE_HOME:-$HOME/Library/Caches}/go-mod"
fi

echo "==> [Gate 1.1] Checking for forbidden Cgo imports (\"C\")..."
# Ask the Go loader which files can participate, including cgo-only packages.
# No compiler runs and mobile samples need not exist.
targets=$(go tool dist list | grep -E '^(darwin|windows|linux)/')
for target in $targets; do
  native=$(GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=1 go list -f     '{{if or .CgoFiles .CFiles .CXXFiles .MFiles .HFiles .FFiles .SFiles .SwigFiles .SwigCXXFiles .SysoFiles}}{{.ImportPath}} {{.CgoFiles}} {{.CFiles}} {{.CXXFiles}} {{.MFiles}} {{.HFiles}} {{.FFiles}} {{.SFiles}} {{.SwigFiles}} {{.SwigCXXFiles}} {{.SysoFiles}}{{end}}' ./...)
  if [[ -n $native ]]; then
    echo "FAIL: native code in desktop module for $target" >&2
    echo "$native" >&2
    exit 1
  fi
done
echo "PASS: No native files selected on desktop."
if [[ ${1:-} == --cgo-only ]]; then
  exit 0
fi

echo "==> [Gate 1.2] Verifying locked pkg/core/interfaces.go checksum..."
shasum -a 256 -c pkg/core/interfaces.sha256

echo "==> [Gate 1.3] Running CGO_ENABLED=0 go vet ./..."
CGO_ENABLED=0 go vet ./...
echo "PASS: go vet clean."

echo "==> [Gate 1.4] Running CGO_ENABLED=0 go test -race=false ./..."
CGO_ENABLED=0 go test -race=false ./...
echo "PASS: Gate 1 passed."
