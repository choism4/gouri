# <img src="docs/assets/logo.png" alt="Gouri Logo" width="56" height="56" align="middle" />&nbsp; Gouri

**Agent-Native desktop runtime in pure Go.** Built for Tauri v2 apps that need fast rebuilds, parallel worktrees without gigabytes of `target/`, and raw binary streaming over `gouri://`.

![Gouri — Ship desktop apps, not target/.](docs/assets/hero.png)

Gouri (Go + Auriga / Tauri) calls macOS `NSApplication`, `NSWindow`, and `WKWebView` directly from Go through [`ebitengine/purego`](https://github.com/ebitengine/purego). It pulls in one external Go module and needs no Rust or C toolchain. Incremental rebuilds run in `0.240 s` on the starter app (`1.44 s` on a 756-command app), and a full `vet` + `test` + live `WKWebView` IPC check finishes in `0.960 s` (`Gate 1 + Gate 2`).

> **Status (`v0.1.0-bootstrap`):** Running and verified on macOS (`arm64` Apple Silicon). Core packages (`pkg/core`, `pkg/ipc`, `pkg/migrate`, `pkg/plugin`, `pkg/protocol`, `pkg/runtime`) cross-compile to `linux/amd64` and `windows/amd64` with `CGO_ENABLED=0`. Native Windows (`WebView2`) and Linux (`WebKitGTK`) runtimes are planned for Phase 2.

---

## Why Gouri?

[![Gouri 15-Second Hero Demo (1080p30)](docs/assets/demo-poster.png)](docs/assets/demo.mp4)

15-second demo ([`docs/assets/demo.mp4`](docs/assets/demo.mp4), poster: [`docs/assets/demo-poster.png`](docs/assets/demo-poster.png)): pixel Gouri racing Rust Tauri's build cache, followed by the migration command.

1. **One Go cache, no Rust or C toolchain.** Gouri calls `Cocoa`, `WebKit`, `AppKit`, `Foundation`, and `libSystem` GCD queues directly through `purego`. If you run 20 agent worktrees in parallel, they share one `GOCACHE` instead of duplicating gigabytes of Rust `target/` folders.
2. **Verify in under a second.** `gouri dev --smoke-test` builds the app, boots a real `WKWebView`, runs JSON IPC, `gouri://` binary, and plugin checks, writes structured stderr telemetry (`"smoke.pass"`), and exits `0` in **0.631 s** (`Gate 2` median). Agents don't have to guess whether a build actually boots.
3. **Keep your Tauri v2 frontend.** `gouri migrate` reads `tauri.conf.json` and your Rust commands to generate `gouri.conf.json` and Go bindings, while `@gouri-apps/tauri-compat` shims `invoke`, `listen`, and `emit`. Existing Tauri v2 frontends run without editing call sites.
4. **Skip JSON for binary data.** `pkg/ipc.BinaryRegistry` serves raw `[]byte` payloads through `WKURLSchemeHandler` (`gouri://localhost/binary/*`) straight into an `ArrayBuffer`, with no JSON or base64 encoding. A 1 MiB fetch in `WKWebView` hits the **1.00 ms** `performance.now()` timer floor, and in-process `pkg/protocol` routing handles 4 MiB in **6.917 µs** median.

![Gouri Build and Agent Verification Speed](docs/benchmarks/build_speed.svg)

![Gouri Artifact Footprint, Memory, and Binary Protocol](docs/benchmarks/binary_size_and_loop.svg)

Raw numbers and methodology: [`docs/benchmarks/results.json`](docs/benchmarks/results.json) and [`docs/benchmarks/bench_report.md`](docs/benchmarks/bench_report.md).

---

## 30-second quickstart

You need Go 1.25+ (`go1.26.0` tested) on macOS. You don't need an Xcode C/C++ toolchain.

### 1. Install `gouri`

```sh
# Install the CLI directly
CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@latest

# Or clone the repository to run from source and run the verification gates
git clone https://github.com/choism4/gouri
cd gouri
```

### 2. Create and run an app

```sh
# Scaffold a new Gouri app pointing go.mod at your local checkout
CGO_ENABLED=0 go run ./cmd/gouri init my-app --dir /tmp/my-app --gouri-replace .

# Build + boot real WKWebView + run IPC smoke checks (< 1s warm)
CGO_ENABLED=0 go run ./cmd/gouri dev --dir /tmp/my-app --smoke-test

# Launch a live window with file-watch rebuilds
CGO_ENABLED=0 go run ./cmd/gouri dev --dir /tmp/my-app

# Package a stripped macOS .app bundle
CGO_ENABLED=0 go run ./cmd/gouri build --dir /tmp/my-app
```

### 3. Run the verification gates

Scripts: [`scripts/gate1.sh`](scripts/gate1.sh) · [`scripts/gate2.sh`](scripts/gate2.sh) · [`scripts/gate3.sh`](scripts/gate3.sh)

```sh
# Gate 1: Pure-Go import check + interfaces.sha256 lock + go vet + go test ./... (0.329 s median)
bash scripts/gate1.sh

# Gate 2: Build ./examples/smoke-app + headless WKWebView --smoke-test under 5s watchdog (0.631 s median)
bash scripts/gate2.sh

# Gate 3: Live window --hold 3s + System Events inspection + screencapture verification
bash scripts/gate3.sh
```

### 4. Migrate a Tauri v2 app

```sh
# Generate the deterministic Go scaffold (gouri-backend/ + .gouri/tauri-compat/)
CGO_ENABLED=0 go run ./cmd/gouri migrate ./your-tauri-app

# Install the built-in skill for full autonomous end-to-end migration
CGO_ENABLED=0 go run ./cmd/gouri skill install
# Then run in your coding agent: /tauri-to-gouri ./your-tauri-app
```

---

## Benchmarks and honest tradeoffs

### 1. Real 756-command desktop app (measured side by side)

Measured on an Apple M4 Pro while migrating the same 756-command desktop app (`951` Cargo packages → `2` Go modules, Go 1.26, `CGO_ENABLED=0`), matching [`docs/assets/hero.png`](docs/assets/hero.png):

| Metric | Rust Tauri v2 (measured) | Gouri / Pure Go (measured) | Difference |
| --- | --- | --- | --- |
| Build cache (20 worktrees) | `74 GB` (`~3.7 GB × 20`) | **`185 MB`** shared `GOCACHE` | **`400×` smaller** |
| Clean build (non-incremental) | `147–572 s` *(opt-level 0/1)* | **`4.60 s`** *(3-run median)* | **`32–124×` faster** |
| Dev reload (1-line edit) | `44–53 s` *(incremental)* | **`1.44 s`** *(3-run median)* | **`31–37×` faster** |

### 2. Minimal starter app (`examples/smoke-app`)

Gouri numbers below were measured on an Apple M4 Pro (12 cores, 24.0 GiB RAM, macOS `27.0.1` `arm64`, `go1.26.0`, `CGO_ENABLED=0`, commit `dd0dac7`) and recorded in [`docs/benchmarks/results.json`](docs/benchmarks/results.json). The Tauri v2 and Electron columns show typical reference ranges from public docs and benchmarks, not side by side runs on this machine.

| Metric | Gouri `v0.1.0-bootstrap` (measured) | Tauri v2 / Rust (reference range) | Electron (reference range) |
| --- | --- | --- | --- |
| Clean build | **3.440 s** (`fresh GOCACHE`, `-trimpath -ldflags="-s -w"`) | 45–180 s (`cargo tauri build` cold) | 10–45 s (bundler + package) |
| Incremental build (1-line edit) | **0.240 s** (warm `GOCACHE`) | 2–12 s (`rustc` incremental + link) | 0.5–3 s (JS/TS rebuild) |
| Verify loop (compile + WebView + IPC) | **0.631 s** (`Gate 2`) / **0.960 s** (`Gate 1+2`) | 5–20 s | 3–12 s |
| Stripped `.app` bundle size | **7.50 MiB** (`7,862,472` bytes; unstripped bin `10.96 MiB`) | **3–10 MiB** *(smaller for minimal apps)* | 120–200+ MiB (ships Chromium) |
| Backend process RSS (macOS) | **115.03 MiB** *(Go + in-process Cocoa/WebKit + shared OS WebKit)* | **8–20 MiB** *(lower pure-backend RSS)* | 150–300+ MiB (total app) |
| External dependencies | **1 Go module** (`github.com/ebitengine/purego`) | 300–500+ Cargo crates | 100–400+ npm packages + Chromium |
| 1 MiB `gouri://` fetch (`WKWebView`) | **1.00 ms** (`ArrayBuffer`, 1 ms `performance.now()` floor) | — | — |
| 4 MiB `pkg/protocol` router | **6.917 µs** median (`HandleURL`, zero-copy `[]byte` return) | — | — |
| Cross-compile (`CGO_ENABLED=0`) | `linux/amd64` **93.8 ms** · `windows/amd64` **96.8 ms** *(core pkgs)* | Requires target linker/SDK | Platform target packager |

Two other numbers from [`docs/benchmarks/results.json`](docs/benchmarks/results.json):
- `gouri build` packages the stripped `.app` bundle in **206 ms** internal build time (**233.4 ms** wall time).
- 4 MiB protocol router breakdown (`HandleURL`): `12.0 µs` (`gouri://localhost/binary/frame?fmt=rgba&seq=1`) and `1.834 µs` (`gouri://binary/frame?fmt=rgba&seq=2`).

### Where Tauri (Rust) wins

Gouri optimizes for build speed, a single Go toolchain, and fast agent verification loops. Rust Tauri is still the better choice in three places:

1. **Smaller minimal binaries.** Stripped Tauri v2 starter apps usually land around **3–6 MiB** (up to ~10 MiB with plugins). Gouri's stripped `smoke-app` `.app` bundle is **7.50 MiB** because Go statically embeds its runtime, GC, scheduler, and reflection metadata.
2. **Lower idle backend memory.** A minimal Rust Tauri backend sits at **8–20 MiB** RSS before WebKit maps windows. Gouri's live host process measures **115.03 MiB** RSS after `WKWebView` boots and transfers 1 MiB. That happens because the Go host loads macOS `Cocoa`, `AppKit`, and `WebKit` frameworks plus Retina backing stores in-process alongside Go's GC heap (`WKWebView` page content still runs in macOS's shared `WebKit.WebContent` processes).
3. **Tight CPU loops and P99 latency.** Rust compiles through LLVM with no GC pauses, which typically gives it a **2–5x** lead on heavy numerical, DSP, or codec work and tighter P99 tail latency.

---

## Migrate from Tauri v2

Move an existing Tauri v2 app (`src-tauri/` plus your web frontend) without rewriting frontend source code.

### 1. Generate the deterministic scaffold

```sh
gouri migrate ./your-tauri-app
# Or directly from a local Gouri checkout:
CGO_ENABLED=0 go run ./cmd/gouri migrate ./your-tauri-app
```

`gouri migrate ./your-tauri-app` generates the deterministic scaffold—it does not port Rust command bodies or rewrite bundler aliases on its own. It scans `tauri.conf.json`, `capabilities/*.json`, and `src/**/*.rs` (`#[tauri::command]`, `#[derive(Serialize, Deserialize)]`, `tauri::State<T>`) and writes:
- `gouri-backend/gouri.conf.json` (with `gouri:` CSP rules added)
- `gouri-backend/backend_migrated.go` (`BindStruct`-compatible Go methods and JSON structs)
- `gouri-backend/backend_migrated_test.go` (baseline tests)
- `gouri-backend/main.go` and `gouri-backend/go.mod` (bootable `package main` entrypoint)
- `.gouri/tauri-compat/` (embedded `@gouri-apps/tauri-compat` shim and `.d.ts` declarations)

### 2. Run full autonomous end-to-end migration

For a complete end-to-end migration (porting or bridging Rust command implementations, wiring frontend `@tauri-apps/*` aliases to `.gouri/tauri-compat`, and running populated-data `WKWebView` E2E verification), install the built-in `tauri-to-gouri` coding-agent skill and run it on your project:

```sh
# Install SKILL.md into ~/.claude/skills and ~/.agents/skills
gouri skill install
```

Then run in your AI coding agent:

```text
/tauri-to-gouri ./your-tauri-app
```

You can also pass `--install-skill` to `gouri migrate`, or inspect the embedded playbook with `gouri skill print` (canonical copy: [`skills/tauri-to-gouri/SKILL.md`](skills/tauri-to-gouri/SKILL.md)).

### 3. Manual alias wiring (without an agent)

If you are migrating manually, alias `@tauri-apps/api`, `@tauri-apps/api/core`, `@tauri-apps/api/event`, `@tauri-apps/plugin-dialog`, `@tauri-apps/plugin-fs`, and `@tauri-apps/plugin-clipboard-manager` to `./.gouri/tauri-compat` in `vite.config.ts` and `tsconfig.json`, then run `gouri dev --dir ./gouri-backend --smoke-test` and `gouri build --dir ./gouri-backend`. Config snippets are in [`skills/tauri-to-gouri/SKILL.md`](skills/tauri-to-gouri/SKILL.md).

---

## Architecture and platform status

```text
gouri/
├── cmd/gouri/                    # CLI: migrate, init, dev (--smoke-test / watch), build (.app)
├── pkg/
│   ├── core/                     # Locked contracts (interfaces.go + interfaces.sha256) & gouri.conf.json
│   ├── runtime/                  # Main-thread dispatcher abstraction
│   │   └── darwin/               # Pure-Go macOS AppKit & WKWebView runtime (purego + objc/)
│   ├── ipc/                      # Router, BindStruct reflection, BinaryRegistry, bridge.js, .d.ts gen
│   ├── protocol/                 # gouri:// custom scheme router, FSAssetProvider, DevProxyProvider
│   ├── plugin/                   # Built-in OS primitives: dialog, fs, clipboard
│   └── migrate/                  # Tauri v2 config, capability, and Rust command scanner/codegen
├── js/
│   ├── @gouri-apps/api/          # Native Gouri JS/TS IPC, event & binary SDK
│   └── @gouri-apps/tauri-compat/ # Drop-in @tauri-apps/* compatibility shim
├── examples/smoke-app/           # End-to-end pure-Go reference & Gate 2/3 smoke app
├── skills/
│   ├── tauri-to-gouri/SKILL.md   # Deterministic Tauri v2 migration playbook
│   └── gouri-maintainer/SKILL.md # Maintainer triage, Red-First & Gate 1-3 playbook
└── scripts/                      # gate1.sh, gate2.sh, gate3.sh, benchmark/run.sh
```

| Target | Compile (`CGO_ENABLED=0`) | Native runtime status |
| --- | --- | --- |
| macOS (`arm64` Apple Silicon) | Verified (`3.440 s` clean / `0.240 s` incr) | **Implemented** (`AppKit` + `WKWebView` via `ebitengine/purego`) |
| Windows (`windows/amd64`) | Core packages pass (`96.8 ms`) | Phase 2 roadmap (`WebView2` pure-Go COM/DLL runtime) |
| Linux (`linux/amd64`) | Core packages pass (`93.8 ms`) | Phase 2 roadmap (`WebKitGTK` via `purego`) |

---

## Contributing

[`scripts/gate1.sh`](scripts/gate1.sh) and [`skills/gouri-maintainer/SKILL.md`](skills/gouri-maintainer/SKILL.md) guard four rules:

1. **No Cgo (`CGO_ENABLED=0`).** Do not add `import "C"` or native C/C++ build dependencies.
2. **Keep the core contract locked.** [`pkg/core/interfaces.go`](pkg/core/interfaces.go) is checksum-checked against [`pkg/core/interfaces.sha256`](pkg/core/interfaces.sha256).
3. **Keep binary payloads off JSON.** Raw byte streams stay on `pkg/ipc.BinaryRegistry` and `gouri://*/binary/*` with no JSON or base64 wrapping.
4. **Keep core plugins small.** Built-in plugins cover basic OS primitives (`dialog`, `fs`, `clipboard`). Domain features belong in external `plugin.Plugin` packages or `BindStruct` services.
