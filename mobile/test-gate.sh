#!/bin/bash
set -eu
base=$(mktemp -d)
trap 'rm -rf "$base"' EXIT
mkdir -p "$base/scripts" "$base/node_modules"
cp "$(dirname "$0")/../scripts/gate1.sh" "$base/scripts/"
cd "$base"
echo 'module example.org/test' > go.mod
echo 'package x' > normal.go
bash scripts/gate1.sh --cgo-only
reject() {
  if bash scripts/gate1.sh --cgo-only >/dev/null 2>&1; then
    echo "accepted forbidden file $1" >&2
    exit 1
  fi
  rm "$1"
}
for src in 'import ("C")' '/**/ import "C"' 'import/**/"C"' $'import (\n "C" // comment\n)'; do
  printf '//go:build cgo\n\npackage x\n%s\n' "$src" > hidden.go
  reject hidden.go
done
echo 'package x; import "C"' > node_modules/hidden.go
reject node_modules/hidden.go
for ext in c m s; do
  touch "native.$ext"
  reject "native.$ext"
done
