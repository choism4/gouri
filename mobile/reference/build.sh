#!/bin/bash
set -eu
cd "$(dirname "$0")"
mkdir -p dist
cp ../index.html dist/
npm install --no-save @tauri-apps/cli@2.12.6
cli=node_modules/.bin/tauri
"$cli" "$1" init --ci
if [[ $1 == android ]]; then
  "$cli" android build --debug --target x86_64 --apk
else
  target=aarch64-sim
  if [[ $(uname -m) == x86_64 ]]; then target=x86_64; fi
  "$cli" ios build --debug --target "$target" --no-sign
fi
