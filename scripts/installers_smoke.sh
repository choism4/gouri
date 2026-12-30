#!/usr/bin/env bash
# Builds every installer `gouri build` produces on this OS from a generated app, then installs
# it the way a user would, checks the installed tree, and uninstalls it:
#   Linux:   .deb (apt install / apt remove), .rpm (dnf install / dnf remove in a Fedora
#            container, see rpm_install_smoke.sh) and .AppImage (--appimage-extract, extract-and-run)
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

python3 - "$WORK/app" "$PUBKEY" "$PRODUCT" "$VERSION" "$REPO_ROOT" <<'EOF'
import json, os, re, shutil, sys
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
if sys.platform == "darwin" and os.getenv("CI") == "true":
    icons = sys.argv[5] + "/e2e/parity/app/src-tauri/icons/"
    shutil.copyfile(icons + "128x128.png", app + "/paper.png")
    shutil.copyfile(icons + "icon.icns", app + "/volume.icns")
    b["icon"] = ["volume.icns"]
    b.setdefault("macOS", {})["dmg"] = {
        "background": "paper.png", "windowSize": {"width": 710, "height": 445},
        "appPosition": {"x": 157, "y": 206}, "applicationFolderPosition": {"x": 520, "y": 212},
    }
# bundle.linux.appimage.files: an extra file placed in the AppImage (Tauri semantics).
b.setdefault("linux", {})["appimage"] = {"files": {"/usr/share/inst-demo/extra.txt": "res/hello.txt"}}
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
  linux) BUNDLES=deb,rpm,appimage OS=linux ;;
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
  RPM="$OUT/${PRODUCT}-${VERSION}-1.${UARCH}.rpm"
  [ -f "$DEB" ] && [ -f "$RPM" ] && [ -f "$APPIMAGE" ] || fail "installers missing: $(ls "$OUT")"
  verify_ref appimage "$APPIMAGE"
  verify_sig "$DEB"
  verify_sig "$RPM"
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
  for f in "/usr/bin/$BIN" "/usr/lib/$PRODUCT/data/hello.txt" "/usr/share/applications/$PRODUCT.desktop"; do
    [ -e "$f" ] || fail "missing $f"
  done
  if command -v desktop-file-validate >/dev/null; then desktop-file-validate "/usr/share/applications/$PRODUCT.desktop"; fi
  probe_ok "/usr/bin/$BIN"
  [ "$PROBE_DIR" = "/usr/lib/$PRODUCT/data/hello.txt" ] || fail "resource_dir of the .deb install is $PROBE_DIR"
  if [ "$GUI" = 1 ]; then xvfb-run -a "/usr/bin/$BIN" --smoke-test; fi
  $SUDO dpkg --purge inst-demo
  [ ! -e "/usr/bin/$BIN" ] && [ ! -e "/usr/lib/$PRODUCT" ] || fail "files left after removal"

  echo "==> .rpm: install, probe and remove in a Fedora container"
  if command -v docker >/dev/null 2>&1; then
    # Docker's seccomp profile blocks the user namespaces WebKitGTK's bubblewrap sandbox
    # needs, so the container run of --smoke-test turns the web process sandbox off.
    docker run --rm -e GOURI_GUI_TESTS="$GUI" -e WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1 \
      -v "$OUT:/pkgs:ro" -v "$REPO_ROOT/scripts:/scripts:ro" \
      "${GOURI_RPM_IMAGE:-fedora:44}" bash /scripts/rpm_install_smoke.sh "/pkgs/$(basename "$RPM")" "$PRODUCT" "$BIN" inst-demo
  elif [ -n "${CI:-}" ]; then
    fail "docker is needed to install the .rpm in a Fedora container"
  else
    echo "   (no docker: .rpm install skipped)"
  fi

  echo "==> AppImage: extract, run extracted, extract-and-run"
  (cd "$WORK" && "$APPIMAGE" --appimage-extract >/dev/null)
  for f in AppRun "$PRODUCT.desktop" "usr/bin/$BIN" "usr/lib/$PRODUCT/data/hello.txt" usr/share/inst-demo/extra.txt \
    usr/lib/libgtk-3.so.0 usr/lib/libwebkit2gtk-4.1.so.0 usr/lib/gtk-3.0 usr/share/glib-2.0/schemas; do
    [ -e "$WORK/squashfs-root/$f" ] || fail "AppImage lacks $f"
  done
  ls "$WORK"/squashfs-root/usr/lib/*/webkit2gtk-4.1/WebKitWebProcess >/dev/null || fail "AppImage lacks WebKitWebProcess"
  echo "   AppImage carries $(find "$WORK/squashfs-root/usr/lib" -name '*.so*' | wc -l) libraries, $(du -sh "$APPIMAGE" | cut -f1)"
  probe_ok "$WORK/squashfs-root/AppRun"
  case "$PROBE_DIR" in "$WORK/squashfs-root/usr/lib/$PRODUCT/data/hello.txt") ;; *) fail "AppImage resource_dir: $PROBE_DIR" ;; esac
  APPIMAGE_EXTRACT_AND_RUN=1 probe_ok "$APPIMAGE"
  if [ "$GUI" = 1 ]; then APPIMAGE_EXTRACT_AND_RUN=1 xvfb-run -a "$APPIMAGE" --smoke-test; fi
  if [ "$GUI" = 1 ] && [ -n "${GOURI_APPIMAGE_CLEAN_IMAGE:-}" ]; then
    # An AppImage runs on distributions with the build host's glibc or newer (as Tauri's
    # does), so "host-release" means the official image of the build host's own release.
    if [ "$GOURI_APPIMAGE_CLEAN_IMAGE" = host-release ]; then
      GOURI_APPIMAGE_CLEAN_IMAGE="$(. /etc/os-release && echo "$ID:$VERSION_ID")"
    fi
    echo "==> AppImage: launch in a clean $GOURI_APPIMAGE_CLEAN_IMAGE container without GTK or WebKitGTK"
    cp "$APPIMAGE" "$WORK/clean.AppImage"
    docker run --rm -v "$WORK:/w:ro" -v "$REPO_ROOT/scripts/appimage_clean_launch.sh:/launch.sh:ro" \
      -v "$REPO_ROOT/cmd/gouri/appimage_excludelist.txt:/excludelist:ro" -e GOURI_SMOKE_TIMEOUT \
      "$GOURI_APPIMAGE_CLEAN_IMAGE" bash /launch.sh /w/clean.AppImage /excludelist
  fi
  ;;

windows)
  # report_nsis_leftovers INSTDIR SHORTCUT KEY VIEW: only called after the silent
  # uninstall wait expires with something left behind. Prints RestartManager holders
  # for leftover files, matching processes (app, uninstaller copy, msedgewebview2),
  # and whether the shortcut and registry key remain.
  report_nsis_leftovers() {
    local inst="$1" sm="$2" key="$3" view="$4"
    echo "==> NSIS uninstall leftover diagnostics" >&2
    if [ -e "$inst" ]; then
      echo "  install dir remains: $inst" >&2
    else
      echo "  install dir removed: $inst" >&2
    fi
    if [ -e "$sm" ]; then
      echo "  Start menu shortcut remains: $sm" >&2
    else
      echo "  Start menu shortcut removed: $sm" >&2
    fi
    if MSYS_NO_PATHCONV=1 reg query "$key" $view >/dev/null 2>&1; then
      echo "  uninstall registry key remains: $key ($view)" >&2
    else
      echo "  uninstall registry key removed: $key ($view)" >&2
    fi
    cat > "$WORK/nsis-leftovers.ps1" <<'PSEOF'
param([string]$Inst, [string]$Shortcut, [string]$BinName)
$ErrorActionPreference = 'Continue'
Add-Type -TypeDefinition @"
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
public class GouriRmCheck {
  [StructLayout(LayoutKind.Sequential)]
  public struct RM_UNIQUE_PROCESS {
    public int dwProcessId;
    public System.Runtime.InteropServices.ComTypes.FILETIME ProcessStartTime;
  }
  [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
  public struct RM_PROCESS_INFO {
    public RM_UNIQUE_PROCESS Process;
    [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 256)] public string strAppName;
    [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 64)] public string strServiceShortName;
    public int ApplicationType;
    public uint AppStatus;
    public uint TSSessionId;
    [MarshalAs(UnmanagedType.Bool)] public bool bRestartable;
  }
  [DllImport("rstrtmgr.dll", CharSet = CharSet.Unicode)]
  static extern int RmStartSession(out uint pSessionHandle, int dwSessionFlags, string strSessionKey);
  [DllImport("rstrtmgr.dll")]
  static extern int RmEndSession(uint pSessionHandle);
  [DllImport("rstrtmgr.dll", CharSet = CharSet.Unicode)]
  static extern int RmRegisterResources(uint pSessionHandle, uint nFiles, string[] rgsFilenames, uint nApplications, IntPtr rgApplications, uint nServices, string[] rgsServiceNames);
  [DllImport("rstrtmgr.dll")]
  static extern int RmGetList(uint dwSessionHandle, out uint pnProcInfoNeeded, ref uint pnProcInfo, [In, Out] RM_PROCESS_INFO[] rgAffectedApps, ref uint lpdwRebootReasons);
  public static string[] WhoLocks(string path) {
    uint handle;
    if (RmStartSession(out handle, 0, Guid.NewGuid().ToString()) != 0) return new[] { "RmStartSession failed" };
    try {
      if (RmRegisterResources(handle, 1, new[] { path }, 0, IntPtr.Zero, 0, null) != 0) return new[] { "RmRegisterResources failed" };
      uint need = 0, count = 0, reasons = 0;
      int res = RmGetList(handle, out need, ref count, null, ref reasons);
      if (res == 0) return new[] { "no RestartManager holders (reasons=" + reasons + ")" };
      if (res != 234) return new[] { "RmGetList rc=" + res };
      var info = new RM_PROCESS_INFO[need];
      count = need;
      res = RmGetList(handle, out need, ref count, info, ref reasons);
      if (res != 0) return new[] { "RmGetList(fill) rc=" + res };
      var list = new List<string>();
      list.Add("reasons=" + reasons);
      for (int i = 0; i < count; i++) {
        list.Add("pid=" + info[i].Process.dwProcessId + " name=" + info[i].strAppName + " svc=" + info[i].strServiceShortName + " type=" + info[i].ApplicationType);
      }
      return list.ToArray();
    } finally {
      RmEndSession(handle);
    }
  }
}
"@
$targets = @()
if (Test-Path -LiteralPath $Inst) {
  Get-ChildItem -LiteralPath $Inst -Recurse -File -Force -ErrorAction SilentlyContinue | ForEach-Object { $targets += $_.FullName }
}
if (Test-Path -LiteralPath $Shortcut) {
  $targets += $Shortcut
}
if ($targets.Count -eq 0) {
  [Console]::Error.WriteLine("  RestartManager: no leftover files to inspect")
} else {
  foreach ($t in $targets) {
    [Console]::Error.WriteLine("  RestartManager for ${t}:")
    foreach ($line in [GouriRmCheck]::WhoLocks($t)) {
      [Console]::Error.WriteLine("    $line")
    }
  }
}
[Console]::Error.WriteLine("  processes (app / uninstaller copy / msedgewebview2):")
$procs = Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object {
  $_.Name -like "*$BinName*" -or
  $_.Name -match "^(Au_|Un_|uninstall|msedgewebview2)" -or
  ($_.ExecutablePath -and ($_.ExecutablePath -like "*~nsu*" -or $_.ExecutablePath -like "$Inst*"))
}
if (-not $procs) {
  [Console]::Error.WriteLine("    (none)")
} else {
  foreach ($p in $procs) {
    [Console]::Error.WriteLine("    pid=$($p.ProcessId) ppid=$($p.ParentProcessId) name=$($p.Name) path=$($p.ExecutablePath)")
  }
}
PSEOF
    MSYS_NO_PATHCONV=1 powershell -NoProfile -ExecutionPolicy Bypass -File "$(cygpath -w "$WORK/nsis-leftovers.ps1")" \
      -Inst "$(cygpath -w "$inst")" -Shortcut "$(cygpath -w "$sm")" -BinName "$BIN" || true
  }

  # nsis_cycle FLAG INSTDIR HIVE SHORTCUTROOT: silent install (with FLAG), check the tree,
  # registry and Start menu shortcut, probe, silent uninstall and check nothing is left.
  nsis_cycle() {
    local flag="$1" inst="$2" hive="$3" smroot="$4" key sm view=""
    key="$hive\\Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\$PRODUCT"
    sm="$smroot/Microsoft/Windows/Start Menu/Programs/$PRODUCT.lnk"
    # Like tauri-bundler's, the x64 installer writes HKLM in the 64-bit view (SetRegView 64);
    # nothing may land in WOW6432Node, or Apps & features lists the app twice.
    [ "$hive" = HKLM ] && view=/reg:64
    # MSYS_NO_PATHCONV keeps Git Bash from turning /S, /v, /i ... into paths.
    MSYS_NO_PATHCONV=1 "$SETUP" /S $flag
    [ -f "$inst/$BIN.exe" ] && [ -f "$inst/data/hello.txt" ] && [ -f "$inst/uninstall.exe" ] || fail "NSIS $flag install tree: $(ls -R "$inst" 2>&1)"
    MSYS_NO_PATHCONV=1 reg query "$key" $view /v DisplayVersion | grep -q "$VERSION" || fail "NSIS $flag uninstall key missing from $hive"
    if [ "$hive" = HKLM ]; then
      MSYS_NO_PATHCONV=1 reg query "$key" /reg:32 >/dev/null 2>&1 && fail "NSIS $flag uninstall key written to WOW6432Node" || true
      [ ! -e "$(winenv LOCALAPPDATA)/$PRODUCT/$BIN.exe" ] || fail "NSIS $flag per-machine install went to LOCALAPPDATA"
    else
      MSYS_NO_PATHCONV=1 reg query "HKLM\\Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\$PRODUCT" /reg:64 >/dev/null 2>&1 && fail "NSIS $flag per-user install wrote HKLM" || true
    fi
    [ -f "$sm" ] || fail "NSIS $flag Start menu shortcut missing"
    probe_ok "$inst/$BIN.exe"
    if [ "$GUI" = 1 ]; then "$inst/$BIN.exe" --smoke-test; fi
    MSYS_NO_PATHCONV=1 "$inst/uninstall.exe" /S
    # The uninstaller copies itself to %TEMP% and returns before it finishes; tauri-bundler's
    # removes the install directory before the shortcuts and registry keys, so wait for all.
    for _ in $(seq 1 90); do
      if [ ! -e "$inst" ] && [ ! -e "$sm" ] &&
        ! MSYS_NO_PATHCONV=1 reg query "$key" $view >/dev/null 2>&1; then break; fi
      sleep 1
    done
    if [ -e "$inst" ] || [ -e "$sm" ] || MSYS_NO_PATHCONV=1 reg query "$key" $view >/dev/null 2>&1; then
      report_nsis_leftovers "$inst" "$sm" "$key" "$view"
    fi
    [ ! -e "$inst" ] || fail "NSIS $flag uninstall left $(ls -R "$inst")"
    [ ! -e "$sm" ] || fail "NSIS $flag uninstall left the Start menu shortcut"
    MSYS_NO_PATHCONV=1 reg query "$key" $view >/dev/null 2>&1 && fail "NSIS $flag uninstall key left behind" || true
  }

  SETUP="$OUT/${PRODUCT}_${VERSION}_${WINARCH}-setup.exe"
  MSI="$OUT/${PRODUCT}_${VERSION}_${WINARCH}_en-US.msi"
  [ -f "$SETUP" ] && [ -f "$MSI" ] || fail "installers missing: $(ls "$OUT")"
  verify_ref msi "$MSI"
  verify_sig "$SETUP"

  echo "==> NSIS: silent install, probe, registry, silent uninstall"
  nsis_cycle "" "$(winenv LOCALAPPDATA)/$PRODUCT" HKCU "$(winenv APPDATA)"

  # The NSIS uninstaller keeps the folder of the application in the registry, and the MSI installs there again: both
  # templates are tauri-bundler's.
  forget_install_dir() {
    for root in HKCU HKLM; do
      MSYS_NO_PATHCONV=1 reg delete "$root\\Software\\Example Co\\$PRODUCT" /f /reg:64 >/dev/null 2>&1 || true
    done
  }
  echo "==> MSI: quiet install, probe, quiet uninstall"
  forget_install_dir
  MSIW="$(cygpath -w "$MSI")"
  MSYS_NO_PATHCONV=1 msiexec /i "$MSIW" /qn /l*v "$(cygpath -w "$WORK/msi-install.log")" || { cat "$WORK/msi-install.log"; fail "msiexec /i"; }
  PF="$(winenv ProgramFiles)/$PRODUCT"
  [ -f "$PF/$BIN.exe" ] && [ -f "$PF/data/hello.txt" ] || fail "MSI install tree: $(ls -R "$PF" 2>&1)"
  probe_ok "$PF/$BIN.exe"
  if [ "$GUI" = 1 ]; then "$PF/$BIN.exe" --smoke-test; fi
  MSYS_NO_PATHCONV=1 msiexec /x "$MSIW" /qn /l*v "$(cygpath -w "$WORK/msi-remove.log")" || { cat "$WORK/msi-remove.log"; fail "msiexec /x"; }
  [ ! -e "$PF/$BIN.exe" ] || fail "MSI uninstall left files"

  for mode in perMachine both; do
    echo "==> NSIS installMode $mode: rebuild, silent installs, probe, uninstall"
    python3 - "$WORK/app/gouri.conf.json" "$mode" <<'PYEOF'
import json, sys
cfg = json.load(open(sys.argv[1]))
cfg["bundle"].setdefault("windows", {})["nsis"] = {"installMode": sys.argv[2]}
json.dump(cfg, open(sys.argv[1], "w"), indent=2)
PYEOF
    (cd "$WORK/app" && TAURI_SIGNING_PRIVATE_KEY="$WORK/updater.key" TAURI_SIGNING_PRIVATE_KEY_PASSWORD=smoke-pw \
      "$WORK/gouri$EXE" build --bundles nsis >/dev/null)
    verify_sig "$SETUP"
    if [ "$mode" = perMachine ]; then
      nsis_cycle "" "$(winenv ProgramFiles)/$PRODUCT" HKLM "$(winenv ProgramData)"
    else
      # installMode both: the install-mode page's choice, made on the command line.
      # NSIS's MultiUser.nsh installs per-user into FOLDERID_UserProgramFiles.
      nsis_cycle /CURRENTUSER "$(winenv LOCALAPPDATA)/Programs/$PRODUCT" HKCU "$(winenv APPDATA)"
      nsis_cycle /ALLUSERS "$(winenv ProgramFiles)/$PRODUCT" HKLM "$(winenv ProgramData)"
    fi
  done

  forget_install_dir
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
  if [ "${CI:-}" = true ]; then
    arch=x64
    if [ "$GOARCH" = arm64 ]; then arch=aarch64; fi
    [ "$(basename "$DMG")" = "${PRODUCT}_${VERSION}_$arch.dmg" ] || fail "unexpected dmg name"
    cmp "$WORK/app/paper.png" "$MNT/.background/paper.png" || fail "dmg background"
    cmp "$WORK/app/volume.icns" "$MNT/.VolumeIcon.icns" || fail "dmg volume icon"
    [ "$(GetFileInfo -aC "$MNT")" = 1 ] || fail "dmg custom icon flag"
    [ "$(GetFileInfo -c "$MNT/.VolumeIcon.icns")" = '"icnC"' ] || fail "dmg icon creator"
    python3 - "$MNT" "$PRODUCT.app" <<'PYDMG'
import os, sys
root, app = sys.argv[1:]
if os.readlink(os.path.join(root, "Applications")) != "/Applications":
    raise SystemExit("wrong Applications target")
for item in (".", app, ".background/paper.png", ".VolumeIcon.icns"):
    if os.stat(os.path.join(root, item)).st_mode & 0o022:
        raise SystemExit(f"group or world writable on disk image: {item}")
PYDMG
  fi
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
