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
if grep -rnE --include='*.go' --exclude-dir='.git' --exclude-dir='node_modules' '^[[:space:]]*import[[:space:]]+"C"|^[[:space:]]*"C"[[:space:]]*$' .; then
  echo "FAIL: Cgo import \"C\" detected. Gouri must remain Zero-Cgo." >&2
  exit 1
fi
echo "PASS: Zero Cgo imports detected."

echo "==> [Gate 1.2] Verifying locked pkg/core/interfaces.go checksum..."
shasum -a 256 -c pkg/core/interfaces.sha256

echo "==> [Gate 1.3] Running CGO_ENABLED=0 go vet ./..."
CGO_ENABLED=0 go vet ./...
echo "PASS: go vet clean."

echo "==> [Gate 1.4] Running CGO_ENABLED=0 go test -race=false ./..."
CGO_ENABLED=0 go test -race=false ./...
echo "PASS: Gate 1 passed."
