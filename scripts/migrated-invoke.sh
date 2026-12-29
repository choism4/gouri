#!/usr/bin/env bash
# Called by the desktop CI jobs inside their interactive test display.
set -euo pipefail
CGO_ENABLED=0 go test -count=1 -timeout 5m -v -run '^Test(GeneratedCommandChannel|MigratedInvokeWebview|MigratedCore13Webview|MigratedChildWebviews|MigratedWindowSetup|MigratedDesktopStartup|MigratedAppMenu|MigratedTraySetup|MigratedNativeListeners)$' ./pkg/migrate 2>&1 | tee migrated-invoke.log
# A skipped test, including the live subtest, supplies no comparison.
grep -q -- '--- PASS: TestGeneratedCommandChannel/Webview ' migrated-invoke.log
grep -q -- '--- PASS: TestMigratedInvokeWebview ' migrated-invoke.log
grep -Fq -- '--- PASS: TestMigratedNativeListeners/2.12.7 ' migrated-invoke.log
grep -Fq -- '--- PASS: TestMigratedNativeListeners/2.13.1 ' migrated-invoke.log
if [[ $(go env GOOS) == linux ]]; then
  grep -q -- '--- PASS: TestMigratedCore13Webview ' migrated-invoke.log
  grep -Fq -- '--- PASS: TestMigratedChildWebviews/2.12.7 ' migrated-invoke.log
  grep -Fq -- '--- PASS: TestMigratedChildWebviews/2.13.1 ' migrated-invoke.log
  grep -Fq -- '--- PASS: TestMigratedAppMenu/2.12.7 ' migrated-invoke.log
  grep -Fq -- '--- PASS: TestMigratedAppMenu/2.13.1 ' migrated-invoke.log
  grep -Fq -- '--- PASS: TestMigratedAppMenu/setup-2.12.7 ' migrated-invoke.log
  grep -Fq -- '--- PASS: TestMigratedAppMenu/setup-2.13.1 ' migrated-invoke.log
  grep -Fq -- '--- PASS: TestMigratedTraySetup/2.12.7 ' migrated-invoke.log
  grep -Fq -- '--- PASS: TestMigratedTraySetup/2.13.1 ' migrated-invoke.log
  grep -Fq -- '--- PASS: TestMigratedDesktopStartup/2.12.7 ' migrated-invoke.log
  grep -Fq -- '--- PASS: TestMigratedDesktopStartup/2.13.1 ' migrated-invoke.log
  grep -Fq -- '--- PASS: TestMigratedWindowSetup/2.12.7 ' migrated-invoke.log
  grep -Fq -- '--- PASS: TestMigratedWindowSetup/2.13.1 ' migrated-invoke.log
fi
