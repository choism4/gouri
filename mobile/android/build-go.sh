#!/bin/sh
# Cross-compile the Go core for Android and drop it into the Gradle
# project's jniLibs as a PIE executable named like a shared library, so
# the APK packager extracts it to nativeLibraryDir where the Kotlin host
# can exec it.
#
# CGO_ENABLED=0 and no NDK: this is the whole point of the child-process
# design (see README.md). Constraints verified with Go 1.25.5:
#   - -buildmode=pie is required; plain exe fails to link on android.
#   - Only android/arm64 supports internal linking with CGO_ENABLED=0.
#     android/arm, android/amd64 and android/386 all fail with
#     "requires external (cgo) linking, but cgo is not enabled".
#     So: arm64-v8a only. That covers essentially all physical devices
#     since ~2017 and satisfies Play's 64-bit requirement, but x86_64
#     emulators cannot run the core; use an arm64 emulator image or a
#     real device. Other ABIs require the gomobile/c-shared fallback
#     (CGO_ENABLED=1 + NDK); see README.md.
#
# Usage: ./build-go.sh [path-to-go-main-package]
#   default: ./example-go
set -eu

cd "$(dirname "$0")"
MAIN_PKG="${1:-./example-go}"
OUT="app/src/main/jniLibs/arm64-v8a"

mkdir -p "$OUT"
echo "building $MAIN_PKG -> $OUT/libgouri_core.so (GOOS=android GOARCH=arm64 CGO_ENABLED=0)"
GOOS=android GOARCH=arm64 CGO_ENABLED=0 \
    go build -buildmode=pie -trimpath -ldflags="-s -w" \
    -o "$OUT/libgouri_core.so" "$MAIN_PKG"

echo "done. Next: ./gradlew assembleDebug (needs Android SDK; see README.md)"
