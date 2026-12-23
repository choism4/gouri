#!/bin/bash
set -eu
cd "$(dirname "$0")"
if [[ $1 == android ]]; then CGO_ENABLED=0 go run ./render; fi
export CGO_ENABLED=1 GOOS=$1 GOARCH=$2
out=${OUT:-build}/$1-$2-${3:-native}
mkdir -p "$out"
case $1 in
android)
 case $2 in arm64) triple=aarch64; abi=arm64-v8a;; amd64) triple=x86_64; abi=x86_64;; *) echo "unsupported Android ABI $2" >&2; exit 2;; esac
 export CC="$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/$(uname | tr A-Z a-z)-x86_64/bin/${triple}-linux-android24-clang"
 package=${ANDROID_PACKAGE:-org.example.probe}
 [[ $package =~ ^[a-zA-Z_][a-zA-Z_0-9]*(\.[a-zA-Z_][a-zA-Z_0-9]*)+$ ]] || exit 2
 prefix=${package//_/_1}
 export CGO_CFLAGS="-DJNI_PREFIX=Java_${prefix//./_}_Rust"
 export CGO_LDFLAGS="-Wl,-z,max-page-size=16384"
 go build -trimpath -ldflags="-X main.packageName=$package" -buildmode=c-shared -o "$out/libprobe.so" .
 "${CC%/*}/llvm-readelf" -lW "$out/libprobe.so" > "$out/segments"
 awk '$1 == "LOAD" {n++; if ($NF != "0x4000" && $NF != "0x10000") bad=1} END {exit (!n || bad)}' "$out/segments" || {
   echo "Expected 16 KiB aligned LOAD segments" >&2
   cat "$out/segments" >&2
   exit 1
 }
 mkdir -p "android/src/main/jniLibs/$abi"
 cp "$out/libprobe.so" "android/src/main/jniLibs/$abi/"
 ;;
ios)
 sdk=${3:-iphoneos}
 arch=$2
 if [[ $arch == amd64 ]]; then arch=x86_64; fi
 suffix=
 if [[ $sdk == iphonesimulator ]]; then suffix=-simulator; fi
 export CC="$(xcrun --sdk "$sdk" -f clang)"
 export CGO_CFLAGS="-target $arch-apple-ios15.0$suffix -isysroot $(xcrun --sdk "$sdk" --show-sdk-path)"
 export CGO_LDFLAGS="$CGO_CFLAGS"
 go build -trimpath -buildmode=c-archive -o "$out/libprobe.a" .
 ;;
esac
