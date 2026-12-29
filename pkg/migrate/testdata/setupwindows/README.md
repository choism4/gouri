# Desktop setup and document-start scripts

The reference starts without an automatic window. Setup opens a splash
screen and a preview, finds the preview by label and asks it to close.
An application handler prevents only the preview from closing. A local
handler uses a cloned handle to hide it. Without the first handler the
window disappears, and without the second it stays visible. Setup builds
a visible editor from a deferred configuration, applies the Linux-only
dark theme on a local builder, updates the editor title
and closes the splash screen. The window list keeps the hidden preview
and excludes the closed splash screen. The other
configuration stays deferred. Only the editor is allowed to invoke
the command that records the result.

An embedded script sets up both logs. The page reads the main document's log and the log of a
new frame. The main document sees all scripts in order, including the
Tauri global at document start. The frame sees only scripts registered
for every frame. The same page checks window labels, the title override,
the configured resizable flag, the dark theme and the hidden preview.
It then subscribes to the editor's targeted event and closes the preview
again. The close arm shares a match with the resize arm. It must deliver
the original label and leave the preview open with its title intact.

In an isolated Linux desktop, copy the repository's
`e2e/parity/app/src-tauri/icons/32x32.png` to `src-tauri/icon.png` in
a working copy. Run `cargo run --release` in `src-tauri`. The printed
JSON after `__WIRE__` is the reference. For Tauri 2.12.7, change the two
exact versions in that copy of Cargo.toml to tauri 2.12.7 and tauri-build
2.7.6. Both reference versions produced identical JSON on each display.
With Openbox, the editor reports `isResizable() == false` at startup
(`replies.json`). Without a window manager the same GTK call returns
`true` at that point in both Tauri versions (`replies-xvfb.json`).
On a managed X11 desktop install `xprop` to identify the window manager.

`TestMigratedWindowSetup` migrates each version and replaces just the
generated finish stub. It compares all ten records with the reference
for the display.
