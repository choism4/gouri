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
runtime=build/ios-arm64-iphonesimulator/Runtime.app
ditto "$scene" "$runtime"
plutil -replace CFBundleIdentifier -string org.example.runtime "$runtime/Info.plist"
codesign -s - --force "$runtime"
xcrun simctl install "$device" "$runtime"
document=build/ios-arm64-iphonesimulator/Document.app
ditto "$probe" "$document"
plutil -replace CFBundleIdentifier -string org.example.document "$document/Info.plist"
codesign -s - --force "$document"
xcrun simctl install "$device" "$document"
baseline=$(find reference/gen/apple -name 'Baseline.app' -type d | head -1)
test -n "$baseline"
codesign --force --sign - "$baseline"
xcrun simctl install "$device" "$baseline"
out=$PWD/results
collect() {
  for name in probe baseline scene runtime document; do
    cp "$(xcrun simctl get_app_container "$device" org.example.$name data)/Documents/probe.log" "$out/$name.log" || true
  done
  cp "$(xcrun simctl get_app_container "$device" org.example.probe data)/Documents/entry.log" "$out/entry.log" || true
  cp "$(xcrun simctl get_app_container "$device" org.example.scene data)/Documents/entry.log" "$out/scene-entry.log" || true
  cp "$(xcrun simctl get_app_container "$device" org.example.runtime data)/Documents/entry.log" "$out/runtime-entry.log" || true
  xcrun xcresulttool export attachments --path "$out/test.xcresult" --output-path "$out/screens" || true
}
trap collect EXIT
cd ios/tests
xcodegen generate
xcodebuild test -scheme Rotation -destination "platform=iOS Simulator,id=$device" \
  -parallel-testing-enabled NO -resultBundlePath "$out/test.xcresult"
trap - EXIT
collect
printf 'main-thread\nsignal-ok\nrefused\nreleased\n' | diff -u - "$out/entry.log"
printf 'connected\nmain-thread\nsignal-ok\nrefused\nreleased\n' | diff -u - "$out/scene-entry.log"
printf 'connected\nmain-thread\nsignal-ok\n' | diff -u - "$out/runtime-entry.log"
cd ../..
# Who may call a command: port/reference/runtime-window/document has the steps.
python3 - <<'PYTEST'
import json
from pathlib import Path
steps = json.loads(Path("../port/reference/runtime-window/document/steps.json").read_text())
want = ["PASS " + name for name in ["launch", *(s["name"] for s in steps), "values"]]
got = Path("results/document.log").read_text().splitlines()
assert got == want, "\n".join(got)
PYTEST
python3 - <<'PYTEST'
from pathlib import Path
from compare import compare
compare(*(Path(f"results/{name}.log").read_text().splitlines() for name in ("scene", "baseline")))
compare(*(Path(f"results/{name}.log").read_text().splitlines() for name in ("runtime", "baseline")))
PYTEST
