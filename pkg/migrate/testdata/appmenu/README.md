# Read and replace a native app menu

The Rust builder installs a menu before opening a window. The
page switches to a temporary menu to inspect the previous one, updates
a disabled item and a nested check mark, restores the original bar and
reads it back. All IDs used by the page are application IDs. The
separator receives an automatic ID, so the page records its kind.

To record the Rust reference, copy this directory to a work directory
and copy `e2e/parity/app/src-tauri/icons/32x32.png` from the repository
to `src-tauri/icon.png` there. Run `cargo run --release` in `src-tauri`
on a Linux GTK desktop. The JSON following `__WIRE__` is the result.
Tauri 2.13.1 and 2.12.7 returned the same ten records. For 2.12.7 use
tauri-build 2.7.6 in the copy of Cargo.toml.

To exercise setup, replace `src-tauri/src/main.rs` in the copy with
`setup.rs`. This version starts with a different menu, appends children
and replaces the bar after window creation. It also registers its menu
listener in setup. Both versions of Tauri returned the same ten records
for this source and the same page.

`TestMigratedAppMenu` rebuilds the app for both versions, supplies the
Go body of the reporting command and compares the unmodified page's
replies with `replies.json`. The generated app includes the original
menu handler. This test exercises menu state without synthesizing a
shortcut or clicking a native item.
