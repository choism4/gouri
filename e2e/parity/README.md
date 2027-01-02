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
the job. On macOS the scale changes by a second, virtual display that is the main one
for a while, so windows of other apps may move; both end with the runner, also if it is
killed.

Pull requests and scheduled runs compare macOS on Intel. To investigate
an Apple silicon result from Gate 4, dispatch the workflow on the same branch
with `macos_arm64=true`. Both the Tauri build and the drivers will use that
runner type. Windows still runs alongside it. For example:

```sh
gh workflow run parity.yml --ref "$(git branch --show-current)" -f macos_arm64=true -f only='^(drag-command|drag-region|tray|tray-setup)$' -f runs=8
```

To check whether the first launch on a fresh desktop affects the result,
pass `-f gouri_first=true` to a manual run or set `PARITY_GOURI_FIRST=true`
for `scripts/parity.sh record`. Each scenario still alternates the two
runtimes. Tauri runs first by default. Use a scenario without a preliminary
environment check, such as `dialog`, to isolate the first application launch.

## Reading a result

The job summary has one row per scenario:

* **same**: every Gouri run equals one whole Tauri run, after the allowed
  differences below. After a [repetition](#repetitions): no value came so much more
  often in one app than in the other that chance hardly explains it.
* **different**: a consistent difference, a fault one run proves, or a significant rate difference. A
  tracked difference still reads "different"; tracking only stops it from
  failing CI a second time.
* **inconclusive**: the evidence does not allow a verdict, and the job fails. If a
  repetition can give one, the job "Repeat" decides instead.
* **blocked**: the machine cannot perform the gesture (decided by asking the
  Tauri app, never the Gouri app). It says nothing about Gouri, and the job
  fails, also where that was to be expected.

The exit code of `report` adds up: 1 if there are differences that are not
tracked, tracked ones that are gone, or a broken build that was not caught; 4 if
a scenario is inconclusive; 8 if one is blocked; 16 if one has to be repeated, see
[Repetitions](#repetitions). With `-again`, as in CI, the names of the last go to a
file and the 16 is left out. 2 means
that there is no report, for example because no scenario was selected or the
builds are of another commit. Only 0 says that everything was compared and
nothing is new.

These make a scenario inconclusive:

* a run is missing, repeated, from another OS or of another build than the job
  that built the apps wrote down (`builds.json`), or parts of the recording are
  mixed up;
* a run did not go through exactly the planned steps in order. The plan comes
  from the scenario in the source, not from a trace. If Gouri alone stops
  because the app did not react, that is a difference;
* Tauri was not in the state the plan says: which windows exist after a step,
  whether the step ends the app, and with which exit code. A Gouri that dies
  beside a healthy Tauri is different; two apps that die are not the same;
* something is missing in a Tauri run that every recording contains: the events
  of the launch, or one of the values in `required.json`. A key alone is not
  enough. The value must have the type or be one of the values listed there, and
  no fact of Tauri may be null unless a list says so;
* the native reading did not succeed, on either side;
* a step did not do to Tauri what `essential.json` says, or the scenario does not
  have exactly the steps listed there;
* an action or a page query failed on Tauri;
* the app did not come to rest in time, a native reading or a screenshot
  failed, the image file is missing or cannot be decoded to its end, or messages
  of the app were lost;
* it has to be repeated:
  * one Tauri run of three lacks evidence for one of the reasons above, and nothing is
    certain without it. That happened in 3 of 449 recordings. More than one, or one of
    Gouri, fails the job;
  * one Tauri run of three sent [resizes](#events-that-a-run-may-leave-out) in an order that
    no rule describes, all runs have evidence, and nothing is certain without it. With two
    such runs the job fails;
  * a value of some Gouri runs, but not of all, was in no Tauri run;
  * Gouri matches Tauri only as a mix of several runs. Values that belong together
    must come from one run;
  * two or more Tauri runs deviate from the others in the same step. A single run
    that deviates is listed, but does not fail the job. A run that equals another
    one does not deviate; the column "Tauri vs Tauri" then counts the variants.

### Repetitions

Three runs of each app cannot judge a value that is not always the same. In the
jobs of 25 December 2026, all with the same version of Tauri on the same image, the
three Tauri runs of one job were compared with those of another as if they were
Gouri. That failed 93 of 884 times on macOS and 82 of 1060 on Windows. The Gouri
runs failed 90 and 79 times. With some 45 scenarios in a job, the check was red
whatever Gouri did.

So a scenario that differs in some runs only is recorded again, usually with 16 runs of each
app, and judged by how often each value came. The runs are divided at random among
two apps 9999 times. If the values are as far apart as here in less than 1 % of the
divisions, Gouri is different and the job "Repeat" fails. One of these values is
whether a run differs from the usual one at all: a Gouri that does something else
wrong in each run is different, although nothing of it comes often. Where most Tauri
runs differ from the usual one too, as in `native-view-below` on Windows, that shows
nothing. If no value alone
is a new difference, the same is asked about every two values that vary: Tauri may have
both or neither where Gouri has one of them. These are two questions with a limit of
1 % each, so equal apps can come out different in up to 2 % of the repetitions.

The first comparison can still fail immediately in these cases.

* a difference that shows in all three Gouri runs, except for the measured
  [resize sequences](#events-that-a-run-may-leave-out)
* a single wrong final size, position or scale during a Windows scale change,
  or a missing or stale last trusted page resize, even in the repetition
* a Gouri that crashes, ends too early or with another exit code, does not do what the
  next step needs, or whose page gives no answer where that of Tauri does. A Gouri run
  that could not be recorded to the end counts as well, because an app that hangs or
  dies while it is looked at leaves just that. None of 1595 Gouri runs was like this.

An app that still runs where it should have ended is left to a repetition, because one
Tauri run did that too. Up to 6 of 16 Gouri runs may do it.

A listed difference (`known_differences.json`) is never new, and it is none in a
scenario where Tauri shows it about as often as Gouri.

The recordings of those jobs were judged this way in random halves, Tauri against
Tauri: 2 of 880 comparisons were different, both for an event that a run may leave
out, whose rate has a rule of its own. It covers those of which there are
enough recordings: 8 scenarios on macOS and 14 on Windows.

This is from how many runs on 16 runs show a difference, if nothing else varies. With
many other values that vary, it takes one or two more:

| Tauri runs with the value | Gouri runs with the value |
| --- | --- |
| 0 of 16 | 7 of 16 |
| 1 of 16 | 9 of 16 |
| 2 of 16 | 11 of 16 |
| 4 of 16 | 13 of 16 |
| 8 of 16 | 16 of 16 |

A rarer one passes and only shows in the table "How often each value came". The same
value in the table of several jobs is worth a look.

Two values that belong together are only noticed if each of them comes often. If Tauri
always has the same number in two places and Gouri never does, 16 runs show it where
there are four different numbers, but hardly where there are eight. A listed value is
not looked at together with others.

A number that varies in Tauri and that Gouri never has right can pass as well: in a trial 16 runs showed it in 49 of 60 cases with three
different numbers, and in 27 of 60 with four.

Up to four Tauri runs may lack usable evidence, for example because a dialog did not
open in time. With less than twelve left there is no verdict, and the job is red. A Tauri
run with [resizes](#events-that-a-run-may-leave-out) that no rule describes is unusable as
well. If there is one, more than four unusable runs leave no verdict, however many runs
there are. The report names each of them, and the rates count only the others.

### What a verdict covers

What a "same" proves: on that runner image, for that gesture, none of the
recorded values differed in the three runs, or, where they were repeated, not more
often than the table above says. It does not cover other OS versions,
architectures, DPI settings, or anything the trace does not record.
In particular:

* the screenshots are not compared as images. Each is reduced to 24 mean
  brightness values with a tolerance of 3 out of 255, so a small control, a
  text or another hue can change and the scenario is still "same". The files are
  there to be looked at;
* `essential.json` holds one or two effects per step, not everything the step
  does, and for a few steps only a reason why nothing is visible. An effect that
  Tauri itself no longer has makes the scenario inconclusive, not different;
* which app a window belongs to is what the recorder says. It asks for the
  windows of the process it started (Windows) or from inside it (macOS); the
  report has no way to check that;
* an event the page sends after it was last asked for its state, and that gets
  lost, leaves no gap. This concerns the last step and pages that are closing;
* the order of events between two observers (page and OS, or the `tauri://` and
  DOM events of one page) is not compared. `order` in the trace keeps the order
  each page itself saw;
* on Windows, when a scenario leaves the window position unset (`launch/launch`,
  rule `W01`, kind `cascade`), different outer positions are accepted only when
  every relative offset inside the window (`client`, `frame`, `innerPosition`,
  `outerPosition`, `location-change`) and the window size (`outer`, `client`,
  `frame` width/height, `innerSize`, `outerSize`) match exactly, and both outer
  positions are non-negative integers on a 26px `CW_USEDEFAULT` cascade step or
  at `(108,89)`, which is the clamped corner of the CI runner screen (evidence:
  Tauri run 1 `78,78` -> run 2 `104,89`, and clamped `108,89`). App-set positions
  and non-cascade placements (such as centered `54,24`) stay flagged;
* the WebView's profile (storage, cookies, cache) is shared by all runs of an
  app on one runner;
* the two hosts report the end of the app differently. Tauri passes on its
  `ExitRequested` and `Exit` events. Gouri has no exit event and gives its exit
  hook no code, so `app/main.go` writes `exit` after `Run` returns and always
  reports the code as null. A Gouri that exits with a wrong code from such a
  request shows only in the exit code of the process;
* the sample app enables the Tauri features `tray-icon`, `image-png`,
  `protocol-asset`, and `macos-private-api` (and does **not** enable
  `unstable`, so the main webview uses the default `WindowContent` layout),
  and links serde and serde_json itself. A default Tauri app can be built
  with other features of the shared crates.

### Tray callbacks

`tray` creates the icon and menu from JavaScript. `tray-setup` registers
an equivalent icon and menu in the backend during setup. Both use the same
PNG and the same physical clicks. For the setup case, the host stream
records the button, state and icon ID at the global and per-icon listeners,
in delivery order, and the menu item ID selected with the keyboard.
The check for a clickable status item runs in a separate Tauri process
with the same startup options. A host without a clickable tray cannot
provide evidence for either runtime.

## Not covered

No scenario covers these, so a table without differences says nothing about
them:

* several webviews in one window (child webviews);
* native dialogs (open, save, message);
* the clipboard API on Linux;
* deep links and single-instance delivery;
* restarting the app and restoring its windows;
* downloads;
* page zoom;
* printing;
* text input through an input method other than the Korean two-set layout, and
  typing Korean in anything but a text field;
* a native view that draws frames. The views of the scenarios show one colour.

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
| `recorded.json` | Tauri runs of earlier jobs, for events that a run may leave out. |
| `known_differences.json` | Real differences already found, each with its cause. Now only decisions, which are also in the departures of `port/ARCHITECTURE.md`. |
| `required.json` | What a recording of Tauri always contains, and of which type, per system. |
| `essential.json` | The steps of every scenario and what each does to Tauri, written by hand beside `runner/scenarios.go`. |

Reused from Gate 4: `osinput`, `dragsource`, `ci/macos-grant-input.sh` and the
`GOURI_GUI_TESTS` guard.

## Typing Korean

The `ime-` scenarios press the keys of the two-set layout and leave composing to
the input method of the system. The page records `beforeinput`, `input`, the
composition events and the caret, for these scenarios only. The runner chooses
the input method before the app starts and puts the old one back afterwards:

* macOS: the input source `com.apple.inputmethod.Korean.2SetKorean`, through Text
  Input Sources in a process of its own (`runner input-source list` shows what
  there is and changes nothing);
* Windows: the Microsoft Korean input method, through
  `ITfInputProcessorProfileMgr`. If it is not registered, a GitHub-hosted runner
  installs the language feature `Language.Basic~~~ko-KR` once per job; no other
  machine does. The runner presses the Hangul key if the method starts in its
  Latin mode.

Then it types g, k, s into the Tauri app. If that does not give 한, or the input
method could not be chosen, the scenario is **blocked**, never "same". Once Tauri
has composed, a Gouri window that the input method does not work in is a
difference.

What `essential.json` says of these scenarios was written before a runner had
recorded them. If Tauri does something else there, the report says so and is
inconclusive; correct the entry to what Tauri shows.

`ime-candidate` finds the candidate window on the screen, by what changed inside
the app window apart from the row of the field, follows it to where it ends
outside the app window, and records its box relative to the field. The input
method asks the app where the caret is, so a wrong answer shows as another place.
A change smaller than any candidate window does not count. Anything larger does,
whatever it is: compare the box and look at the screenshot.

On macOS, after checking that the candidate has disappeared from the screen,
the runner moves the pointer within the field in both apps. The input method's
hidden panel can stay in the app's window list through idle polling until the
next event. [Tauri also showed a hidden panel after selection](https://github.com/choism4/gouri/actions/runs/52738907420/job/163237768736).
In [the pointer experiment](https://github.com/choism4/gouri/actions/runs/52800041662),
the window number, frame and class (`NSPanel.ViewBridge.rendezvous`) matched
the panel that had just shown the candidates. The trace keeps these details
in each step's `otherWindows`. The comparison still checks every entry in
`native.otherWindows`, including hidden panels.

On Windows the font of the Korean text can change during a job, for both apps at
once. In [this one](https://github.com/choism4/gouri/actions/runs/51648590058) it did
so 25 minutes after Korean first came into the language list, and from then on the
candidate window was 1 pixel lower and, after two syllables, 2 pixels further left.
Why is not known. If all Tauri runs of a job come before that moment and a Gouri run
after it, or the other way round, `ime-candidate` is different for that reason alone.

## Files over the asset protocol

What `essential.json` says of `asset-protocol` follows the answers of Tauri,
`src/protocol/asset.rs` of tauri 2.12.7:

* a path outside the scope gets `resp.status(403).body(Vec::new())` with
  `Access-Control-Allow-Origin` alone, so the type and the range are null. WebKit
  adds the length `0` to an empty body, and WebView2 gives none;
* only `content-range` is in `ACCESS_CONTROL_EXPOSE_HEADERS`, so a page never reads
  `accept-ranges`, also not from a 206;
* `bytes=-16` is no simple header for Chromium, unlike `bytes=0-15`. It asks with
  `OPTIONS` first, no answer has `Access-Control-Allow-Headers`, and `fetch` fails.
  WebKit does not ask.

## Native views

In the `native-view` scenarios the page asks the host for a view of its own that
lies with the webview, as the picture of a video player does: above it with clicks
going through, above it and taking them, below a transparent page, and beside a
narrower webview. The page says where, and says it again when its layout changes.
On macOS the view is an `NSView` with a `CAMetalLayer`, on Windows a child window.
`app/nativeview.go` uses what a Gouri app gets (`core.NativeWindowController`,
`core.NativeChildHost`), `app/src-tauri/src/native_view.rs` what a Tauri app gets
(`ns_view`, `with_webview`, `hwnd`); the views themselves are the same.

Recorded for each view: its place, whether it is above or below the webview, what
the system finds under its middle (`hit`), what colour the screen shows there, the
presses it got (`native-view-down`) and when it left its window
(`native-view-gone`).

On Windows a layered child window needs Windows 8 or later in the manifest of the
app. Tauri's default manifest names no system, so `src-tauri/build.rs` adds them,
as `gouri build` does.

## Window menu keys on Windows

`menu-key` installs a menu bar through the JS API and focuses a text
field. It presses Ctrl+Shift+K twice and records both the menu action
and the page's trusted key events. The reference must have a native bar
and receive K on both presses. The separate
[Go menu check](../../port/reference/menu-adapter) covers the shortcuts
of the public Go packages.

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
| `sampled` | the repetition finds comparable rates for the complete listed event streams |
| `sampled-optional` | the repetition finds comparable rates for one exact optional event or its absence |
| `skipped` | one did not send the middle one of three listed events in a row |
| `reordered` | the same occurrences of an event came in another order |
| `unordered` | an event came at another place among the others |
| `burst` | a gesture reported more or fewer values on the way from the first to the last one |
| `settled` | an animation passed through other values before the last one |

An event rule is only used where the streams are not equal as recorded. A burst
keeps its first and its last payload (the first as fields that begin with
`~first.`). A `*` in a key stands for one name and does not reach into the members
of that name.

`known_differences.json` is for real differences. CI fails on a difference that
is not listed, and on a listed one that no longer shows, so the change that
fixes one also removes its lines. That a line no longer shows is only said about
scenarios that were compared. Each line has the places, one exact key and
the exact values, written as the report shows them; another value or another key
is new. A place is one step of one scenario where the difference was measured;
there are no wildcards, and `places` gives names to sets that several lines
share. An entry counts as a whole: at each step, all of its lines for that step
must show, or none of them is tracked there. So a method that is known to be
missing does not cover one that gives no answer. `flaky` marks a line that does
not show in every run and may be missing from the whole. Entries with
`compatibility` are differences by design that an app can still notice, such as
the origin of the page; the report lists them in a section of their own.

## Events that a run may leave out

Three runs can all miss an intermediate resize on one machine. In the
[85 Windows reports](oracle/testdata/v17.txt) from [#374](https://github.com/choism4/gouri/issues/374),
this happened twice in Tauri and four times in Gouri. Comparing three such runs
with the older 33 Tauri runs gives 0.0014 even for Tauri itself.

The Windows comparison sends these scenarios to the repeat job even when the
three runs agree. The two apps alternate on one machine.

* `dpi` and `native-view-dpi` run 30 times each per app. A `skipped` rule
  identifies an optional middle resize between two required events. A digit
  per step records its presence (1) or absence (0). An exact permutation test
  draws whole runs from both apps, keeping the two steps together. It considers
  the counts at each step and their sum, correcting for taking the most extreme
  of the three. Below 1% the rate differs. If the Tauri sample cannot distinguish
  a total loss, the result is inconclusive. The old `recorded.json` rates remain
  visible as diagnostics.
* `dpi-two-displays` runs 24 times per app. A `sampled` rule compares the
  frequencies of complete ordered streams using the [repetition test](#repetitions).
  [Run 52815903903](https://github.com/choism4/gouri/actions/runs/52815903903)
  showed both intermediate sizes, or just one, followed by the same final
  resize in every return drag. Only exact listed streams qualify.
* `window-state` on Windows sometimes emits a single `dom:main.resize` while
  restoring a restarted window (`V21` at `save-and-restart` with
  `{"h":520,"trusted":true,"w":760}`: 18/256 Tauri and 15/256 Gouri runs; `V22`
  at `maximize-and-restart` with `{"h":697,"trusted":true,"w":1024}`: 25/256
  Tauri and 20/256 Gouri runs across 16 repetitions through
  [#437](https://github.com/choism4/gouri/issues/437), seen in
  [run 53265579050](https://github.com/choism4/gouri/actions/runs/53265579050)).
  A `sampled-optional` rule leaves agreeing runs `same` and sends a disagreement
  to the 16-run repetition (which reports `different` from 9 of 16 Gouri runs on
  against 1 of 16 in Tauri); any other payload, a second resize, another step,
  or another event still fails at once.

Each step that is below 1% by that corrected chance is a difference of its own,
with its direction. If the sum stands out more than either step, it is the only
one. So the entry for [#374](https://github.com/choism4/gouri/issues/374) in
`known_differences.json` covers one thing: `native-view-dpi` sends the middle resize
of `scale-up` more often, as in 189 of 290 Gouri runs and 145 of 292 of Tauri over
13 jobs. It is `flaky`, because few jobs show it, and the report gives its counts
when one does. A loss, a gain at `scale-back` (126 and 118 runs, p = 0.42) and a
gain that shows most in the sum still fail. In 4,000 simulated repetitions with the
measured gap, 2.1% fail instead of 5.1%; between equal apps 0.5% do instead of 0.6%.

Each app’s last trusted resize must give its own final viewport. A missing
or stale final resize invalidates the Tauri evidence or fails Gouri, even
once. Final size, position and scale also stay strict. Unlisted intermediate
resizes and orders appear as varying values in the ordinary repetition test.
In [run 52820538063](https://github.com/choism4/gouri/actions/runs/52820538063),
one of 24 Gouri runs and no Tauri run repeated 512×384 before returning to
640×480 at `api-to-scale-1`. Replaying those samples gives the same verdict
for both apps. Planting more duplicates in successive Gouri runs first
produces a difference at 9 of 24 (adjusted p = 0.0043). The two larger
samples fit in 29-minute jobs on the measured hosts.

Tauri can also send less than the rule asks for. In
[run 53105517336](https://github.com/choism4/gouri/actions/runs/53105517336) the page of one
`dpi` run was held up while the scale went back: the step took 6.5 s instead of 2.5 s, and
the page heard only of 900×640, not of 720×512 first. No observation was lost. It was the
first such run in 110 Windows comparisons. Such a run cannot say how often Tauri sends the
middle resize, so it does not count: one of three asks for a repetition, and there up to
four may be unusable. A Gouri run like this is judged as any other value that varies: it
asks for a repetition, and there it counts how often it comes.

### How often the repetition detects a loss

These are simulations of the resize comparison alone. Misses include all trials
without a finding. A partial loss leaves the stated fraction of normal deliveries.

| Sample | False alarms | Misses at half rate | Misses at quarter rate | Misses at zero |
| --- | ---: | ---: | ---: | ---: |
| Native view, 30 per app | 31/2000 | 890/2000 | 68/2000 | 0/2000 |
| Return drag, 24 per app | 9/1000 | 558/1000 | 73/1000 | 0/1000 |

For the native view, draw ten paired jobs with replacement from the 85 reports,
randomly exchanging sides within each job. Keep all three runs of a job together.
For the return drag, draw from the 48 observed streams in the paired job above
with replacement for each app. To plant a loss, independently remove optional
native-view events or replace the return drag stream with the observed form
that has only the second intermediate size. These estimates depend on the
sampled machines. A halving can still escape detection.

For the **whole two-display scenario**, resample all steps of the 48 traces
from run 52820538063 together. Drawing 24 launch pairs with replacement
and randomly exchanging sides within each pair produced 68 false alarms
in 2,000 trials (3.40%). Drawing 24 traces per app independently with
replacement from the pooled traces produced 29 in 2,000 (1.45%). The 1%
test threshold does not guarantee a 1% false alarm rate for the full
scenario. These estimates cover only the variation seen in one job.

### Historical baseline

For comparison, these percentages show how often the old fixed record alone
would flag an independent sample with each planted fault. The test
`TestTheReadmeSaysWhatRunsCanShow` recomputes this table from `recorded.json`.

| | `native-view-dpi`, 3 runs | 5 runs | 10 runs | `dpi`, 3 runs | 5 runs | 10 runs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| never sends it | 100.0 | 100.0 | 100.0 | 0.0 | 100.0 | 100.0 |
| never sends it in `scale-up` | 2.8 | 16.7 | 100.0 | 0.0 | 11.2 | 100.0 |
| never sends it in `scale-back` | 3.7 | 34.2 | 100.0 | 0.0 | 0.8 | 3.9 |
| always sends it | 0.0 | 0.0 | 100.0 | 0.0 | 100.0 | 100.0 |
| always sends it in `scale-up` | 0.0 | 0.3 | 2.7 | 0.0 | 0.6 | 2.8 |
| always sends it in `scale-back` | 0.0 | 0.0 | 1.8 | 0.0 | 15.7 | 100.0 |
| sends it as Tauri does | 0.0 | 0.1 | 0.1 | 0.0 | 0.2 | 0.3 |

To refresh the diagnostic record on a new image or WebView2 version, follow
these steps.

1. Run the workflow for the scenarios of the rule with 10 runs until there are at
   least 30 Tauri runs on one image.
2. Replace the whole entry in `recorded.json`: a line per job with the column "Tauri
   runs here" of its report. Take every job on that image, also one that looks odd,
   with all its runs, and nothing of Gouri. Correct the image, the version and the
   sums.
3. `go test ./e2e/parity/oracle` checks the sums and prints the rows of the table above
   that have changed.

## Commands

```
bash scripts/parity.sh tauri  out    # build with Tauri (Rust and Node)
bash scripts/parity.sh gouri  out    # build with Gouri, plus runner and probe
bash scripts/parity.sh manifest out  # name the builds
bash scripts/parity.sh record out    # CI only
PARITY_OS=darwin PARITY_SHARDS=3 PARITY_COMMIT=<sha> bash scripts/parity.sh report out   # compare downloaded traces
```

To study a CI run locally, download its `parity-traces-*` artifacts into
`out/traces` and `parity-builds-*` into `out`, and run `report`. That opens no
windows. The commit of a pull request run is the merge commit GitHub made for it.

## Adding a scenario

Add an entry to `scenarios()` in `runner/scenarios.go`. It must not branch on
the runtime under test or on what it observes, and must do nothing outside its
steps: the report runs it without an app to learn the plan. Where a step opens or
closes a window, say so with `r.expect` before it, and where one ends the app,
with `r.ends`. List every step in `essential.json` with something that shows its
effect on Tauri, or with the reason why nothing does. Do not generate that list
from the scenario: it is there to notice a gesture that got lost. Then run CI,
look at both screenshots, and give every new difference an entry in one of the
two lists.
