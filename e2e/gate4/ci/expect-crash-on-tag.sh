#!/usr/bin/env bash
# Mutation check for Gate 4: in a temporary git worktree of HEAD, swap in the
# runtime sources (pkg/, replaced wholesale) of an older release that is known to crash, run the
# selected scenario(s), and require that the harness reports the app process
# dying (on at least one of several attempts). The caller's working tree is never modified; the worktree is removed
# afterwards.
set -euo pipefail
TAG="${1:?usage: expect-crash-on-tag.sh <tag>}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$REPO_ROOT"
if [ "${GOURI_GUI_TESTS:-}" != "1" ]; then
  echo "SKIP: the Gate 4 crash check opens native windows and sends OS input; set GOURI_GUI_TESTS=1 to run it (CI sets it)."
  exit 0
fi

git rev-parse --verify --quiet "$TAG^{commit}" >/dev/null || { echo "FAIL: tag $TAG not found (fetch tags first)." >&2; exit 1; }
WORK="$(mktemp -d)"
TREE="$WORK/tree"
LOG="$WORK/gate4.log"
cleanup() {
  git -C "$REPO_ROOT" worktree remove --force "$TREE" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

git worktree add --quiet --detach "$TREE" HEAD
# Replace pkg/ wholesale: an overlay would keep files added after $TAG, which
# reference symbols the old sources lack and stop the harness from compiling.
rm -rf "$TREE/pkg"
git -C "$TREE" checkout --quiet "$TAG" -- pkg/
# The crash is timing-dependent (it does not happen on every run on Intel
# runners), so run the scenario up to GATE4_CRASH_ATTEMPTS times and pass on the
# first attempt in which the app process dies. GATE4_CRASH_MEASURE=1 runs every
# attempt and reports the crash rate instead of stopping at the first crash.
ATTEMPTS="${GATE4_CRASH_ATTEMPTS:-5}"
MEASURE="${GATE4_CRASH_MEASURE:-0}"
echo "==> temporary worktree at HEAD with pkg/ from $TAG; running ${GATE4_RUN:-all scenarios} up to $ATTEMPTS times"
crashes=0
first=0
for i in $(seq 1 "$ATTEMPTS"); do
  set +e
  bash "$TREE/scripts/gate4.sh" >"$LOG" 2>&1
  status=$?
  set -e
  if ! grep -q '\[Gate 4.3\]' "$LOG"; then
    # vet or the harness build failed, so no scenario ran: retrying cannot help.
    cat "$LOG"
    echo "FAIL: the Gate 4 harness at HEAD does not build against $TAG's pkg/, so no scenario ran. Keep e2e/gate4 compiling against $TAG (it must not need runtime API added after $TAG)." >&2
    exit 1
  fi
  if [ "$status" -ne 0 ] && grep -q 'harness app process terminated' "$LOG"; then
    crashes=$((crashes + 1))
    [ "$first" -eq 0 ] && first=$i
    echo "==> attempt $i/$ATTEMPTS: app process died (crash reproduced)"
    if [ "$MEASURE" != "1" ]; then
      cat "$LOG"
      break
    fi
  elif [ "$status" -eq 0 ]; then
    echo "==> attempt $i/$ATTEMPTS: scenario passed on $TAG (no crash)"
  else
    echo "==> attempt $i/$ATTEMPTS: scenario failed on $TAG without the app process dying"
    grep -E -- '--- FAIL|harness_test.go|scenarios_test.go' "$LOG" | head -20 || true
  fi
done
ran=$i
echo "==> $TAG crash rate: $crashes of $ran attempts crashed"
if [ "$crashes" -eq 0 ]; then
  cat "$LOG"
  echo "FAIL: no attempt crashed on $TAG in $ran tries, so Gate 4 would not have caught its crash." >&2
  exit 1
fi
echo "PASS: Gate 4 detects the $TAG crash (app process died on attempt $first of $ran)."
