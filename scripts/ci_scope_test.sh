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

echo "==> [1/4] Synthetic rule cases..."
run_case "push_main"          "push"         "main"                $'port/README.md\n'                                  "true"  "Event is push"
run_case "schedule"           "schedule"     ""                    $'README.md\n'                                       "true"  "Event is schedule"
run_case "pr_to_main"         "pull_request" "main"                $'port/README.md\n'                                  "true"  "targets main"
run_case "port_ledger_only"    "pull_request" "choism4/port-ledger" $'port/README.md\nport/ledger/tao/src/window.tsv\n'  "false" "skipping"
run_case "port_ref_scenarios"  "pull_request" "choism4/port-ledger" $'port/reference/windows-window/scenarios.txt\n'      "true"  "tauri_reference_test.go"
run_case "port_ref_tauri_txt"  "pull_request" "choism4/port-ledger" $'port/reference/windows-window/tauri.txt\n'          "true"  "tauri_reference_test.go"
run_case "port_ref_taskbar"    "pull_request" "choism4/port-ledger" $'port/reference/windows-window/taskbar.ps1\n'        "true"  "tauri_reference_e2e_windows_test.go"
run_case "port_ref_readme"     "pull_request" "choism4/port-ledger" $'port/reference/windows-window/README.md\n'          "false" "skipping"
run_case "port_ref_probe"      "pull_request" "choism4/port-ledger" $'port/reference/windows-keyboard/probe/src/main.rs\n' "false" "skipping"
run_case "port_ref_mixed"      "pull_request" "choism4/port-ledger" $'port/reference/windows-window/README.md\nport/reference/windows-window/tauri.txt\n' "true" "tauri.txt"
run_case "compare_wf_muda"     "pull_request" "choism4/port-ledger" $'.github/workflows/muda-windows-compare.yml\n'       "false" "skipping"
run_case "compare_wf_macos"    "pull_request" "choism4/port-ledger" $'.github/workflows/macos-keyboard-compare.yml\n'     "false" "skipping"
run_case "compare_wf_nested"   "pull_request" "choism4/port-ledger" $'.github/workflows/sub/foo-compare.yml\n'            "true"  "sub/foo-compare.yml"
run_case "compare_wf_mixed"    "pull_request" "choism4/port-ledger" $'.github/workflows/macos-keyboard-compare.yml\npkg/core/config.go\n' "true" "pkg/core/config.go"
run_case "unknown_workflow"    "pull_request" "choism4/port-ledger" $'.github/workflows/release.yml\n'                    "true"  "release.yml"
run_case "bundles_workflow"    "pull_request" "choism4/port-ledger" $'.github/workflows/bundles.yml\n'                    "true"  "bundles.yml"
run_case "docs_only"          "pull_request" "choism4/port-ledger" $'README.md\ndocs/guide.md\nLICENSE\n'               "false" "skipping"
run_case "unimported_port"    "pull_request" "choism4/port-ledger" $'internal/port/wry/lib.go\ninternal/port/http/uri.go\n' "false" "skipping"
run_case "imported_port_pkg"   "pull_request" "choism4/port-ledger" $'internal/port/sys/win32/layout.go\n'                  "true"  "under imported internal/port package internal/port/sys/win32"
run_case "imported_port_sub"   "pull_request" "choism4/port-ledger" $'internal/port/tao/templates/window.tmpl\n'            "true"  "under imported internal/port package internal/port/tao"
run_case "imported_port_tdata" "pull_request" "choism4/port-ledger" $'internal/port/tao/testdata/keyboard_fixture.json\n' "true"  "under imported internal/port package internal/port/tao"
run_case "imported_port_doc"   "pull_request" "choism4/port-ledger" $'internal/port/tao/README.md\ninternal/port/tao/LICENSE\n' "false" "skipping"
run_case "unimported_port_sub" "pull_request" "choism4/port-ledger" $'internal/port/wry/testdata/a.json\n'                "false" "skipping"
run_case "mobile_unimported"   "pull_request" "choism4/port-ledger" $'mobile/android/MainActivity.kt\n'                     "false" "skipping"
run_case "mobile_workflow"     "pull_request" "choism4/port-ledger" $'.github/workflows/mobile.yml\n.github/workflows/mobile-ios.yml\n' "false" "skipping"
run_case "mixed_unimp_pkg"     "pull_request" "choism4/port-ledger" $'port/README.md\ninternal/port/wry/lib.go\npkg/core/config.go\n' "true" "pkg/core/config.go"
run_case "cmd_change"         "pull_request" "choism4/port-ledger" $'cmd/gouri/main.go\n'                               "true"  "cmd/gouri/main.go"
run_case "gomod_change"       "pull_request" "choism4/port-ledger" $'go.mod\n'                                          "true"  "go.mod"
run_case "script_change"      "pull_request" "choism4/port-ledger" $'scripts/ci_scope.sh\n'                             "true"  "scripts/ci_scope.sh"
run_case "workflow_change"    "pull_request" "choism4/port-ledger" $'.github/workflows/ci.yml\n'                        "true"  ".github/workflows/ci.yml"
run_case "empty_diff_safe"    "pull_request" "choism4/port-ledger" $''                                                  "true"  "No changed files"

echo "==> [2/4] Real git repo cases (deleted file, renamed out of pkg/, renamed within unimported port/)..."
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

# Case C2: rename from port/reference/windows-window/scenarios.txt to README.md -> full CI
git -C "$GREPO" checkout -q -b rename-ref-file "$BASE"
mkdir -p "$GREPO/port/reference/windows-window"
echo "s" > "$GREPO/port/reference/windows-window/scenarios.txt"
git -C "$GREPO" add port/reference/windows-window/scenarios.txt
git -C "$GREPO" commit -q -m "add scenarios"
BASE_REF_SC="$(git -C "$GREPO" rev-parse HEAD)"
git -C "$GREPO" mv port/reference/windows-window/scenarios.txt port/reference/windows-window/README.md
git -C "$GREPO" commit -q -m "rename scenarios"
HEAD_REN_SC="$(git -C "$GREPO" rev-parse HEAD)"
out="$(cd "$GREPO" && EVENT_NAME=pull_request BASE_REF=choism4/port-ledger BASE_SHA="$BASE_REF_SC" HEAD_SHA="$HEAD_REN_SC" bash "$SCRIPT" --imports-file "$IMPORTS")"
printf '%s\n' "$out" | grep -q '^run_full=true$' || { echo "FAIL [git_rename_ref_scenarios]: $out" >&2; exit 1; }
echo "PASS [git_rename_ref_scenarios]: $(printf '%s\n' "$out" | grep '^reason=')"

# Case C3: deleted standalone compare workflow -> fast CI
git -C "$GREPO" checkout -q -b delete-compare-wf "$BASE"
mkdir -p "$GREPO/.github/workflows"
echo "name: C" > "$GREPO/.github/workflows/foo-compare.yml"
git -C "$GREPO" add .github/workflows/foo-compare.yml
git -C "$GREPO" commit -q -m "add compare wf"
BASE_DEL_WF="$(git -C "$GREPO" rev-parse HEAD)"
git -C "$GREPO" rm -q .github/workflows/foo-compare.yml
git -C "$GREPO" commit -q -m "delete compare wf"
HEAD_DEL_WF="$(git -C "$GREPO" rev-parse HEAD)"
out="$(cd "$GREPO" && EVENT_NAME=pull_request BASE_REF=choism4/port-ledger BASE_SHA="$BASE_DEL_WF" HEAD_SHA="$HEAD_DEL_WF" bash "$SCRIPT" --imports-file "$IMPORTS")"
printf '%s\n' "$out" | grep -q '^run_full=false$' || { echo "FAIL [git_delete_compare_wf]: $out" >&2; exit 1; }
echo "PASS [git_delete_compare_wf]: $(printf '%s\n' "$out" | grep '^reason=')"

# Case C4: compare workflow referenced by ci.yml -> full CI
git -C "$GREPO" checkout -q -b ref-compare-wf "$BASE"
mkdir -p "$GREPO/.github/workflows"
echo "uses: ./.github/workflows/used-compare.yml" > "$GREPO/.github/workflows/ci.yml"
echo "name: Used" > "$GREPO/.github/workflows/used-compare.yml"
git -C "$GREPO" add .github/workflows/ci.yml .github/workflows/used-compare.yml
git -C "$GREPO" commit -q -m "add referenced compare wf"
BASE_USED_WF="$(git -C "$GREPO" rev-parse HEAD)"
echo "# tweak" >> "$GREPO/.github/workflows/used-compare.yml"
git -C "$GREPO" commit -q -am "edit referenced compare wf"
HEAD_USED_WF="$(git -C "$GREPO" rev-parse HEAD)"
out="$(cd "$GREPO" && EVENT_NAME=pull_request BASE_REF=choism4/port-ledger BASE_SHA="$BASE_USED_WF" HEAD_SHA="$HEAD_USED_WF" bash "$SCRIPT" --imports-file "$IMPORTS")"
printf '%s\n' "$out" | grep -q '^run_full=true$' || { echo "FAIL [git_referenced_compare_wf]: $out" >&2; exit 1; }
echo "PASS [git_referenced_compare_wf]: $(printf '%s\n' "$out" | grep '^reason=')"

# Case C5: rename ci.yml to a *-compare.yml name -> full CI
git -C "$GREPO" checkout -q -b rename-ci-to-compare "$BASE"
mkdir -p "$GREPO/.github/workflows"
echo "name: CI" > "$GREPO/.github/workflows/ci.yml"
git -C "$GREPO" add .github/workflows/ci.yml
git -C "$GREPO" commit -q -m "add ci.yml"
BASE_REN_CI="$(git -C "$GREPO" rev-parse HEAD)"
git -C "$GREPO" mv .github/workflows/ci.yml .github/workflows/x-compare.yml
git -C "$GREPO" commit -q -m "rename ci.yml"
HEAD_REN_CI="$(git -C "$GREPO" rev-parse HEAD)"
out="$(cd "$GREPO" && EVENT_NAME=pull_request BASE_REF=choism4/port-ledger BASE_SHA="$BASE_REN_CI" HEAD_SHA="$HEAD_REN_CI" bash "$SCRIPT" --imports-file "$IMPORTS")"
printf '%s\n' "$out" | grep -q '^run_full=true$' || { echo "FAIL [git_rename_ci_to_compare]: $out" >&2; exit 1; }
echo "PASS [git_rename_ci_to_compare]: $(printf '%s\n' "$out" | grep '^reason=')"

# Case D: failure case (missing BASE_SHA) -> exits non-zero so CI fallback runs full suite
if EVENT_NAME=pull_request BASE_REF=choism4/port-ledger BASE_SHA="" HEAD_SHA="" bash "$SCRIPT" --imports-file "$IMPORTS" >/dev/null 2>&1; then
  echo "FAIL [missing_sha_exits_nonzero]: expected non-zero exit" >&2
  exit 1
fi
echo "PASS [missing_sha_exits_nonzero]: exited non-zero for CI fallback to full"

# Case E: mobile imported package (with nested non-package file) -> full CI
IMPORTS_MOB="${TMP_DIR}/imports_mob.txt"
cat "$IMPORTS" > "$IMPORTS_MOB"
echo "mobile/bridge" >> "$IMPORTS_MOB"
printf 'mobile/bridge/templates/view.xml\n' > "${TMP_DIR}/mob_imp.files"
out_mob="$(EVENT_NAME=pull_request BASE_REF=choism4/port-ledger bash "$SCRIPT" --files-file "${TMP_DIR}/mob_imp.files" --imports-file "$IMPORTS_MOB")"
printf '%s\n' "$out_mob" | grep -q '^run_full=true$' || { echo "FAIL [mobile_imported_sub]: $out_mob" >&2; exit 1; }
echo "PASS [mobile_imported_sub]: $(printf '%s\n' "$out_mob" | grep '^reason=')"

# Case F: transitive test-helper import detected via go list -deps -test
TMEM="${TMP_DIR}/modtest"
mkdir -p "$TMEM/pkg/a" "$TMEM/internal/testhelper" "$TMEM/internal/port/deep" "$TMEM/mobile/mbridge/res"
cat > "$TMEM/go.mod" <<'EOF'
module example.com/scopetest

go 1.25.0
EOF
cat > "$TMEM/internal/port/deep/deep.go" <<'EOF'
package deep
func Val() int { return 1 }
EOF
cat > "$TMEM/internal/testhelper/helper.go" <<'EOF'
package testhelper
import "example.com/scopetest/internal/port/deep"
func Helper() int { return deep.Val() }
EOF
cat > "$TMEM/pkg/a/a.go" <<'EOF'
package a
EOF
cat > "$TMEM/pkg/a/a_test.go" <<'EOF'
package a
import (
	"testing"
	"example.com/scopetest/internal/testhelper"
)
func TestA(t *testing.T) { _ = testhelper.Helper() }
EOF
cat > "$TMEM/mobile/mbridge/mbridge.go" <<'EOF'
package mbridge
EOF
mkdir -p "$TMEM/cmd/app"
cat > "$TMEM/cmd/app/main.go" <<'EOF'
package main
import _ "example.com/scopetest/mobile/mbridge"
func main() {}
EOF
printf 'internal/port/deep/templates/item.tmpl\n' > "${TMP_DIR}/tdeep.files"
out_tdeep="$(cd "$TMEM" && EVENT_NAME=pull_request BASE_REF=choism4/port-ledger bash "$SCRIPT" --files-file "${TMP_DIR}/tdeep.files")"
printf '%s\n' "$out_tdeep" | grep -q '^run_full=true$' || { echo "FAIL [transitive_test_helper_dep]: $out_tdeep" >&2; exit 1; }
printf '%s\n' "$out_tdeep" | grep -qF 'internal/port/deep' || { echo "FAIL [transitive_test_helper_dep_reason]: $out_tdeep" >&2; exit 1; }
echo "PASS [transitive_test_helper_dep]: $(printf '%s\n' "$out_tdeep" | grep '^reason=')"

printf 'mobile/mbridge/res/config.json\n' > "${TMP_DIR}/tmob.files"
out_tmob="$(cd "$TMEM" && EVENT_NAME=pull_request BASE_REF=choism4/port-ledger bash "$SCRIPT" --files-file "${TMP_DIR}/tmob.files")"
printf '%s\n' "$out_tmob" | grep -q '^run_full=true$' || { echo "FAIL [live_mobile_imported_parent]: $out_tmob" >&2; exit 1; }
echo "PASS [live_mobile_imported_parent]: $(printf '%s\n' "$out_tmob" | grep '^reason=')"

echo "==> [3/4] Live go list check on this repository..."
# pkg/runtime imports them all.
for pkg in wry tauri tauriruntimewry tao; do
  printf 'internal/port/%s/lib.go\n' "$pkg" > "${TMP_DIR}/live_opt_in.files"
  out="$(EVENT_NAME=pull_request BASE_REF=choism4/port-ledger bash "$SCRIPT" --files-file "${TMP_DIR}/live_opt_in.files")"
  printf '%s\n' "$out" | grep -q '^run_full=true$' || { echo "FAIL [live_golist_${pkg}]: $out" >&2; exit 1; }
  echo "PASS [live_golist_${pkg}]: $(printf '%s\n' "$out" | grep '^reason=')"
done

# A package that nobody imports yet does not need the installers.
printf 'internal/port/nobody/lib.go\n' > "${TMP_DIR}/live_nobody.files"
out_nobody="$(EVENT_NAME=pull_request BASE_REF=choism4/port-ledger bash "$SCRIPT" --files-file "${TMP_DIR}/live_nobody.files")"
printf '%s\n' "$out_nobody" | grep -q '^run_full=false$' || { echo "FAIL [live_golist_nobody]: $out_nobody" >&2; exit 1; }
echo "PASS [live_golist_nobody]: $(printf '%s\n' "$out_nobody" | grep '^reason=')"

printf 'internal/port/sys/win32/layout.go\n' > "${TMP_DIR}/live_win32.files"
out_win32="$(EVENT_NAME=pull_request BASE_REF=choism4/port-ledger bash "$SCRIPT" --files-file "${TMP_DIR}/live_win32.files")"
printf '%s\n' "$out_win32" | grep -q '^run_full=true$' || { echo "FAIL [live_golist_win32]: $out_win32" >&2; exit 1; }
echo "PASS [live_golist_win32]: $(printf '%s\n' "$out_win32" | grep '^reason=')"

echo "==> [4/4] What needs a macOS runner..."
MREPO="${TMP_DIR}/macrepo"
mkdir -p "$MREPO/pkg/tagged"
git -C "$MREPO" init -q
git -C "$MREPO" config user.email "test@example.com"
git -C "$MREPO" config user.name "Test"
printf '//go:build darwin && !ios\n\npackage tagged\n' > "$MREPO/pkg/tagged/a.go"
printf '//go:build !darwin\n\npackage tagged\n' > "$MREPO/pkg/tagged/b.go"
git -C "$MREPO" add .
git -C "$MREPO" commit -q -m "base"
MBASE="$(git -C "$MREPO" rev-parse HEAD)"

# mac_case <want> <path...>: a request that changes these files.
mac_case() {
  local want="$1" out path code
  shift
  git -C "$MREPO" checkout -q --detach "$MBASE"
  for path in "$@"; do
    mkdir -p "$MREPO/$(dirname "$path")"
    echo "// changed" >> "$MREPO/$path"
  done
  git -C "$MREPO" add .
  git -C "$MREPO" commit -q -m "change"
  code=0
  out="$(cd "$MREPO" && GITHUB_OUTPUT= BASE_SHA="$MBASE" HEAD_SHA="$(git rev-parse HEAD)" bash "$SCRIPT" --macos)" || code=$?
  if [ "$code" != 0 ] || [ "$(printf '%s\n' "$out" | sed -n 's/^mac=//p')" != "$want" ]; then
    echo "FAIL [macos $*]: want ${want}, exit ${code}: ${out}" >&2
    exit 1
  fi
  echo "PASS [macos $*]: $(printf '%s' "$out" | tr '\n' ' ')"
}

# Translated code runs on macOS also where no name or build tag says so.
mac_case go internal/port/tauri/app.go
mac_case go internal/port/tauri/adapter_window_test.go
mac_case go internal/port/tauriruntimewry/lib_events.go
mac_case go internal/port/tauripluginshell/commands.go
mac_case go internal/port/tauripluginwindowstate/lib.go
mac_case go internal/port/tauripluginnotyetthere/lib.go
mac_case go internal/port/wry/lib.go
mac_case go internal/port/wry/wkwebview/mod.go
mac_case go internal/port/tao/window.go
mac_case go internal/port/muda/platform_impl/macos/mod.go
mac_case go internal/port/muda/testdata/expected.json
mac_case go internal/desktopadapter/bindings.go
mac_case go internal/desktopadapter/testdata/bindings/transport.mjs
mac_case go internal/desktopowner/services.go
mac_case go internal/desktopcontract/lifecycle_test.go
mac_case go port/README.md internal/port/tauri/app.go
# The other systems, and documents.
mac_case none internal/port/tao/platform_impl/windows/event_loop.go
mac_case none internal/port/tao/platform_impl/linux/x11/window.go
mac_case none internal/port/trayicon/platform_impl/gtk/mod.go
mac_case none internal/port/wry/webview2/mod.go internal/port/wry/webkitgtk/mod.go internal/port/wry/android/mod.go
mac_case none internal/port/sys/win32/layout.go
mac_case none internal/port/tauripluginshell/open_windows.go internal/port/tauripluginshell/open_linux_test.go
mac_case none internal/port/tauri/README.md internal/desktopadapter/README.md
mac_case none port/ledger/tao/src/window.tsv docs/guide.md
mac_case none pkg/tagged/b.go
# Everything else as before.
mac_case go pkg/tagged/a.go
mac_case go pkg/core/config.go
mac_case go cmd/gouri/main.go
mac_case full pkg/runtime/darwin/app.go
mac_case full internal/port/sys/objc/objc.go internal/port/tauri/app.go
mac_case full go.mod
mac_case full .github/workflows/ci.yml
mac_case full scripts/ci_scope.sh

# A deleted file counts, and a failure is one, so that the job takes "full".
git -C "$MREPO" checkout -q --detach "$MBASE"
git -C "$MREPO" rm -q pkg/tagged/a.go
git -C "$MREPO" commit -q -m "delete"
out="$(cd "$MREPO" && GITHUB_OUTPUT= BASE_SHA="$MBASE" HEAD_SHA="$(git rev-parse HEAD)" bash "$SCRIPT" --macos)"
printf '%s\n' "$out" | grep -q '^mac=go$' || { echo "FAIL [macos deleted]: $out" >&2; exit 1; }
echo "PASS [macos deleted]: $(printf '%s' "$out" | tr '\n' ' ')"
for head in "" 0000000000000000000000000000000000000001; do
  if (cd "$MREPO" && GITHUB_OUTPUT= BASE_SHA="$MBASE" HEAD_SHA="$head" bash "$SCRIPT" --macos) >/dev/null 2>&1; then
    echo "FAIL [macos head '${head}']: expected non-zero exit" >&2
    exit 1
  fi
  echo "PASS [macos head '${head}']: exited non-zero for CI fallback to full"
done

echo "==> [5/5] Gate 4 arm64 on pull requests into main..."
gate4_case() {
  local label="$1"
  local want="$2"
  local content="$3"
  local f="${TMP_DIR}/g4_${label}.files"
  printf '%s' "$content" > "$f"
  local out
  out="$(GITHUB_OUTPUT= bash "$SCRIPT" --gate4-arm64 --files-file "$f")"
  local got
  got="$(printf '%s\n' "$out" | sed -n 's/^gate4_arm64=//p')"
  if [ "$got" != "$want" ]; then
    echo "FAIL [gate4_arm64 ${label}]: got=${got}, want=${want}: ${out}" >&2
    exit 1
  fi
  echo "PASS [gate4_arm64 ${label}]: $(printf '%s' "$out" | tr '\n' ' ')"
}

# One path of each kind that must add macos-latest to gate4_os:
gate4_case "e2e_gate4"          "true"  $'e2e/gate4/app/main.go\n'
gate4_case "gate4_known_fail"   "true"  $'e2e/gate4/known_failures.txt\n'
gate4_case "sys_objc"           "true"  $'internal/port/sys/objc/objc.go\n'
gate4_case "wkwebview"          "true"  $'internal/port/wry/wkwebview/mod.go\n'
gate4_case "tao_macos_impl"     "true"  $'internal/port/tao/platform_impl/macos/window.go\n'
gate4_case "tao_platform_macos" "true"  $'internal/port/tao/platform/macos.go\n'
gate4_case "muda_macos"         "true"  $'internal/port/muda/platform_impl/macos/mod.go\n'
gate4_case "trayicon_macos"     "true"  $'internal/port/trayicon/platform_impl/macos/mod.go\n'
gate4_case "runtimewry_macos"   "true"  $'internal/port/tauriruntimewry/system_macos.go\n'
gate4_case "vibrancy_macos"     "true"  $'internal/port/windowvibrancy/macos_vibrancy.go\n'
gate4_case "tauri_vibrancy"     "true"  $'internal/port/tauri/vibrancy/macos.go\n'
gate4_case "rfd_macos"          "true"  $'internal/port/rfd/macos.go\n'
gate4_case "autolaunch_macos"   "true"  $'internal/port/autolaunch/macos.go\n'
gate4_case "runtime_darwin_dir" "true"  $'pkg/runtime/darwin/app_darwin.go\n'
gate4_case "runtime_darwin_go"  "true"  $'pkg/runtime/platform_darwin.go\n'
gate4_case "adapter_darwin"     "true"  $'internal/desktopadapter/native_darwin.go\n'
gate4_case "plugin_darwin"      "true"  $'pkg/plugin/dialog_darwin.go\n'
gate4_case "darwin_arm64"       "true"  $'pkg/plugin/example/helper_darwin_arm64.go\n'
gate4_case "protocol_darwin"    "true"  $'pkg/protocol/darwin_attach.go\n'
gate4_case "mixed_change"       "true"  $'README.md\npkg/runtime/windows/app_windows.go\npkg/runtime/darwin/app_darwin.go\n'
# Changes that must NOT add macos-latest:
gate4_case "docs_only"          "false" $'README.md\ndocs/guide.md\ne2e/gate4/README.md\n'
gate4_case "windows_only"       "false" $'pkg/runtime/windows/app_windows.go\ninternal/port/tao/platform_impl/windows/window.go\ninternal/port/wry/webview2/mod.go\n'
gate4_case "linux_only"         "false" $'pkg/runtime/linux/app_linux.go\ninternal/port/wry/webkitgtk/mod.go\n'
gate4_case "migrate_only"       "false" $'pkg/migrate/call_hints.go\nCHANGELOG.md\n'
# Unreadable diff must exit non-zero so CI does not add the job and warns in summary.
for head in "" 0000000000000000000000000000000000000001; do
  if (cd "$MREPO" && GITHUB_OUTPUT= BASE_SHA="$MBASE" HEAD_SHA="$head" bash "$SCRIPT" --gate4-arm64) >/dev/null 2>&1; then
    echo "FAIL [gate4_arm64 head '${head}']: expected non-zero exit" >&2
    exit 1
  fi
  echo "PASS [gate4_arm64 head '${head}']: exited non-zero so CI skips arm64 Gate 4 with summary note"
done

echo "PASS: ci_scope_test.sh verified all rules, git edge cases, failure fallback, live go list, macOS scope and Gate 4 arm64 scope."
