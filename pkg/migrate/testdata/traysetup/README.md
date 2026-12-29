# Retrieve the tray icons created in setup

Rust setup creates two icons. The page looks up both of them, changes
the first one's properties, replaces its menu and removes the icons
individually. The page also builds an icon and passes an image ID to
a command. The command sets the image, removes the icon from the
application, updates a retained handle and registers a second icon.
The page reads the returned image after closing the original ID.
The final operation repeats the removal and records the
error. The source registers a global tray event listener and an icon
listener that shows and focuses the main window on left button release.
The page tests resource management without synthetic input.

To reproduce the reference, work on a copy of this directory. Copy
`e2e/parity/app/src-tauri/icons/32x32.png` from this repository to
`src-tauri/icon.png` in that copy. Run `cargo run --release` in
`src-tauri` in a Linux GTK session with AppIndicator. The line starting
with `__WIRE__` contains the reference after the prefix. To run against
Tauri 2.12.7, change the Tauri and tauri-build pins in the copy to
2.12.7 and 2.7.6. Both versions returned the same 21 records.

`TestMigratedTraySetup` migrates both versions, supplies the two Go
command bodies and compares the original page's output with `replies.json`.
`TestSetupTrayIcon` in `internal/port/tauri` checks click and menu
dispatch separately with in-memory platform adapters.
