#!/usr/bin/env bash
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true && "$(uname)" == Darwin ]]
cd "$(dirname "$0")"
export CARGO_TARGET_DIR="$PWD/target" CARGO_HOME="$PWD/target/cargo"
export GOCACHE="$PWD/target/cache" GOMODCACHE="$PWD/target/modules" TMPDIR="$PWD/target/tmp"
export CGO_ENABLED=0 CARGO_PROFILE_DEV_DEBUG=0 CARGO_INCREMENTAL=0
mkdir -p "$TMPDIR"
echo "$CARGO_TARGET_DIR"
cargo build --locked
go build -p 2 -o target/go-loop ./go
target/debug/macos-loop-reference > target/tao.txt
target/go-loop > target/go.txt
GOURI_COMPARE_MACOS_LOOP=1 go test -p 2 -count=1 -run '^TestLoopRecording$' ../..
