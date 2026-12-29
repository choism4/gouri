# Events from the page to native listeners

The original page emits to the application, to a label, to individual
target kinds and to all listeners. Setup installs listeners on the
application and the main webview window. The replies exercise both a
serialized payload forwarded as a string (`emit`) and raw JSON sent
back as its original value (`emit_str`). A separate round trip marks
each delivery boundary, including cases with no reply.

To reproduce `replies.json`, copy this directory and place the repository's
`e2e/parity/app/src-tauri/icons/32x32.png` at `src-tauri/icon.png` in that
copy. Run `cargo run --release` from `src-tauri` in a Linux GTK session.
The line beginning with `__WIRE__` contains the JSON after that prefix.
Repeat with tauri 2.12.7 and tauri-build 2.7.6 in the copy. The two
versions returned the same twenty records, including ten empty replies.

`TestMigratedNativeListeners` generates the Go application, fills in only
the reporting command and compares the same page against this capture.
