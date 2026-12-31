# Benchmark methodology

How Gouri's published numbers are measured, what they prove, and how to
reproduce them. Every current number traces to
[`results.json`](./results.json) (Gouri commit `46f8d8838`,
`v0.13.0-14-g46f8d8838`, measured `2026-12-31`).

## Evidence tiers

| Tier | What it is | Reproducible? |
| --- | --- | --- |
| **A. Starter pair** | `examples/smoke-app` vs `benchmarks/repro/tauri-starter` via `compare-pair.py`, `worktree-cache.sh`, and `tauri-worktree-cache.sh` | Yes — both apps live in this repo |
| **B. Public showcases** | `neohtop-gouri`, `open-pencil-gouri` (`v0.13.0`, `2026-12-31`); `cc-switch-gouri`, `apiark-gouri` (`v0.4.0` figures; repos pinned to `v0.5.0`) | Yes — public repos |
| **C. Private 756-command app** | Older measurement on a non-public app (`185 MB` vs `~74 GB`, `4.60 s` vs `147-572 s`, `1.44 s` vs `44-53 s`) | No — kept only as a dated historical note |
| **D. Reference ranges** | Electron and Wails figures | No — labeled "reference", never "measured" |

## Machine and toolchain (`2026-12-31`)

- **Host:** Apple M4 Pro, 12 cores, 24 GiB RAM, macOS 27.0.1 (`26A434`, `arm64`)
- **Go:** `go1.26.0 darwin/arm64`, `CGO_ENABLED=0`, flags `-trimpath -ldflags="-s -w"`
- **Rust / Cargo:** `rustc 1.98.1`, `cargo 1.98.1`
- **Gouri commit:** `46f8d8838` (`v0.13.0-14-g46f8d8838`)
- **Tauri starter pins** (matching `e2e/parity/app/src-tauri/Cargo.toml`):
  `tauri =2.12.7`, `tauri-build =2.7.6`, `tauri-plugin-fs =2.7.1`
- **Tauri release profile:** `opt-level=3`, `debug=false`, `incremental=false`,
  `strip=true`, `lto=false`, `codegen-units=16`

### Known interference on this measurement run

- Other workloads ran on the same Mac during testing (1-minute load average
  ranged from `4.1` to `28.2`). All raw runs and load averages are retained in
  [`results.json`](./results.json).
- The `compare-pair.py` runs and `tauri-worktree-cache.sh` runs were **not
  measured under the same load**. In addition, host `rustc` invocations ran
  through an active `rustc` wrapper configured outside this repository. That
  explains the gap between Tauri clean builds in `compare-pair.py`
  (`176.98 s` median `[174.68–473.02 s]` and `216.78 s` median
  `[196.32–234.76 s]`) and `tauri-worktree-cache.sh` (`42.25 s` median
  `[37.86–42.89 s]`). The README and website report `6.81 s` (Gouri) and
  `42.25 s` (Tauri); both series are kept here and in `results.json`.
  Artifact and cache sizes are unaffected by timing interference.

## What the scripts measure

1. **`benchmarks/repro/compare-pair.py`** — alternates Gouri and Tauri across
   3 runs for clean release build (fresh `GOCACHE` / fresh `CARGO_TARGET_DIR`),
   warm 1-line incremental rebuild (isolated copy), stripped binary size, and
   `gouri build` `.app` bundle size. Launches no GUI window.
   - Note on parity: `examples/smoke-app` calls `plugin.RegisterAllOnRouter`
     (all built-in plugins), while `tauri-starter` links `tauri-plugin-fs`
     only. Both use `dist/` static HTML/JS/CSS with a `ping` IPC command.
2. **`benchmarks/repro/worktree-cache.sh`** — creates 20 real `git worktree`
   checkouts, builds `examples/smoke-app` against one fresh shared `GOCACHE`
   sequentially (recording size after worktree #1, #5, #10, #20) and then
   concurrently (`parallel=20`).
3. **`benchmarks/repro/tauri-worktree-cache.sh`** — creates 3 real
   `git worktree` checkouts of `benchmarks/repro/tauri-starter` (`release`
   profile), once with per-worktree `target/` (`SHARED_TARGET=0`, sequential)
   and once with one shared `CARGO_TARGET_DIR` (`SHARED_TARGET=1`, concurrent,
   `parallel=3`).
   - 5-worktree and 20-worktree baseline Tauri figures are **calculated** from
     the 3 measured worktrees (`5 × 872,832,856 B` and `20 × 872,832,856 B`).
   - Frontend build and `node_modules` are excluded on both sides.
4. **`benchmarks/repro/runtime-mem-startup.py`** +
   **`.github/workflows/bench-runtime.yml`** — manual `workflow_dispatch`
   macOS runner job (runs sparingly to avoid backing up CI). Opens both apps
   in the same job, waits for each app's ready marker on stderr (`smoke.pass`
   for Gouri; `bench.ready` for Tauri with `BENCH_PRINT_READY=1`), waits 3 s,
   and counts the host PID plus all newly spawned `com.apple.WebKit.*` PIDs
   via `ps -o rss=` and `footprint`. Not run on developer Macs.

## Reproducing locally

```sh
# Starter pair (no GUI)
python3 benchmarks/repro/compare-pair.py \
  --name starter --work-dir /path/to/scratch --out-json results/starter.json \
  --runs 3 --gouri-dir . --gouri-pkg ./examples/smoke-app \
  --gouri-edit examples/smoke-app/main.go \
  --tauri-dir benchmarks/repro/tauri-starter --tauri-edit src/main.rs \
  --tauri-bin tauri-starter

# Gouri 20-worktree shared GOCACHE
WORKTREES=20 TARGET=./examples/smoke-app bash benchmarks/repro/worktree-cache.sh

# Tauri 3-worktree baseline and shared CARGO_TARGET_DIR control
APP_DIR=. MANIFEST_REL=benchmarks/repro/tauri-starter/Cargo.toml \
  WORKTREES=3 PHASE=sequential SHARED_TARGET=0 CARGO_PROFILE=release \
  bash benchmarks/repro/tauri-worktree-cache.sh

APP_DIR=. MANIFEST_REL=benchmarks/repro/tauri-starter/Cargo.toml \
  WORKTREES=3 PHASE=concurrent PARALLEL=3 SHARED_TARGET=1 CARGO_PROFILE=release \
  bash benchmarks/repro/tauri-worktree-cache.sh
```

## Reporting rules

- State the app, machine, commit/version, toolchain, release profile, and date.
- Label calculated/extrapolated values (`5×`, `20×` Tauri) explicitly.
- Keep binary units (`MiB`/`GiB`) with raw bytes in `results.json`.
- Report where Gouri is worse (binary/bundle size, and pending CI memory)
  without adjusting ratios or wording to fit a headline.

## Findings from `2026-12-31`

- **Starter `.app` / binary size:** Gouri is `20.57 MiB` (`21,568,964 B`) vs
  Tauri `11.06 MiB` (`11,595,984 B`) — Gouri is **1.86× larger (+9.51 MiB)**.
- **Starter 20-worktree cache ratio:** `16.26 GiB` (calculated `20 × 0.813 GiB`)
  vs `290.95 MiB` shared `GOCACHE` = **57.2×** (using `compare-pair.py`'s
  `0.894 GiB` single-`target/` reading: `17.88 GiB` = **62.9×**). Neither
  reaches `100×`.
- **Shared `CARGO_TARGET_DIR` control:** `0.813 GiB` (`832.36 MiB`, **2.9×**
  Gouri's `290.95 MiB`) at 3 concurrent worktrees (`65.05 s` wall vs `37.86 s`
  for 1 cold build).
- **Showcases:** `neohtop-gouri` and `open-pencil-gouri` now use `v0.13.0` and
  were re-measured on `2026-12-31` (3 serialized runs, median reported, fresh
  `GOCACHE`, `CGO_ENABLED=0`, under background load: OpenPencil
  `5.75/8.60/7.74` → `11.33/9.66/8.23`, NeoHtop `10.50/9.52/8.19` →
  `13.47/10.64/8.73`). Both binaries are now larger than the prior Rust runs
  (`18.06` vs `12.65 MiB` on OpenPencil, `17.98` vs `5.75 MiB` on NeoHtop).
  `cc-switch-gouri` and `apiark-gouri` keep their `v0.4.0` figures (repos use
  `v0.5.0`).
