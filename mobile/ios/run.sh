#!/bin/bash
set -euo pipefail
device=$(xcrun simctl list devices available -j | python3 -c 'import json,sys; print(next(d["udid"] for group in json.load(sys.stdin)["devices"].values() for d in group if "iPhone" in d["name"]))')
xcrun simctl bootstatus "$device" -b
xcrun simctl install "$device" build/ios-arm64-iphonesimulator/Probe.app
baseline=$(find reference/gen/apple -name 'Baseline.app' -type d | head -1)
test -n "$baseline"
codesign --force --sign - "$baseline"
xcrun simctl install "$device" "$baseline"
out=$PWD/results
collect() {
  for name in probe baseline; do
    cp "$(xcrun simctl get_app_container "$device" org.example.$name data)/Documents/probe.log" "$out/$name.log" || true
  done
  cp "$(xcrun simctl get_app_container "$device" org.example.probe data)/Documents/entry.log" "$out/entry.log" || true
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
