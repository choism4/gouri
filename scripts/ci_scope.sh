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
#     is outside port/** (except port/reference/**), documentation (*.md, docs/**, LICENSE*),
#     .github/workflows/mobile*.yml, mobile/** (when not imported), and
#     internal/port/** packages not imported by ./pkg/... or ./cmd/...
#   - determining the changed files or imported packages fails
#
# Outputs (key=value lines on stdout, and appended to $GITHUB_OUTPUT if set):
#   run_full=true|false
#   reason=<one-line explanation>
#   changed_count=<integer>

EVENT_NAME="${EVENT_NAME:-${GITHUB_EVENT_NAME:-}}"
BASE_REF="${BASE_REF:-${GITHUB_BASE_REF:-}}"
BASE_SHA="${BASE_SHA:-}"
HEAD_SHA="${HEAD_SHA:-}"
FILES_FILE=""
IMPORTS_FILE=""

while [ "$#" -gt 0 ]; do
  case "$1" in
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
# across all desktop OSes (darwin, linux, windows) and architectures (amd64, arm64).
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
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
      go list -deps -test -f '{{.ImportPath}}' ./pkg/... ./cmd/... >> "${TMP_DIR}/raw_imports.txt"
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

# Classify every changed path.
COUNT=0
TRIGGER=""
while IFS= read -r -d '' path; do
  [ -z "$path" ] && continue
  COUNT=$((COUNT + 1))

  case "$path" in
    port/reference/*)
      TRIGGER="${path} (test fixture read by pkg/runtime/windows)"
      break
      ;;
    port/*|.github/workflows/mobile*.yml)
      continue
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
  emit "false" "Only unimported internal/port/**, port/** (except port/reference/**), mobile/**, mobile workflows, or documentation changed (${COUNT} path(s)); skipping installers, updater comparison, and Gate 4." "$COUNT"
fi
