# Tauri 2.13 core commands

This fixture compares the same page and configuration on the Rust and
migrated Go backends. The 220 replies in `replies.json` came from Tauri
2.13.1 on Linux with WebKitGTK. They include the seven additional core
commands, malformed arguments, the global API, calls on a real tray
resource and the eleven new predefined menu items. Menu checks cover
default and custom text, nested submenus and insert, append and prepend.
Eight replies record when a tray event channel ends on removal,
ID reuse and explicit resource closure. The page also reads the document
URL, base URI, origin and encoded asset URL.
The two window creation commands deliberately reuse the label `main`.
This checks whether arguments pass validation before Tauri reports an
existing label. The checks do not open a new native window.
Two styles in one page check that 2.13.1 applies them and shares one
nonce within that directive. The recording stores no nonce values.
The page replaces only the exact executable directory returned
by the backend with `$EXE`. It preserves separators, extensions and all
error text.

The tray calls require the AppIndicator runtime (`libayatana-appindicator3-1`
on Ubuntu) in addition to WebKitGTK. Run the Rust reference only in a
disposable Linux test session. On Linux the profile calls return an
empty list or success after validating the ID.
The native profile stores on Apple and Windows have different behavior.
The permission grants for both profile calls are explicit.

From the repository root with desktop build dependencies installed, run

```sh
work=$(mktemp -d)
cp -R pkg/migrate/testdata/core13/. "$work"
cp e2e/parity/app/src-tauri/icons/32x32.png "$work/src-tauri/icon.png"
cd "$work/src-tauri"
cargo update -p tauri-macros --precise 2.8.1
cargo build --release
dbus-run-session -- xvfb-run -a ./target/release/wireexample > "$work/output"
sed -n 's/^__WIRE__//p' "$work/output" > "$work/actual.json"
diff -u <(jq -S . ../replies.json) <(jq -S . "$work/actual.json")
```

The Linux desktop CI job runs the migrated app as part of
`scripts/migrated-invoke.sh`. To run the comparison alone from the root

```sh
GOURI_GUI_TESTS=1 CGO_ENABLED=0 dbus-run-session -- xvfb-run -a \
  go test -count=1 ./pkg/migrate -run '^TestMigratedCore13Webview$'
```
