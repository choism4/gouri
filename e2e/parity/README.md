# Parity: the same app on Tauri and on Gouri

Gate 4 checks Gouri against expectations written in this repository, so it
cannot find behaviour nobody thought of. This harness has no expectations. It
runs one app on real Tauri and on Gouri, drives both with the same real OS
input, records what the OS and the page observe, and reports every value that
differs. Tauri is the oracle.

It only runs on GitHub Actions (`.github/workflows/parity.yml`): recording opens
windows, moves the real pointer and types on the real keyboard, and refuses to
start unless `GOURI_GUI_TESTS=1`.

## Reading a result

The job summary has one row per scenario:

* **same**: no value differed, after the allowed differences below.
* **different**: at least one did. A tracked difference still reads "different";
  tracking only stops it from failing CI a second time.
* **could not run**: the machine cannot perform the gesture (decided by asking
  the Tauri app, never the Gouri app). It says nothing about Gouri.

"Tauri vs Tauri" compares every Tauri run with the other Tauri runs. If that is
not stable, the harness, not Gouri, has a problem, and the job fails: that is
when two or more Tauri runs deviate in a step. A single run that deviates is
listed in the report, but does not fail the job.

What a "same" proves: on that runner image, for that gesture, none of the
recorded values differed in any of the runs. It does not cover other OS
versions, architectures, DPI settings, or anything the trace does not record.

## Layout

| Path | What it is |
| --- | --- |
| `app/dist` | The frontend. Both builds embed these files unchanged; it uses only `window.__TAURI__` and the DOM. |
| `app/src-tauri` | The Tauri half. `Cargo.toml` and `Cargo.lock` pin tauri 2.12.7, tauri-runtime 2.12.4, tauri-runtime-wry 2.12.5, tauri-utils 2.10.4, tao 0.37.3, wry 0.57.4, muda 0.20.0, tray-icon 0.25.1, window-vibrancy 0.8.1 and webview2-com 0.39.1. |
| `app/main.go` | The Gouri half: the wiring `gouri migrate` generates. A unit test keeps `gouri.conf.json` equal to the translation of `tauri.conf.json`. |
| `probe/` | macOS: a dylib inserted into both apps, so one piece of code reads both through AppKit. Windows is read from outside, through user32 and dwmapi. |
| `runner/` | Launches an app per scenario and run, performs the gestures through Gate 4's `osinput`, and records the trace. |
| `oracle/` | Trace format, comparison and report. No OS dependency, unit tested everywhere. |
| `allowed.json` | Every allowed difference, with its reason. |
| `known_differences.json` | Real differences already found. |

Reused from Gate 4: `osinput`, `dragsource`, `ci/macos-grant-input.sh` and the
`GOURI_GUI_TESTS` guard.

## The trace

A scenario is a list of steps. After each gesture the runner waits until neither
events nor native state change for three polls, then records:

* events, in the order each observer saw them: the page (`tauri://` events,
  DOM events and API replies are separate streams, since their relative order
  varies on Tauri too;
  DOM events carry `isTrusted`), the app process (close requested, destroyed,
  exit), and the OS (AppKit notifications, or WinEvents);
* native state: windows, classes, title, every style bit, frames, z-order,
  visibility, icon and cursor fingerprints, DPI, menus with their accelerators,
  hit-test results on Windows, WKWebView settings on macOS;
* page state: DOM values and every window getter of the JS API;
* whether the process is alive, its exit code and crash text;
* a screenshot, compared only as a coarse brightness grid.

A drag is two steps, one while the button is still held, because the OS runs its
own event loop there.

## Allowed and known differences

`allowed.json` is for values that carry no behaviour: `tolerance` (a number may
be off by that much), `pair` (exactly these two values), `unstable` (a handle or
a clock), `burst` (how many intermediate events a gesture fires), `unordered`
(an event's place among the others) and `settled` (only the last payload in the
step, for values an OS animation passes through). A rule that
covers a whole branch, or has no reason, is rejected by a unit test.

`known_differences.json` is for real differences. CI fails on a difference that
is not listed, and on an entry that no longer shows, so the change that fixes
one also removes its entry. An entry matches by scenario, step and key, and by
value or offset where one is given: then any other value counts as new again.
An entry that covers every scenario must give one.

## Commands

```
bash scripts/parity.sh tauri  out    # build with Tauri (Rust and Node)
bash scripts/parity.sh gouri  out    # build with Gouri, plus runner and probe
bash scripts/parity.sh record out    # CI only
PARITY_OS=darwin bash scripts/parity.sh report out   # compare downloaded traces
```

To study a CI run locally, download its `parity-traces-*` artifacts into
`out/traces` and run `report`. That opens no windows.

## Adding a scenario

Add an entry to `scenarios()` in `runner/scenarios.go`. It must not branch on
the runtime under test. Then run CI, look at both screenshots, and give every
new difference an entry in one of the two lists.
