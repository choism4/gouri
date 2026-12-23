#!/bin/bash
set -eu
cd "$(dirname "$0")"
export CGO_ENABLED=1 GOOS=$1 GOARCH=$2
out=${OUT:-build}/$1-$2-${3:-native}
mkdir -p "$out"
case $1 in
android)
 case $2 in arm64) triple=aarch64; abi=arm64-v8a;; amd64) triple=x86_64; abi=x86_64;; esac
 export CC="$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/$(uname | tr A-Z a-z)-x86_64/bin/${triple}-linux-android24-clang"
 go build -trimpath -buildmode=c-shared -o "$out/libprobe.so" .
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
