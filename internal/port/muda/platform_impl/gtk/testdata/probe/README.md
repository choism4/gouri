# GTK recordings

From this directory in a fresh archive, with Rust and shasum installed,
run the portable comparison input generator with

```sh
sh record.sh
```

It checks the SHA-256 of upstream_mnemonic.rs, the unmodified
src/platform_impl/gtk/mnemonic.rs from muda 0.20.0 (archive checksum in Cargo.lock),
compiles that module and writes 1,024 rows to mnemonic.tsv. The Go package test reads
these rows on all hosts. Build products stay in work/.

The second probe is Linux CI only. It needs GTK 3 development headers, libxdo,
Ayatana AppIndicator, Xvfb, xauth and a session bus. The workflow runs

```sh
mkdir -p work/tmp work/icons
chmod 700 work/icons
export CARGO_HOME="$PWD/work/cargo" CARGO_TARGET_DIR="$PWD/work/target" TMPDIR="$PWD/work/tmp"
echo "$CARGO_TARGET_DIR"
cargo build --locked -j 2
dbus-run-session -- xvfb-run -a "$CARGO_TARGET_DIR/debug/gtk-record"
```

The locked dependencies are the unmodified crates. Set GTK_RECORDING to the
absolute path of work/gtk.txt when running TestNativeRecording under another
Xvfb session. This compares text, check synchronization and events, sensitivity,
visibility, tray rectangle availability and icon replacement and cleanup.
The popup predates the first window. The trace reads visible submenu and icon
labels, submenu child counts and accelerator closures in that popup and two
bars, then checks the second bar after removing the first. TestNativeNotify
also exercises signal and idle callbacks and their GLib destroy notifiers.
It does not inspect pixels on a panel, inject user input, test a compositor or
exercise interactive About and clipboard actions.
