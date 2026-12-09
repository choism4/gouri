#!/usr/bin/env bash
# Runs inside a Fedora container (scripts/installers_smoke.sh starts it): installs the .rpm
# that `gouri build` wrote with dnf, which resolves its WebKitGTK and GTK soname requirements,
# checks the installed tree, probes the app headlessly, optionally launches it under Xvfb,
# and removes it again.
#   usage: rpm_install_smoke.sh <package.rpm> <productName> <binary> <package name>
set -euo pipefail
RPM="$1" PRODUCT="$2" BIN="$3" PKG="$4"
fail() { echo "FAIL: $*" >&2; exit 1; }

echo "==> rpm: query and check digests"
rpm -qip "$RPM"
rpm -qlvp "$RPM"
rpm -qp --requires "$RPM"
rpm -K "$RPM" | tee /dev/stderr | grep -q "digests OK" || fail "rpm -K"

echo "==> rpm: dnf install"
EXTRA=""
[ "${GOURI_GUI_TESTS:-}" = 1 ] && EXTRA="xorg-x11-server-Xvfb xorg-x11-xauth which"
# shellcheck disable=SC2086
dnf install -y -q "$RPM" $EXTRA
rpm -q "$PKG" || fail "rpm does not list $PKG as installed"
rpm -V "$PKG" || fail "rpm -V reports changed files right after install"
for f in "/usr/bin/$BIN" "/usr/lib/$PRODUCT/data/hello.txt" "/usr/share/applications/$PRODUCT.desktop"; do
  [ -e "$f" ] || fail "missing $f"
done
if command -v desktop-file-validate >/dev/null; then desktop-file-validate "/usr/share/applications/$PRODUCT.desktop"; fi

out="$(GOURI_PROBE_RESOURCE=data/hello.txt "/usr/bin/$BIN")" || fail "resource probe exited non-zero: $out"
echo "   probe: $(echo "$out" | head -1)"
echo "$out" | grep -q "installed-resource-ok" || fail "resource probe output: $out"
[ "$(echo "$out" | head -1)" = "/usr/lib/$PRODUCT/data/hello.txt" ] || fail "resource_dir of the .rpm install is $(echo "$out" | head -1)"
if [ "${GOURI_GUI_TESTS:-}" = 1 ]; then
  GOURI_SMOKE_TIMEOUT=60s xvfb-run -a "/usr/bin/$BIN" --smoke-test
fi

echo "==> rpm: dnf remove"
dnf remove -y -q "$PKG"
! rpm -q "$PKG" >/dev/null 2>&1 || fail "$PKG still installed"
[ ! -e "/usr/bin/$BIN" ] && [ ! -e "/usr/lib/$PRODUCT" ] && [ ! -e "/usr/share/applications/$PRODUCT.desktop" ] || fail "files left after removal: $(ls -R "/usr/lib/$PRODUCT" 2>&1)"
echo "rpm install smoke OK"
