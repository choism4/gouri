# WiX template

`main.wxs`, `default-locale-strings.xml`, `languages.json`, `update-task.xml`,
`install-task.ps1` and `uninstall-task.ps1` are tauri-bundler's MSI template
(crates/tauri-bundler/src/bundle/windows/msi, tauri-bundler 2.11.0), used unchanged so
`gouri build` produces the MSI `tauri build` does and custom templates
(`bundle.windows.wix.template`) written for tauri-bundler keep working. They are licensed
under the MIT license in `LICENSE-MIT` (tauri is dual-licensed Apache-2.0 OR MIT). To
update them, copy the same files from a newer tauri-bundler release and run the MSI tests.
