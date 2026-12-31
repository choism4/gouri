# Gouri Benchmarks & Footprint Report (`46f8d8838`, `2026-12-31`)

Side-by-side measurements of Gouri (`46f8d8838`, `v0.13.0-14-g46f8d8838`) and
Tauri v2 (`tauri =2.12.7`, `tauri-plugin-fs =2.7.1`) on one Apple M4 Pro
(12 cores, 24 GiB RAM, macOS 27.0.1 `arm64`, `go1.26.0`, `rustc 1.98.1`,
`cargo 1.98.1`). Raw runs live in [`results.json`](./results.json); protocol
and caveats live in [`methodology.md`](./methodology.md).

![Build Speed (Starter Pair)](./build_speed.svg)

![Binary Size & Worktree Cache (Starter Pair)](./binary_size_and_loop.svg)

## 1. Starter pair (release, same machine)

- **Gouri:** `./examples/smoke-app`, `CGO_ENABLED=0 -trimpath -ldflags="-s -w"`
- **Tauri:** `benchmarks/repro/tauri-starter`, `release`
  (`opt-level=3`, `debug=false`, `incremental=false`, `strip=true`,
  `lto=false`, `codegen-units=16`)

| Metric | Gouri (`46f8d8838`) | Tauri (`2.12.7`) | Delta |
| --- | ---: | ---: | --- |
| Clean build (low-load series) | **6.81 s** (`6.64–7.10 s`) | 176.98 s (`174.68–473.02 s`)* | Faster; see note* |
| Clean build (high-load series) | **9.74 s** (`8.18–16.62 s`) | 216.78 s (`196.32–234.76 s`)* | Faster; see note* |
| Clean build (`tauri-worktree-cache.sh`) | — | **42.25 s** (`37.86–42.89 s`) | 3 cold git worktrees |
| 1-line incremental rebuild (warm) | **0.65 s** (`0.64–1.08 s`) | **13.50 s** (`13.41–13.80 s`) | **20.8× faster** |
| Stripped binary | 20.69 MiB (`21,691,954 B`) | **11.06 MiB** (`11,595,984 B`) | **Gouri 1.87× larger** |
| `.app` bundle (`gouri build`) | 20.57 MiB (`21,568,964 B`) | — (+~18 KiB plist/icon) | **Gouri 1.86× larger (+9.51 MiB)** |
| Host + WebKit memory & start-up | Pending CI runner | Pending CI runner | `.github/workflows/bench-runtime.yml` |

\* Host `rustc` ran through an active wrapper outside this repo, plus
background load (`4.1–28.2`). `tauri-worktree-cache.sh` measured `37.86–42.89 s`
clean; `compare-pair.py` measured `174.68–234.76 s` (one outlier `473.02 s`).
With `BENCH_PRINT_READY=1` added, Tauri's stripped binary is `11.07 MiB`
(`11,612,448 B`). `smoke-app` links all built-in plugins; `tauri-starter` links
`tauri-plugin-fs` only.

## 2. Worktree build cache (starter pair, release)

Gouri really built 20 git worktrees (`examples/smoke-app`). Tauri really built
3 git worktrees sequentially (baseline) and 3 concurrently with a shared
`CARGO_TARGET_DIR` (control); 5 and 20 baseline Tauri values are calculated.

| Worktrees | Gouri shared `GOCACHE` (measured) | Tauri per-worktree `target/` | Ratio | Tauri shared `CARGO_TARGET_DIR` (control) |
| ---: | ---: | ---: | ---: | ---: |
| 1 | **282.35 MiB** (`296,061,603 B`) | 832.40 MiB (`0.813 GiB`) | **2.9×** | 832.36 MiB (`0.813 GiB`) |
| 3 | — | 2.439 GiB (`2,618,498,568 B`, measured) | — | **0.813 GiB** (`65.05 s` wall) |
| 5 | **284.16 MiB** (`297,958,735 B`) | 4.06 GiB *(calculated `5×`)* | **14.6×** | — |
| 20 | **290.95 MiB** (`305,087,423 B`) | 16.26 GiB *(calculated `20×`)* | **57.2×** | — (**2.9×** if shared) |

- Gouri cache growth from worktree #2 to #20 combined: **+8.61 MiB**.
- Gouri 20-worktree concurrent wall time (`parallel=20`, fresh `GOCACHE`):
  `127.83 s` (final cache `290.95 MiB`).
- Using `compare-pair.py`'s single `target/` (`0.894 GiB` / `960,127,556 B`),
  calculated 20-worktree Tauri is `17.88 GiB` (**62.9×** Gouri). Neither ratio
  reaches `100×`.
- **Shared `CARGO_TARGET_DIR` tradeoff:** saves `1.63 GiB` at 3 worktrees
  (`~15.4 GiB` estimated at 20 worktrees), reducing the disk gap to `2.9×`.
  Cargo's build-directory lock serializes concurrent builds (`65.05 s` wall for
  3 concurrent worktrees vs `37.86 s` for 1 cold build).

## 3. Showcase rebuild check (`46f8d8838`)

Both candidate showcases were cloned locally with `go.mod` pointed at
`46f8d8838` (never pushed):

- **NeoHtop** (`choism4/neohtop-gouri` `2bd55f0`, tag `1.3.0-gouri.1`): **fails
  to build** — `companion_darwin.go:10` and `icons_darwin.go:21` import
  `github.com/choism4/gouri/pkg/runtime/darwin/objc`, moved to
  `internal/port/sys/objc` in commit `7fd74a443` (before `v0.10.0`).
- **OpenPencil** (`choism4/open-pencil-gouri` `f21a0c6`, tag `0.18.0-gouri.1`):
  **fails to build** — `domain_files_darwin.go:9`, `domain_network_darwin.go:16`,
  and `domain_system_darwin.go:11` import the same removed package.

## 4. Where Gouri is worse

1. **Starter app size:** Gouri's `.app` is **20.57 MiB** vs Tauri's **11.06 MiB**
   stripped binary (**1.86× larger, +9.51 MiB**) because Go embeds its runtime,
   GC, reflection metadata, and the translated window code introduced in `v0.6.0`.
2. **Memory & start-up:** Not yet re-measured side by side (requires a macOS CI
   runner). The older `v0.1.0-bootstrap` (`2026-12-06`) measurement recorded
   `115.03 MiB` host RSS after `WKWebView` boot (no Tauri comparison).
3. **1-worktree and shared-target disk cache:** At 1 worktree (or with shared
   `CARGO_TARGET_DIR`), Tauri is only `2.9×` larger than Gouri, not `57×` or
   `100×`.
4. **Showcase compatibility:** Current `main` breaks external modules that
   imported `pkg/runtime/darwin/objc` (fixed in `internal/` only).

## 5. Older measurements (not re-measured on `46f8d8838`)

- **`v0.1.0-bootstrap` (`dd0dac7`, `2026-12-06`):** `gouri dev --smoke-test`
  `0.631 s`, `gate1` `0.329 s`, host RSS `115.03 MiB` (no Tauri baseline),
  1 MiB `gouri://` fetch `1.00 ms`, 4 MiB router `6.917 µs`, cross-compile
  `linux/amd64` `93.8 ms` / `windows/amd64` `96.8 ms`, stripped binary
  `7.50 MiB`.
- **`v0.4.0` public showcases (before `v0.6.0` + `7fd74a443`):** CC Switch
  (hybrid) `137.5 MiB` vs `95.1 GiB`, OpenPencil `256.1 MiB` vs `134.5 GiB`,
  NeoHtop `245.9 MiB` vs `77.6 GiB`, ApiArk `218 MiB` vs `96–148 GiB`.
- **Private 756-command app (not reproducible):** `185 MB` shared `GOCACHE` vs
  `~74 GB` `target/` (20 worktrees), `4.60 s` vs `147–572 s` clean (`opt-level
  0/1`), `1.44 s` vs `44–53 s` incremental.
