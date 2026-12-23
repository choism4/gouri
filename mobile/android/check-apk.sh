#!/bin/bash
set -euo pipefail
apk=$1
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
readelf="$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/$(uname | tr A-Z a-z)-x86_64/bin/llvm-readelf"
"$ANDROID_HOME/build-tools/35.0.0/zipalign" -c -P 16 4 "$apk"
for abi in arm64-v8a x86_64; do
  entry="lib/$abi/libprobe.so"
  # Compressed entries would silently skip the zipalign page check.
  unzip -lv "$apk" "$entry" | awk '$2=="Stored" {n++} END {exit n!=1}'
  unzip -p "$apk" "$entry" > "$work/libprobe.so"
  "$readelf" -lW "$work/libprobe.so" | awk -v abi="$abi" '
    $1 == "LOAD" {print abi, $0; n++; if ($NF != "0x4000" && $NF != "0x10000") bad=1}
    END {exit (!n || bad)}'
done
