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
- **Single-build starter pair (replaced by CI run `52966929181`, `2026-12-31`):**
  The earlier local M4 Pro single-build times (`6.81 s` vs `42.25 s` clean,
  `0.65 s` vs `13.50 s` incremental) ran under this Mac's host Cargo config
  (`jobs = 2` and a `rustc` wrapper). They are replaced in the READMEs and
  website by the clean `macos-15` CI 5-run alternating measurement below
  (`27.20 s` vs `154.26 s` clean; `1.31 s` vs `37.52 s` incremental, `28.7×`
  faster). The historical local series remain in `results.json` for audit.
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
  `[37.86–42.89 s]`). Previously the README and website reported `6.81 s`
  (Gouri) and `42.25 s` (Tauri); both historical local series are kept here
  and in `results.json` for audit, while the READMEs and website now report
  the clean `macos-15` CI 5-run alternating figures below.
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
   macOS CI job (`macos-15`, Apple M1 virtual machine, 3 cores, 7 GiB RAM).
   Builds `benchmarks/repro/gouri-starter` (`CGO_ENABLED=0 -trimpath -ldflags="-s -w"`)
   and `benchmarks/repro/tauri-starter` (`cargo build --release --locked`) in
   the same job. Runs one uncounted warm-up per side (recorded in JSON), then
   10 valid alternating rounds (`round 1: gouri, tauri; round 2: tauri, gouri; ...`).
   Both apps open the same page and print `bench.ready` to stderr when the
   first `ping` reaches the backend (`BENCH_PRINT_READY=1`). After a 3 s
   settle wait, the script records the host PID plus newly spawned
   `com.apple.WebKit.*` helper PIDs via `ps -ax -o pid=,rss=,comm=` (RSS) and
   macOS `footprint` (physical footprint — what Activity Monitor shows, used
   as the main memory number). Runs are valid only when WebKit spawns exactly
   1 `WebContent`, at most 1 `Networking`, at most 1 `GPU`, and 0 other helper
   processes; invalid runs are kept in `invalid_runs` and retried up to
   `--max-retries 10`. Termination uses `SIGTERM` (5 s grace), then `SIGKILL`.
   Not run on developer Macs.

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

# Memory & start-up (CI only — opens real windows; never run on a developer Mac)
gh workflow run bench-runtime.yml --repo choism4/gouri --ref main -f runs=10
# Artifact uploaded as bench-runtime-macos (runtime_mem_startup.json)
```

## Reporting rules

- State the app, machine, commit/version, toolchain, release profile, and date.
- Label calculated/extrapolated values (`5×`, `20×` Tauri) explicitly.
- Keep binary units (`MiB`/`GiB`) with raw bytes in `results.json`.
- Report where Gouri is worse (binary/bundle size and runtime memory)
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
- **Runtime memory & start-up (CI run [`52911817012`](https://github.com/choism4/gouri/actions/runs/52911817012), `2026-12-31`, `v0.13.0` plus 26 later commits, `14bc389`):**
  Measured `benchmarks/repro/gouri-starter` vs `benchmarks/repro/tauri-starter`
  (`Tauri 2.12.7`) on GitHub Actions `macos-15` (Apple M1 VM, 3 cores, 7 GiB
  RAM, 10 valid alternating runs per side, 0 invalid). Activity Monitor memory
  footprint: Gouri `65.98 MiB` (`65.02` to `67.06`) vs Tauri `55.0 MiB`
  (`54.09` to `55.06`) app + WebKit (`1.20×` more); app process only
  `26.5 MiB` (`26` to `27`) vs `17.0 MiB` (`17` to `17`) (`1.56×` more). RSS
  app + WebKit: `158.58 MiB` (`149.05` to `159.36`) vs `136.75 MiB` (`131.75`
  to `141.78`) (`1.16×` more). Tauri uses less memory. Start-up to first ping:
  overall `1.39 s` (`1.27` to `1.48`) vs `1.29 s` (`1.23` to `1.37`), with two
  groups (~`0.12 s` faster right after itself than after the other app). By
  position (`order_in_round=1`: `1.28 s` vs `1.23 s`, `+0.045 s`;
  `order_in_round=2`: `1.40 s` vs `1.35 s`, `+0.046 s`), start-up is about the
  same, Gouri slightly slower on this machine. Do not compare these VM times
  with times from another computer.
- **Showcases:** `neohtop-gouri` and `open-pencil-gouri` now use `v0.13.0` and
  were re-measured on `2026-12-31` (3 serialized runs, median reported, fresh
  `GOCACHE`, `CGO_ENABLED=0`, under background load: OpenPencil
  `5.75/8.60/7.74` → `11.33/9.66/8.23`, NeoHtop `10.50/9.52/8.19` →
  `13.47/10.64/8.73`). Both binaries are now larger than the prior Rust runs
  (`18.12` vs `12.66 MiB` on OpenPencil, `18.03` vs `5.69 MiB` on NeoHtop in
  the `macos-15` CI runs below).
  `cc-switch-gouri` and `apiark-gouri` keep their `v0.4.0` figures (repos use
  `v0.5.0`).

## Swarm worktree and starter-pair measurement (`2026-12-31`, CI run `52966929181`)

Main reproducible evidence measured on GitHub Actions
[run `52966929181`](https://github.com/choism4/gouri/actions/runs/52966929181)
via `.github/workflows/bench-swarm.yml` (standard free `macos-15` runner:
Apple M1 VM, 3 cores, 7 GiB RAM, `macOS 15.8.3` `24H241`, `arm64`,
`go1.26.12`, `cargo 1.101.0`, `rustc 1.101.0`, commit `f97599d`). No `nice`,
no `rustc` wrapper, no `jobs` limit, and no `sccache` (`sccache` is not
installed on the runner). `swarm-bench.py` isolated `CARGO_HOME` to a fresh
empty directory containing only symlinks to `registry` and `git` (zero Cargo
config files in `CARGO_HOME` or repo), cleared `RUSTC_WRAPPER`,
`RUSTC_WORKSPACE_WRAPPER`, `CARGO_BUILD_JOBS`, `CARGO_TARGET_DIR`,
`CARGO_INCREMENTAL`, and `GOMAXPROCS`, and kept `CGO_ENABLED=0`.

Artifacts committed under `docs/benchmarks/`:
- [`starter_pair_5.json`](./starter_pair_5.json) — 5 alternating single-build runs (`examples/smoke-app` vs `benchmarks/repro/tauri-starter`)
- [`swarm_disk_n40.jsonl`](./swarm_disk_n40.jsonl) / [`swarm_disk_n40_summary.json`](./swarm_disk_n40_summary.json) — Part 1 disk (`N=40`, all three setups completed)
- [`swarm_time_n5.jsonl`](./swarm_time_n5.jsonl) / [`swarm_time_n5_summary.json`](./swarm_time_n5_summary.json) — Part 2 time (`N=5`, 3 rounds each)
- [`swarm_time_n10.jsonl`](./swarm_time_n10.jsonl) / [`swarm_time_n10_summary.json`](./swarm_time_n10_summary.json) — Part 2 time (`N=10`, 3 rounds each)
- [`swarm_time_n20.jsonl`](./swarm_time_n20.jsonl) / [`swarm_time_n20_summary.json`](./swarm_time_n20_summary.json) — Part 2 time (`N=20`, 3 rounds each)

Three parallel `macos-15` jobs ran (`disk-40`: `2h24m`, `single-and-time-5-10`:
`2h31m`, `time-20`: `4h50m`). Unused preinstalled simulators and older Xcode
versions were removed on the runner before measuring (`44 GiB` → `196 GiB`
free). No GUI window was opened.

### Single-build starter pair (5 alternating runs on `macos-15`, `f97599d`)

`examples/smoke-app` (`CGO_ENABLED=0 -trimpath -ldflags="-s -w"`, all built-in
plugins) vs `benchmarks/repro/tauri-starter` (`release`, `tauri-plugin-fs`
only) via `benchmarks/repro/compare-pair.py` (`--runs 5`, clean `CARGO_HOME`,
no wrapper, no `jobs` limit).

| Metric — median (min–max) | Gouri (`examples/smoke-app`) | Tauri (`tauri-starter`, `release`) | Ratio |
| --- | ---: | ---: | ---: |
| Clean release build (fresh cache) | **`27.20 s`** (`23.50–28.77 s`) | **`154.26 s`** (`145.83–187.05 s`) | **`5.7×` faster** |
| 1-line incremental rebuild (warm) | **`1.31 s`** (`0.94–1.77 s`) | **`37.52 s`** (`30.11–46.28 s`) | **`28.7×` faster** |
| Stripped binary | `20.78 MiB` (`21,792,978 B`) | **`7.15 MiB`** (`7,499,744 B`) | **Gouri `2.91×` larger** |
| Clean `GOCACHE` / `target/` | `283.00 MiB` (`296,744,638 B`) | `705.54 MiB` (`739,813,249 B`) | `2.5×` |

These absolute times belong to a 3-core, 7 GiB Apple M1 VM (`1m` load
`9.47–28.36` during the alternating runs); do not compare them directly with
times from another computer.

### Part 1: Disk usage (`du -sk`, `N=40` measured on `macos-15`, no extrapolation)

Every worktree received a unique one-line edit inside `ping()`. Setup `a`
really kept all built Gouri binaries on disk and measured both `GOCACHE` only
(`a1`) and `GOCACHE` plus all built binaries (`a2`, equal weight with `b` and
`c`, because Cargo's `target/` holds the built Tauri binary too). Module caches
were filled beforehand and excluded from both sides: Go `GOMODCACHE`
`171.3 MiB` (`179,625,984 B`), Cargo `registry` `676.1 MiB` (`708,960,256 B`,
`git = 0 B`).

| N | a1. Gouri `GOCACHE` | a2. Gouri `GOCACHE` + bins | b. Tauri per-wt `target/` | b/a1 | b/a2 | c. Tauri shared `target/` | c/a1 | c/a2 |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | `288.1 MiB` | `308.6 MiB` | `717.7 MiB` (`0.70 GiB`) | `2.5×` | `2.3×` | `718.0 MiB` | `2.5×` | `2.3×` |
| 5 | `302.3 MiB` | `404.6 MiB` | `3.50 GiB` | `11.9×` | `8.9×` | `718.0 MiB` | `2.4×` | `1.8×` |
| 10 | `320.0 MiB` | `524.7 MiB` | `7.01 GiB` | `22.4×` | `13.7×` | `718.0 MiB` | `2.2×` | `1.4×` |
| 20 | `355.4 MiB` | `764.9 MiB` | `14.03 GiB` | `40.4×` | `18.8×` | `718.0 MiB` | `2.0×` | `0.9×` |
| 30 | `390.8 MiB` | `1,005.1 MiB` | `21.05 GiB` | `55.1×` | `21.4×` | `718.0 MiB` | `1.8×` | `0.7×` |
| 40 | `426.3 MiB` | `1,245.3 MiB` | `28.06 GiB` | **`67.4×`** | **`23.1×`** | `718.0 MiB` | **`1.7×`** | **`0.6×`** |

- All `40` worktrees completed on `a`, `b`, and `c` (`161.11 GiB` free at the
  end of `b`). Every marker verified in its compiled binary (`40` Gouri
  binaries of `21,467,186 B` each; `80` Tauri binaries of `7,499,744 B` each).
- `du -skc` cross-checks for `b` matched the running sum closely (`0 B` diff
  at `N=1` and `N=5`, `0.01%` at `N=10`, `0.15%` at `N=20`, `0.19%` at `N=30`,
  `0.21%` / `60 MiB` at `N=40`).
- **Key honest result:** At `N=40`, `b/a1` is **`67.4×`** (below `100×`), and
  counting all 40 kept Gouri binaries (`a2`), `b/a2` is **`23.1×`**. Because
  Cargo overwrites the single binary in a shared `CARGO_TARGET_DIR` while
  Gouri keeps every worktree's `main` object and output binary, `c` is smaller
  than `a2` from `N=20` onward (`0.9×` at `20`, `0.7×` at `30`, **`0.6×`** at
  `40`).

### Part 2: Concurrent warm 1-line rebuild time (`macos-15`, same `N` for `a`, `b`, `c`)

All three setups ran in the **same job** for each `N` (`5` and `10` in
`single-and-time-5-10`; `20` in `time-20`), 3 rounds each, barrier-released
simultaneously, no `nice`, no Cargo wrapper or `jobs` limit.

| N | Setup | First (median of 3) | Median (median of 3) | Last (median of 3) | vs `a` (last) | Own binary after all | Load avg (1 m range) |
| ---: | --- | ---: | ---: | ---: | ---: | --- | --- |
| 5 | a. `gouri_shared_gocache` | `3.12 s` | `3.34 s` | `3.42 s` | `1.0×` | `5/5, 5/5, 5/5` | `8.59–14.84` |
| 5 | b. `tauri_per_worktree_target` | `210.93 s` | `211.05 s` | `211.61 s` | `61.9×` | `5/5, 5/5, 5/5` | `23.02–42.56` |
| 5 | c. `tauri_shared_target` | `38.88 s` | `123.47 s` | `196.20 s` | `57.4×` | `1/5, 1/5, 1/5` | `13.38–28.55` |
| 10 | a. `gouri_shared_gocache` | `4.65 s` | `5.08 s` | `5.35 s` | `1.0×` | `10/10, 10/10, 10/10` | `23.46–25.40` |
| 10 | b. `tauri_per_worktree_target` | `519.51 s` | `520.42 s` | `522.45 s` | `97.6×` | `10/10, 10/10, 10/10` | `22.94–50.51` |
| 10 | c. `tauri_shared_target` | `42.05 s` | `237.91 s` | `447.80 s` | `83.7×` | `1/10, 1/10, 1/10` | `6.73–32.50` |
| 20 | a. `gouri_shared_gocache` | `14.79 s` | `15.30 s` | `16.37 s` | `1.0×` | `20/20, 20/20, 20/20` | `22.93–38.39` |
| 20 | b. `tauri_per_worktree_target` | `3,639.55 s` | `3,671.42 s` | `3,674.49 s` | `224.5×` | `20/20, 20/20, 20/20` | `25.31–75.10` |
| 20 | c. `tauri_shared_target` | `41.37 s` | `393.86 s` | `741.45 s` | `45.3×` | `1/20, 1/20, 1/20` | `4.95–19.63` |

- Zero build failures across all 315 concurrent builds.
- **How to read `N=20`, setup `b`:** The `224.5×` figure (`3,674.49 s` vs
  `16.37 s`) is mostly the small memory of the runner (7 GiB RAM, 3 cores):
  launching 20 unthrottled Rust builds at once drove 1-minute load to `75.10`
  and thrashed CPU and memory. The same 20 builds one after another (setup `c`)
  needed `741.45 s`, so the best Tauri way here is **`45.3×`** (`741.45 s` vs
  `16.37 s`), and that is the number to quote.
- **Serialization and lock-wait detection in `c`:** Per-worktree finish times
  in `c` stepped linearly by ~`40–45 s` (for example `N=20` round 1: `54.5 s`,
  `105.6 s`, `151.7 s`, ..., `852.4 s`), confirming builds ran one at a time.
  The literal substring `"Blocking waiting for file lock"` matched `0` times in
  the captured output because the GitHub Actions runner image sets
  `CARGO_TERM_COLOR=always`, which inserts ANSI color codes inside Cargo's
  status line. `swarm-bench.py` now sets `CARGO_TERM_COLOR=never` and strips
  ANSI escapes before matching.
- **Overwritten binary proof in `c` (and the simple way out):** At every `N`
  (`5`, `10`, `20`), all builds shared `1` output binary path. Every build saw
  its own marker immediately upon exit (before the next waiting build finished
  linking), but after all builds settled only **`1/N`** kept its own marker
  and **`(N-1)/N`** had their binary overwritten by another worktree (`4/5`,
  `9/10`, `19/20`). The simple way out is either to **copy the binary away
  before the next build finishes** or to **use one `target/` directory per
  worktree** (setup `b`).

### Dev profile — starter pair (`macos-15` CI, run `53011479245`, `e3c57f1`)

Measured on GitHub Actions
[run `53011479245`](https://github.com/choism4/gouri/actions/runs/53011479245)
using the same `macos-15` runner class (Apple M1 VM, 3 cores, 7 GiB RAM,
`go1.26.12`, `cargo 1.101.0`, `rustc 1.101.0`), comparing what developers
actually run during iteration:

- **Gouri (`gouri dev` flags from `cmd/gouri/build.go`):**
  `CGO_ENABLED=0 go build -trimpath` (no `-ldflags="-s -w"`, keeps debug info).
- **Tauri (`cargo build --locked`, no `--release`):** Cargo default `dev`
  profile (`opt-level=0`, debug info on, `incremental=true`). Although the
  GitHub Actions runner image sets `CARGO_INCREMENTAL=0` globally,
  `swarm-bench.py` and `compare-pair.py` explicitly unset `CARGO_INCREMENTAL`,
  `RUSTC_WRAPPER`, `RUSTC_WORKSPACE_WRAPPER`, `CARGO_BUILD_JOBS`,
  `CARGO_TARGET_DIR`, and `GOMAXPROCS`, and isolate `CARGO_HOME` to `registry`
  and `git` symlinks only. Recorded metadata confirms
  `cargo_home_isolated: true`, `cargo_incremental_env: null`,
  `cargo_build_jobs: null`, `rustc_wrapper_configured: false`, and empty
  `cargo_config_files_in_cargo_home` across all four dev artifacts
  (`swarm_dev_disk_n40_summary.json`, `swarm_dev_time_n5_summary.json`,
  `swarm_dev_time_n10_summary.json`, `swarm_dev_time_n20_summary.json`).
  `CARGO_TERM_COLOR=never` was also set and ANSI codes stripped so lock-wait
  counts are exact.

Artifacts: [`starter_pair_dev_5.json`](./starter_pair_dev_5.json),
[`swarm_dev_disk_n40.jsonl`](./swarm_dev_disk_n40.jsonl) /
[`swarm_dev_disk_n40_summary.json`](./swarm_dev_disk_n40_summary.json),
[`swarm_dev_time_n5.jsonl`](./swarm_dev_time_n5.jsonl) /
[`swarm_dev_time_n5_summary.json`](./swarm_dev_time_n5_summary.json),
[`swarm_dev_time_n10.jsonl`](./swarm_dev_time_n10.jsonl) /
[`swarm_dev_time_n10_summary.json`](./swarm_dev_time_n10_summary.json),
[`swarm_dev_time_n20.jsonl`](./swarm_dev_time_n20.jsonl) /
[`swarm_dev_time_n20_summary.json`](./swarm_dev_time_n20_summary.json).

#### Single-build dev profile (5 alternating runs, `examples/smoke-app` vs `tauri-starter`)

| Metric — median (min–max) | Gouri (`-trimpath`) | Tauri (`dev`, incremental on) | Ratio |
| --- | ---: | ---: | ---: |
| Clean dev build | **`22.61 s`** (`21.02–24.77 s`) | **`71.62 s`** (`66.70–79.11 s`) | **`3.2×` faster** |
| 1-line incremental rebuild (warm) | **`1.81 s`** (`1.61–2.18 s`) | **`7.08 s`** (`5.53–7.85 s`) | **`3.9×` faster** |
| Dev binary | `30.01 MiB` (`31,468,642 B`) | **`29.73 MiB`** (`31,175,888 B`) | About the same |
| Clean `GOCACHE` / `target/` | `283.09 MiB` (`296,840,289 B`) | `1.09 GiB` (`1,171,005,749 B`) | `3.9×` |

With Cargo's incremental compilation enabled, the single-build gap is much
smaller than in release (`3.2×` clean and `3.9×` for a 1-line edit vs `5.7×`
and `28.7×` in release).

#### Dev-profile disk usage (`du -sk`, `N=40` measured on `macos-15`, no extrapolation)

Excluded module caches (filled before): Go `GOMODCACHE` `171.4 MiB`
(`179,740,672 B`), Cargo `registry` `676.1 MiB` (`708,960,256 B`, `git = 0 B`).
Note that setup `c` grew by `+15.9 MiB` between `N=1` (`1,127.4 MiB`) and
`N=5..40` (`1,143.3 MiB`) for Cargo's incremental directory, further confirming
incremental compilation was active.

| N | a1. Gouri `GOCACHE` | a2. Gouri `GOCACHE` + bins | b. Tauri per-wt `target/` | b/a1 | b/a2 | c. Tauri shared `target/` | c/a1 | c/a2 |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | `288.2 MiB` | `317.8 MiB` | `1.10 GiB` | `3.9×` | `3.5×` | `1,127.4 MiB` | `3.9×` | `3.5×` |
| 5 | `302.4 MiB` | `450.3 MiB` | `5.51 GiB` | `18.7×` | `12.5×` | `1,143.3 MiB` | `3.8×` | `2.5×` |
| 10 | `320.1 MiB` | `616.0 MiB` | `11.02 GiB` | `35.3×` | `18.3×` | `1,143.3 MiB` | `3.6×` | `1.9×` |
| 20 | `355.5 MiB` | `947.3 MiB` | `22.05 GiB` | `63.5×` | `23.8×` | `1,143.3 MiB` | `3.2×` | `1.2×` |
| 30 | `390.9 MiB` | `1,278.6 MiB` | `33.07 GiB` | `86.6×` | `26.5×` | `1,143.3 MiB` | `2.9×` | `0.9×` |
| 40 | `426.4 MiB` | `1,610.0 MiB` | `44.10 GiB` | **`105.9×`** | **`28.1×`** | `1,143.3 MiB` | **`2.7×`** | **`0.7×`** |

#### Dev-profile concurrent warm 1-line rebuilds (`macos-15`, same `N`, 3 rounds each)

| N | Setup | First (median) | Median (median) | Last (median) | vs `a` (last) | Lock waits / round | Own binary after all | Load avg (1 m range) |
| ---: | --- | ---: | ---: | ---: | ---: | --- | --- | --- |
| 5 | a. `gouri_shared_gocache` | `3.76 s` | `4.10 s` | `4.16 s` | `1.0×` | `0/0/0` | `5/5, 5/5, 5/5` | `15.05–16.58` |
| 5 | b. `tauri_per_worktree_target` | `18.68 s` | `19.03 s` | `19.24 s` | `4.6×` | `5/5/5` | `5/5, 5/5, 5/5` | `20.93–24.13` |
| 5 | c. `tauri_shared_target` | `6.66 s` | `16.48 s` | `26.81 s` | `6.4×` | `5/5/5` | `1/5, 1/5, 1/5` | `19.11–24.50` |
| 10 | a. `gouri_shared_gocache` | `6.01 s` | `6.83 s` | `7.36 s` | `1.0×` | `0/0/0` | `10/10, 10/10, 10/10` | `23.47–24.55` |
| 10 | b. `tauri_per_worktree_target` | `94.61 s` | `95.28 s` | `96.14 s` | `13.1×` | `10/10/10` | `10/10, 10/10, 10/10` | `28.26–52.47` |
| 10 | c. `tauri_shared_target` | `9.24 s` | `32.94 s` | `59.53 s` | `8.1×` | `10/10/10` | `1/10, 1/10, 1/10` | `16.07–20.58` |
| 20 | a. `gouri_shared_gocache` | `19.75 s` | `20.98 s` | `22.05 s` | `1.0×` | `0/0/0` | `20/20, 20/20, 20/20` | `17.76–39.91` |
| 20 | b. `tauri_per_worktree_target` | `814.04 s` | `833.18 s` | `838.21 s` | `38.0×` | `20/20/20` | `20/20, 20/20, 20/20` | `26.78–94.39` |
| 20 | c. `tauri_shared_target` | `12.31 s` | `91.07 s` | `177.66 s` | `8.1×` | `20/20/20` | `1/20, 1/20, 1/20` | `15.75–25.00` |

- **Exact lock-wait counts (`CARGO_TERM_COLOR=never` + ANSI strip):**
  - `a`: `0` lock waits across all 105 concurrent builds.
  - `b`: every build waited on `package cache` (`15/15` at `N=5`, `30/30` at
    `N=10`, `60/60` at `N=20`); **`0`** `build directory` waits.
  - `c`: every build waited on `package cache` (`15/15`, `30/30`, `60/60`) and
    every build except the first per round waited on `build directory`
    (`12/15` at `N=5`, `27/30` at `N=10`, `57/60` at `N=20`).
- **How to read `N=20` in dev profile:** `c` reached its **first** completed
  build faster than `a` (`12.31 s` vs `19.75 s`), while taking **`8.1×`**
  longer for all 20 (`177.66 s` vs `22.05 s`) and overwriting `19/20`
  binaries. Setup `b` at `N=20` (`838.21 s`, `38.0×`) again saturated the
  runner's 7 GiB RAM (1-minute load `94.39`), so **`8.1×`** (`c` vs `a`) is the
  fair number to quote for `N=20`.

### Real showcase apps — NeoHtop (`53011479245`) and OpenPencil (`53041032571`)

Measured on GitHub Actions standard `macos-15` runners (Apple M1 VM, 3 cores,
7 GiB RAM, `macOS 15.8.3` `24H241`, `go1.26.12`, clean isolated `CARGO_HOME`,
no wrapper, no `jobs` limit, `CARGO_INCREMENTAL` unset, `CARGO_TERM_COLOR=never`,
`CGO_ENABLED=0`) using `benchmarks/repro/showcase-swarm-bench.py`. Apps were
cloned only on the runner with zero edits to upstream repositories. Unused
preinstalled simulators and older Xcode versions were removed first. Every
worktree received a unique one-line edit and built both `debug` and `release`
(upstream `[profile.release]`: OpenPencil `lto = true, codegen-units = 1`;
NeoHtop `lto = "fat", codegen-units = 1, opt-level = 3, incremental = false`).

Artifacts: [`showcase_neohtop.jsonl`](./showcase_neohtop.jsonl) /
[`showcase_neohtop_summary.json`](./showcase_neohtop_summary.json) and
[`showcase_open-pencil.jsonl`](./showcase_open-pencil.jsonl) /
[`showcase_open-pencil_summary.json`](./showcase_open-pencil_summary.json).

#### Single builds (3 runs each, `macos-15` CI)

| App | Metric — median | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | Ratio |
| --- | --- | ---: | ---: | ---: |
| **NeoHtop** (`8385885`, `rustc 1.101.0`) | Clean release build | `255.71 s` | **`24.79 s`** | **`10.3×` faster** |
| **NeoHtop** | Clean debug build | `152.88 s` | **`24.35 s`** | **`6.3×` faster** |
| **NeoHtop** | 1-line incremental rebuild (warm debug) | `13.59 s` | **`1.79 s`** | **`7.6×` faster** |
| **NeoHtop** | Stripped release binary | **`5.69 MiB`** (`5,965,856 B`) | `18.03 MiB` (`18,907,170 B`) | Gouri **`3.17×` larger** |
| **OpenPencil** (`daa0997`, `rustc 1.98.1`) | Clean release build | `525.77 s` | **`34.12 s`** | **`15.4×` faster** |
| **OpenPencil** | Clean debug build | `232.23 s` | **`34.98 s`** | **`6.6×` faster** |
| **OpenPencil** | 1-line incremental rebuild (warm debug) | `7.71 s` | **`2.62 s`** | **`2.9×` faster** |
| **OpenPencil** | Stripped release binary | **`12.66 MiB`** (`13,278,672 B`) | `18.12 MiB` (`19,003,394 B`) | Gouri **`1.43×` larger** |

For OpenPencil, desktop icons and native menu files were generated once outside
timing with `bun install --frozen-lockfile`, `bun run generate:icons --target desktop`,
and `bun run generate:tauri-menu`, and copied into every worktree of both sides
(verified by an untimed preflight check using scratch caches).

#### Multi-worktree disk usage (`du -sk`, debug + release, measured only)

`a1` = Gouri shared `GOCACHE` only; `a2` = `GOCACHE` plus all kept debug and
release binaries; `b` = Tauri per-worktree `target/`; `c` = Tauri shared
`CARGO_TARGET_DIR`.

**NeoHtop** (run [`53011479245`](https://github.com/choism4/gouri/actions/runs/53011479245), all 20 completed on `a`, `b`, `c`):

| N | a1. Gouri `GOCACHE` | a2. Gouri `GOCACHE` + bins | b. Tauri per-wt `target/` | b/a1 | b/a2 | c. Tauri shared `target/` | c/a1 |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | `294.7 MiB` | `337.9 MiB` | `3.19 GiB` | `11.1×` | `9.7×` | `3.18 GiB` | `11.1×` |
| 5 | `320.0 MiB` | `536.4 MiB` | `15.96 GiB` | `51.1×` | `30.5×` | `3.20 GiB` | `10.2×` |
| 10 | `351.7 MiB` | `784.5 MiB` | `31.89 GiB` | `92.9×` | `41.6×` | `3.20 GiB` | `9.3×` |
| 15 | `383.3 MiB` | `1,032.6 MiB` | `47.83 GiB` | `127.8×` | `47.4×` | `3.20 GiB` | `8.5×` |
| 20 | `415.0 MiB` | `1,280.7 MiB` | **`63.77 GiB`** | **`157.4×`** | **`51.0×`** | `3.20 GiB` | `7.9×` |

`du -skc` cross-checks for NeoHtop `b` matched within `0.44%` at `N=20`
(`63.77 GiB` sum vs `63.49 GiB` cross-check).

**OpenPencil** (run [`53041032571`](https://github.com/choism4/gouri/actions/runs/53041032571), `a` and `c` completed `20`; `b` reached **`14`** before the `350 min` timeout with `113.57 GiB` still free):

| N | a1. Gouri `GOCACHE` | a2. Gouri `GOCACHE` + bins | b. Tauri per-wt `target/` | b/a1 | b/a2 | c. Tauri shared `target/` | c/a1 | c/a2 |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | `307.1 MiB` | `351.2 MiB` | `6.41 GiB` | `21.4×` | `18.7×` | `6.40 GiB` | `21.4×` | `18.7×` |
| 5 | `336.4 MiB` | `556.8 MiB` | `32.02 GiB` | `97.5×` | `58.9×` | `7.20 GiB` | `21.9×` | `13.2×` |
| 10 | `373.0 MiB` | `813.8 MiB` | `64.05 GiB` | `175.8×` | `80.6×` | `8.03 GiB` | `22.0×` | `10.1×` |
| 14 | `402.2 MiB` | `1,019.4 MiB` | **`89.66 GiB`** | **`228.2×`** | **`90.1×`** | `8.69 GiB` | `22.1×` | `8.7×` |
| 15 | `409.6 MiB` | `1,070.8 MiB` | — | — | — | `8.86 GiB` | `22.1×` | `8.5×` |
| 20 | `446.1 MiB` | `1,327.8 MiB` | — | — | — | **`9.68 GiB`** | `22.2×` | `7.5×` |

- `du -skc` cross-checks for OpenPencil `b` matched within `0.29%` at `N=10`
  (`0 B` diff at `N=1`, `0.22%` at `N=5`, `0.29%` at `N=10`).
- Even with a shared `CARGO_TARGET_DIR` (`c`), OpenPencil grew from `6.40 GiB`
  (`N=1`) to **`9.68 GiB`** (`N=20`, `+3.28 GiB`).
- **Calculated note (not measured, excluded from table):** At the measured
  `N=14` mean of `6.404 GiB`/worktree, OpenPencil `b` at `N=20` would be
  `128.09 GiB` (`294.0×` measured `a1`, `98.8×` measured `a2`).

### Second machine — local Part 1 disk only (Apple M4 Pro, `9cea8c1e0`)

Measured earlier on a different computer (Apple M4 Pro, 12 cores, 24 GiB RAM,
macOS 27.0.1, `go1.26.0`, `cargo 1.98.1`, `rustc 1.98.1`, `nice -n 15`, host
shared module caches `GOMODCACHE` `3.69 GiB` / Cargo `3.31 GiB` excluded;
`sccache 0.15.0` installed and not measured). Local Part 2 times were removed
because host Cargo config (`jobs = 2` and a `rustc` wrapper) made timings
unfair. Raw log: [`swarm_runs.jsonl`](./swarm_runs.jsonl); summary:
[`swarm_summary.json`](./swarm_summary.json).

| N | a1. Gouri `GOCACHE` | b. Tauri per-wt `target/` | b/a1 | c. Tauri shared `target/` | c/a1 |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | `287.6 MiB` | `925.2 MiB` | `3.2×` | `924.0 MiB` | `3.2×` |
| 5 | `301.9 MiB` | `4.52 GiB` | `15.3×` | `924.0 MiB` | `3.1×` |
| 10 | `320.2 MiB` | `9.03 GiB` | `28.9×` | `924.0 MiB` | `2.9×` |
| 12 | `327.7 MiB` | `10.83 GiB` | `33.9×` | `924.0 MiB` | `2.8×` |
| 20 | `358.2 MiB` | — | — | `924.0 MiB` | `2.6×` |
| 30 | `395.9 MiB` | — | — | `924.0 MiB` | `2.3×` |
| 40 | `432.4 MiB` | — | — | `924.0 MiB` | `2.1×` |

Setup `b` stopped cleanly before worktree #13 at `19.51 GiB` free (`< 20.00 GiB`
floor). Output binaries were not kept in that earlier run (`20.41 MiB` each
for Gouri; `11.06 MiB` each inside `target/` for Tauri). Calculated (not
measured, text only): using the `N=12` mean of `924.54 MiB`/worktree, `b`
would be `36.11 GiB` at `N=40` (`85.5×` `a1`, below `100×`).

### Reproducing swarm benchmark

```sh
# Quick local default (N=5, clean CARGO_HOME, prints tables, cleans up)
python3 benchmarks/repro/swarm-bench.py 5

# Manual CI run on GitHub Actions standard macos-15 runners
gh workflow run bench-swarm.yml --repo choism4/gouri --ref main -f n=40 -f part2_n=20 -f rounds=3
```

`benchmarks/repro/worktree-cache.sh` and
`benchmarks/repro/tauri-worktree-cache.sh` also support `EDIT_FILE`,
`JSONL_OUT`, `MIN_FREE_GIB`, and `NICE_LEVEL`, and `tauri-worktree-cache.sh`
passes `CARGO_TARGET_DIR` explicitly for baseline runs so a host Cargo
`target-dir` setting cannot silently merge per-worktree builds.
