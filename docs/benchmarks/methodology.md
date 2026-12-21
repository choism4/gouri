# Benchmark methodology

How gouri's numbers are measured, what they do and do not prove, and how to
check them on your own machine. If a number in the README cannot be traced to
a row in this document, treat it as a bug and open an issue.

## The claim being measured

gouri's thesis is about the **agent-era development loop**: many parallel
worktrees, repeated edit–verify cycles. The metrics that matter are therefore
dev-loop costs, not runtime throughput:

1. **Disk multiplied by worktrees** — build cache per parallel checkout.
2. **Edit–verify latency** — clean build, 1-line incremental rebuild, and a
   real-WebView smoke test.
3. **Toolchain weight** — what must be installed before the first build.

Runtime metrics (binary size, host RSS, CPU-bound throughput) are reported as
honest tradeoffs, not as the headline. Rust/Tauri wins several of those; see
"Where Rust Tauri v2 and Wails v2 win today" in the README.

## Evidence tiers

Not every published number has the same strength. They are labeled by tier
wherever they appear, and tiers are never averaged together.

| Tier | What it is | Reproducible by a stranger? |
| --- | --- | --- |
| **A. Repro script** | `benchmarks/repro/bench.sh` on `examples/smoke-app` (macOS) / `cmd/gouri` (non-macOS); `benchmarks/repro/worktree-cache.sh` (gouri side) and `benchmarks/repro/tauri-worktree-cache.sh` (Tauri side) for the worktree disk claim | Yes — clone and run; `bench.sh` <10 s on the reference machine at the default `RUNS=1` |
| **B. Public showcases** | Per-app migrations with public repos: CC Switch, OpenPencil, NeoHtop, ApiArk (all at gouri v0.4.0) | Yes — clone the showcase repo and rebuild; numbers are per-app |
| **C. Headline app** | The 756-command production desktop app behind "185 MB vs ~74 GB" | No — the app is not public. Conditions are stated transparently, and the measurement remains labeled Tier C (non-public) until replaced by a public reproducible equivalent |
| **D. Reference ranges** | Tauri/Electron/Wails figures taken from typical public ranges | No — explicitly labeled "reference", never "measured" |

Tier D numbers must never be quoted without the word "reference". Tier C
numbers must never be quoted without their app and machine (below).

## Reference machine and headline conditions

Unless a table says otherwise, measured numbers come from one machine:
**Apple M4 Pro, 12 cores, 24 GiB RAM, macOS arm64, `go1.26.0`,
`CGO_ENABLED=0`**. Single-machine results are a known limitation (see
"Threats to validity"); community runs on other hardware are welcome using
the submission template below.

Headline figures and their exact conditions (README, "Benchmarks and honest
tradeoffs"):

| Figure | App | Conditions |
| --- | --- | --- |
| 185 MB shared `GOCACHE` vs ~74 GB `target/` (20 worktrees) | 756-command app (Tier C) | ~3.7 GB `target/` × 20 vs one shared `GOCACHE`; Apple M4 Pro |
| 4.60 s clean build vs 147–572 s Tauri | 756-command app (Tier C) | Gouri: 3-run median. Tauri: opt-level 0/1 range |
| 1.44 s dev reload vs 44–53 s Tauri | 756-command app (Tier C) | 1-line edit, incremental; Gouri: 3-run median |
| 137.5 MiB vs 95.1 GiB (20 worktrees) | CC Switch showcase (Tier B) | Hybrid: Pure Go shell + domain cdylib — always state this caveat |
| 256.1 MiB vs 134.5 GiB | OpenPencil showcase (Tier B) | 100% Pure Go |
| 245.9 MiB vs 77.6 GiB | NeoHtop showcase (Tier B) | 100% Pure Go |
| 218 MiB vs 96–148 GiB | ApiArk showcase (Tier B) | 100% Pure Go; binary units (`MiB`/`GiB`, consistent with the `451–695×` ratio and the READMEs/docs site) |
| 3.440 s clean / 0.240 s incremental / 0.631 s verify | `examples/smoke-app` (Tier A) | **v0.1.0-bootstrap, measured 2026-12-06** — re-measurement on the current release is pending; do not quote as current-version performance |

The showcase rows explain why the disk numbers differ across the README:
each row is a different app with a different dependency graph. They are not
inconsistent measurements of one thing.

## What `bench.sh` actually measures

Read the script before quoting it. As of this writing it does, in order:

1. `go mod download` (untimed; module cache is warm afterwards).
2. **Clean build** with a fresh temporary `GOCACHE`,
   `-trimpath -ldflags="-s -w"`. Target differs by OS: `examples/smoke-app`
   on macOS, `./cmd/gouri` elsewhere — **macOS and Linux clean-build times
   from this script are not the same workload and must not be compared
   directly.**
3. **Warm incremental rebuild** after a 1-line edit (macOS only; isolated
   temp copy, working tree untouched).
4. **Populated `GOCACHE` size** as the sum of file sizes (not `du` blocks).
5. Stripped binary size, and on macOS the `.app` bundle size via
   `gouri build`.
6. **`gouri dev --smoke-test` wall time** (macOS only): build + real
   `WKWebView` boot + IPC, gated on a `smoke.pass` event.
7. **Cross-compile times** for `linux/amd64` and `windows/amd64`
   (6 core packages, `CGO_ENABLED=0`). Note: these run against the
   **default, warm `GOCACHE`**, not the fresh one — they measure warm
   cross-compilation, not cold.

Results print as a Markdown table and save to
`benchmarks/repro/last_run.json` (gitignored) with host, toolchain, commit,
and timestamp.

`RUNS` repeats every timed metric: `RUNS=3 bash benchmarks/repro/bench.sh`
reports medians in the table and `metrics.*`, with every raw value plus
min/max under `runs.*` in the JSON. Clean builds get a fresh `GOCACHE` per
run; the incremental runs reuse the last clean run's cache and change the
1-line marker each time; cross-compiles stay warm-cache as noted above.
Sizes (binary, bundle) are measured once. The default `RUNS=1` is a quick
check — numbers intended for publication should use `RUNS=3` or more and
say so.

### Known limitations of the script

- **Default is a single run.** `bench.sh` defaults to `RUNS=1` for speed;
  a single run is not a publishable number. Use `RUNS=3` (median + range)
  for anything quoted externally, as the published starter numbers did.
- **Worktree scripts measure one side each.**
  `benchmarks/repro/worktree-cache.sh` automates the shared-`GOCACHE`
  half (sequential growth per worktree plus a concurrent phase);
  `benchmarks/repro/tauri-worktree-cache.sh` automates the Tauri half
  (`cargo build` once per worktree of the same app, per-worktree
  `target/` summed; frontend build and `node_modules` excluded, so the
  Tauri disk figure is a lower bound). The headline ratio is Tier A
  only once both scripts have run on the same machine for the same app;
  until then it pairs a Tier A gouri figure with Tier B/C Tauri
  figures.
- **No competitor measurement.** Tauri/Electron columns are Tier D
  reference ranges, not same-machine runs.
- **Smoke test is macOS-only in the script**, although `--smoke-test`
  itself runs on Windows (0.80 s recorded) and Linux (`xvfb-run`).
- Timing includes process startup of the measured command; sub-100 ms
  figures carry that overhead.

## Reporting rules

Every published number must carry, in the same table or sentence:

- the **app** measured (starter / named showcase / 756-command app),
- the **machine and OS**,
- the **gouri version or commit** and toolchain version,
- the **date** measured,
- **measured vs reference** labeling (Tier A–C vs D),
- binary units (**MiB/GiB**) for disk and memory, with byte counts in the
  underlying JSON.

Ratios ("400× smaller") must be computable from the two numbers printed
next to them. If a ratio needs a number from another section, it is
misleading and must be rewritten.

## 20-worktree cache measurement

`benchmarks/repro/worktree-cache.sh` implements the gouri side:
`WORKTREES=20` (default) git worktrees of this repo at `HEAD` — plain
copies if there is no git checkout, recorded as `mode` in the JSON — each
building `TARGET` (default `./cmd/gouri`, `CGO_ENABLED=0`, no GUI launch)
once against one fresh shared `GOCACHE`, sequentially and then
concurrently (`PARALLEL` caps concurrency). It reports per-worktree build
times, cache size after each worktree, growth after worktree #1, and the
concurrent phase's wall time and final cache size, saving
`benchmarks/repro/worktree_last_run.json` (gitignored). `TMPDIR`,
`GOCACHE`, and `GOTMPDIR` are honoured as base locations when set; the
fresh caches are created under `GOCACHE` if given, never measuring or
polluting an existing cache.

`benchmarks/repro/tauri-worktree-cache.sh` implements the Tauri side:
`APP_DIR=/path/to/app WORKTREES=20` creates 20 worktrees of the same
app at the same commit (plain copies if no git checkout, recorded as
`mode`), runs `cargo build` once in each (debug profile by default,
`CARGO_PROFILE=release` for release), and sums the per-worktree
`target/` directories, saving `tauri_worktree_last_run.json`
(gitignored). `PHASE=concurrent` builds them in parallel and records
wall time. Baseline rules, enforced or recorded by the script:

1. `sccache`/shared `CARGO_TARGET_DIR` **off** for the baseline. An
   active `RUSTC_WRAPPER` is recorded in the JSON; `SHARED_TARGET=1`
   runs the shared-`target/` workaround as an explicit control (disk
   stops multiplying, Cargo's file lock serializes the builds) and
   must be reported separately — workarounds are a different claim.
2. Compare the summed `target/` against the single shared `GOCACHE`
   above, plus wall time for worktree #20's first build in both
   setups, from the same machine.
3. `node_modules` is excluded on both sides (copies skip it; the gouri
   script builds a Go package only). Frontend dependencies are
   identical in both stacks and must stay excluded or be counted
   symmetrically. The frontend build itself is also excluded, so the
   Tauri figure is a lower bound.

Until both scripts have run on the same machine for the same app,
quote the ratio as Tier A (gouri) vs Tier B/C (Tauri), never as a
single-tier measurement.

## Working draft protocol: same-machine competitor comparison

Reference ranges invite the (fair) cherry-picking accusation. A same-machine
Tauri run should use: the same frontend, `create-tauri-app` defaults plus
the plugins the gouri build uses, both `opt-level=0` (dev) and release
profiles reported separately, cold `target/` for clean build, and a 1-line
Rust edit for incremental. Publish the full command lines and raw runs, not
just medians.

## Submitting your own run

Run `RUNS=3 bash benchmarks/repro/bench.sh` (and optionally
`bash benchmarks/repro/worktree-cache.sh`; for the Tauri side,
`APP_DIR=... bash benchmarks/repro/tauri-worktree-cache.sh`), then open
an issue or PR with:

- the contents of `benchmarks/repro/last_run.json` (and
  `worktree_last_run.json` / `tauri_worktree_last_run.json` if you ran them),
- machine model, RAM, OS version, Go version (already in the JSON),
- anything unusual: thermal throttling, Rosetta/VM, antivirus, slow disk.

Results from VMs and shared CI runners are still useful if labeled as such;
they are never mixed into the reference-machine table.

## Threats to validity

- **One reference machine.** All Tier A–C numbers are Apple M4 Pro. Intel,
  Windows-native, and Linux-native figures will differ; the direction of
  the dev-loop gap is the claim, not the exact ratio on your hardware.
- **Starter numbers are stale** (v0.1.0-bootstrap, 2026-12-06) relative to
  the current release. Re-measurement is pending and will replace, not
  supplement, the old row.
- **Showcases are maintainer forks.** The four Tier B migrations are public
  and rebuildable, but they were performed by the gouri maintainer, not
  independent adopters. Independent migrations are the missing evidence
  tier and the project's stated next milestone.
- **CC Switch is hybrid.** Its shell is Pure Go; its domain logic remains a
  cdylib. Quoting CC Switch numbers as "Pure Go" without the caveat is a
  misquote.
- **Cache-size accounting differs by toolchain.** `GOCACHE` is shared by
  design; `target/` is per-worktree by default. That asymmetry *is* the
  thesis, but readers using `sccache` or a shared target dir will see a
  smaller disk gap and should compare against the workaround-aware
  protocol above once it exists.
