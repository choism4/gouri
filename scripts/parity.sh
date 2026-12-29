#!/usr/bin/env bash
# Differential harness: the same app and the same real OS input on Tauri and on
# Gouri. See e2e/parity/README.md.
#
#   scripts/parity.sh tauri  <out>   build the sample app with Tauri (needs Rust and Node)
#   scripts/parity.sh gouri  <out>   build it with Gouri, plus the runner and its helpers
#   scripts/parity.sh manifest <out> write <out>/builds.json: which binaries were built from which commit
#   scripts/parity.sh record <out>   drive both apps (only with GOURI_GUI_TESTS=1 on a hosted runner)
#   scripts/parity.sh report <out>   compare the traces below <out>/traces; the exit
#                                    code adds up: 1 new or stale differences,
#                                    4 inconclusive, 8 blocked, 16 a repetition
#                                    has to judge (2: no report)
#
# Environment: PARITY_RUNS (default 3), PARITY_SHARD (index/count), PARITY_ONLY
# (scenario name pattern), PARITY_COMMIT (manifest, report: the commit the apps
# are built from, default HEAD), PARITY_OS (report: OS of the traces),
# PARITY_SHARDS (report: number of shards that were recorded). For the broken
# build of e2e/parity/ci/build-mutant.sh: PARITY_SUBJECT=mutant, PARITY_TRACES
# (trace directory name), PARITY_RATES=1 (report: judge many runs by how often each
# value came), PARITY_AGAIN (report: a file for the names of the scenarios that a
# repetition has to judge; the exit code then leaves them out), PARITY_EXPECT (keys
# that must be reported as new),
# PARITY_KNOWN (known-differences file inside e2e/parity; default
# known_differences.json).
#
# WARNING: record moves the real pointer, types on the real keyboard and changes
# the clipboard and the display scale. Outside a GitHub-hosted runner it refuses
# unless PARITY_DRIVE_THIS_DESKTOP=yes is set as well.
set -euo pipefail

CMD="${1:?usage: parity.sh tauri|gouri|manifest|record|report <out>}"
mkdir -p "${2:?usage: parity.sh $CMD <out>}"
OUT="$(cd "$2" && pwd)"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
export CGO_ENABLED=0

# The CLI released with tauri 2.12.7; it only drives cargo and the bundler. The
# version is a file so that the CI cache key of the Tauri build covers it.
TAURI_CLI="@tauri-apps/cli@$(cat e2e/parity/app/src-tauri/tauri-cli.version)"
EXE=""
case "$(uname -s)" in
  Darwin) OS=darwin ;;
  MINGW*|MSYS*|CYGWIN*) OS=windows; EXE=.exe; OUT="$(cygpath -m "$OUT")" ;;
  *) OS=other ;;
esac

COMMIT="${PARITY_COMMIT:-$(git rev-parse HEAD)}"

# The apps' one executable each: inside the .app on macOS, next to nothing on Windows.
find_bin() {
  if [ "$OS" = darwin ]; then find "$OUT/$1" -path '*.app/Contents/MacOS/*' -type f | head -1; else find "$OUT/$1" -maxdepth 1 -name '*.exe' | head -1; fi
}

case "$CMD" in
  tauri)
    export CARGO_TARGET_DIR="${CARGO_TARGET_DIR:-$OUT/target}"
    rm -rf "$OUT/tauri"; mkdir -p "$OUT/tauri"
    cd e2e/parity/app
    if [ "$OS" = darwin ]; then
      npx --yes "$TAURI_CLI" build --bundles app -- --locked
      cp -R "$CARGO_TARGET_DIR/release/bundle/macos/Parity App.app" "$OUT/tauri/"
    else
      npx --yes "$TAURI_CLI" build --no-bundle -- --locked
      cp "$CARGO_TARGET_DIR/release/parity-app$EXE" "$OUT/tauri/"
    fi
    ;;
  gouri|gouri-app)
    rm -rf "$OUT/gouri"
    GOFLAGS="${GOFLAGS:-${PARITY_GOFLAGS:-}}" go run ./cmd/gouri build --dir e2e/parity/app --out "$OUT/gouri" --no-bundle
    # The mutant uses the original runner, drag source and probe.
    if [ "$CMD" = gouri-app ]; then exit 0; fi
    go build -o "$OUT/dragsource$EXE" ./e2e/gate4/dragsource
    go build -o "$OUT/runner$EXE" ./e2e/parity/runner
    if [ "$OS" = darwin ]; then
      clang -Wall -Werror -fobjc-arc -dynamiclib -mmacosx-version-min=12.0 -framework AppKit -framework WebKit \
        -o "$OUT/probe.dylib" e2e/parity/probe/probe_darwin.m
    fi
    ;;
  manifest)
    ARGS=("tauri=$(find_bin tauri)" "gouri=$(find_bin gouri)")
    if [ -d "$OUT/mutant" ]; then ARGS+=("mutant=$(find_bin mutant)"); fi
    "$OUT/runner$EXE" manifest -commit "$COMMIT" -os "$OS" -out "$OUT/builds.json" "${ARGS[@]}"
    ;;
  record)
    if [ "${GOURI_GUI_TESTS:-}" != "1" ]; then
      echo "SKIP: the parity runner opens windows and sends OS input; set GOURI_GUI_TESTS=1 to run it (only CI does)."
      exit 0
    fi
    ARGS=(-tauri "$(find_bin tauri)" -gouri "$(find_bin "${PARITY_SUBJECT:-gouri}")" -dragsource "$OUT/dragsource$EXE" -out "$OUT/${PARITY_TRACES:-traces}"
      -gouri-first="${PARITY_GOURI_FIRST:-false}" -runs "${PARITY_RUNS:-3}" -shard "${PARITY_SHARD:-1/1}" -only "${PARITY_ONLY:-}")
    if [ "$OS" = darwin ]; then
      ARGS+=(-probe "$OUT/probe.dylib")
    fi
    "$OUT/runner$EXE" record "${ARGS[@]}"
    ;;
  report)
    RUNNER="$OUT/runner$EXE"
    # Not `go run`, which turns every exit code into 1.
    [ -x "$RUNNER" ] || { RUNNER="$OUT/report$EXE"; go build -o "$RUNNER" ./e2e/parity/runner; }
    "$RUNNER" report -in "$OUT/${PARITY_TRACES:-traces}" -md "$OUT/report.md" -known "${PARITY_KNOWN:-known_differences.json}" -only "${PARITY_ONLY:-}" -runs "${PARITY_RUNS:-3}" \
      -builds "$OUT/builds.json" -commit "$COMMIT" -subject "${PARITY_SUBJECT:-gouri}" -shards "${PARITY_SHARDS:-1}" \
      ${PARITY_AGAIN:+-again "$PARITY_AGAIN"} ${PARITY_RATES:+-rates} \
      ${PARITY_OS:+-os "$PARITY_OS"} ${PARITY_EXPECT:+-expect "$PARITY_EXPECT"}
    ;;
  *) echo "unknown command $CMD" >&2; exit 2 ;;
esac
