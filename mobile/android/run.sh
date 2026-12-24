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

# Capture a diagnostic full logcat dump after the scenario recording is finished.
# Disconnects during recording itself stay fatal; assertions below judge by the
# finished recording file.
dump_system_log() {
  local out=$1
  if ! adb logcat -d > "$out"; then
    echo "warning: adb logcat -d failed for $out after recording completed" >&2
  fi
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
  adb logcat -d -v raw Probe:I '*:S' > results/$name-raw.log
  grep -x eval-42 results/$name-raw.log | sort -u > results/$name-eval.log
  grep -vx eval-42 results/$name-raw.log > results/$name.log
  if [[ $name == probe ]]; then
    adb logcat -d -v raw A4:I '*:S' > results/frames.log
    grep -qx frames-exercised results/frames.log
    adb logcat -d -v raw SignalProbe:I '*:S' > results/entry.log
    test "$(grep -cx signal-ok results/entry.log)" = 1
  fi
  dump_system_log results/$name-system.log
  adb shell am force-stop org.example.$name
done

cmp results/probe-eval.log results/baseline-eval.log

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
dump_system_log results/recreation-system.log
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
dump_system_log results/webview-system.log
cat results/webview.log
for marker in kotlin-view created ui-ok; do
  test "$(grep -cx "$marker" results/webview.log)" = 3
done
grep -qx globals-6 results/webview.log
grep -qx globals-1 results/webview.log

# Tauri reference plugin scenarios (shared EchoPlugin Kotlin source).
# Gouri execution is switched off until PR #262 and PR #279 merge.
set_baseline_scenario() {
  local mode=$1
  adb shell am force-stop org.example.baseline
  adb shell run-as org.example.baseline sh -c "mkdir -p files && printf '%s' '$mode' > files/scenario.txt"
}

echo "=== Tauri Android EchoPlugin scenario ==="
set_baseline_scenario plugin
adb logcat -c
adb shell am start -W org.example.baseline/.MainActivity
for attempt in {1..45}; do
  adb logcat -d -v raw EchoPlugin:I '*:S' > results/baseline-plugin.log
  if grep -Eq '^PLUGIN (ALL_OK|FATAL)' results/baseline-plugin.log; then break; fi
  sleep 1
done
cat results/baseline-plugin.log
grep -qx 'PLUGIN config=hello-from-config' results/baseline-plugin.log
grep -qx 'PLUGIN ping=hi/7' results/baseline-plugin.log
grep -q '^PLUGIN fail=.*E_SAMPLE.*rejected-by-plugin' results/baseline-plugin.log
grep -qx 'PLUGIN delayed=late/true' results/baseline-plugin.log
grep -qx 'PLUGIN events=1,2,3 sent=3' results/baseline-plugin.log
grep -qx 'PLUGIN large=12288/12288 sent=12288' results/baseline-plugin.log
grep -qx 'PLUGIN perm=granted/granted' results/baseline-plugin.log
grep -qx 'PLUGIN ALL_OK' results/baseline-plugin.log

echo "=== Tauri Android Back button scenario ==="
set_baseline_scenario back
adb logcat -c
adb shell am start -W org.example.baseline/.MainActivity
for attempt in {1..30}; do
  adb logcat -d -v raw EchoPlugin:I '*:S' > results/baseline-back.log
  if grep -qx 'BACK ready' results/baseline-back.log; then break; fi
  sleep 1
done
grep -qx 'BACK ready' results/baseline-back.log
adb shell input keyevent KEYCODE_BACK
for attempt in {1..15}; do
  adb logcat -d -v raw EchoPlugin:I '*:S' > results/baseline-back.log
  if grep -qx 'BACK popstate' results/baseline-back.log; then break; fi
  sleep 1
done
cat results/baseline-back.log
grep -qx 'BACK before' results/baseline-back.log
grep -qx 'BACK ready' results/baseline-back.log
grep -qx 'BACK popstate' results/baseline-back.log

echo "=== Tauri Android Activity recreation while plugin answer is pending ==="
set_baseline_scenario recreate
adb logcat -c
adb shell am start -W org.example.baseline/.MainActivity
for attempt in {1..30}; do
  adb logcat -d -v raw EchoPlugin:I '*:S' > results/baseline-recreate.log
  if grep -qx 'RECREATE pending' results/baseline-recreate.log; then break; fi
  sleep 1
done
grep -qx 'RECREATE pending' results/baseline-recreate.log
# font_scale is not in Tauri's default android:configChanges, so changing it forces real recreation.
orig_font_scale=$(adb shell settings get system font_scale 2>/dev/null || echo 1.0)
adb shell settings put system font_scale 1.15
for attempt in {1..30}; do
  adb logcat -d -v raw EchoPlugin:I '*:S' > results/baseline-recreate.log
  if grep -qE '^(RECREATE after-ping=|WINDOW destroyed)' results/baseline-recreate.log; then break; fi
  sleep 1
done
# Give a pending late answer time to arrive if the activity survived.
sleep 4
adb logcat -d -v raw EchoPlugin:I '*:S' > results/baseline-recreate.log
adb shell settings put system font_scale "${orig_font_scale:-1.0}" || true
dump_system_log results/baseline-recreate-system.log
cat results/baseline-recreate.log
grep -qx 'RECREATE pending' results/baseline-recreate.log
grep -qE '^(RECREATE (resolved=after-recreate/true|error=)|WINDOW destroyed)' results/baseline-recreate.log
adb shell am force-stop org.example.baseline
