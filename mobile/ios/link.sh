#!/bin/bash
set -eu
cd "$(dirname "$0")/.."
dir=${OUT:-build}/ios-$1-$2
app="$dir/Probe.app"
mkdir -p "$app"
cp ios/Info.plist "$app/"
target=arm64-apple-ios15.0
if [[ $1 == amd64 ]]; then target=x86_64-apple-ios15.0; fi
if [[ $2 == iphonesimulator ]]; then target=$target-simulator; fi
xcrun --sdk "$2" swiftc -DDEBUG -target "$target" -sdk "$(xcrun --sdk "$2" --show-sdk-path)" \
  -import-objc-header "$dir/libprobe.h" ios/*.swift "$dir/libprobe.a" -o "$app/Probe" -framework Security -framework WebKit
if [[ ${GITHUB_ACTIONS:-} == true ]]; then
  xcrun ibtool --compile "$app/LaunchScreen.storyboardc" ios/LaunchScreen.storyboard --target-device iphone --minimum-deployment-target 15.0
  codesign -s - --force "$app"
fi
