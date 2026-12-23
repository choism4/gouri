#!/usr/bin/env bash
# Differential harness: the same app and the same real OS input on Tauri and on
# Gouri. See e2e/parity/README.md.
#
#   scripts/parity.sh tauri  <out>   build the sample app with Tauri (needs Rust and Node)
#   scripts/parity.sh gouri  <out>   build it with Gouri, plus the runner and its helpers
#   scripts/parity.sh record <out>   drive both apps (only with GOURI_GUI_TESTS=1, which CI sets)
#   scripts/parity.sh report <out>   compare the traces below <out>/traces
#
# Environment: PARITY_RUNS (default 3), PARITY_SHARD (index/count), PARITY_ONLY
# (scenario name pattern), PARITY_OS (report: OS of the traces).
#
# WARNING: record moves the real pointer and types on the real keyboard.
set -euo pipefail

CMD="${1:?usage: parity.sh tauri|gouri|record|report <out>}"
mkdir -p "${2:?usage: parity.sh $CMD <out>}"
OUT="$(cd "$2" && pwd)"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
export CGO_ENABLED=0

# The CLI released with tauri 2.12.7; it only drives cargo and the bundler.
TAURI_CLI="@tauri-apps/cli@2.12.6"
EXE=""
case "$(uname -s)" in
  Darwin) OS=darwin ;;
  MINGW*|MSYS*|CYGWIN*) OS=windows; EXE=.exe; OUT="$(cygpath -m "$OUT")" ;;
  *) OS=other ;;
esac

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
  gouri)
    rm -rf "$OUT/gouri"
    go run ./cmd/gouri build --dir e2e/parity/app --out "$OUT/gouri" --no-bundle
    go build -o "$OUT/dragsource$EXE" ./e2e/gate4/dragsource
    go build -o "$OUT/runner$EXE" ./e2e/parity/runner
    if [ "$OS" = darwin ]; then
      clang -Wall -Werror -fobjc-arc -dynamiclib -mmacosx-version-min=12.0 -framework AppKit -framework WebKit \
        -o "$OUT/probe.dylib" e2e/parity/probe/probe_darwin.m
    fi
    ;;
  record)
    if [ "${GOURI_GUI_TESTS:-}" != "1" ]; then
      echo "SKIP: the parity runner opens windows and sends OS input; set GOURI_GUI_TESTS=1 to run it (only CI does)."
      exit 0
    fi
    # The apps' one executable each: inside the .app on macOS, next to nothing on Windows.
    find_bin() {
      if [ "$OS" = darwin ]; then find "$OUT/$1" -path '*.app/Contents/MacOS/*' -type f | head -1; else find "$OUT/$1" -maxdepth 1 -name '*.exe' | head -1; fi
    }
    ARGS=(-tauri "$(find_bin tauri)" -gouri "$(find_bin gouri)" -dragsource "$OUT/dragsource$EXE" -out "$OUT/traces"
      -runs "${PARITY_RUNS:-3}" -shard "${PARITY_SHARD:-1/1}" -only "${PARITY_ONLY:-}")
    if [ "$OS" = darwin ]; then
      # A killed run must not make the next one restore or ask about its windows.
      defaults write io.github.choism4.gouri.parity ApplePersistenceIgnoreState -bool YES
      ARGS+=(-probe "$OUT/probe.dylib")
    fi
    "$OUT/runner$EXE" record "${ARGS[@]}"
    ;;
  report)
    go run ./e2e/parity/runner report -in "$OUT/traces" -md "$OUT/report.md" -only "${PARITY_ONLY:-}" ${PARITY_OS:+-os "$PARITY_OS"}
    ;;
  *) echo "unknown command $CMD" >&2; exit 2 ;;
esac
