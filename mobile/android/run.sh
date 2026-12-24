#!/bin/bash
set -euo pipefail

adb install android/build/outputs/apk/debug/*.apk
adb install "$(find reference/gen/android -name '*debug*.apk' -print -quit)"

rotate_and_capture() {
  local rotation=$1 aspect=$2 label=$3
  # The launcher can temporarily mask the previous app's landscape lock.
  # Set it with the tested activity in front, then wait for a fresh page report.
  adb shell wm user-rotation lock "$rotation"
  for attempt in {1..30}; do
    sleep 1
    if adb logcat -d -v raw Probe:I '*:S' | tail -1 | grep -Fq "PASS hello/42 $aspect"; then
      adb exec-out screencap -p > "results/$name-$label.png"
      return
    fi
    if [[ $attempt == 10 ]]; then adb shell wm user-rotation lock "$rotation"; fi
  done
  adb exec-out screencap -p > "results/$name-$label.png"
  echo "No $aspect report from $name" >&2
  # Still collect the lifecycle trace. compare.py fails missing transitions.
}

for name in probe baseline; do
  adb logcat -c
  adb shell am start -W org.example.$name/.MainActivity
  rotate_and_capture 0 tall initial
  rotate_and_capture 1 wide rotated
  adb shell input keyevent HOME
  sleep 4
  adb shell am start -W org.example.$name/.MainActivity
  sleep 7
  adb exec-out screencap -p > results/$name-returned.png
  adb logcat -d > results/$name-system.log
  adb logcat -d -v raw Probe:I '*:S' > results/$name-raw.log
  grep -x eval-42 results/$name-raw.log | sort -u > results/$name-eval.log
  grep -vx eval-42 results/$name-raw.log > results/$name.log
  if [[ $name == probe ]]; then
    adb logcat -d -v raw A4:I '*:S' > results/frames.log
    grep -qx frames-exercised results/frames.log
    grep -qx created results/frames.log
    grep -qx handle results/frames.log
    adb logcat -d -v raw SignalProbe:I '*:S' > results/entry.log
    test "$(grep -cx signal-ok results/entry.log)" = 1
  fi
  # Closing a task must go through onDestroy and the final RunEvent.
  # Save the lifecycle comparison before this extra pause.
  adb shell am start -W --activity-single-top -n org.example.$name/.MainActivity -a android.intent.action.VIEW -d https://example.org/close
  for attempt in {1..25}; do
    adb logcat -d -v raw Probe:I '*:S' > results/$name-close.log
    if grep -qx closed results/$name-close.log; then break; fi
    sleep 1
  done
  adb logcat -d > results/$name-close-system.log
  test "$(grep -cx closed results/$name-close.log)" = 1
  ! grep -qx FAIL results/$name-close.log || exit 1
  adb shell am force-stop org.example.$name
done

cmp results/probe-eval.log results/baseline-eval.log

# Who may call a command: port/reference/runtime-window/document has the steps.
adb logcat -c
adb shell am start -W -n org.example.probe/.MainActivity -a android.intent.action.VIEW -d https://example.org/document
for attempt in {1..120}; do
  adb logcat -d -v raw Document:I '*:S' > results/document.log
  if grep -q '^\(PASS\|FAIL\) values' results/document.log; then break; fi
  sleep 1
done
adb logcat -d > results/document-system.log
cat results/document.log
python3 - <<'PYTEST'
import json
from pathlib import Path
steps = json.loads(Path("../port/reference/runtime-window/document/steps.json").read_text())
want = ["PASS " + name for name in ["launch", *(s["name"] for s in steps), "values"]]
got = [line for line in Path("results/document.log").read_text().splitlines() if not line.startswith("---")]
assert got == want, "\n".join(got)
PYTEST
adb shell am force-stop org.example.probe

# Separate process lifetime from the page comparison.
adb logcat -c
adb shell am start -W -n org.example.probe/.ExerciseActivity -a android.intent.action.VIEW -d https://example.org/entry
rotated=false
for attempt in {1..90}; do
  adb logcat -d -v raw A1:I A2:I Probe:I '*:S' > results/recreation.log
  if [[ $rotated == false ]] && grep -q '^rotate-child-[12]$' results/recreation.log; then
    # Configuration.ORIENTATION_PORTRAIT is 1 and LANDSCAPE is 2.
    target=0
    if grep -qx rotate-child-1 results/recreation.log; then target=1; fi
    adb shell wm user-rotation lock "$target"
    rotated=true
  fi
  if grep -qx released-ok results/recreation.log && [[ $(grep -cx destroy results/recreation.log) == 2 ]]; then break; fi
  sleep 1
done
adb logcat -d > results/recreation-system.log
cat results/recreation.log
grep -qx released-ok results/recreation.log
test "$(grep -cx thread-ok results/recreation.log)" = 6
test "$(grep -cx panic-ok results/recreation.log)" = 6
test "$(grep -cx resume results/recreation.log)" = 7
test "$(grep -cx concurrent-destroy-ok results/recreation.log)" = 1

test "$(grep -cx proxy-ok results/recreation.log)" = 1
test "$(grep -cx destroy results/recreation.log)" = 2
test "$(grep -cx stale-ignored results/recreation.log)" -ge 5
grep -qx opened-ok results/recreation.log
grep -qx metrics-ok results/recreation.log
test "$(grep -cx slow-setup-ok results/recreation.log)" = 1
test "$(grep -cx rotation-ok results/recreation.log)" = 1

# Fresh process for K1's process-lifecycle observer and the UI pipe.
adb shell am force-stop org.example.probe
adb logcat -c
adb shell am start -W -n org.example.probe/.a3.ProbeActivity
for attempt in {1..60}; do
  adb logcat -d -v raw A3:I '*:S' > results/webview.log
  if grep -qx globals-1 results/webview.log; then break; fi
  sleep 1
done
adb logcat -d > results/webview-system.log
cat results/webview.log
for marker in kotlin-view created ui-ok; do
  test "$(grep -cx "$marker" results/webview.log)" = 3
done
grep -qx globals-6 results/webview.log
grep -qx globals-1 results/webview.log
