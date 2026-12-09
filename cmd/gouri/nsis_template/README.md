# NSIS template

`installer.nsi`, `includes/` and `languages/` are tauri-bundler's NSIS installer template
(crates/tauri-bundler/src/bundle/windows/nsis, tauri-bundler 2.11.0), used unchanged so
`gouri build` produces the installer `tauri build` does and custom templates
(`bundle.windows.nsis.template`) written for tauri-bundler keep working. They are
licensed under the MIT license in `LICENSE-MIT` (tauri is dual-licensed Apache-2.0 OR
MIT). To update them, copy the same directory from a newer tauri-bundler release and run
the NSIS tests.
