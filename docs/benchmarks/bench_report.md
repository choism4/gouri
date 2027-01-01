# Gouri Benchmarks & Footprint Report (`46f8d8838`, `2026-12-31`)

Side-by-side starter measurements of Gouri (`46f8d8838`, `v0.13.0-14-g46f8d8838`)
and Tauri v2 (`tauri =2.12.7`, `tauri-plugin-fs =2.7.1`) on one Apple M4 Pro
(12 cores, 24 GiB RAM, macOS 27.0.1 `arm64`, `go1.26.0`, `rustc 1.98.1`,
`cargo 1.98.1`). Raw runs live in [`results.json`](./results.json); protocol
and load notes live in [`methodology.md`](./methodology.md).

![Build Speed (Starter Pair)](./build_speed.svg)

![Binary Size & Worktree Cache (Starter Pair)](./binary_size_and_loop.svg)

## 1. Private 756-command desktop app (older measurement, not reproducible)

Measured earlier on Apple M4 Pro comparing the same 756-command desktop app on
Rust Tauri v2 vs Pure Go Gouri (Go 1.26, `CGO_ENABLED=0`). Not re-measured on
`46f8d8838`.

| Metric | Rust Tauri v2 | Gouri (Pure Go) | Difference |
| --- | ---: | ---: | --- |
| Build cache (20 worktrees) | `74 GB` (`~3.7 GB × 20`, calculated) | **`185 MB`** shared `GOCACHE` | **`400×` smaller** |
| Clean build | `147–572 s` (`opt-level 0/1`) | **`4.60 s`** (3-run median) | **`32–124×` faster** |
| Dev reload (1-line edit) | `44–53 s` (incremental) | **`1.44 s`** (3-run median) | **`31–37×` faster** |

## 2. Starter pair (`46f8d8838`, `2026-12-31`, release)

- **Gouri:** `./examples/smoke-app`, `CGO_ENABLED=0 -trimpath -ldflags="-s -w"`
- **Tauri:** `benchmarks/repro/tauri-starter`, `release`
  (`opt-level=3`, `debug=false`, `incremental=false`, `strip=true`,
  `lto=false`, `codegen-units=16`)

| Metric | Gouri | Tauri | Notes |
| --- | ---: | ---: | --- |
| Clean build (`macos-15` CI, run `52966929181`) | **27.20 s** (`23.50–28.77 s`) | **154.26 s** (`145.83–187.05 s`) | `5.7×` faster (5 alternating runs, clean `CARGO_HOME`) |
| 1-line incremental rebuild (warm, `macos-15` CI) | **1.31 s** (`0.94–1.77 s`) | **37.52 s** (`30.11–46.28 s`) | `28.7×` faster (5 alternating runs, clean `CARGO_HOME`) |
| Stripped binary | 20.69 MiB (`21,691,954 B`) | **11.06 MiB** (`11,595,984 B`) | **Gouri 1.87× larger** |
| `.app` bundle (`gouri build`) | 20.57 MiB (`21,568,964 B`) | — (+~18 KiB plist/icon) | **Gouri 1.86× larger (+9.51 MiB)** |
| Host + WebKit memory & start-up | See table below (`benchmarks/repro/gouri-starter`) | See table below (`benchmarks/repro/tauri-starter`) | Measured in CI (`2026-12-31`, run `52911817012`) |

`smoke-app` links all built-in plugins; `tauri-starter` links `tauri-plugin-fs`
only. With `BENCH_PRINT_READY=1` added, Tauri's stripped binary is `11.07 MiB`
(`11,612,448 B`).

### Memory and start-up (`benchmarks/repro/gouri-starter` vs `benchmarks/repro/tauri-starter`)

Measured in GitHub Actions [run `52911817012`](https://github.com/choism4/gouri/actions/runs/52911817012) on `2026-12-31` (`macos-15`, Apple M1 virtual machine, 3 cores, 7 GiB RAM) at Gouri **`14bc389`** (`v0.13.0` plus 26 later commits) vs Tauri **`2.12.7`**. Both apps opened the same page in alternating order (10 valid runs per side, 0 invalid runs; warm-up runs were uncounted), with start-up recorded when the first ping reached the backend and memory sampled 3 s later. **Memory footprint** (from macOS `footprint`) is what Activity Monitor shows and is used as the main memory figure. **Tauri uses less memory.**

| Metric — median (min to max) | Gouri (`gouri-starter`) | Tauri (`tauri-starter`) | Difference |
| --- | ---: | ---: | --- |
| Memory footprint, app + WebKit | 65.98 MiB (65.02 to 67.06) | **55.0 MiB** (54.09 to 55.06) | **Gouri 1.20× more** |
| Memory footprint, app process only | 26.5 MiB (26 to 27) | **17.0 MiB** (17 to 17) | **Gouri 1.56× more** |
| RSS, app + WebKit | 158.58 MiB (149.05 to 159.36) | **136.75 MiB** (131.75 to 141.78) | **Gouri 1.16× more** |
| Start-up to first ping (overall) | 1.39 s (1.27 to 1.48) | **1.29 s** (1.23 to 1.37) | See position breakdown |

Start-up has two groups on both sides: starting right after itself is about `0.12 s` faster than starting after the other app, so the overall medians fall between the two groups (Gouri after self `1.28 s` / `1,275.72 ms` [n=4] vs after Tauri `1.40 s` / `1,402.12 ms` [n=6]; Tauri after self `1.23 s` / `1,233.37 ms` [n=5] vs after Gouri `1.35 s` / `1,350.81 ms` [n=5]). Compared in the same position (`order_in_round`), Gouri is about `0.05 s` slower:

- **`order_in_round=1` (n=5 each):** Gouri **1.28 s** (`1,277.99 ms`) vs Tauri **1.23 s** (`1,233.37 ms`), `+0.045 s` (`+44.62 ms`).
- **`order_in_round=2` (n=5 each):** Gouri **1.40 s** (`1,396.69 ms`) vs Tauri **1.35 s** (`1,350.81 ms`), `+0.046 s` (`+45.88 ms`).

Overall start-up result: **about the same, Gouri slightly slower on this machine**. These absolute times belong to a small 3-core, 7 GiB virtual machine; do not compare them with times from another computer. Note that this measurement used `benchmarks/repro/gouri-starter`, whereas the build and `20.57 MiB` size table above used `examples/smoke-app`.

### Worktree build cache (starter pair, release: `examples/smoke-app` vs `benchmarks/repro/tauri-starter`)

Gouri really built 20 git worktrees (`examples/smoke-app`). Tauri really built
3 git worktrees sequentially (baseline) and 3 concurrently with a shared
`CARGO_TARGET_DIR` (control); 5 and 20 baseline Tauri values are calculated.

| Worktrees | Gouri shared `GOCACHE` (measured) | Tauri per-worktree `target/` | Ratio | Tauri shared `CARGO_TARGET_DIR` (control) |
| ---: | ---: | ---: | ---: | ---: |
| 1 | **282.35 MiB** (`296,061,603 B`) | 832.40 MiB (`0.813 GiB`) | **2.9×** | 832.36 MiB (`0.813 GiB`) |
| 3 | — | 2.439 GiB (`2,618,498,568 B`, measured) | — | **0.813 GiB** (`65.05 s` wall) |
| 5 | **284.16 MiB** (`297,958,735 B`) | 4.06 GiB *(calculated `5×`)* | **14.6×** | — |
| 20 | **290.95 MiB** (`305,087,423 B`) | 16.26 GiB *(calculated `20×`)* | **57×** | — (`2.9×` if shared) |

- Gouri cache growth from worktree #2 to #20 combined: **+8.61 MiB**.
- Gouri 20-worktree concurrent wall time (`parallel=20`, fresh `GOCACHE`):
  `127.83 s` (final cache `290.95 MiB`).
- **Shared `CARGO_TARGET_DIR` tradeoff:** saves `1.63 GiB` at 3 worktrees
  (`~15.4 GiB` estimated at 20 worktrees), bringing disk to `2.9×` Gouri.
  Cargo's build-directory lock serializes concurrent builds (`65.05 s` wall for
  3 concurrent worktrees vs `37.86 s` for 1 cold build).

## 3. Where Gouri is worse

1. **Mobile targets & ecosystem maturity (Tauri v2 / Wails v2).** Tauri v2
   supports iOS and Android alongside desktop, and both Tauri v2 and Wails v2
   have larger third-party ecosystems.
2. **Smaller starter binaries (Tauri).** Gouri's `.app` is **20.57 MiB** vs
   Tauri's **11.06 MiB** stripped binary (**1.86× larger, +9.51 MiB**), due to
   Go's runtime, GC, reflection metadata, and the translated window code from
   `v0.6.0`.
3. **Lower memory usage (Tauri).** Tauri uses less memory on `macos-15`
   CI ([run `52911817012`](https://github.com/choism4/gouri/actions/runs/52911817012),
   `2026-12-31`, `v0.13.0` plus 26 later commits, `gouri-starter` vs
   `tauri-starter`): Activity Monitor memory footprint is **65.98 MiB** vs
   **55.0 MiB** app + WebKit (**1.20× more**) and **26.5 MiB** vs **17.0 MiB**
   app process only (**1.56× more**); RSS is **158.58 MiB** vs **136.75 MiB**
   app + WebKit (**1.16× more**). Start-up is about the same, Gouri slightly
   slower on this machine (about `0.05 s` slower in the same position).
4. **1-worktree and shared-`target/` cache (Tauri).** At 1 worktree or with
   shared `CARGO_TARGET_DIR`, disk is `2.9×` Gouri, not `57×` or `100×`.
5. **Zero-GC CPU-bound work (Tauri).** LLVM without GC pauses leads by
   **2–5×** on tight numerical, DSP, or codec loops.

## 4. Older dated measurements (not re-measured on `46f8d8838`)

- **`v0.1.0-bootstrap` (`dd0dac7`, `2026-12-06`):** `gouri dev --smoke-test`
  `0.631 s`, `gate1` `0.329 s`, 1 MiB `gouri://` fetch `1.00 ms`, 4 MiB router
  `6.917 µs`, cross-compile `linux/amd64` `93.8 ms` / `windows/amd64` `96.8 ms`,
  stripped binary `7.50 MiB`. (The older single-process host RSS reading from
  that run is kept only in `historical_not_remeasured.v0_1_0_bootstrap` of
  [`results.json`](./results.json).)
- **Public showcases (`v0.13.0`, `2026-12-31`, 3-trial median under background load):**
  OpenPencil `402.2 MiB (14 wt)` vs `89.66 GiB (14 wt)` (`228.2×` `a1`, `90.1×` `a2` w/ bins; 14 real worktrees on `macos-15` CI `53041032571`),
  clean release `34.12 s` vs `525.77 s`, clean debug `34.98 s` vs `232.23 s`,
  incremental `2.62 s` vs `7.71 s`, stripped release binary `18.12 MiB` vs
  `12.66 MiB` (`1.43×` larger), load `5.75/8.60/7.74` → `11.33/9.66/8.23`;
  NeoHtop `415.0 MiB` vs `63.77 GiB` (`157.4×` `a1`, `51.0×` `a2` w/ bins; 20 real worktrees on `macos-15` CI `53011479245`),
  clean release `24.79 s` vs `255.71 s`, clean debug `24.35 s` vs `152.88 s`,
  incremental `1.79 s` vs `13.59 s`, stripped release binary `18.03 MiB` vs
  `5.69 MiB` (`3.17×` larger), load `10.50/9.52/8.19` → `13.47/10.64/8.73`.
  Rust columns are from the earlier unthrottled runs.
- **Public showcases (figures from `v0.4.0`; repos use `v0.5.0`):** CC Switch
  (hybrid) `137.5 MiB` vs `95.1 GiB`, ApiArk `218 MiB` vs `96–148 GiB`.
