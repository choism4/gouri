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
  (`18.06` vs `12.65 MiB` on OpenPencil, `17.98` vs `5.75 MiB` on NeoHtop).
  `cc-switch-gouri` and `apiark-gouri` keep their `v0.4.0` figures (repos use
  `v0.5.0`).

## Swarm worktree measurement (`2026-12-31`, `9cea8c1e0`)

Reproducible disk and concurrent rebuild measurement of the parity starter pair
(`benchmarks/repro/gouri-starter` vs `benchmarks/repro/tauri-starter` — same
HTML page, same `ping` IPC command, `fs` plugin only) using
`benchmarks/repro/swarm-bench.py`. Raw per-worktree and per-round records live
in [`swarm_runs.jsonl`](./swarm_runs.jsonl); aggregated tables live in
[`swarm_summary.json`](./swarm_summary.json).

### Protocol and host conditions

- **Host:** Apple M4 Pro, 12 cores, 24 GiB RAM, macOS 27.0.1 (`26A434`, `arm64`)
- **Commit / toolchain:** Gouri `9cea8c1e0`, `go1.26.0 darwin/arm64`
  (`CGO_ENABLED=0 -trimpath -ldflags=-s -w`), `cargo 1.98.1`, `rustc 1.98.1`,
  Cargo profile `release` (`--locked`)
- **Unique edits:** Every worktree receives a different one-line edit inside
  `ping()` containing a unique marker string (`SWARM_P1_*` / `SWARM_P2_*`), so
  builds are never no-ops and the compiled binary can be checked directly.
- **Disk accounting:** Allocated bytes via `du -sk` (`× 1024`). For setup `a`,
  `GOCACHE` starts fresh and empty. For setup `b`, each worktree sets an
  explicit `CARGO_TARGET_DIR` inside its own checkout (overriding any host
  Cargo `target-dir` setting). For setup `c`, every worktree shares one
  `CARGO_TARGET_DIR`. Setups ran one at a time, and each setup's worktrees and
  target/cache directories were deleted before starting the next.
- **Module caches (filled before, excluded from both sides):** Go `GOMODCACHE`
  `3.69 GiB` (`3,962,097,664 B`); Cargo `registry + git` `3.31 GiB`
  (`3,549,384,704 B`: `registry` `3,358,486,528 B`, `git` `190,898,176 B`).
  Both are the host's shared caches and may include dependencies from other
  projects.
- **`sccache` and host Cargo config:** `sccache 0.15.0` was installed on the
  host and was **not measured** and not used. Host Cargo configuration outside
  this repository set a `rustc` wrapper, `jobs = 2`, and `CARGO_INCREMENTAL = 0`
  (no local paths recorded).
- **Concurrency and load:** Other workloads shared the host and build volume
  during the run (1-minute load average `5.43–28.56` overall; per-round values
  are saved in `swarm_runs.jsonl`). Part 1 ran under `nice -n 15`; Part 2 ran
  under `nice -n 5`. Free-space checks ran before every worktree and every
  round, stopping cleanly below a `20.00 GiB` floor. No GUI window was opened.

### Part 1: Disk usage (`du`, measured worktrees only)

| N | a. Gouri shared `GOCACHE` | b. Tauri per-worktree `target/` | b/a | c. Tauri shared `CARGO_TARGET_DIR` | c/a |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | `287.6 MiB` (`301,555,712 B`) | `925.2 MiB` (`970,113,024 B`) | `3.2×` | `924.0 MiB` (`968,855,552 B`) | `3.2×` |
| 5 | `301.9 MiB` (`316,579,840 B`) | `4.52 GiB` (`4,851,073,024 B`) | `15.3×` | `924.0 MiB` (`968,855,552 B`) | `3.1×` |
| 10 | `320.2 MiB` (`335,806,464 B`) | `9.03 GiB` (`9,695,379,456 B`) | `28.9×` | `924.0 MiB` (`968,855,552 B`) | `2.9×` |
| 12 | `327.7 MiB` (`343,658,496 B`) | `10.83 GiB` (`11,633,426,432 B`) | `33.9×` | `924.0 MiB` (`968,855,552 B`) | `2.8×` |
| 20 | `358.2 MiB` (`375,578,624 B`) | — | — | `924.0 MiB` (`968,855,552 B`) | `2.6×` |
| 30 | `395.9 MiB` (`415,150,080 B`) | — | — | `924.0 MiB` (`968,855,552 B`) | `2.3×` |
| 40 | `432.4 MiB` (`453,365,760 B`) | — | — | `924.0 MiB` (`968,855,552 B`) | `2.1×` |

- Setup `a` and setup `c` completed all `40` worktrees; every marker verified
  in its built binary. Setup `b` stopped cleanly before worktree #13 when free
  space hit `19.51 GiB` (`< 20.00 GiB` floor). `du -skc` cross-checks for `b`
  matched the running sum at `N=1` (`diff = 0 B`), `N=5` (`1.83 MiB`, `0.04%`),
  and `N=10` (`2.22 MiB`, `0.02%`).
- With unique one-line edits per worktree, Gouri's content-addressed `GOCACHE`
  grows by about **`+3.71 MiB`** per worktree (`287.6 MiB` → `432.4 MiB` over
  `N=1..40`), whereas shared `CARGO_TARGET_DIR` stays flat at **`924.0 MiB`**
  because Cargo overwrites the single target binary on each build. As a result,
  `c/a` narrows from `3.2×` (`N=1`) to **`2.1×`** (`N=40`).
- **Calculated values (not measured, excluded from table):** Using the
  measured `b` mean of `924.54 MiB` (`969,452,203 B`) per worktree from `N=12`,
  calculated `b` would be `18.06 GiB` at `N=20` (`51.6×` measured `a`) and
  `36.11 GiB` at `N=40` (`85.5×` measured `a`) — **below `100×`**. Gouri's
  output binaries sit outside `GOCACHE` (`21,400,418 B` / `20.41 MiB` each);
  Tauri's sit inside `target/` (`11,595,936 B` / `11.06 MiB` each). Including
  40 calculated Gouri output binaries (`816.4 MiB`, totaling `1.22 GiB` with
  `GOCACHE`), calculated `b` at `N=40` would be `29.6×`.

### Part 2: Concurrent warm 1-line rebuild time (all worktrees launched together)

Each worktree was built once first (warm), edited on one line with a unique
round marker, and all worktrees were released simultaneously via a barrier
under `nice -n 5` for 3 rounds. Setup `b` first attempted `N=10`, which stopped
cleanly before round 1 (`19.70 GiB < 20.00 GiB` floor; recorded in
`swarm_runs.jsonl`), so `b` ran at `N=5` (largest run completing all 3 rounds
above the floor) and is not ratio-compared against `N=20`.

| Setup | N | Rounds | First (median) | Median (median) | Last (median) | Lock waits / round | Own binary after all | Load avg (1 m range) |
| --- | ---: | ---: | ---: | ---: | ---: | --- | --- | --- |
| a. `gouri_shared_gocache` | 20 | 3 | `3.16 s` | `11.30 s` | `11.84 s` | `0/0/0` | `20/20, 20/20, 20/20` | `8.25–10.25` |
| b. `tauri_per_worktree_target` | 5 | 3 | `30.32 s` | `59.11 s` | `85.31 s` | `5/5/5` | `5/5, 5/5, 5/5` | `6.37–15.91` |
| c. `tauri_shared_target` | 20 | 3 | `33.50 s` | `333.05 s` | `593.53 s` | `20/20/20` | `1/20, 1/20, 1/20` | `6.01–8.08` |

- At `N=20`, `c` (`tauri_shared_target`) is **`10.6×` slower to first**,
  **`29.5×` slower to median**, and **`50.1×` slower to last** (`593.53 s` vs
  `11.84 s`) than `a`.
- **Lock waits observed (`"Blocking waiting for file lock"`):**
  - `a`: `0` lock waits across all 60 builds.
  - `b` (`N=5`): `5/5` worktrees waited in every round on `package cache`
    (`15/15` builds) and `shared package cache` (`3/15` builds); **no**
    `build directory` waits. Host Cargo config (`rustc` wrapper + `jobs = 2`)
    also limited concurrency.
  - `c` (`N=20`): `20/20` worktrees waited in every round — `build directory`
    (`57/60` builds, i.e., 19 of 20 per round) and `package cache` (`60/60`
    builds).
- **Binary overwrite proof (marker strings):**
  - `a` (`N=20`): `20` distinct output paths; `20/20` contained their own
    marker both at exit and after all 20 finished (`0/20` other markers).
  - `b` (`N=5`): `5` distinct output paths; `5/5` contained their own marker
    both at exit and after all 5 finished (`0/5` other markers).
  - `c` (`N=20`): **`1` shared output path**. Every build saw its own marker
    immediately upon exit (`20/20`), before the next waiting build finished
    linking (~`27 s` later), but after all 20 settled only **`1/20`** kept its
    own marker and **`19/20`** ended up with another worktree's binary.

### Reproducing swarm benchmark

```sh
# Quick default (N=5, cleans up after itself, prints tables)
python3 benchmarks/repro/swarm-bench.py 5

# Full protocol used above (adjust --work-dir and --min-free-gib for your disk)
python3 benchmarks/repro/swarm-bench.py 40 --part both \
  --part1-n 40 --part2-n 20 --part2-rounds 3 \
  --work-dir /path/to/scratch --min-free-gib 20 \
  --jsonl /path/to/swarm_runs.jsonl --summary-json /path/to/swarm_summary.json
```

`benchmarks/repro/worktree-cache.sh` and
`benchmarks/repro/tauri-worktree-cache.sh` also support `EDIT_FILE`,
`JSONL_OUT`, `MIN_FREE_GIB`, and `NICE_LEVEL`, and `tauri-worktree-cache.sh`
now passes `CARGO_TARGET_DIR` explicitly for baseline runs so a host Cargo
`target-dir` setting cannot silently merge per-worktree builds.
