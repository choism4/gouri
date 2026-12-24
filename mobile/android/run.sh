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

require_file() {
  local path=$1 desc=$2
  if [[ ! -s "$path" ]]; then
    echo "FAIL: missing or empty $desc ($path)" >&2
    exit 1
  fi
}

require_line() {
  local line=$1 path=$2 desc=$3
  if ! grep -qxF "$line" "$path"; then
    echo "FAIL: missing '$line' in $desc ($path)" >&2
    exit 1
  fi
}

require_regex() {
  local re=$1 path=$2 desc=$3
  if ! grep -qE "$re" "$path"; then
    echo "FAIL: missing pattern /$re/ in $desc ($path)" >&2
    exit 1
  fi
}

require_count() {
  local want=$1 line=$2 path=$3 desc=$4
  local got
  got=$(grep -cxF "$line" "$path" || true)
  if [[ "$got" != "$want" ]]; then
    echo "FAIL: expected $want of '$line' in $desc ($path), got $got" >&2
    exit 1
  fi
}

require_min_count() {
  local min=$1 line=$2 path=$3 desc=$4
  local got
  got=$(grep -cxF "$line" "$path" || true)
  if [[ "$got" -lt "$min" ]]; then
    echo "FAIL: expected >=$min of '$line' in $desc ($path), got $got" >&2
    exit 1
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
  dump_system_log results/$name-system.log
  require_file "results/$name-initial.png" "$name initial screenshot"
  require_file "results/$name-rotated.png" "$name rotated screenshot"
  require_file "results/$name-returned.png" "$name returned screenshot"
  require_file "results/$name-raw.log" "$name raw Probe log"
  if ! grep -x eval-42 results/$name-raw.log | sort -u > results/$name-eval.log || [[ ! -s "results/$name-eval.log" ]]; then
    echo "FAIL: missing 'eval-42' in $name raw Probe log (results/$name-raw.log)" >&2
    exit 1
  fi
  if ! grep -vx eval-42 results/$name-raw.log > results/$name.log || [[ ! -s "results/$name.log" ]]; then
    echo "FAIL: missing lifecycle lines in $name raw Probe log (results/$name-raw.log)" >&2
    exit 1
  fi
  if [[ $name == probe ]]; then
    adb logcat -d -v raw A4:I '*:S' > results/frames.log
    require_file results/frames.log "probe frames log"
    require_line frames-exercised results/frames.log "probe frames log"
    adb logcat -d -v raw SignalProbe:I '*:S' > results/entry.log
    require_file results/entry.log "probe entry log"
    require_count 1 signal-ok results/entry.log "probe entry log"
  fi
  adb shell am force-stop org.example.$name
done

cmp results/probe-eval.log results/baseline-eval.log || {
  echo "FAIL: results/probe-eval.log and results/baseline-eval.log differ" >&2
  exit 1
}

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
require_file results/recreation.log "recreation log"
cat results/recreation.log
require_line released-ok results/recreation.log "recreation log"
require_count 6 thread-ok results/recreation.log "recreation log"
require_count 6 panic-ok results/recreation.log "recreation log"
require_count 7 resume results/recreation.log "recreation log"
require_count 1 concurrent-destroy-ok results/recreation.log "recreation log"
require_count 1 proxy-ok results/recreation.log "recreation log"
require_count 2 destroy results/recreation.log "recreation log"
require_min_count 5 stale-ignored results/recreation.log "recreation log"
require_line opened-ok results/recreation.log "recreation log"
require_line metrics-ok results/recreation.log "recreation log"
require_count 1 slow-setup-ok results/recreation.log "recreation log"
require_count 1 rotation-ok results/recreation.log "recreation log"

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
require_file results/webview.log "webview log"
cat results/webview.log
for marker in kotlin-view created ui-ok; do
  require_count 3 "$marker" results/webview.log "webview log"
done
require_line globals-6 results/webview.log "webview log"
require_line globals-1 results/webview.log "webview log"

# Tauri reference plugin scenarios (shared EchoPlugin Kotlin source).
# Gouri execution is switched off until PR #262 and PR #279 merge.
set_baseline_scenario() {
  local mode=$1
  adb shell am force-stop org.example.baseline
  # Matches mobile/reference/src/lib.rs: app.path().app_data_dir() returns
  # activity.dataDir.absolutePath (without /files) on Android.
  adb shell run-as org.example.baseline mkdir -p files
  printf '%s' "$mode" | adb shell -T run-as org.example.baseline tee files/scenario.txt >/dev/null
  local written
  written=$(adb shell run-as org.example.baseline cat files/scenario.txt | tr -d '\r')
  if [[ "$written" != "$mode" ]]; then
    echo "FAIL: files/scenario.txt contains '$written', want '$mode'" >&2
    exit 1
  fi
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
dump_system_log results/baseline-plugin-system.log
require_file results/baseline-plugin.log "baseline EchoPlugin log"
cat results/baseline-plugin.log
require_line 'PLUGIN config=hello-from-config' results/baseline-plugin.log "baseline EchoPlugin log"
require_line 'PLUGIN ping=hi/7' results/baseline-plugin.log "baseline EchoPlugin log"
require_regex '^PLUGIN fail=.*E_SAMPLE.*rejected-by-plugin' results/baseline-plugin.log "baseline EchoPlugin log"
require_line 'PLUGIN delayed=late/true' results/baseline-plugin.log "baseline EchoPlugin log"
require_line 'PLUGIN events=1,2,3 sent=3' results/baseline-plugin.log "baseline EchoPlugin log"
require_line 'PLUGIN large=12288/12288 sent=12288' results/baseline-plugin.log "baseline EchoPlugin log"
require_line 'PLUGIN perm=granted/granted' results/baseline-plugin.log "baseline EchoPlugin log"
require_line 'PLUGIN ALL_OK' results/baseline-plugin.log "baseline EchoPlugin log"

echo "=== Tauri Android Back button scenario ==="
set_baseline_scenario back
adb logcat -c
adb shell am start -W org.example.baseline/.MainActivity
for attempt in {1..30}; do
  adb logcat -d -v raw EchoPlugin:I '*:S' > results/baseline-back.log
  if grep -qx 'BACK ready' results/baseline-back.log; then break; fi
  sleep 1
done
require_file results/baseline-back.log "baseline back log"
require_line 'BACK ready' results/baseline-back.log "baseline back log"
adb shell input keyevent KEYCODE_BACK
for attempt in {1..15}; do
  adb logcat -d -v raw EchoPlugin:I '*:S' > results/baseline-back.log
  if grep -qx 'BACK popstate' results/baseline-back.log; then break; fi
  sleep 1
done
dump_system_log results/baseline-back-system.log
require_file results/baseline-back.log "baseline back log"
cat results/baseline-back.log
require_line 'BACK before' results/baseline-back.log "baseline back log"
require_line 'BACK ready' results/baseline-back.log "baseline back log"
require_line 'BACK popstate' results/baseline-back.log "baseline back log"

echo "=== Tauri Android Activity recreation while plugin answer is pending ==="
set_baseline_scenario recreate
adb logcat -c
adb shell am start -W org.example.baseline/.MainActivity
for attempt in {1..30}; do
  adb logcat -d -v raw EchoPlugin:I '*:S' > results/baseline-recreate.log
  if grep -qx 'RECREATE pending' results/baseline-recreate.log; then break; fi
  sleep 1
done
require_file results/baseline-recreate.log "baseline recreate log"
require_line 'RECREATE pending' results/baseline-recreate.log "baseline recreate log"
# font_scale is not in Tauri's default android:configChanges, so changing it forces real recreation.
orig_font_scale=$(adb shell settings get system font_scale | tr -d '\r')
case "$orig_font_scale" in
  ""|null) orig_font_scale=1.0 ;;
esac
restore_font_scale() {
  adb shell settings put system font_scale "$orig_font_scale"
}
trap restore_font_scale EXIT
adb shell settings put system font_scale 1.15
for attempt in {1..30}; do
  adb logcat -d -v raw EchoPlugin:I '*:S' > results/baseline-recreate.log
  if grep -qE '^(RECREATE after-ping=|WINDOW destroyed)' results/baseline-recreate.log; then break; fi
  sleep 1
done
# Give a pending late answer time to arrive if the activity survived.
sleep 4
adb logcat -d -v raw EchoPlugin:I '*:S' > results/baseline-recreate.log
dump_system_log results/baseline-recreate-system.log
restore_font_scale
trap - EXIT
require_file results/baseline-recreate.log "baseline recreate log"
cat results/baseline-recreate.log
require_line 'RECREATE pending' results/baseline-recreate.log "baseline recreate log"
if grep -qE '^RECREATE (error=|after-ping-error=)' results/baseline-recreate.log; then
  echo "FAIL: plugin error reported during activity recreation (results/baseline-recreate.log)" >&2
  exit 1
fi
if grep -qxF 'WINDOW destroyed' results/baseline-recreate.log; then
  echo "recreate outcome: activity destroyed (WINDOW destroyed)"
elif grep -qxF 'RECREATE resolved=after-recreate/true' results/baseline-recreate.log && \
     grep -qxF 'RECREATE after-ping=ok/9' results/baseline-recreate.log; then
  echo "recreate outcome: activity survived with delayed answer and follow-up ping"
else
  echo "FAIL: recreate log must contain either 'WINDOW destroyed' or both 'RECREATE resolved=after-recreate/true' and 'RECREATE after-ping=ok/9'" >&2
  exit 1
fi
adb shell am force-stop org.example.baseline
