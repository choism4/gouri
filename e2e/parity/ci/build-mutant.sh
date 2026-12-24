#!/usr/bin/env bash
# Builds the sample app with a deliberately broken Gouri runtime, to prove the
# harness catches it: windows stop reporting tauri://move and lose their
# minimize button. The broken sources go through `go build -overlay`, so the
# working tree is never touched.
#
#   e2e/parity/ci/build-mutant.sh <out>          writes <out>/mutant
#   e2e/parity/ci/build-mutant.sh <out> --check  only makes the broken sources
#
# PARITY_MUTANT_OS is Darwin or Windows and replaces the system it runs on, for the check.
set -euo pipefail
OUT="$(mkdir -p "$1" && cd "$1" && pwd)"
cd "$(dirname "${BASH_SOURCE[0]}")/../../.."

native() { if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else echo "$1"; fi; }
WORK="$OUT/mutant-src"
rm -rf "$WORK" "$OUT/mutant"; mkdir -p "$WORK"
REPLACE=""
# mutate <file> <sed expression>: fails if the expression no longer matches.
mutate() {
  local copy="$WORK/$(echo "$1" | tr / _)"
  [ -f "$copy" ] || cp "$1" "$copy"
  sed "$2" "$copy" > "$copy.new"
  if cmp -s "$copy" "$copy.new"; then echo "FAIL: mutation '$2' matches nothing in $1; update build-mutant.sh" >&2; exit 1; fi
  mv "$copy.new" "$copy"
  case "$REPLACE" in *"/$1\""*) ;; *) REPLACE="$REPLACE${REPLACE:+,}\"$(native "$PWD/$1")\":\"$(native "$copy")\"" ;; esac
}

case "${PARITY_GOFLAGS:-}" in
  *gouri_port*)
    case "${PARITY_MUTANT_OS:-$(uname -s)}" in
      Darwin)
        mutate internal/port/tauri/manager_window.go 's/name = "move"/name = "mutant"/'
        mutate internal/port/tao/platform_impl/macos/window_create.go 's/^\t\t\tNSWindowStyleMaskMiniaturizable |$/\t\t\t0 |/'
        ;;
      *)
        mutate internal/port/tauri/manager_window.go 's/name = "move"/name = "mutant"/'
        mutate internal/port/tao/platform_impl/windows/window_state.go 's/style |= WS_MINIMIZEBOX$/style \&^= WS_MINIMIZEBOX/'
        ;;
    esac
    ;;
  *)
    case "${PARITY_MUTANT_OS:-$(uname -s)}" in
      Darwin)
        mutate pkg/runtime/darwin/window_delegate.go 's/emitEvent("tauri:\/\/move"/emitEvent("tauri:\/\/mutant"/'
        mutate pkg/runtime/darwin/window_native.go 's/styleMask |= nsWindowStyleMaskMiniaturizable$/styleMask \&^= nsWindowStyleMaskMiniaturizable/'
        ;;
      *)
        mutate pkg/runtime/windows/event_loop_windows.go 's/emitEvent("tauri:\/\/move"/emitEvent("tauri:\/\/mutant"/'
        mutate internal/port/tao/platform_impl/windows/window_state.go 's/style |= WS_MINIMIZEBOX$/style \&^= WS_MINIMIZEBOX/'
        ;;
    esac
    ;;
esac
if [ "${2:-}" = --check ]; then echo "ok: ${REPLACE}"; rm -rf "$WORK"; exit; fi
echo "{\"Replace\":{$REPLACE}}" > "$WORK/overlay.json"
GOFLAGS="${PARITY_GOFLAGS:-} -overlay=$(native "$WORK/overlay.json")" bash scripts/parity.sh gouri "$WORK/out"
mv "$WORK/out/gouri" "$OUT/mutant"
rm -rf "$WORK"
