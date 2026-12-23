#!/bin/bash
set -euo pipefail
device=$(xcrun simctl list devices available -j | python3 -c 'import json,sys; print(next(d["udid"] for group in json.load(sys.stdin)["devices"].values() for d in group if "iPhone" in d["name"]))')
xcrun simctl bootstatus "$device" -b
probe=build/ios-arm64-iphonesimulator/Probe.app
xcrun simctl install "$device" "$probe"
# Use the very same binary with a scene manifest. The delegate supplies
# the configuration for each connecting session.
scene=build/ios-arm64-iphonesimulator/Scene.app
ditto "$probe" "$scene"
plutil -replace CFBundleIdentifier -string org.example.scene "$scene/Info.plist"
plutil -insert UIApplicationSceneManifest -json '{"UIApplicationSupportsMultipleScenes":false,"UISceneConfigurations":{}}' "$scene/Info.plist"
codesign -s - --force "$scene"
xcrun simctl install "$device" "$scene"
baseline=$(find reference/gen/apple -name 'Baseline.app' -type d | head -1)
test -n "$baseline"
codesign --force --sign - "$baseline"
xcrun simctl install "$device" "$baseline"
out=$PWD/results
collect() {
  for name in probe baseline scene; do
    cp "$(xcrun simctl get_app_container "$device" org.example.$name data)/Documents/probe.log" "$out/$name.log" || true
  done
  cp "$(xcrun simctl get_app_container "$device" org.example.probe data)/Documents/entry.log" "$out/entry.log" || true
  cp "$(xcrun simctl get_app_container "$device" org.example.scene data)/Documents/entry.log" "$out/scene-entry.log" || true
  xcrun xcresulttool export attachments --path "$out/test.xcresult" --output-path "$out/screens" || true
}
trap collect EXIT
cd ios/tests
xcodegen generate
xcodebuild test -scheme Rotation -destination "platform=iOS Simulator,id=$device" \
  -parallel-testing-enabled NO -resultBundlePath "$out/test.xcresult"
trap - EXIT
collect
printf 'main-thread\nsignal-ok\n' | diff -u - "$out/entry.log"
printf 'connected\nmain-thread\nsignal-ok\n' | diff -u - "$out/scene-entry.log"
cd ../..
python3 - <<'PYTEST'
from pathlib import Path
from compare import compare
compare(*(Path(f"results/{name}.log").read_text().splitlines() for name in ("scene", "baseline")))
PYTEST

# Tauri reference plugin scenario (shared EchoPlugin Swift source).
# Gouri execution is switched off until PR #268 and PR #279 merge.
echo "=== Tauri iOS EchoPlugin scenario ==="
xcrun simctl terminate "$device" org.example.baseline || true
container=$(xcrun simctl get_app_container "$device" org.example.baseline data)
rm -f "$container/Documents/plugin.log"
printf 'plugin' > "$container/Documents/scenario.txt"
xcrun simctl launch "$device" org.example.baseline
for attempt in $(seq 1 45); do
  if [[ -f "$container/Documents/plugin.log" ]]; then
    cp "$container/Documents/plugin.log" "$out/baseline-plugin.log"
    if grep -Eq '^PLUGIN (ALL_OK|FATAL)' "$out/baseline-plugin.log"; then break; fi
  fi
  sleep 1
done
xcrun simctl terminate "$device" org.example.baseline || true
cat "$out/baseline-plugin.log"
grep -qx 'PLUGIN config=hello-from-config' "$out/baseline-plugin.log"
grep -qx 'PLUGIN ping=hi/7' "$out/baseline-plugin.log"
grep -q '^PLUGIN fail=.*E_SAMPLE.*rejected-by-plugin' "$out/baseline-plugin.log"
grep -qx 'PLUGIN delayed=late/true' "$out/baseline-plugin.log"
grep -qx 'PLUGIN events=1,2,3 sent=3' "$out/baseline-plugin.log"
grep -qx 'PLUGIN large=12288/12288 sent=12288' "$out/baseline-plugin.log"
grep -qx 'PLUGIN perm=granted/granted' "$out/baseline-plugin.log"
grep -qx 'PLUGIN ALL_OK' "$out/baseline-plugin.log"
