#!/bin/bash
set -euo pipefail
adb install android/build/outputs/apk/debug/*.apk
adb install "$(find reference/gen/android -name '*debug*.apk' | head -1)"
adb shell settings put system accelerometer_rotation 0
for name in probe baseline; do
  adb shell settings put system user_rotation 0
  adb logcat -c
  adb shell am start -W org.example.$name/.MainActivity
  sleep 12
  adb exec-out screencap -p > results/$name-initial.png
  adb shell settings put system user_rotation 1
  sleep 6
  adb exec-out screencap -p > results/$name-rotated.png
  adb shell input keyevent HOME
  sleep 4
  adb shell am start -W org.example.$name/.MainActivity
  sleep 7
  adb exec-out screencap -p > results/$name-returned.png
  adb logcat -d > results/$name-system.log
  adb logcat -d -v raw Probe:I '*:S' > results/$name.log
  adb shell am force-stop org.example.$name
done
