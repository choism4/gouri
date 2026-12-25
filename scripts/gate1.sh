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
CGO_ENABLED=0 go run scripts/check-native.go
# Also ask the loader about both the shipped build and cgo-only packages.
targets=$(go tool dist list | grep -E '^(darwin|windows|linux)/')
for target in $targets; do
  for enabled in 0 1; do
    native=$(GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=$enabled go list -deps -f \
      '{{if and .Module .Module.Main (or .CgoFiles .CFiles .CXXFiles .MFiles .FFiles .SFiles .SwigFiles .SwigCXXFiles .SysoFiles)}}{{.ImportPath}}{{end}}' ./...)
    if [[ -n $native ]]; then
      echo "FAIL: native code in $native for $target CGO_ENABLED=$enabled" >&2
      exit 1
    fi
  done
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

# The tests of cmd/gouri build about twenty applications one after another beside the other packages. That took
# up to 530 seconds on macos-15-intel; the 600 of go test are too close.
echo "==> [Gate 1.4] Running CGO_ENABLED=0 go test -timeout 25m -race=false ./..."
CGO_ENABLED=0 go test -timeout 25m -race=false ./...
echo "PASS: Gate 1 passed."
