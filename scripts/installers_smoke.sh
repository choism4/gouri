#!/usr/bin/env bash
# Builds every installer `gouri build` produces on this OS from a generated app, then installs
# it the way a user would, checks the installed tree, and uninstalls it:
#   Linux:   .deb (apt install / apt remove) and .AppImage (--appimage-extract, extract-and-run)
#   Windows: NSIS setup.exe (/S, uninstall.exe /S) and MSI (msiexec /i /qn, msiexec /x /qn)
#   macOS:   .dmg (hdiutil attach, copy the .app out, codesign --verify, detach)
# Each installer is also a signed updater artifact: latest.json and the signatures are checked
# with tauri-plugin-updater's code (tools/updater-reference) when cargo is available.
#
# The installed app is probed headlessly (GOURI_PROBE_RESOURCE makes it resolve a bundled
# resource through plugin:path|resolve_resource and print it). Launching it with --smoke-test
# opens a window, so that step runs only when GOURI_GUI_TESTS=1 (CI).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
export CGO_ENABLED=0

GOOS="$(go env GOOS)"
GOARCH="$(go env GOARCH)"
EXE=""
if [ "$GOOS" = windows ]; then
  EXE=".exe"
  # Native Windows tools get C:/... paths; Git Bash's /tmp-style paths only work inside bash.
  WORK="$(cd "$WORK" && pwd -W)"
  REPO_ROOT="$(cd "$REPO_ROOT" && pwd -W)"
fi
case "$GOARCH" in
  amd64) UARCH=x86_64 DEBARCH=amd64 AIARCH=amd64 WINARCH=x64 ;;
  arm64) UARCH=aarch64 DEBARCH=arm64 AIARCH=aarch64 WINARCH=arm64 ;;
  *) echo "unsupported GOARCH $GOARCH" >&2; exit 1 ;;
esac
PRODUCT="Inst Demo"
BIN="Inst-Demo"
VERSION="0.3.1"
GUI="${GOURI_GUI_TESTS:-}"
# WebView2 and WebKitGTK cold starts on CI runners take several seconds.
export GOURI_SMOKE_TIMEOUT=30s

fail() { echo "FAIL: $*" >&2; exit 1; }
# winenv NAME: a Windows environment variable as a POSIX path (Git Bash may rename variables).
winenv() { cygpath -u "$(MSYS_NO_PATHCONV=1 cmd.exe /d /c "echo %$1%" | tr -d '\r')"; }

echo "==> build gouri and a generated app"
(cd "$REPO_ROOT" && go build -o "$WORK/gouri$EXE" ./cmd/gouri)
"$WORK/gouri$EXE" init instdemo --dir "$WORK/app" --identifier com.example.instdemo --gouri-replace "$REPO_ROOT" >/dev/null
"$WORK/gouri$EXE" signer generate -w "$WORK/updater.key" -p smoke-pw --ci >/dev/null
PUBKEY="$(cat "$WORK/updater.key.pub")"
mkdir -p "$WORK/app/res"
echo "installed-resource-ok" > "$WORK/app/res/hello.txt"

python3 - "$WORK/app" "$PUBKEY" "$PRODUCT" "$VERSION" <<'EOF'
import json, re, sys
app, pubkey, product, version = sys.argv[1:5]
path = app + "/gouri.conf.json"
cfg = json.load(open(path))
cfg["productName"] = product
cfg["version"] = version
b = cfg.setdefault("bundle", {})
b["resources"] = {"res/hello.txt": "data/hello.txt"}
b["createUpdaterArtifacts"] = True
b["publisher"] = "Example Co"
b["shortDescription"] = "Installer smoke test"
cfg.setdefault("plugins", {})["updater"] = {"pubkey": pubkey, "endpoints": ["https://dl.example.com/latest.json"]}
json.dump(cfg, open(path, "w"), indent=2)

# Headless probe: resolve a resource through the real path plugin and print it.
main = app + "/main.go"
src = open(main).read()
probe = '''
	if probe := os.Getenv("GOURI_PROBE_RESOURCE"); probe != "" {
		pr := ipc.NewRouter()
		if err := plugin.RegisterAllOnRouter(pr, plugin.WithAppConfig(cfg)); err != nil {
			fmt.Println("register:", err)
			os.Exit(2)
		}
		args, _ := json.Marshal(map[string]string{"path": probe})
		resp := pr.Handle(context.Background(), core.InvokeRequest{ID: "probe", Cmd: "plugin:path|resolve_resource", Args: args})
		p, _ := resp.Data.(string)
		// resolve_directory(Resource) backs resourceDir()/resolveResource() in
		// @tauri-apps/api and the fs Resource base; it must agree with resolve_resource.
		dirArgs, _ := json.Marshal(map[string]any{"directory": 11, "path": probe})
		dirResp := pr.Handle(context.Background(), core.InvokeRequest{ID: "probe-dir", Cmd: "plugin:path|resolve_directory", Args: dirArgs})
		if d, _ := dirResp.Data.(string); d != p {
			fmt.Println("resolve_directory(Resource) disagrees:", d, dirResp.Error, "vs", p)
			os.Exit(4)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			fmt.Println("resolve_resource:", resp.Error, err)
			os.Exit(3)
		}
		fmt.Printf("%s\\n%s", p, data)
		os.Exit(0)
	}
'''
anchor = "\tcfg.Assets = distFS\n"
assert anchor in src
src = src.replace(anchor, anchor + probe, 1)
open(main, "w").write(src)
EOF

REF=""
if command -v cargo >/dev/null 2>&1; then
  echo "==> build the tauri-plugin-updater reference verifier"
  (cd "$REPO_ROOT/tools/updater-reference" && cargo build --quiet --release)
  REF="$REPO_ROOT/tools/updater-reference/target/release/updater-reference$EXE"
fi

case "$GOOS" in
  linux) BUNDLES=deb,appimage OS=linux ;;
  windows) BUNDLES=nsis,msi OS=windows ;;
  darwin) BUNDLES=dmg OS=darwin ;;
esac

echo "==> gouri build --bundles $BUNDLES"
(cd "$WORK/app" && TAURI_SIGNING_PRIVATE_KEY="$WORK/updater.key" TAURI_SIGNING_PRIVATE_KEY_PASSWORD=smoke-pw \
  "$WORK/gouri$EXE" build --bundles "$BUNDLES" --updater-base-url "https://dl.example.com/v$VERSION" --json > "$WORK/report.json")
OUT="$WORK/app/build"
cat "$WORK/app/build/latest.json"

# verify_ref <installer-kind> <artifact>: manifest lookup + signature with the upstream code.
verify_ref() {
  [ -n "$REF" ] || { echo "   (no cargo: reference check skipped for $1)"; return 0; }
  "$REF" "$OUT/latest.json" "$OS" "$UARCH" "$1" "$2" "$PUBKEY"
}
verify_sig() {
  [ -n "$REF" ] || return 0
  "$REF" verify "$1" "$1.sig" "$PUBKEY" "$VERSION"
}

probe_ok() {
  local out
  out="$(GOURI_PROBE_RESOURCE=data/hello.txt "$@")" || fail "resource probe exited non-zero: $out"
  echo "   probe: $(echo "$out" | head -1)"
  echo "$out" | grep -q "installed-resource-ok" || fail "resource probe output: $out"
  PROBE_DIR="$(echo "$out" | head -1)"
}

case "$GOOS" in
linux)
  DEB="$OUT/${PRODUCT}_${VERSION}_${DEBARCH}.deb"
  APPIMAGE="$OUT/${PRODUCT}_${VERSION}_${AIARCH}.AppImage"
  [ -f "$DEB" ] && [ -f "$APPIMAGE" ] || fail "installers missing: $(ls "$OUT")"
  verify_ref appimage "$APPIMAGE"
  verify_sig "$DEB"
  "$REF" "$OUT/latest.json" "$OS" "$UARCH" deb "$DEB" "$PUBKEY" 2>/dev/null && fail "linux-$UARCH must point at the AppImage" || true

  echo "==> .deb: inspect, install, probe, remove"
  dpkg-deb --info "$DEB"
  dpkg-deb --contents "$DEB"
  SUDO=""; [ "$(id -u)" = 0 ] || SUDO=sudo
  if [ -n "${GOURI_DEB_FORCE_DEPENDS:-}" ]; then
    $SUDO dpkg --force-depends -i "$DEB"
  else
    $SUDO apt-get install -y "$DEB"
  fi
  dpkg -s inst-demo | grep -q "Status: install ok installed" || fail "dpkg does not list inst-demo as installed"
  for f in "/usr/bin/$BIN" "/usr/lib/$PRODUCT/data/hello.txt" "/usr/share/applications/$BIN.desktop"; do
    [ -e "$f" ] || fail "missing $f"
  done
  if command -v desktop-file-validate >/dev/null; then desktop-file-validate "/usr/share/applications/$BIN.desktop"; fi
  probe_ok "/usr/bin/$BIN"
  [ "$PROBE_DIR" = "/usr/lib/$PRODUCT/data/hello.txt" ] || fail "resource_dir of the .deb install is $PROBE_DIR"
  if [ "$GUI" = 1 ]; then xvfb-run -a "/usr/bin/$BIN" --smoke-test; fi
  $SUDO dpkg --purge inst-demo
  [ ! -e "/usr/bin/$BIN" ] && [ ! -e "/usr/lib/$PRODUCT" ] || fail "files left after removal"

  echo "==> AppImage: extract, run extracted, extract-and-run"
  (cd "$WORK" && "$APPIMAGE" --appimage-extract >/dev/null)
  for f in AppRun "$BIN.desktop" "usr/bin/$BIN" "usr/lib/$PRODUCT/data/hello.txt"; do
    [ -e "$WORK/squashfs-root/$f" ] || fail "AppImage lacks $f"
  done
  probe_ok "$WORK/squashfs-root/AppRun"
  case "$PROBE_DIR" in "$WORK/squashfs-root/usr/lib/$PRODUCT/data/hello.txt") ;; *) fail "AppImage resource_dir: $PROBE_DIR" ;; esac
  APPIMAGE_EXTRACT_AND_RUN=1 probe_ok "$APPIMAGE"
  if [ "$GUI" = 1 ]; then APPIMAGE_EXTRACT_AND_RUN=1 xvfb-run -a "$APPIMAGE" --smoke-test; fi
  ;;

windows)
  SETUP="$OUT/${PRODUCT}_${VERSION}_${WINARCH}-setup.exe"
  MSI="$OUT/${PRODUCT}_${VERSION}_${WINARCH}_en-US.msi"
  [ -f "$SETUP" ] && [ -f "$MSI" ] || fail "installers missing: $(ls "$OUT")"
  verify_ref msi "$MSI"
  verify_sig "$SETUP"

  echo "==> NSIS: silent install, probe, registry, silent uninstall"
  # MSYS_NO_PATHCONV keeps Git Bash from turning /S, /v, /i ... into paths.
  MSYS_NO_PATHCONV=1 "$SETUP" /S
  INST="$(winenv LOCALAPPDATA)/$PRODUCT"
  [ -f "$INST/$BIN.exe" ] && [ -f "$INST/data/hello.txt" ] && [ -f "$INST/uninstall.exe" ] || fail "NSIS install tree: $(ls -R "$INST" 2>&1)"
  MSYS_NO_PATHCONV=1 reg query "HKCU\\Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\$PRODUCT" /v DisplayVersion | grep -q "$VERSION" || fail "uninstall key missing"
  [ -f "$(winenv APPDATA)/Microsoft/Windows/Start Menu/Programs/$PRODUCT.lnk" ] || fail "Start menu shortcut missing"
  probe_ok "$INST/$BIN.exe"
  if [ "$GUI" = 1 ]; then "$INST/$BIN.exe" --smoke-test; fi
  MSYS_NO_PATHCONV=1 "$INST/uninstall.exe" /S
  # The uninstaller copies itself to %TEMP% and returns before it finishes. Removing the
  # (by then empty) install directory is its last step, after the shortcut and the
  # registry keys, so the directory being gone means the uninstall has finished.
  for _ in $(seq 1 60); do [ -e "$INST" ] || break; sleep 1; done
  [ ! -e "$INST" ] || fail "NSIS uninstall left $(ls -R "$INST")"
  MSYS_NO_PATHCONV=1 reg query "HKCU\\Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\$PRODUCT" >/dev/null 2>&1 && fail "uninstall key left behind" || true

  echo "==> MSI: quiet install, probe, quiet uninstall"
  MSIW="$(cygpath -w "$MSI")"
  MSYS_NO_PATHCONV=1 msiexec /i "$MSIW" /qn /l*v "$(cygpath -w "$WORK/msi-install.log")" || { cat "$WORK/msi-install.log"; fail "msiexec /i"; }
  PF="$(winenv ProgramFiles)/$PRODUCT"
  [ -f "$PF/$BIN.exe" ] && [ -f "$PF/data/hello.txt" ] || fail "MSI install tree: $(ls -R "$PF" 2>&1)"
  probe_ok "$PF/$BIN.exe"
  if [ "$GUI" = 1 ]; then "$PF/$BIN.exe" --smoke-test; fi
  MSYS_NO_PATHCONV=1 msiexec /x "$MSIW" /qn /l*v "$(cygpath -w "$WORK/msi-remove.log")" || { cat "$WORK/msi-remove.log"; fail "msiexec /x"; }
  [ ! -e "$PF/$BIN.exe" ] || fail "MSI uninstall left files"

  echo "==> NSIS perMachine: rebuild, silent install (the runner is elevated), probe, uninstall"
  python3 - "$WORK/app/gouri.conf.json" <<'PYEOF'
import json, sys
cfg = json.load(open(sys.argv[1]))
cfg["bundle"].setdefault("windows", {})["nsis"] = {"installMode": "perMachine"}
json.dump(cfg, open(sys.argv[1], "w"), indent=2)
PYEOF
  (cd "$WORK/app" && TAURI_SIGNING_PRIVATE_KEY="$WORK/updater.key" TAURI_SIGNING_PRIVATE_KEY_PASSWORD=smoke-pw \
    "$WORK/gouri$EXE" build --bundles nsis >/dev/null)
  verify_sig "$SETUP"
  MSYS_NO_PATHCONV=1 "$SETUP" /S
  PM="$(winenv ProgramFiles)/$PRODUCT"
  [ -f "$PM/$BIN.exe" ] && [ -f "$PM/data/hello.txt" ] && [ -f "$PM/uninstall.exe" ] || fail "perMachine install tree: $(ls -R "$PM" 2>&1)"
  [ ! -e "$(winenv LOCALAPPDATA)/$PRODUCT/$BIN.exe" ] || fail "perMachine installed into LOCALAPPDATA"
  # Like tauri-bundler's, the x64 installer writes HKLM in the 64-bit view (SetRegView 64);
  # nothing may land in WOW6432Node, or Apps & features lists the app twice.
  MSYS_NO_PATHCONV=1 reg query "HKLM\\Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\$PRODUCT" /reg:64 /v DisplayVersion | grep -q "$VERSION" || fail "perMachine uninstall key missing from the 64-bit HKLM view"
  MSYS_NO_PATHCONV=1 reg query "HKLM\\Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\$PRODUCT" /reg:32 >/dev/null 2>&1 && fail "perMachine uninstall key written to WOW6432Node" || true
  MSYS_NO_PATHCONV=1 reg query "HKLM\\Software\\Example Co\\$PRODUCT" /reg:64 /ve | grep -qi "Program Files" || fail "perMachine install-dir key missing from the 64-bit HKLM view"
  [ -f "$(winenv ProgramData)/Microsoft/Windows/Start Menu/Programs/$PRODUCT.lnk" ] || fail "all-users Start menu shortcut missing"
  probe_ok "$PM/$BIN.exe"
  MSYS_NO_PATHCONV=1 "$PM/uninstall.exe" /S
  for _ in $(seq 1 60); do [ -e "$PM" ] || break; sleep 1; done
  [ ! -e "$PM" ] || fail "perMachine uninstall left $(ls -R "$PM")"
  MSYS_NO_PATHCONV=1 reg query "HKLM\\Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\$PRODUCT" /reg:64 >/dev/null 2>&1 && fail "perMachine uninstall key left behind" || true

  echo "==> MSI bundle.windows.wix.language [en-US, ko-KR]: one MSI per language (ICE-validated), install ko-KR"
  python3 - "$WORK/app/gouri.conf.json" <<'PYEOF'
import json, sys
cfg = json.load(open(sys.argv[1]))
cfg["bundle"].setdefault("windows", {})["wix"] = {"language": ["en-US", "ko-KR"]}
json.dump(cfg, open(sys.argv[1], "w"), indent=2)
PYEOF
  rm -f "$OUT"/*.msi
  (cd "$WORK/app" && TAURI_SIGNING_PRIVATE_KEY="$WORK/updater.key" TAURI_SIGNING_PRIVATE_KEY_PASSWORD=smoke-pw \
    "$WORK/gouri$EXE" build --bundles msi >/dev/null)
  KO="$OUT/${PRODUCT}_${VERSION}_${WINARCH}_ko-KR.msi"
  [ -f "$MSI" ] && [ -f "$KO" ] || fail "per-language MSIs missing: $(ls "$OUT")"
  verify_sig "$KO"
  # msi_property MSI NAME: a Property table value, read through the Windows Installer COM
  # API (it has no type library, so every call goes through InvokeMember).
  cat > "$WORK/msi-property.ps1" <<'PSEOF'
param([string]$Path, [string]$Name)
$ErrorActionPreference = 'Stop'
function Call($o, $m, $kind, $a) { $o.GetType().InvokeMember($m, $kind, $null, $o, $a) }
$i = New-Object -ComObject WindowsInstaller.Installer
$db = Call $i 'OpenDatabase' 'InvokeMethod' @($Path, 0)
$v = Call $db 'OpenView' 'InvokeMethod' @("SELECT Value FROM Property WHERE Property='$Name'")
Call $v 'Execute' 'InvokeMethod' $null | Out-Null
$r = Call $v 'Fetch' 'InvokeMethod' $null
if ($r -eq $null) { exit 1 }
Write-Output (Call $r 'StringData' 'GetProperty' @(1))
PSEOF
  msi_property() {
    MSYS_NO_PATHCONV=1 powershell -NoProfile -ExecutionPolicy Bypass -File "$(cygpath -w "$WORK/msi-property.ps1")" -Path "$(cygpath -w "$1")" -Name "$2" | tr -d '\r'
  }
  [ "$(msi_property "$MSI" ProductLanguage)" = 1033 ] || fail "en-US MSI ProductLanguage: $(msi_property "$MSI" ProductLanguage)"
  [ "$(msi_property "$KO" ProductLanguage)" = 1042 ] || fail "ko-KR MSI ProductLanguage: $(msi_property "$KO" ProductLanguage)"
  KOW="$(cygpath -w "$KO")"
  MSYS_NO_PATHCONV=1 msiexec /i "$KOW" /qn /l*v "$(cygpath -w "$WORK/msi-ko-install.log")" || { cat "$WORK/msi-ko-install.log"; fail "msiexec /i ko-KR"; }
  [ -f "$PF/$BIN.exe" ] && [ -f "$PF/data/hello.txt" ] || fail "ko-KR MSI install tree: $(ls -R "$PF" 2>&1)"
  probe_ok "$PF/$BIN.exe"
  MSYS_NO_PATHCONV=1 msiexec /x "$KOW" /qn /l*v "$(cygpath -w "$WORK/msi-ko-remove.log")" || { cat "$WORK/msi-ko-remove.log"; fail "msiexec /x ko-KR"; }
  [ ! -e "$PF/$BIN.exe" ] || fail "ko-KR MSI uninstall left files"
  ;;

darwin)
  DMG="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["dmgPath"])' "$WORK/report.json")"
  [ -f "$DMG" ] || fail "dmg missing"
  verify_ref app "$OUT/$PRODUCT.app.tar.gz"
  echo "==> .dmg: attach, copy the app out, verify, detach"
  MNT="$WORK/mnt"
  mkdir -p "$MNT"
  hdiutil attach -nobrowse -readonly -mountpoint "$MNT" "$DMG" >/dev/null
  trap 'hdiutil detach "$MNT" >/dev/null 2>&1 || true; rm -rf "$WORK"' EXIT
  [ -L "$MNT/Applications" ] || fail "dmg lacks the Applications link"
  mkdir -p "$WORK/Applications"
  ditto "$MNT/$PRODUCT.app" "$WORK/Applications/$PRODUCT.app"
  hdiutil detach "$MNT" >/dev/null
  codesign --verify --strict --deep "$WORK/Applications/$PRODUCT.app"
  [ -f "$WORK/Applications/$PRODUCT.app/Contents/Resources/data/hello.txt" ] || fail "resource missing from the installed app"
  probe_ok "$WORK/Applications/$PRODUCT.app/Contents/MacOS/$BIN"
  if [ "$GUI" = 1 ]; then "$WORK/Applications/$PRODUCT.app/Contents/MacOS/$BIN" --smoke-test; fi
  ;;
esac
echo "PASS: $BUNDLES installers built, installed, probed and removed"
