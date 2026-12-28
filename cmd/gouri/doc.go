// Command gouri is the Pure Go (CGO_ENABLED=0) CLI for scaffolding, running,
// verifying, migrating, signing, and packaging Gouri desktop applications.
//
// Install without Cgo or native C/C++ build toolchains:
//
//	CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@latest
//
// # Subcommands
//
//   - gouri init <name>: Scaffold a standalone Pure Go desktop application with embedded frontend assets and gouri.conf.json.
//   - gouri dev [--dir <path>] [--smoke-test] [--no-dev-server] [--port <port>] [--no-watch] [--additional-watch-folders <path>] [--config <json|file>]: Run watch-mode desktop development or headless/live native WebView smoke verification (WKWebView, WebView2, or WebKitGTK) that validates JSON IPC, gouri:// binary streaming, and plugins.
//   - gouri build [--dir <path>] [--config <json|file>]: Package stripped Zero-Cgo native bundles and OS installers from bundle.targets (macOS .app/.dmg with Hardened Runtime signing & notarization, Windows GUI .exe/NSIS/MSI, Linux ELF/.deb/.AppImage) plus Tauri-compatible updater artifacts and latest.json.
//   - gouri migrate <tauri-app-dir>: Scan tauri.conf.json/json5, platform overlays, capabilities, and Rust #[tauri::command] signatures to generate a bootable Pure Go backend and @gouri-apps/tauri-compat shim.
//   - gouri signer: Generate Minisign Ed25519 keypairs and sign release bundles interchangeably with tauri signer.
//   - gouri skill: Install or inspect the bundled coding-agent migration and maintainer skills.
//   - gouri version: Print the CLI version.
//
// See https://choism4.github.io/gouri/ for full guides, installer targets, and
// Tauri v2 migration instructions.
package main
