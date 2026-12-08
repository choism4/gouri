#!/usr/bin/env bash
# Mutation check for Gate 4: swap in the runtime sources (pkg/) of an older
# release that is known to crash, run the selected scenario(s), and require that
# the harness reports the app process dying. Restores pkg/ afterwards.
set -euo pipefail
TAG="${1:?usage: expect-crash-on-tag.sh <tag>}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$REPO_ROOT"
if [ "${GOURI_GUI_TESTS:-}" != "1" ]; then
  echo "SKIP: the Gate 4 crash check opens native windows and sends OS input; set GOURI_GUI_TESTS=1 to run it (CI sets it)."
  exit 0
fi
LOG="$(mktemp)"
restore() { git checkout HEAD -- pkg/ && git clean -fdq pkg/; }
trap restore EXIT

git checkout "$TAG" -- pkg/
echo "==> runtime sources (pkg/) now at $TAG; running ${GATE4_RUN:-all scenarios}"
set +e
bash scripts/gate4.sh >"$LOG" 2>&1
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
