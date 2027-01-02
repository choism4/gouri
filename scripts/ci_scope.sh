#!/usr/bin/env bash
set -euo pipefail

# Decides whether a CI run needs the full suite (installers, updater interop,
# Gate 4 real-input E2E, live GUI tests) or only the fast checks (Zero-cgo,
# interface checksum, build/vet, headless unit tests, port ledger, skill lint).
#
# Full CI runs whenever:
#   - the event is not pull_request (pushes to main, schedule, workflow_dispatch)
#   - the pull request targets main
#   - any changed file (including deleted files and both sides of a rename)
#     is outside port/** (except the three port/reference/windows-window files
#     read by pkg/runtime/windows), documentation (*.md, docs/**, LICENSE*),
#     .github/workflows/mobile*.yml, standalone .github/workflows/*-compare.yml
#     workflows not referenced by ci.yml or bundles.yml, mobile/** (when not
#     imported), and internal/port/** packages not imported by ./pkg/... or ./cmd/...,
#     neither in the default build nor in that of the mobile commands
#     (-tags gouri_mobile)
#   - determining the changed files or imported packages fails
#
# Outputs (key=value lines on stdout, and appended to $GITHUB_OUTPUT if set):
#   run_full=true|false
#   reason=<one-line explanation>
#   changed_count=<integer>
#
# With --macos it decides instead what a port request (base other than main) needs from
# the few macOS runners. It needs BASE_SHA and HEAD_SHA and writes:
#   mac=full  the public runtime or the CI itself changed: Go on the Intel runner, Gate 2 and
#             both Gate 4 jobs
#   mac=go    Darwin code, code below the runtime, translated code that macOS builds,
#             or code whose tests run only in the macOS job: Go on the arm64 runner
#   mac=none  no macOS job
#   why=<the first path that decided, or why there is none>

# With --gate4-arm64 it decides whether a pull request into main needs Gate 4 on
# the macOS arm64 runner (macos-latest). It uses --files-file or BASE_SHA/HEAD_SHA:
#   gate4_arm64=true|false
#   why=<first matching path or explanation>

EVENT_NAME="${EVENT_NAME:-${GITHUB_EVENT_NAME:-}}"
BASE_REF="${BASE_REF:-${GITHUB_BASE_REF:-}}"
BASE_SHA="${BASE_SHA:-}"
HEAD_SHA="${HEAD_SHA:-}"
MACOS_SCOPE=""
GATE4_ARM64_SCOPE=""
FILES_FILE=""
IMPORTS_FILE=""

while [ "$#" -gt 0 ]; do
  case "$1" in
    --macos)
      MACOS_SCOPE=1
      shift
      ;;
    --gate4-arm64)
      GATE4_ARM64_SCOPE=1
      shift
      ;;
    --files-file)
      FILES_FILE="${2:-}"
      shift 2
      ;;
    --imports-file)
      IMPORTS_FILE="${2:-}"
      shift 2
      ;;
    *)
      echo "ci_scope.sh: unknown argument: $1" >&2
      exit 2
      ;;
  esac
done

emit() {
  local run_full="$1"
  local reason="$2"
  local count="${3:-0}"
  {
    printf 'run_full=%s\n' "$run_full"
    printf 'reason=%s\n' "$reason"
    printf 'changed_count=%s\n' "$count"
  } | if [ -n "${GITHUB_OUTPUT:-}" ]; then
    tee -a "$GITHUB_OUTPUT"
  else
    cat
  fi
}

decide_macos() {
  if [ -z "$BASE_SHA" ] || [ -z "$HEAD_SHA" ]; then
    echo "ci_scope.sh: BASE_SHA and HEAD_SHA are required for --macos" >&2
    exit 1
  fi
  local ci backend port only darwin mac why
  TMP_DIR="$(mktemp -d)"
  trap 'rm -rf "$TMP_DIR"' EXIT
  changed() { git -c core.quotepath=off diff --name-only --no-renames "$BASE_SHA...$HEAD_SHA" -- "$@"; }
  local docs=(':!*.md' ':!*LICENSE*')
  # What macOS does not build, by the name of the file or of a directory.
  local others=(':!*_linux.go' ':!*_windows.go' ':!*_android.go'
    ':!*_linux_test.go' ':!*_windows_test.go' ':!*_android_test.go')
  local d
  for d in linux gtk webkitgtk windows webview2 win32 android; do
    others+=(":(exclude,glob)**/$d/**")
  done

  # The jobs themselves: only a run of all of them shows that they still work.
  ci="$(changed .github/workflows/ci.yml scripts/ci_scope.sh scripts/ci_scope_test.sh)"

  # The public runtime, the Objective-C bindings and the live tests.
  backend="$(changed pkg/runtime internal/port/sys/objc \
    'pkg/plugin/*darwin*' examples/smoke-app e2e/gate4 scripts/gate2.sh scripts/gate4.sh go.mod go.sum \
    ':!pkg/runtime/linux' ':!pkg/runtime/windows' ':!*_linux.go' ':!*_windows.go' \
    ':!*_linux_test.go' ':!*_windows_test.go' "${docs[@]}")"

  # Translated code and the adapter on it. Most of it says nothing about macOS in its name or
  # in a build tag, and it still runs there.
  port="$(changed internal/port ':(glob)internal/desktop*/**' "${others[@]}" "${docs[@]}")"

  # Tested by the macOS job only (Linux and Windows skip these or run a part of them),
  # and the packages below the runtime.
  only="$(changed pkg/core pkg/ipc pkg/protocol cmd/gouri pkg/migrate pkg/minisign tools/portledger ':(glob)mobile/*.go' \
    skills .claude/skills scripts/lint_skill_pr.sh scripts/gate1.sh ':!*_android.go' \
    ':!*_linux.go' ':!*_windows.go' ':!pkg/*.md' ':!cmd/*.md')"

  # Darwin code: by path, or by a build tag that names darwin or ios without "!".
  changed internal pkg cmd "${docs[@]}" > "$TMP_DIR/changed"
  tagged() {
    { git grep -E '^//go:build ' "$1" -- internal pkg cmd || [ $? -eq 1 ]; } |
      sed -E 's/![[:space:]]*(darwin|ios)//g; s/^[^:]*://' |
      awk -F: '{f=$1; sub(/^[^:]*:/, ""); if ($0 ~ /(^|[^a-z0-9_])(darwin|ios)([^a-z0-9_]|$)/) print f}'
  }
  { tagged "$BASE_SHA"; tagged "$HEAD_SHA"; } | sort -u > "$TMP_DIR/tagged"
  darwin="$(awk 'NR == FNR {tag[$0]; next}
    ($0 in tag) || /(^|[\/_.-])(darwin|macos|ios|apple|wkwebview|objc|swiftrs|xcode)([\/_.-]|$)/' \
    "$TMP_DIR/tagged" "$TMP_DIR/changed")"

  if [ -n "$ci" ]; then mac=full why="$ci"
  elif [ -n "$backend" ]; then mac=full why="$backend"
  elif [ -n "$darwin" ]; then mac=go why="$darwin"
  elif [ -n "$port" ]; then mac=go why="$port"
  elif [ -n "$only" ]; then mac=go why="$only"
  else mac=none why="no file that macOS builds or tests differently"; fi
  printf 'mac=%s\nwhy=%s\n' "$mac" "${why%%$'\n'*}" | tee -a "${GITHUB_OUTPUT:-/dev/null}"
}

decide_gate4_arm64() {
  TMP_DIR="$(mktemp -d)"
  trap 'rm -rf "$TMP_DIR"' EXIT
  if [ -n "$FILES_FILE" ]; then
    if [ ! -f "$FILES_FILE" ]; then
      echo "ci_scope.sh: files file not found: $FILES_FILE" >&2
      exit 1
    fi
    cp "$FILES_FILE" "$TMP_DIR/changed.txt"
  else
    if [ -z "$BASE_SHA" ] || [ -z "$HEAD_SHA" ]; then
      echo "ci_scope.sh: BASE_SHA and HEAD_SHA are required for --gate4-arm64" >&2
      exit 1
    fi
    if ! git -c core.quotepath=off diff --name-only --no-renames "$BASE_SHA...$HEAD_SHA" > "$TMP_DIR/changed.txt"; then
      echo "ci_scope.sh: git diff failed for ${BASE_SHA}...${HEAD_SHA}" >&2
      exit 1
    fi
  fi

  local hit=""
  local p
  while IFS= read -r p; do
    [ -z "$p" ] && continue
    case "$p" in
      *.md|*.MD|*LICENSE*)
        continue
        ;;
    esac
    case "$p" in
      e2e/gate4/*|\
      pkg/runtime/darwin/*|\
      internal/port/sys/objc/*|\
      internal/port/wry/wkwebview/*|\
      internal/port/tao/platform_impl/macos/*|\
      internal/port/tao/platform/macos*|\
      internal/port/muda/platform_impl/macos/*|\
      internal/port/trayicon/platform_impl/macos/*|\
      internal/port/tauriruntimewry/*_macos*|\
      internal/port/windowvibrancy/macos*|\
      internal/port/tauri/vibrancy/*macos*|\
      internal/port/rfd/macos*|\
      internal/port/autolaunch/macos*|\
      pkg/protocol/darwin_*|\
      internal/*_darwin.go|internal/*_darwin_arm64.go|internal/*_darwin_test.go|internal/*_darwin_arm64_test.go|\
      pkg/*_darwin.go|pkg/*_darwin_arm64.go|pkg/*_darwin_test.go|pkg/*_darwin_arm64_test.go)
        hit="$p"
        break
        ;;
    esac
  done < "$TMP_DIR/changed.txt"

  local flag="false"
  local why="no e2e/gate4, macOS port, or macOS runtime file changed"
  if [ -n "$hit" ]; then
    flag="true"
    why="$hit"
  fi
  printf 'gate4_arm64=%s\nwhy=%s\n' "$flag" "$why" | tee -a "${GITHUB_OUTPUT:-/dev/null}"
}

if [ -n "$MACOS_SCOPE" ]; then
  decide_macos
  exit 0
fi

if [ -n "$GATE4_ARM64_SCOPE" ]; then
  decide_gate4_arm64
  exit 0
fi

# Rule 1: non-PR events always run full CI.
if [ "$EVENT_NAME" != "pull_request" ]; then
  emit "true" "Event is ${EVENT_NAME:-unknown}; running full CI." 0
  exit 0
fi

# Rule 2: PRs targeting main always run full CI.
if [ "$BASE_REF" = "main" ]; then
  emit "true" "Pull request targets main; running full CI." 0
  exit 0
fi

# Collect changed paths (NUL-separated in TMP_PATHS). For renames/copies, both
# the old path and the new path are included.
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
TMP_PATHS="${TMP_DIR}/paths.nul"
: > "$TMP_PATHS"

if [ -n "$FILES_FILE" ]; then
  if [ ! -f "$FILES_FILE" ]; then
    echo "ci_scope.sh: files file not found: $FILES_FILE" >&2
    exit 1
  fi
  # Accept newline-delimited paths in --files-file.
  tr '\n' '\0' < "$FILES_FILE" > "$TMP_PATHS"
else
  if [ -z "$BASE_SHA" ] || [ -z "$HEAD_SHA" ]; then
    echo "ci_scope.sh: BASE_SHA and HEAD_SHA are required for pull_request scope checks" >&2
    exit 1
  fi
  if ! git diff --name-status -M -z "${BASE_SHA}...${HEAD_SHA}" > "${TMP_DIR}/status.nul"; then
    echo "ci_scope.sh: git diff failed for ${BASE_SHA}...${HEAD_SHA}" >&2
    exit 1
  fi
  python3 - "${TMP_DIR}/status.nul" "$TMP_PATHS" <<'PY'
import sys

raw = open(sys.argv[1], "rb").read()
out = open(sys.argv[2], "wb")
parts = raw.split(b"\0")
i = 0
while i < len(parts):
    status = parts[i]
    i += 1
    if not status:
        continue
    code = status[:1]
    if code in (b"R", b"C"):
        if i + 1 >= len(parts):
            sys.exit("malformed rename/copy record in git diff --name-status -z")
        out.write(parts[i] + b"\0")
        out.write(parts[i + 1] + b"\0")
        i += 2
    else:
        if i >= len(parts):
            sys.exit("malformed status record in git diff --name-status -z")
        out.write(parts[i] + b"\0")
        i += 1
out.close()
PY
fi

# Gather internal/port packages transitively imported by ./pkg/... or ./cmd/...
# across all desktop OSes (darwin, linux, windows) and architectures (amd64, arm64). The
# tag of the mobile commands counts too.
TMP_IMPORTS="${TMP_DIR}/imports.txt"
if [ -n "$IMPORTS_FILE" ]; then
  if [ ! -f "$IMPORTS_FILE" ]; then
    echo "ci_scope.sh: imports file not found: $IMPORTS_FILE" >&2
    exit 1
  fi
  sort -u "$IMPORTS_FILE" > "$TMP_IMPORTS"
else
  MODULE="$(CGO_ENABLED=0 go list -m)"
  if [ -z "$MODULE" ]; then
    echo "ci_scope.sh: failed to determine Go module path" >&2
    exit 1
  fi
  : > "${TMP_DIR}/raw_imports.txt"
  for spec in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
    os="${spec%/*}"
    arch="${spec#*/}"
    for tags in "" gouri_mobile; do
      CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
        go list -tags "$tags" -deps -test -f '{{.ImportPath}}' ./pkg/... ./cmd/... >> "${TMP_DIR}/raw_imports.txt"
    done
  done
  # Strip test-variant suffix (" [pkg.test]") and module prefix so entries match
  # repo-relative directories (e.g. internal/port/tao, mobile/bridge).
  awk -v pfx="${MODULE}/" '
    {
      sub(/ \[.*/, "", $0)
      if ($0 == pfx "internal/port" || index($0, pfx "internal/port/") == 1 ||
          $0 == pfx "mobile" || index($0, pfx "mobile/") == 1) {
        print substr($0, length(pfx) + 1)
      }
    }
  ' "${TMP_DIR}/raw_imports.txt" | sort -u > "$TMP_IMPORTS"
fi

is_imported_dir_or_parent() {
  local path="$1"
  local stop="$2"
  local check_dir="${path%/*}"
  while :; do
    if grep -Fxq "$check_dir" "$TMP_IMPORTS"; then
      MATCHED_IMPORT_DIR="$check_dir"
      return 0
    fi
    if [ "$check_dir" = "$stop" ]; then
      return 1
    fi
    case "$check_dir" in
      */*) check_dir="${check_dir%/*}" ;;
      *) return 1 ;;
    esac
  done
}

is_doc_file() {
  local p="$1"
  local base="${p##*/}"
  case "$p" in
    docs/*|*.md|*.MD)
      return 0
      ;;
  esac
  case "$base" in
    LICENSE|LICENSE.*|LICENSE-*|NOTICE|NOTICE.*|COPYING|COPYING.*)
      return 0
      ;;
  esac
  return 1
}

is_standalone_compare_workflow() {
  local p="$1"
  local rest=""
  case "$p" in
    .github/workflows/*-compare.yml)
      rest="${p#.github/workflows/}"
      ;;
    *)
      return 1
      ;;
  esac
  # Must be a direct child of .github/workflows/ (no subdirectories).
  case "$rest" in
    */*) return 1 ;;
  esac
  # Never treat ci.yml, bundles.yml, or any workflow referenced by them as standalone.
  if [ "$rest" = "ci.yml" ] || [ "$rest" = "bundles.yml" ]; then
    return 1
  fi
  for caller in .github/workflows/ci.yml .github/workflows/bundles.yml; do
    if [ -f "$caller" ] && grep -Fq "$rest" "$caller"; then
      return 1
    fi
  done
  return 0
}

# Classify every changed path.
COUNT=0
TRIGGER=""
while IFS= read -r -d '' path; do
  [ -z "$path" ] && continue
  COUNT=$((COUNT + 1))

  case "$path" in
    # Exact port/reference files read or executed by tests in pkg/ or cmd/:
    port/reference/windows-window/scenarios.txt)
      TRIGGER="${path} (read by pkg/runtime/windows/tauri_reference_test.go and tauri_reference_e2e_windows_test.go)"
      break
      ;;
    port/reference/windows-window/tauri.txt)
      TRIGGER="${path} (read by pkg/runtime/windows/tauri_reference_test.go and tauri_reference_e2e_windows_test.go)"
      break
      ;;
    port/reference/windows-window/taskbar.ps1)
      TRIGGER="${path} (executed by pkg/runtime/windows/tauri_reference_e2e_windows_test.go)"
      break
      ;;
    port/reference/*)
      # Other files under port/reference/** (README, probe sources, standalone
      # keyboard/command harnesses) are not read by pkg/ or cmd/.
      continue
      ;;
    port/*|.github/workflows/mobile*.yml)
      continue
      ;;
    .github/workflows/*-compare.yml)
      if is_standalone_compare_workflow "$path"; then
        continue
      fi
      TRIGGER="${path} (nested or referenced by ci.yml or bundles.yml)"
      break
      ;;
    internal/port/*)
      if is_doc_file "$path"; then
        continue
      fi
      MATCHED_IMPORT_DIR=""
      if is_imported_dir_or_parent "$path" "internal/port"; then
        TRIGGER="${path} (under imported internal/port package ${MATCHED_IMPORT_DIR})"
        break
      fi
      continue
      ;;
    mobile/*)
      if is_doc_file "$path"; then
        continue
      fi
      MATCHED_IMPORT_DIR=""
      if is_imported_dir_or_parent "$path" "mobile"; then
        TRIGGER="${path} (under imported mobile package ${MATCHED_IMPORT_DIR})"
        break
      fi
      continue
      ;;
  esac

  if is_doc_file "$path"; then
    continue
  fi

  TRIGGER="$path"
  break
done < "$TMP_PATHS"

if [ "$COUNT" -eq 0 ]; then
  emit "true" "No changed files detected; running full CI." 0
  exit 0
fi

if [ -n "$TRIGGER" ]; then
  emit "true" "Full CI required because change touches ${TRIGGER}." "$COUNT"
else
  emit "false" "Only unimported internal/port/**, port/** (except port/reference files read by pkg/runtime/windows), mobile/**, mobile or standalone *-compare.yml workflows, or documentation changed (${COUNT} path(s)); skipping installers, updater comparison, and Gate 4." "$COUNT"
fi
