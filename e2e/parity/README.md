# Parity: the same app on Tauri and on Gouri

Gate 4 checks Gouri against expectations written in this repository, so it
cannot find behaviour nobody thought of. This harness has no expectations. It
runs one app on real Tauri and on Gouri, drives both with the same real OS
input, records what the OS and the page observe, and reports every value that
differs. Tauri is the oracle.

It only runs on GitHub Actions (`.github/workflows/parity.yml`): recording opens
windows, moves the real pointer, types on the real keyboard and changes the
clipboard and the display scale. The runner refuses to touch any of that unless
`GOURI_GUI_TESTS=1` is set and the machine is a GitHub-hosted runner. On a
disposable machine of your own, `PARITY_DRIVE_THIS_DESKTOP=yes` replaces the
second condition. A display scale or mouse button it could not put back fails
the job.

## Reading a result

The job summary has one row per scenario:

* **same**: every Gouri run equals one whole Tauri run, after the allowed
  differences below.
* **different**: at least one value of a Gouri run was in no Tauri run. A
  tracked difference still reads "different"; tracking only stops it from
  failing CI a second time.
* **inconclusive**: the evidence does not allow a verdict, and the job fails.
* **blocked**: the machine cannot perform the gesture (decided by asking the
  Tauri app, never the Gouri app). It says nothing about Gouri. A scenario that
  is blocked without `mayBlock` in `runner/scenarios.go` fails the job.

These make a scenario inconclusive:

* a run is missing, repeated, from another OS, another recording or another
  build, or did not go through exactly the planned steps in order. The plan
  comes from the scenario in the source, not from a trace. If Gouri alone stops
  because the app did not react, that is a difference;
* an action or a page query failed on Tauri;
* the app did not come to rest in time, a native reading or a screenshot
  failed, or page messages were lost;
* Gouri matches Tauri only as a mix of several runs. Values that belong together
  must come from one run;
* two or more Tauri runs deviate from the others in the same step. A single run
  that deviates is listed, but does not fail the job.

What a "same" proves: on that runner image, for that gesture, none of the
recorded values differed in any of the runs. It does not cover other OS
versions, architectures, DPI settings, or anything the trace does not record.
In particular:

* the screenshot is reduced to 24 mean brightness values; a small control or
  another hue can change without a trace;
* the order of events between two observers (page and OS, or the `tauri://` and
  DOM events of one page) is not compared. `order` in the trace keeps the order
  each page itself saw;
* the WebView's profile (storage, cookies, cache) is shared by all runs of an
  app on one runner;
* the two hosts report the end of the app differently. Tauri passes on its
  `ExitRequested` and `Exit` events. Gouri has no exit event and gives its exit
  hook no code, so `app/main.go` writes `exit` after `Run` returns and always
  reports the code as null. A Gouri that exits with a wrong code from such a
  request shows only in the exit code of the process;
* the sample app enables the Tauri features `tray-icon` and `image-png`, and
  links serde and serde_json itself. A default Tauri app can be built with other
  features of the shared crates.

## Not covered

No scenario covers these, so a table without differences says nothing about
them:

* several webviews in one window (child webviews);
* native dialogs (open, save, message);
* the clipboard API. Copy and paste by keyboard are covered;
* deep links and single-instance delivery;
* restarting the app and restoring its windows;
* downloads;
* page zoom;
* printing;
* text input through an input method (IME);
* a scale change on macOS: the hosted runners have one display at 1x.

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
events nor native state change for three polls, then records the state. Every
event of a run is in exactly one step: a step begins where the one before it
ended, so what happens during the gesture itself, while the state is read or
between two gestures is recorded too. The last step, `end`, has no gesture and
holds what came late. A step has:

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
* a screenshot, compared only as a coarse brightness grid;
* the input that was injected, and when.

Values keep their JSON type from the page to the report: `true` is not
`"true"`, and a missing value is neither `null` nor any string. Each run starts
with a text of its own on the clipboard, so a paste cannot find what another run
copied, and Tauri and Gouri take turns in going first.

A drag is two steps, one while the button is still held, because the OS runs its
own event loop there.

## Allowed and known differences

`allowed.json` is for what carries no behaviour or varies between runs of Tauri
itself. A rule names the steps and values it is about. No kind of rule drops an
event or a value altogether:

| Kind | Two runs are equivalent if |
| --- | --- |
| `pair` | one has exactly this value and the other exactly that one |
| `tolerance` | a number is off by at most this much |
| `values` | both show one of the listed observations, all keys taken together |
| `sequences` | both show one of the listed event sequences, payloads included |
| `reordered` | the same occurrences of an event came in another order |
| `unordered` | an event came at another place among the others |
| `burst` | a gesture reported more or fewer values on the way from the first to the last one |
| `settled` | an animation passed through other values before the last one |

An event rule is only used where the streams are not equal as recorded.

`known_differences.json` is for real differences. CI fails on a difference that
is not listed, and on a listed one that no longer shows, so the change that
fixes one also removes its lines. Each line has the places, one exact key and
the exact values, written as the report shows them; another value or another key
is new. `flaky` marks a line that does not show in every run. Entries with
`compatibility` are differences by design that an app can still notice, such as
the origin of the page; the report lists them in a section of their own.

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
the runtime under test or on what it observes, and must do nothing outside its
steps: the report runs it without an app to learn the plan. Then run CI, look at both screenshots, and give every
new difference an entry in one of the two lists.
