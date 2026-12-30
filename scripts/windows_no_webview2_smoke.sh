#!/usr/bin/env bash
# Proves (or disproves) on a disposable Windows runner that Gouri installers
# bring in the Microsoft Edge WebView2 Runtime when it is truly absent:
#   1. Uninstall the runner's Evergreen WebView2 Runtime via its own setup.exe
#      (never by editing only the registry).
#   2. Check every registry `pv` value that cmd/gouri/nsis_template/includes/webview2.nsh
#      and cmd/gouri/wix_template/main.wxs read, check EdgeWebView\Application files,
#      and confirm the built app cannot pass --smoke-test without the runtime.
#   3. Test default (downloadBootstrapper), embedBootstrapper and offlineInstaller
#      for both NSIS and MSI, verifying each installs WebView2 and the installed app
#      passes --smoke-test.
#
# Fixed-version WebView2 runtimes (webviewInstallMode.type = "fixedRuntime") are not
# downloaded or run here because Microsoft does not provide a stable unversioned URL
# for a fixed-version archive.
#
# Intended for disposable CI runners only (GOURI_ALLOW_UNINSTALL_WEBVIEW2=1 and
# GOURI_GUI_TESTS=1).
set -euo pipefail

if [ "${GOURI_ALLOW_UNINSTALL_WEBVIEW2:-}" != "1" ]; then
  echo "FAIL: refusing to uninstall WebView2 without GOURI_ALLOW_UNINSTALL_WEBVIEW2=1" >&2
  exit 1
fi

if [ "${GOURI_GUI_TESTS:-}" != "1" ]; then
  echo "FAIL: GOURI_GUI_TESTS=1 is required to probe the installed app" >&2
  exit 1
fi

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
export CGO_ENABLED=0

GOOS="$(go env GOOS)"
if [ "$GOOS" != "windows" ]; then
  echo "FAIL: windows_no_webview2_smoke.sh runs only on Windows (got $GOOS)" >&2
  exit 1
fi
GOARCH="$(go env GOARCH)"
case "$GOARCH" in
  amd64) WINARCH=x64 ;;
  arm64) WINARCH=arm64 ;;
  *) echo "FAIL: unsupported GOARCH $GOARCH" >&2; exit 1 ;;
esac

WORK="$(cd "$WORK" && pwd -W)"
REPO_ROOT="$(cd "$REPO_ROOT" && pwd -W)"

PRODUCT="WV2 Demo"
BIN="WV2-Demo"
VERSION="0.3.1"
WVGUID='{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}'
export GOURI_SMOKE_TIMEOUT=30s

winenv() { cygpath -u "$(MSYS_NO_PATHCONV=1 cmd.exe /d /c "echo %$1%" | tr -d '\r')"; }

reg_pv() {
  local hive="$1" path="$2" view="${3:-}"
  local args=("$hive\\$path" /v pv)
  [ -n "$view" ] && args+=("$view")
  MSYS_NO_PATHCONV=1 reg query "${args[@]}" 2>/dev/null | awk '/REG_SZ/ {print $3}' | tr -d '\r' || true
}

# Print the exact registry values webview2.nsh and main.wxs check, plus EdgeWebView files.
show_webview2_state() {
  echo "   HKLM WOW6432Node pv (reg:64): '$(reg_pv HKLM "SOFTWARE\\WOW6432Node\\Microsoft\\EdgeUpdate\\Clients\\$WVGUID" /reg:64)'"
  echo "   HKLM native      pv (reg:64): '$(reg_pv HKLM "SOFTWARE\\Microsoft\\EdgeUpdate\\Clients\\$WVGUID" /reg:64)'"
  echo "   HKLM native      pv (reg:32): '$(reg_pv HKLM "SOFTWARE\\Microsoft\\EdgeUpdate\\Clients\\$WVGUID" /reg:32)'"
  echo "   HKCU             pv         : '$(reg_pv HKCU "SOFTWARE\\Microsoft\\EdgeUpdate\\Clients\\$WVGUID")'"
  for root in "C:/Program Files (x86)/Microsoft/EdgeWebView/Application" \
              "C:/Program Files/Microsoft/EdgeWebView/Application" \
              "$(winenv LOCALAPPDATA)/Microsoft/EdgeWebView/Application"; do
    if [ -d "$root" ]; then
      echo "   dir exists: $root"
      find "$root" -maxdepth 3 -name 'msedgewebview2.exe' 2>/dev/null | sed 's/^/     /' || true
    fi
  done
  MSYS_NO_PATHCONV=1 powershell -NoProfile -Command \
    'Get-Process -Name msedgewebview2 -ErrorAction SilentlyContinue | Select-Object Id, Path | Format-Table -AutoSize' \
    2>/dev/null | sed 's/^/   /' || true
}

any_webview2_pv() {
  local v1 v2 v3 v4
  v1="$(reg_pv HKLM "SOFTWARE\\WOW6432Node\\Microsoft\\EdgeUpdate\\Clients\\$WVGUID" /reg:64)"
  v2="$(reg_pv HKLM "SOFTWARE\\Microsoft\\EdgeUpdate\\Clients\\$WVGUID" /reg:64)"
  v3="$(reg_pv HKLM "SOFTWARE\\Microsoft\\EdgeUpdate\\Clients\\$WVGUID" /reg:32)"
  v4="$(reg_pv HKCU "SOFTWARE\\Microsoft\\EdgeUpdate\\Clients\\$WVGUID")"
  [ -n "$v1$v2$v3$v4" ]
}

any_webview2_binary() {
  for root in "C:/Program Files (x86)/Microsoft/EdgeWebView/Application" \
              "C:/Program Files/Microsoft/EdgeWebView/Application" \
              "$(winenv LOCALAPPDATA)/Microsoft/EdgeWebView/Application"; do
    if [ -d "$root" ] && [ -n "$(find "$root" -maxdepth 3 -name 'msedgewebview2.exe' 2>/dev/null)" ]; then
      return 0
    fi
  done
  return 1
}

uninstall_webview2() {
  echo "==> uninstall Evergreen WebView2 Runtime via setup.exe"
  MSYS_NO_PATHCONV=1 powershell -NoProfile -ExecutionPolicy Bypass -Command '
    $ErrorActionPreference = "Continue"
    Get-Process -Name msedgewebview2 -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
    $found = @()
    foreach ($base in @(
      "${env:ProgramFiles(x86)}\Microsoft\EdgeWebView\Application",
      "${env:ProgramFiles}\Microsoft\EdgeWebView\Application",
      "${env:LOCALAPPDATA}\Microsoft\EdgeWebView\Application"
    )) {
      if (Test-Path $base) {
        $found += Get-ChildItem -Path $base -Recurse -Filter setup.exe -ErrorAction SilentlyContinue |
          Where-Object { $_.Directory.Name -eq "Installer" }
      }
    }
    if ($found.Count -eq 0) {
      Write-Host "   no WebView2 Installer\setup.exe found"
      exit 0
    }
    foreach ($s in $found) {
      $isUser = $s.FullName.StartsWith($env:LOCALAPPDATA, [System.StringComparison]::OrdinalIgnoreCase)
      $args = @("--uninstall", "--msedgewebview", "--verbose-logging", "--force-uninstall")
      if (-not $isUser) { $args += "--system-level" }
      # EdgeUpdate can hold the Chromium setup singleton (exit code 60) briefly after an install.
      for ($attempt = 1; $attempt -le 12; $attempt++) {
        Write-Host "   running $($s.FullName) $($args -join " ") (attempt $attempt)"
        $p = Start-Process -FilePath $s.FullName -ArgumentList $args -Wait -PassThru -NoNewWindow
        Write-Host "   exit code: $($p.ExitCode)"
        if ($p.ExitCode -ne 60) { break }
        Get-Process -Name setup,MicrosoftEdgeUpdate -ErrorAction SilentlyContinue |
          Select-Object Id, Name, Path | Format-Table -AutoSize
        Start-Sleep -Seconds 5
      }
    }
    # Give EdgeUpdate a moment to flush registry and files.
    Start-Sleep -Seconds 3
  '
}

ensure_webview2_absent() {
  uninstall_webview2
  show_webview2_state
  if any_webview2_pv; then
    echo "FAIL: WebView2 registry pv value is still present after official uninstall" >&2
    return 1
  fi
  if any_webview2_binary; then
    echo "FAIL: msedgewebview2.exe is still present after official uninstall" >&2
    return 1
  fi
  echo "   confirmed: WebView2 registry pv values and msedgewebview2.exe are absent"
}

forget_install_dir() {
  for root in HKCU HKLM; do
    MSYS_NO_PATHCONV=1 reg delete "$root\\Software\\Example Co\\$PRODUCT" /f /reg:64 >/dev/null 2>&1 || true
  done
}

dump_msi_log_tail() {
  local log="$1"
  if [ -f "$log" ]; then
    echo "--- MSI log tail ($log) ---"
    MSYS_NO_PATHCONV=1 powershell -NoProfile -Command \
      "Get-Content -Path '$(cygpath -w "$log")' -Tail 80" 2>/dev/null || true
    echo "--- end MSI log tail ---"
  fi
}

probe_app_smoke() {
  local exe="$1"
  local out rc=0
  out="$(timeout 45s env GOURI_SMOKE_TIMEOUT=30s "$exe" --smoke-test 2>&1)" || rc=$?
  echo "   smoke rc=$rc"
  echo "$out" | sed 's/^/     /'
  if [ "$rc" -ne 0 ]; then
    return 1
  fi
  echo "$out" | grep -q '"smoke.pass"'
}

echo "==> build gouri and generate smoke app"
(cd "$REPO_ROOT" && go build -o "$WORK/gouri.exe" ./cmd/gouri)
"$WORK/gouri.exe" init wv2demo --dir "$WORK/app" --identifier com.example.wv2demo --gouri-replace "$REPO_ROOT" >/dev/null

configure_mode() {
  local mode="$1"
  python3 - "$WORK/app/gouri.conf.json" "$PRODUCT" "$VERSION" "$mode" <<'PYEOF'
import json, sys
path, product, version, mode = sys.argv[1:]
cfg = json.load(open(path))
cfg["productName"] = product
cfg["version"] = version
b = cfg.setdefault("bundle", {})
b["publisher"] = "Example Co"
b["shortDescription"] = "WebView2 absent installer test"
w = b.setdefault("windows", {})
if mode == "default":
    w.pop("webviewInstallMode", None)
else:
    w["webviewInstallMode"] = {"type": mode}
json.dump(cfg, open(path, "w"), indent=2)
PYEOF
}

mkdir -p "$WORK/out"
for mode in default embedBootstrapper offlineInstaller; do
  echo "==> build NSIS and MSI for mode=$mode"
  configure_mode "$mode"
  rm -rf "$WORK/app/build"
  (cd "$WORK/app" && "$WORK/gouri.exe" build --bundles nsis,msi >/dev/null)
  mkdir -p "$WORK/out/$mode"
  cp "$WORK/app/build/${PRODUCT}_${VERSION}_${WINARCH}-setup.exe" "$WORK/out/$mode/"
  cp "$WORK/app/build/${PRODUCT}_${VERSION}_${WINARCH}_en-US.msi" "$WORK/out/$mode/"
  ls -lh "$WORK/out/$mode/"
done

mkdir -p "$WORK/standalone"
cp "$WORK/app/build/$BIN.exe" "$WORK/standalone/$BIN.exe"

echo "==> initial WebView2 state"
show_webview2_state

echo "==> remove WebView2 and confirm absence"
if ! ensure_webview2_absent; then
  echo "RESULT: WebView2 Runtime could NOT be made absent on this runner." >&2
  exit 1
fi

echo "==> verify standalone app CANNOT start without WebView2"
neg_rc=0
neg_out="$(timeout 30s env GOURI_SMOKE_TIMEOUT=10s "$WORK/standalone/$BIN.exe" --smoke-test 2>&1)" || neg_rc=$?
echo "   standalone smoke rc=$neg_rc"
echo "$neg_out" | sed 's/^/     /'
if [ "$neg_rc" -eq 0 ] || echo "$neg_out" | grep -q '"smoke.pass"'; then
  echo "FAIL: app passed --smoke-test even though WebView2 was uninstalled!" >&2
  exit 1
fi
echo "   confirmed: app failed to start without WebView2"

RESULTS=()
FAILURES=0

record() {
  local label="$1" status="$2" detail="$3"
  RESULTS+=("$status | $label | $detail")
  if [ "$status" = "FAIL" ]; then
    FAILURES=$((FAILURES + 1))
  fi
}

cleanup_nsis() {
  local inst="$1"
  if [ -f "$inst/uninstall.exe" ]; then
    MSYS_NO_PATHCONV=1 "$inst/uninstall.exe" /S || true
    for _ in $(seq 1 60); do
      [ ! -e "$inst" ] && break
      sleep 1
    done
  fi
  forget_install_dir
}

test_nsis_mode() {
  local mode="$1"
  local setup="$WORK/out/$mode/${PRODUCT}_${VERSION}_${WINARCH}-setup.exe"
  local inst
  inst="$(winenv LOCALAPPDATA)/$PRODUCT"
  echo ""
  echo "=========================================="
  echo "==> TEST NSIS mode=$mode"
  echo "=========================================="
  if ! ensure_webview2_absent; then
    record "NSIS $mode" "FAIL" "could not uninstall WebView2 before test"
    return
  fi
  forget_install_dir
  local rc=0
  local t0 t1
  t0="$(date +%s)"
  MSYS_NO_PATHCONV=1 "$setup" /S || rc=$?
  t1="$(date +%s)"
  echo "   installer exit code=$rc elapsed=$((t1 - t0))s"
  if [ "$rc" -ne 0 ]; then
    record "NSIS $mode" "FAIL" "setup.exe /S exited $rc"
    cleanup_nsis "$inst"
    return
  fi
  show_webview2_state
  if ! any_webview2_pv; then
    record "NSIS $mode" "FAIL" "WebView2 pv still empty after install"
    cleanup_nsis "$inst"
    return
  fi
  if [ ! -f "$inst/$BIN.exe" ]; then
    record "NSIS $mode" "FAIL" "missing $inst/$BIN.exe after install"
    cleanup_nsis "$inst"
    return
  fi
  if ! probe_app_smoke "$inst/$BIN.exe"; then
    record "NSIS $mode" "FAIL" "installed app failed --smoke-test"
    cleanup_nsis "$inst"
    return
  fi
  cleanup_nsis "$inst"
  record "NSIS $mode" "PASS" "installed WebView2 and passed --smoke-test ($((t1 - t0))s)"
}

test_msi_mode() {
  local mode="$1"
  local msi="$WORK/out/$mode/${PRODUCT}_${VERSION}_${WINARCH}_en-US.msi"
  local msiw log pf
  msiw="$(cygpath -w "$msi")"
  log="$WORK/msi-${mode}-install.log"
  pf="$(winenv ProgramFiles)/$PRODUCT"
  echo ""
  echo "=========================================="
  echo "==> TEST MSI mode=$mode"
  echo "=========================================="
  if ! ensure_webview2_absent; then
    record "MSI $mode" "FAIL" "could not uninstall WebView2 before test"
    return
  fi
  forget_install_dir
  local rc=0
  local t0 t1
  t0="$(date +%s)"
  MSYS_NO_PATHCONV=1 msiexec /i "$msiw" /qn /l*v "$(cygpath -w "$log")" || rc=$?
  t1="$(date +%s)"
  echo "   msiexec /i exit code=$rc elapsed=$((t1 - t0))s"
  if [ "$rc" -ne 0 ]; then
    dump_msi_log_tail "$log"
    record "MSI $mode" "FAIL" "msiexec /i exited $rc"
    MSYS_NO_PATHCONV=1 msiexec /x "$msiw" /qn >/dev/null 2>&1 || true
    return
  fi
  show_webview2_state
  if ! any_webview2_pv; then
    dump_msi_log_tail "$log"
    record "MSI $mode" "FAIL" "WebView2 pv still empty after install"
    MSYS_NO_PATHCONV=1 msiexec /x "$msiw" /qn >/dev/null 2>&1 || true
    return
  fi
  if [ ! -f "$pf/$BIN.exe" ]; then
    dump_msi_log_tail "$log"
    record "MSI $mode" "FAIL" "missing $pf/$BIN.exe after install"
    MSYS_NO_PATHCONV=1 msiexec /x "$msiw" /qn >/dev/null 2>&1 || true
    return
  fi
  if ! probe_app_smoke "$pf/$BIN.exe"; then
    record "MSI $mode" "FAIL" "installed app failed --smoke-test"
    MSYS_NO_PATHCONV=1 msiexec /x "$msiw" /qn >/dev/null 2>&1 || true
    return
  fi
  MSYS_NO_PATHCONV=1 msiexec /x "$msiw" /qn /l*v "$(cygpath -w "$WORK/msi-${mode}-remove.log")" || true
  record "MSI $mode" "PASS" "installed WebView2 and passed --smoke-test ($((t1 - t0))s)"
}

for mode in default embedBootstrapper offlineInstaller; do
  test_nsis_mode "$mode"
  test_msi_mode "$mode"
done

echo ""
echo "=========================================="
echo "==> SUMMARY"
echo "=========================================="
for r in "${RESULTS[@]}"; do
  echo "   $r"
done
echo "   NOTE | fixedRuntime | not run (no unversioned official download URL)"

if [ "$FAILURES" -ne 0 ]; then
  echo "FAIL: $FAILURES mode(s) failed" >&2
  exit 1
fi
echo "PASS: all tested WebView2-absent install modes succeeded"
