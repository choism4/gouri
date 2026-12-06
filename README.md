# <img src="docs/assets/logo.png" alt="Gouri Logo" width="56" height="56" align="middle" />&nbsp; Gouri

**Standalone Pure Go desktop runtime — 100× lighter than Rust Tauri.** Ship native desktop apps in pure Go, not `target/`: instant compile loops, one shared `GOCACHE` across parallel worktrees, zero Cgo, raw `gouri://` binary streaming, and agent-native `--smoke-test` verification.

![Gouri — Ship desktop apps, not target/.](docs/assets/hero.png)

Gouri calls macOS `NSApplication`, `NSWindow`, and `WKWebView` directly from Go through [`ebitengine/purego`](https://github.com/ebitengine/purego). It pulls in one external Go module and needs no Rust or C toolchain. Incremental rebuilds run in `0.240 s` on the starter app (`1.44 s` on a 756-command app), and a full `vet` + `test` + live `WKWebView` IPC check finishes in `0.960 s`.

> **Status (`v0.1.0-bootstrap`):** Verified on macOS (`arm64` Apple Silicon). Core packages (`pkg/core`, `pkg/ipc`, `pkg/migrate`, `pkg/plugin`, `pkg/protocol`, `pkg/runtime`) cross-compile to `linux/amd64` and `windows/amd64` with `CGO_ENABLED=0`. Native Windows (`WebView2`) and Linux (`WebKitGTK`) backends are planned next.

---

## Why Gouri?

[![Gouri Hero Demo](docs/assets/demo-poster.png)](docs/assets/demo.mp4)

1. **One `GOCACHE`, zero Rust or C toolchain.** Gouri binds `Cocoa`, `WebKit`, `AppKit`, `Foundation`, and `libSystem` GCD queues directly via `purego`. Twenty parallel agent worktrees share one `185 MB` `GOCACHE` instead of duplicating `74 GB` of `target/` directories.
2. **Verify a real WebView in under a second.** `gouri dev --smoke-test` compiles the app, boots a real `WKWebView`, runs JSON IPC, `gouri://` binary, and plugin checks, emits structured JSON (`"smoke.pass"`), and exits `0` in **0.631 s**.
3. **Raw binary streaming over `gouri://`.** `pkg/ipc.BinaryRegistry` streams `[]byte` payloads through `WKURLSchemeHandler` (`gouri://localhost/binary/*`) straight into an `ArrayBuffer` with no JSON or base64 overhead. A 1 MiB WebView fetch hits the **1.00 ms** `performance.now()` timer floor; in-process `pkg/protocol` routing handles 4 MiB in **6.917 µs**.
4. **Coming from Rust Tauri? Keep your frontend untouched.** `gouri migrate` scans `tauri.conf.json`, capabilities, and Rust `#[tauri::command]` signatures to generate `gouri.conf.json`, Go bindings, and a bootable `package main` backend, while `@gouri-apps/tauri-compat` shims `@tauri-apps/*` APIs. Migrate in 10 minutes without rewriting your web UI.

![Gouri Build and Agent Verification Speed](docs/benchmarks/build_speed.svg)

![Gouri Artifact Footprint, Memory, and Binary Protocol](docs/benchmarks/binary_size_and_loop.svg)

---

## 30-second quickstart

Requires Go 1.25+ (`go1.26.0` tested) on macOS. No Xcode C/C++ toolchain required.

### 1. Install `gouri`

```sh
CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@latest
```

Or run directly from a local clone:

```sh
git clone https://github.com/choism4/gouri
cd gouri
```

### 2. Create, verify, and package an app

```sh
# Scaffold a standalone pure-Go desktop app
gouri init my-app

# Build + boot a real WKWebView + run IPC smoke checks (< 1 s warm)
gouri dev --dir ./my-app --smoke-test

# Launch a live window with watch-mode rebuilds
gouri dev --dir ./my-app

# Package a stripped macOS .app bundle
gouri build --dir ./my-app
```

### 3. Coming from Rust Tauri?

```sh
# Generate gouri-backend/ (main.go, go.mod, gouri.conf.json, Go bindings) + .gouri/tauri-compat/
gouri migrate ./your-tauri-app

# Install the built-in coding-agent skill for full autonomous migration
gouri skill install
# Then run in your coding agent: /tauri-to-gouri ./your-tauri-app
```

If wiring frontend aliases manually, point `@tauri-apps/api`, `@tauri-apps/api/core`, `@tauri-apps/api/event`, `@tauri-apps/plugin-dialog`, `@tauri-apps/plugin-fs`, and `@tauri-apps/plugin-clipboard-manager` at `./.gouri/tauri-compat` in `vite.config.ts` and `tsconfig.json`, then run `gouri dev --dir ./gouri-backend --smoke-test` and `gouri build --dir ./gouri-backend`.

### 4. Verification gates (repo checkout)

```sh
# Gate 1: Zero-Cgo check + interfaces.sha256 lock + go vet + go test ./... (0.329 s)
bash scripts/gate1.sh

# Gate 2: Build ./examples/smoke-app + headless WKWebView --smoke-test (0.631 s)
bash scripts/gate2.sh

# Gate 3: Live window --hold 3s + System Events + screencapture verification
bash scripts/gate3.sh
```

---

## Benchmarks and honest tradeoffs

### 1. Real 756-command desktop app

Measured side by side on Apple M4 Pro migrating the same 756-command desktop app (`951` Cargo packages vs. `2` Go modules, Go 1.26, `CGO_ENABLED=0`):

| Metric | Rust Tauri v2 | Gouri (Pure Go) | Difference |
| --- | --- | --- | --- |
| Build cache (20 worktrees) | `74 GB` (`~3.7 GB × 20`) | **`185 MB`** shared `GOCACHE` | **`400×` smaller** |
| Clean build | `147–572 s` *(opt-level 0/1)* | **`4.60 s`** *(3-run median)* | **`32–124×` faster** |
| Dev reload (1-line edit) | `44–53 s` *(incremental)* | **`1.44 s`** *(3-run median)* | **`31–37×` faster** |

### 2. Minimal starter app (`examples/smoke-app`)

Measured on Apple M4 Pro (12 cores, 24 GiB RAM, macOS `arm64`, `go1.26.0`, `CGO_ENABLED=0`, recorded in [`docs/benchmarks/results.json`](docs/benchmarks/results.json)). Tauri and Electron columns show typical public reference ranges.

| Metric | Gouri `v0.1.0-bootstrap` | Tauri v2 (reference) | Electron (reference) |
| --- | --- | --- | --- |
| Clean build | **3.440 s** (`fresh GOCACHE`, `-s -w`) | 45–180 s (`cargo tauri build`) | 10–45 s (bundler) |
| Incremental build (1-line edit) | **0.240 s** (warm `GOCACHE`) | 2–12 s (`rustc` incr + link) | 0.5–3 s (JS rebuild) |
| Verify loop (compile + WebView + IPC) | **0.631 s** (`Gate 2`) / **0.960 s** (`Gate 1+2`) | 5–20 s | 3–12 s |
| Stripped `.app` bundle | **7.50 MiB** (`7,862,472` B) | **3–10 MiB** | 120–200+ MiB |
| Host process RSS (macOS) | **115.03 MiB** *(in-process AppKit/WebKit)* | **8–20 MiB** | 150–300+ MiB |
| External dependencies | **1 Go module** (`ebitengine/purego`) | 300–500+ Cargo crates | 100–400+ npm pkgs |
| 1 MiB `gouri://` fetch (`WKWebView`) | **1.00 ms** (`ArrayBuffer`) | — | — |
| 4 MiB `pkg/protocol` router | **6.917 µs** median | — | — |
| Cross-compile (`CGO_ENABLED=0`) | `linux/amd64` **93.8 ms** · `windows/amd64` **96.8 ms** | Target linker/SDK | Target packager |

`gouri build` packages the stripped `.app` bundle in **206 ms** internal build time (**233.4 ms** wall time).

### Where Rust Tauri wins

1. **Smaller minimal binaries.** Minimal Tauri v2 apps land around **3–6 MiB**; Gouri's stripped `.app` is **7.50 MiB** due to Go's runtime, GC, and reflection metadata.
2. **Lower idle backend RSS.** A Rust backend sits at **8–20 MiB** RSS before WebKit maps windows; Gouri's host process measures **115.03 MiB** RSS after `WKWebView` boots and transfers 1 MiB (Cocoa/AppKit/WebKit frameworks and backing stores live in-process alongside Go's heap).
3. **Tight CPU loops and P99 latency.** LLVM without GC pauses typically leads by **2–5×** on heavy numerical, DSP, or codec loops.

---

## Architecture

```text
gouri/
├── cmd/gouri/                    # CLI: init, dev (--smoke-test / watch), build (.app), migrate, skill
├── pkg/
│   ├── core/                     # Locked contracts (interfaces.go + interfaces.sha256) & config
│   ├── runtime/                  # Main-thread dispatcher abstraction
│   │   └── darwin/               # Pure-Go macOS AppKit & WKWebView runtime (purego + objc/)
│   ├── ipc/                      # Router, BindStruct reflection, BinaryRegistry, bridge.js, .d.ts gen
│   ├── protocol/                 # gouri:// custom scheme router, FSAssetProvider, DevProxyProvider
│   ├── plugin/                   # Built-in OS primitives (dialog, fs, clipboard, shell, window, path, app, process)
│   └── migrate/                  # Tauri v2 config, capability, and Rust command scanner/codegen
├── js/
│   ├── @gouri-apps/api/          # Native Gouri JS/TS IPC, event & binary SDK
│   └── @gouri-apps/tauri-compat/ # Drop-in @tauri-apps/* compatibility shim
├── examples/smoke-app/           # End-to-end pure-Go reference app
├── skills/                       # Built-in tauri-to-gouri and gouri-maintainer agent skills
└── scripts/                      # gate1.sh, gate2.sh, gate3.sh, benchmark/run.sh
```

| Target | Compile (`CGO_ENABLED=0`) | Native runtime |
| --- | --- | --- |
| macOS (`arm64` Apple Silicon) | Verified (`3.440 s` clean / `0.240 s` incr) | **Implemented** (`AppKit` + `WKWebView` via `purego`) |
| Windows (`windows/amd64`) | Core packages pass (`96.8 ms`) | Planned (`WebView2` pure-Go COM/DLL) |
| Linux (`linux/amd64`) | Core packages pass (`93.8 ms`) | Planned (`WebKitGTK` via `purego`) |

---

## Contributing

[`scripts/gate1.sh`](scripts/gate1.sh) and [`skills/gouri-maintainer/SKILL.md`](skills/gouri-maintainer/SKILL.md) enforce four invariants:

1. **Zero Cgo (`CGO_ENABLED=0`).** No `import "C"` or native C/C++ build dependencies.
2. **Locked core contracts.** [`pkg/core/interfaces.go`](pkg/core/interfaces.go) must match [`pkg/core/interfaces.sha256`](pkg/core/interfaces.sha256).
3. **Keep binary payloads off JSON.** Raw bytes flow over `pkg/ipc.BinaryRegistry` and `gouri://*/binary/*`.
4. **Minimal core plugins.** Built-in plugins stay focused on OS primitives; domain logic belongs in `BindStruct` services or external `plugin.Plugin` packages.
