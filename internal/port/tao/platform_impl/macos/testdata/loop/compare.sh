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
# Each scenario is a process of its own. The last line of its trace is its exit code.
record() { # program, directory, scenario
  mkdir -p "target/$2"
  local code=0
  "$1" "$3" > "target/$2/$3.txt" 2> "target/$2/$3.err" || code=$?
  echo "exit $code" >> "target/$2/$3.txt"
  echo "== $2 $3"
  cat "target/$2/$3.txt"
}
for scenario in basic visible twice delegate policy terminate; do
  record target/debug/macos-loop-reference tao "$scenario"
  record target/go-loop go "$scenario"
done
# Only to see what tao does: nothing compares it.
record target/debug/macos-loop-reference tao terminate-panic
for scenario in panic dialog terminate-panic terminate-inside command-key; do
  record target/go-loop go "$scenario"
done
GOURI_COMPARE_MACOS_LOOP=1 go test -p 2 -count=1 -run '^TestLoopRecording$' ../..
