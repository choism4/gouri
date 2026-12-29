# Tauri application startup and custom URI responses

The same two pages ran in the original Rust application and in a generated
Go application on Linux WebKitGTK. Both Tauri 2.12.7 with tauri-build
2.7.6 and Tauri 2.13.1 with tauri-build 2.8.1 produced the ten records in
`replies.json`. The script fragments form a single statement across two
builder calls. The reader page records the result of the application
scripts followed by the per-window script. Both URI registrations use
the same Rust function for an encoded path, a byte range and a binary POST.

To refresh the reference, copy the fixture to a temporary directory and
copy `e2e/parity/app/src-tauri/icons/32x32.png` to `src-tauri/icon.png`.
Run `cargo run --release` in `src-tauri` on an isolated GTK desktop with
an empty app data directory. Capture the line starting with `__WIRE__`.
Use a fresh directory with the other pair of dependency versions to
check both before updating the JSON.

`TestMigratedDesktopStartup` migrates each version and fills in only
the generated finish command. The macOS launch options are checked by
the generator tests. This GTK comparison does not test Mac activation.
