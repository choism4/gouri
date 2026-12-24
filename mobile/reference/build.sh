#!/bin/bash
set -eu
cd "$(dirname "$0")"
mkdir -p dist
cp ../index.html ../plugin.html dist/
npm install --no-package-lock
npm run tauri -- "$1" init --ci
if [[ $1 == android ]]; then
  npm run tauri -- android build --debug --target x86_64 --apk
else
  target=aarch64-sim
  if [[ $(uname -m) == x86_64 ]]; then target=x86_64; fi
  # Xcode can otherwise select a generic device destination during archive.
  sed -i '' 's/SDKROOT = iphoneos;/SDKROOT = iphonesimulator; SUPPORTED_PLATFORMS = iphonesimulator;/' gen/apple/*.xcodeproj/project.pbxproj
  npm run tauri -- ios build --debug --target "$target" --no-sign
fi
