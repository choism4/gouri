#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

SCRIPT="${REPO_ROOT}/scripts/ci_scope.sh"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

IMPORTS="${TMP_DIR}/imports.txt"
cat > "$IMPORTS" <<'EOF'
internal/port/dpi
internal/port/sys/webview2
internal/port/sys/win32
internal/port/tao
internal/port/tao/platform_impl/windows
EOF

run_case() {
  local label="$1"
  local event="$2"
  local base_ref="$3"
  local files_content="$4"
  local want_full="$5"
  local want_substr="${6:-}"

  local files="${TMP_DIR}/${label}.files"
  printf '%s' "$files_content" > "$files"

  local out
  out="$(EVENT_NAME="$event" BASE_REF="$base_ref" bash "$SCRIPT" --files-file "$files" --imports-file "$IMPORTS")"
  local got_full
  got_full="$(printf '%s\n' "$out" | awk -F= '/^run_full=/{print $2}')"
  local got_reason
  got_reason="$(printf '%s\n' "$out" | awk -F= '/^reason=/{print substr($0, 8)}')"

  if [ "$got_full" != "$want_full" ]; then
    echo "FAIL [${label}]: run_full=${got_full}, want ${want_full} (reason: ${got_reason})" >&2
    exit 1
  fi
  if [ -n "$want_substr" ] && ! printf '%s' "$got_reason" | grep -qF "$want_substr"; then
    echo "FAIL [${label}]: reason '${got_reason}' missing '${want_substr}'" >&2
    exit 1
  fi
  echo "PASS [${label}]: run_full=${got_full} | ${got_reason}"
}

echo "==> [1/3] Synthetic rule cases..."
run_case "push_main"          "push"         "main"                $'port/SUMMARY.md\n'                                 "true"  "Event is push"
run_case "schedule"           "schedule"     ""                    $'README.md\n'                                       "true"  "Event is schedule"
run_case "pr_to_main"         "pull_request" "main"                $'port/SUMMARY.md\n'                                 "true"  "targets main"
run_case "port_ledger_only"   "pull_request" "choism4/port-ledger" $'port/SUMMARY.md\nport/ledger/tao/src/window.tsv\n' "false" "skipping"
run_case "docs_only"          "pull_request" "choism4/port-ledger" $'README.md\ndocs/guide.md\nLICENSE\n'               "false" "skipping"
run_case "unimported_port"    "pull_request" "choism4/port-ledger" $'internal/port/wry/lib.go\ninternal/port/http/uri.go\n' "false" "skipping"
run_case "imported_port_pkg"  "pull_request" "choism4/port-ledger" $'internal/port/sys/win32/layout.go\n'               "true"  "imported internal/port package internal/port/sys/win32"
run_case "imported_port_doc"  "pull_request" "choism4/port-ledger" $'internal/port/tao/README.md\ninternal/port/tao/LICENSE\n' "false" "skipping"
run_case "mixed_unimp_pkg"    "pull_request" "choism4/port-ledger" $'port/SUMMARY.md\ninternal/port/wry/lib.go\npkg/core/config.go\n' "true" "pkg/core/config.go"
run_case "cmd_change"         "pull_request" "choism4/port-ledger" $'cmd/gouri/main.go\n'                               "true"  "cmd/gouri/main.go"
run_case "gomod_change"       "pull_request" "choism4/port-ledger" $'go.mod\n'                                          "true"  "go.mod"
run_case "script_change"      "pull_request" "choism4/port-ledger" $'scripts/ci_scope.sh\n'                             "true"  "scripts/ci_scope.sh"
run_case "workflow_change"    "pull_request" "choism4/port-ledger" $'.github/workflows/ci.yml\n'                        "true"  ".github/workflows/ci.yml"
run_case "empty_diff_safe"    "pull_request" "choism4/port-ledger" $''                                                  "true"  "No changed files"

echo "==> [2/3] Real git repo cases (deleted file, renamed out of pkg/, renamed within unimported port/)..."
GREPO="${TMP_DIR}/repo"
mkdir -p "$GREPO/pkg/foo" "$GREPO/internal/port/wry" "$GREPO/internal/port/sys/win32" "$GREPO/docs"
git -C "$GREPO" init -q
git -C "$GREPO" config user.email "test@example.com"
git -C "$GREPO" config user.name "Test"
echo "package foo" > "$GREPO/pkg/foo/a.go"
echo "package wry" > "$GREPO/internal/port/wry/a.go"
echo "package win32" > "$GREPO/internal/port/sys/win32/a.go"
echo "# doc" > "$GREPO/docs/old.md"
git -C "$GREPO" add .
git -C "$GREPO" commit -q -m "base"
BASE="$(git -C "$GREPO" rev-parse HEAD)"

# Case A: deleted file in imported internal/port/sys/win32
git -C "$GREPO" rm -q internal/port/sys/win32/a.go
git -C "$GREPO" commit -q -m "delete imported win32 file"
HEAD_DEL="$(git -C "$GREPO" rev-parse HEAD)"
out="$(cd "$GREPO" && EVENT_NAME=pull_request BASE_REF=choism4/port-ledger BASE_SHA="$BASE" HEAD_SHA="$HEAD_DEL" bash "$SCRIPT" --imports-file "$IMPORTS")"
printf '%s\n' "$out" | grep -q '^run_full=true$' || { echo "FAIL [git_delete_imported]: $out" >&2; exit 1; }
echo "PASS [git_delete_imported]: $(printf '%s\n' "$out" | grep '^reason=')"

# Case B: rename from pkg/foo/a.go to docs/moved.md -> must check BOTH old and new paths -> full CI
git -C "$GREPO" checkout -q -b rename-from-pkg "$BASE"
git -C "$GREPO" mv pkg/foo/a.go docs/moved.md
git -C "$GREPO" commit -q -m "rename out of pkg"
HEAD_REN_PKG="$(git -C "$GREPO" rev-parse HEAD)"
out="$(cd "$GREPO" && EVENT_NAME=pull_request BASE_REF=choism4/port-ledger BASE_SHA="$BASE" HEAD_SHA="$HEAD_REN_PKG" bash "$SCRIPT" --imports-file "$IMPORTS")"
printf '%s\n' "$out" | grep -q '^run_full=true$' || { echo "FAIL [git_rename_from_pkg]: $out" >&2; exit 1; }
echo "PASS [git_rename_from_pkg]: $(printf '%s\n' "$out" | grep '^reason=')"

# Case C: rename within unimported internal/port/wry -> fast CI
git -C "$GREPO" checkout -q -b rename-unimported "$BASE"
git -C "$GREPO" mv internal/port/wry/a.go internal/port/wry/b.go
git -C "$GREPO" commit -q -m "rename within unimported wry"
HEAD_REN_UNIMP="$(git -C "$GREPO" rev-parse HEAD)"
out="$(cd "$GREPO" && EVENT_NAME=pull_request BASE_REF=choism4/port-ledger BASE_SHA="$BASE" HEAD_SHA="$HEAD_REN_UNIMP" bash "$SCRIPT" --imports-file "$IMPORTS")"
printf '%s\n' "$out" | grep -q '^run_full=false$' || { echo "FAIL [git_rename_unimported]: $out" >&2; exit 1; }
echo "PASS [git_rename_unimported]: $(printf '%s\n' "$out" | grep '^reason=')"

# Case D: failure case (missing BASE_SHA) -> exits non-zero so CI fallback runs full suite
if EVENT_NAME=pull_request BASE_REF=choism4/port-ledger BASE_SHA="" HEAD_SHA="" bash "$SCRIPT" --imports-file "$IMPORTS" >/dev/null 2>&1; then
  echo "FAIL [missing_sha_exits_nonzero]: expected non-zero exit" >&2
  exit 1
fi
echo "PASS [missing_sha_exits_nonzero]: exited non-zero for CI fallback to full"

echo "==> [3/3] Live go list check on this repository..."
printf 'internal/port/wry/lib.go\n' > "${TMP_DIR}/live_wry.files"
out_wry="$(EVENT_NAME=pull_request BASE_REF=choism4/port-ledger bash "$SCRIPT" --files-file "${TMP_DIR}/live_wry.files")"
printf '%s\n' "$out_wry" | grep -q '^run_full=false$' || { echo "FAIL [live_golist_wry]: $out_wry" >&2; exit 1; }
echo "PASS [live_golist_wry]: $(printf '%s\n' "$out_wry" | grep '^reason=')"

printf 'internal/port/sys/win32/layout.go\n' > "${TMP_DIR}/live_win32.files"
out_win32="$(EVENT_NAME=pull_request BASE_REF=choism4/port-ledger bash "$SCRIPT" --files-file "${TMP_DIR}/live_win32.files")"
printf '%s\n' "$out_win32" | grep -q '^run_full=true$' || { echo "FAIL [live_golist_win32]: $out_win32" >&2; exit 1; }
echo "PASS [live_golist_win32]: $(printf '%s\n' "$out_win32" | grep '^reason=')"

echo "PASS: ci_scope_test.sh verified all rules, git edge cases, failure fallback, and live go list."
