#!/usr/bin/env bash
# Runs inside a clean distribution container (see installers_smoke.sh): proves an AppImage
# built by `gouri build` is self-contained. Only the libraries on the AppImage excludelist
# (which every desktop provides: glibc, X11/GL drivers, fontconfig, ...) may be missing
# before the desktop base is installed; GTK 3 and WebKitGTK must never be installed.
# Usage: appimage_clean_launch.sh <AppImage> <excludelist>
set -euo pipefail
APPIMAGE="$1"
EXCLUDELIST="$2"
export DEBIAN_FRONTEND=noninteractive
fail() { echo "FAIL: $*" >&2; exit 1; }

no_gtk_webkit() {
  if dpkg-query -W -f '${Package}\n' | grep -E '^(libwebkit2gtk|libjavascriptcoregtk|libgtk-3-0|libsoup-3|libsoup2)'; then
    fail "the clean image has GTK or WebKitGTK installed"
  fi
}
# missing_libs: sonames the AppImage's ELF files need that neither it nor the system has.
missing_libs() {
  local root=/tmp/squashfs-root
  find "$root" -type f \( -name '*.so*' -o -perm -u+x \) -print0 |
    while IFS= read -r -d '' f; do
      [ "$(head -c4 "$f" | od -An -c | tr -d ' ')" = '177ELF' ] || continue
      LD_LIBRARY_PATH="$root/usr/lib" ldd "$f" 2>/dev/null | awk '/=> not found/ {print $1}'
    done | sort -u
}

no_gtk_webkit
cd /tmp
cp "$APPIMAGE" app.AppImage
chmod +x app.AppImage
./app.AppImage --appimage-extract >/dev/null

echo "==> libraries the AppImage leaves to the system"
missing="$(missing_libs)"
echo "${missing:-(none)}"
for lib in $missing; do
  grep -qxF "$lib" <(sed -e 's/#.*//' -e 's/[[:space:]]//g' "$EXCLUDELIST") ||
    case "$lib" in ld-linux*|ld64.so*) ;; *) fail "$lib is not bundled and not on the excludelist" ;; esac
done

echo "==> install the desktop base (X server for the test, GL, fonts) without GTK or WebKitGTK"
apt-get update -qq
apt-get install -y -qq --no-install-recommends xvfb xauth fonts-dejavu-core fontconfig \
  libgl1 libegl1 libgles2 libegl-mesa0 libgl1-mesa-dri libgbm1 libdrm2 libharfbuzz0b libfreetype6 libfontconfig1 \
  libx11-6 libx11-xcb1 libxcb1 libxext6 libxrender1 libxi6 libxfixes3 libxdamage1 libxcomposite1 libxrandr2 \
  libxcursor1 libxinerama1 libxkbcommon0 libwayland-client0 libwayland-egl1 libwayland-cursor0 libasound2t64 \
  libexpat1 libfribidi0 libgpg-error0 libuuid1 >/dev/null
no_gtk_webkit
missing="$(missing_libs)"
[ -z "$missing" ] || fail "libraries still missing on the desktop base: $missing"

echo "==> launch with --smoke-test"
# Containers have no user namespaces for WebKit's bubblewrap sandbox.
APPIMAGE_EXTRACT_AND_RUN=1 WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1 \
  xvfb-run -a ./app.AppImage --smoke-test
echo "OK: the AppImage runs without GTK or WebKitGTK installed"
