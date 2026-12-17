#!/bin/sh
# Build the Go core as libgouri.a for the iOS template.
#
# macOS + Xcode ONLY. On Linux this cannot work: GOOS=ios requires external
# (cgo) linking against the Apple SDK (TargetConditionals.h etc.).
#
# Usage:
#   scripts/build-go-core.sh [device|simulator] [output-dir]
#
#   device     iphoneos SDK, arm64 (default)
#   simulator  iphonesimulator SDK, arm64 (Apple Silicon) — set GOARCH=amd64
#              for Intel simulators.
#
# Output: <output-dir>/libgouri.a and libgouri.h (generated declarations).
# Default output-dir is ../template/Frameworks relative to this script.
set -eu

TARGET="${1:-device}"
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
OUT_DIR="${2:-$SCRIPT_DIR/../template/Frameworks}"
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/../../.." && pwd)
DEPLOYMENT_TARGET="${IPHONEOS_DEPLOYMENT_TARGET:-15.0}"
GOARCH="${GOARCH:-arm64}"

case "$TARGET" in
  device)    SDK=iphoneos;        PLATFORM=iphoneos ;;
  simulator) SDK=iphonesimulator; PLATFORM=ios-simulator ;;
  *) echo "usage: $0 [device|simulator] [output-dir]" >&2; exit 2 ;;
esac

if [ "$(uname -s)" != "Darwin" ]; then
  echo "error: iOS builds require macOS with Xcode (Apple SDK + signing)." >&2
  echo "       GOOS=ios CGO_ENABLED=0 does not link: ios/arm64 requires" >&2
  echo "       external (cgo) linking. See mobile/ios/DESIGN.md." >&2
  exit 1
fi
command -v xcrun >/dev/null || { echo "error: xcrun not found; install Xcode" >&2; exit 1; }
command -v go >/dev/null || { echo "error: go not found in PATH" >&2; exit 1; }

case "$GOARCH" in
  arm64) CLANG_ARCH=arm64 ;;
  amd64) CLANG_ARCH=x86_64 ;;
  *) echo "error: unsupported GOARCH=$GOARCH (want arm64 or amd64)" >&2; exit 2 ;;
esac

SDK_PATH=$(xcrun --sdk "$SDK" --show-sdk-path)
CLANG=$(xcrun --sdk "$SDK" --find clang)

# cgo needs a CC that targets the right SDK/arch/deployment version.
# (Same approach as $GOROOT/misc/ios/clangwrap.sh and gomobile, except the
# SDK is selectable: clangwrap.sh hardcodes the simulator.)
WRAPPER=$(mktemp -t gouri-clangwrap.XXXXXX.sh)
trap 'rm -f "$WRAPPER"' EXIT
cat > "$WRAPPER" <<EOF
#!/bin/sh
exec "$CLANG" -arch $CLANG_ARCH -isysroot "$SDK_PATH" -m$PLATFORM-version-min=$DEPLOYMENT_TARGET "\$@"
EOF
chmod +x "$WRAPPER"

mkdir -p "$OUT_DIR"
OUT_DIR=$(CDPATH= cd -- "$OUT_DIR" && pwd)

echo "building libgouri.a: target=$TARGET sdk=$SDK arch=$CLANG_ARCH deployment=$DEPLOYMENT_TARGET"
cd "$REPO_ROOT"
CGO_ENABLED=1 GOOS=ios GOARCH="$GOARCH" CC="$WRAPPER" \
  go build -buildmode=c-archive -o "$OUT_DIR/libgouri.a" ./mobile/ios/gocore
echo "wrote $OUT_DIR/libgouri.a (+ libgouri.h)"
echo "note: one slice only. Device+simulator in one artifact needs an"
echo "      XCFramework (xcodebuild -create-xcframework); not wired up yet."
