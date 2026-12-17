#!/bin/sh
# Instantiate the iOS template into a destination directory.
#
# Usage:
#   scripts/scaffold.sh <AppName> <bundle-id> <dest-dir>
#   scripts/scaffold.sh MyApp com.example.myapp ./ios
#
# This is a stand-in for a future `gouri ios init` CLI command (CLI track);
# it only copies files and substitutes the app name / bundle identifier.
# It does not build or sign anything.
set -eu

APP_NAME="${1:-}"
BUNDLE_ID="${2:-}"
DEST="${3:-}"
if [ -z "$APP_NAME" ] || [ -z "$BUNDLE_ID" ] || [ -z "$DEST" ]; then
  echo "usage: $0 <AppName> <bundle-id> <dest-dir>" >&2
  exit 2
fi
case "$APP_NAME" in
  *[!A-Za-z0-9_]*|"") echo "error: AppName must be [A-Za-z0-9_]+" >&2; exit 2 ;;
esac

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
TEMPLATE="$SCRIPT_DIR/../template"

if [ -e "$DEST" ]; then
  echo "error: destination already exists: $DEST" >&2
  exit 1
fi
mkdir -p "$DEST"
cp -R "$TEMPLATE/." "$DEST/"
mkdir -p "$DEST/Frameworks"

# Rename GouriApp -> $APP_NAME in paths, then in file contents.
# (GouriBridge/GouriCore do not contain "GouriApp" and are untouched.)
find "$DEST" -depth -name '*GouriApp*' | while IFS= read -r p; do
  dir=$(dirname -- "$p")
  base=$(basename -- "$p")
  new=$(printf '%s' "$base" | sed "s/GouriApp/$APP_NAME/g")
  mv "$p" "$dir/$new"
done
grep -rl 'GouriApp\|com\.example\.gouriapp' "$DEST" | while IFS= read -r f; do
  # Portable in-place sed (BSD + GNU).
  sed -e "s/GouriApp/$APP_NAME/g" -e "s/com\.example\.gouriapp/$BUNDLE_ID/g" "$f" > "$f.tmp"
  mv "$f.tmp" "$f"
done

echo "scaffolded $DEST/$APP_NAME.xcodeproj (bundle id: $BUNDLE_ID)"
echo "next steps (macOS + Xcode):"
echo "  1. mobile/ios/scripts/build-go-core.sh device $DEST/Frameworks"
echo "  2. copy your built frontend into $DEST/$APP_NAME/dist/"
echo "  3. open $DEST/$APP_NAME.xcodeproj, set DEVELOPMENT_TEAM, run"
