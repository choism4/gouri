# Gouri Benchmarks & Footprint Report (`v0.1.0-bootstrap`)

> **Strict Truth Policy:** Every Gouri number in this report was measured directly on this Apple Silicon macOS host via [`scripts/benchmark/run.sh`](../../scripts/benchmark/run.sh) and stored verbatim in [`results.json`](./results.json). Tauri v2 and Electron numbers are conservative **typical reference ranges** with explicit methodology notes.

![Build & Agent Loop Speed](./build_speed.svg)

![Binary Size & Footprint](./binary_size_and_loop.svg)

---

## 1. Test Environment

| Property | Measured Value |
| --- | --- |
| **Machine / CPU** | Apple M4 Pro (12 logical cores, 24 GiB RAM) |
| **OS** | macOS 27.0.1 (build `26A434`, `arm64`) |
| **Go Toolchain** | `go version go1.26.0 darwin/arm64` (`CGO_ENABLED=0`) |
| **Repository Commit** | `dd0dac7` (`main`) |
| **Measured At (UTC)** | `2026-12-06T07:38:08Z` |

---

## 2. Measured on This Machine (Gouri `v0.1.0-bootstrap`)

| Metric | Measured Result | Raw Runs / Details |
| --- | --- | --- |
| **Clean Build (`CGO_ENABLED=0`)** | **3.440 s** (3440.1 ms) | Fresh `GOCACHE`, `-trimpath -ldflags="-s -w"`; runs: `[3438.963, 3472.191, 3440.076]` ms |
| **Incremental Build (`CGO_ENABLED=0`)** | **0.240 s** (239.8 ms) | Warm `GOCACHE`, 1-line edit in temp `main.go`; runs: `[248.792, 233.676, 239.826]` ms |
| **Agent Verify Loop (`Gate 2`)** | **0.631 s** (630.7 ms) | `CGO_ENABLED=0` build + real `WKWebView` boot + JSON `ping` + 1 MiB `gouri://` fetch + `exit 0`; runs: `[877.012, 630.683, 630.146]` ms |
| **Full Gate 1 (`vet` + `test`)** | **0.329 s** (329.5 ms) | Zero-Cgo check + SHA-256 lock check + `go vet` + `go test ./...`; runs: `[337.198, 323.117, 329.492]` ms |
| **Combined `Gate 1 + Gate 2`** | **0.960 s** (960.2 ms) | Sum of median `gate1.sh` + median `gate2.sh` |
| **Stripped Binary (`smoke-app`)** | **7.50 MiB** (7,861,730 bytes) | `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"` |
| **Unstripped Binary (`smoke-app`)** | **10.96 MiB** (11,494,146 bytes) | Default `CGO_ENABLED=0 go build` |
| **`.app` Bundle (`gouri build`)** | **7.50 MiB** (7,862,472 bytes) | `gouri build` wall time: 233.4 ms (internal build timer: 206 ms) |
| **Go Backend RSS (`--hold 3s`)** | **115.03 MiB** (117792 KiB) | `ps -o rss=` after WebView `smoke.pass`; runs: `[116528.0, 118656.0, 117792.0]` KiB |
| **External Go Modules** | **1 module** | `go list -m all` excluding main module (`github.com/ebitengine/purego` only) |
| **1 MiB `gouri://` Fetch (`WKWebView`)** | **1.00 ms** (~1,000 MiB/s) | Median of 5 `--smoke-test` runs: `[1.0, 1.0, 1.0, 1.0, 1.0]` ms (`performance.now()` 1 ms quantization) |
| **4 MiB `pkg/protocol` Router** | **6.917 µs** | In-process `HandleURL` median across 2 routes |

### 4 MiB Protocol Router Breakdown (`TestRouter_BinaryFastPathAndConfig`)
  - `gouri://localhost/binary/frame?fmt=rgba&seq=1`: **12.000 µs** (~333,333 MiB/s)
  - `gouri://binary/frame?fmt=rgba&seq=2`: **1.834 µs** (~2,181,025 MiB/s)

### Pure-Go Cross-Compilation Check (`CGO_ENABLED=0`, Zero C Toolchain)
| Target (`GOOS/GOARCH`) | Core Packages (`core`, `ipc`, `migrate`) | All Pure-Go Packages (`+ plugin, protocol, runtime`) | Status |
| --- | --- | --- | --- |
| `linux/amd64` | **89.4 ms** | **93.8 ms** | PASS (`exit 0`, zero C toolchain) |
| `windows/amd64` | **75.1 ms** | **96.8 ms** | PASS (`exit 0`, zero C toolchain) |

> **Honest Scope Note:** `pkg/runtime/darwin` is macOS-only (`//go:build darwin`) in `v0.1.0-bootstrap`. Full desktop app cross-compilation to Windows/Linux awaits Phase 2 OS runtime backends (`WebView2` / `WebKitGTK`).

---

## 3. Comparative Overview vs Tauri v2 (Rust) & Electron

> **Important Distinction:** The **Gouri** column contains **Measured** values from this host (`Apple M4 Pro`). The **Tauri v2** and **Electron** columns show conservative **Typical Reference Ranges** from published architectures and public benchmarks — not live side-by-side runs on this machine.

| Dimension | Gouri `v0.1.0-bootstrap` (**Measured**) | Tauri v2 / Rust (**Typical Reference Range**) | Electron (**Typical Reference Range**) |
| --- | --- | --- | --- |
| **Clean Build** | **3.440 s** | 45–180 s (`cargo tauri build` cold) | 10–45 s (bundler + package) |
| **Incremental Build (1-line edit)** | **0.240 s** | 2–12 s (incremental `rustc` + link) | 0.5–3 s (JS/TS rebuild) |
| **Full Verify Loop (Compile + WebView + IPC)** | **0.631 s** (`Gate 2`) / **0.960 s** (`Gate 1+2`) | 5–20 s | 3–12 s |
| **Minimal `.app` Bundle Size** | **7.50 MiB** | **3–10 MiB** *(Tauri smaller)* | 120–200+ MiB |
| **Backend Process RSS (macOS)** | **115.03 MiB** *(+ shared OS WebKit)* | **8–20 MiB** *(Tauri lower)* | 150–300+ MiB (total app) |
| **External Dependencies** | **1 Go module** (`purego`) | 300–500+ Cargo crates | 100–400+ npm packages + Chromium |
| **Native Compiler / C Toolchain** | **None (`CGO_ENABLED=0`)** | `rustc` + Xcode CLT / system WebKit dev libs | Node.js + prebuilt Chromium binary |

### Reference Assumptions
- **Tauri v2 (Rust):** Typical `create-tauri-app` project with ~300–500 transitive crates (`tauri`, `wry`, `tao`, `tokio`, `serde`, `objc2`) built in release/dev mode on Apple Silicon; uses OS-provided `WKWebView` on macOS.
- **Electron:** Typical Vite/TypeScript + `electron-builder` desktop app; ships a full Chromium + Node.js runtime inside every `.app` bundle.

---

## 4. Honest Tradeoffs: Where Tauri (Rust) Wins

Gouri optimizes for **compile speed, Zero-Cgo simplicity, single-toolchain agent verification loops, and Go backend ergonomics** — not for beating Rust at every systems metric. Tauri v2 (Rust) beats Gouri in three clear areas:

1. **Smaller Minimal Binary Size:** A stripped minimal Tauri v2 macOS app is typically **3–6 MiB** (up to ~10 MiB with plugins), whereas Gouri's stripped `smoke-app` binary is **7.50 MiB** because Go embeds its garbage collector, goroutine scheduler, and reflection metadata into every binary.
2. **Lower Backend Idle RSS:** A minimal Rust Tauri backend process typically uses **8–20 MiB** RSS before WebKit window mappings, whereas Gouri's live host process measures **115.03 MiB** RSS after `WKWebView` boot and Retina window + 1 MiB binary transfer (combining `AppKit`/`WebKit` framework & backing-store mappings with Go's runtime/GC heap).
3. **Pure CPU-Bound Compute & Tail Latency:** Rust compiles to LLVM native code with zero GC pauses and zero-cost abstractions. For tight numerical loops, DSP, or deterministic real-time audio/video codecs inside the backend process, Rust outperforms Go on raw throughput and tail latency.

---

## 5. Reproducing These Benchmarks

```bash
bash scripts/benchmark/run.sh
```

The script executes all builds and temp edits inside an isolated `mktemp -d` directory, leaving the repository clean aside from regenerated files in `docs/benchmarks/`.
