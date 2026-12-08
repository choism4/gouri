#!/usr/bin/env bash
# Mutation check for Gate 4: in a temporary git worktree of HEAD, swap in the
# runtime sources (pkg/, replaced wholesale) of an older release that is known to crash, run the
# selected scenario(s), and require that the harness reports the app process
# dying. The caller's working tree is never modified; the worktree is removed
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
echo "==> temporary worktree at HEAD with pkg/ from $TAG; running ${GATE4_RUN:-all scenarios}"
set +e
bash "$TREE/scripts/gate4.sh" >"$LOG" 2>&1
status=$?
set -e
cat "$LOG"
if [ "$status" -eq 0 ]; then
  echo "FAIL: scenario passed on $TAG, so Gate 4 would not have caught its crash." >&2
  exit 1
fi
if ! grep -q 'harness app process terminated' "$LOG"; then
  echo "FAIL: scenario failed on $TAG without the app process dying (expected a crash)." >&2
  exit 1
fi
echo "PASS: Gate 4 detects the $TAG crash (app process died during the scenario)."
