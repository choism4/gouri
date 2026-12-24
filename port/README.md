# Port ledger

Gouri is being changed from "written against a Tauri-shaped API" to a Go translation of
Tauri's own native layer. This directory records, for every upstream function, whether that
has happened.

| File | Content |
|---|---|
| [upstream.json](upstream.json) | the pinned crates: version, sha256 of the published archive, and which paths count |
| [ledger/](ledger) | one TSV file per upstream source file, one row per entry |
| `SUMMARY.md` | counts by crate, system and status (generated locally, ignored by git; CI writes them to its job summary) |
| [ARCHITECTURE.md](ARCHITECTURE.md) | package layout, translation rules, matched upstream quirks, slice order and checklist |
| [reference/](reference) | what real Tauri does, recorded on CI runners, and the programs that record it |

## Rows

`tools/portledger` downloads the pinned crates, checks their sha256, walks the module tree from
`src/lib.rs` with the `cfg` of every module, and lists each function, method, trait
implementation, Objective-C selector, event-handler branch (`WM_*`, user messages, also in tuple and
`|` patterns), GTK signal, WebView2 handler, Objective-C block, static computed by a closure, macro and
test. Closures handed to an executor (`execute_in_thread`, `get_on_main`, `dispatch_handler`, …), a
registration function or a `Box`, `Arc`, `Rc` or `Some` get a row too, because they run later or
elsewhere. Macros of the crate that make functions are expanded, so
`getter!(title, String)` gives a row for `title` next to the row for the macro itself. Nobody types the
list by hand, and the scanner fails if a source file has an `fn` it did not account for.

| Column | Meaning |
|---|---|
| `line` | line in the upstream file |
| `os` | systems the entry is compiled for, from its `cfg` |
| `kind`, `id` | what it is; `id` is unique in the file, `#2` marks a second `cfg` variant |
| `hash` | of the upstream source the row is about, without comments and spacing: the whole function or `match` arm with its guard, its attributes such as `cfg`, and the `cfg` of everything around it, up to the modules in other files that include it. A review belongs to this source: when an update of the crates changes it, or swaps two `cfg` variants, `update` sets the row back to `unreviewed` |
| `status` | see below |
| `evidence` | see below |
| `checker` | who compared a `ported` row with upstream, other than its translator |
| `go` | comma separated `path/file.go#Symbol`, `#Type.Method`, or either with `@TOKEN` when only one branch or selector inside it is meant |
| `note` | the difference, or the reason; empty for `ported` and `unreviewed` |

| Status | Meaning |
|---|---|
| `ported` | translated from this upstream function under `internal/port`, used by the runtime, and compared with upstream by someone other than its translator, who is named in `checker` |
| `translated` | translated under `internal/port`, but not used by the runtime yet or not checked by someone else yet; the note says which |
| `covered` | older handwritten code does this job and will be replaced. The review looked for differences and the note names the ones it found, if any. **It is not a claim that there are no others** |
| `divergent` | Go code covers it and is known to behave differently in a way an application can notice; the note says how |
| `missing` | nothing in Go does this |
| `not-applicable` | there is nothing to translate; the note says why (Rust marker traits, interop with other Rust crates, wrappers reviewed elsewhere) |
| `unreviewed` | nobody has compared the two sides. Never guess: use this |

| Evidence | What it proves |
|---|---|
| `read` | someone read both sides. Nothing was executed |
| `unit` | a headless test runs the Go code, with the operating system replaced by a fake. For code under `internal/port`, CI checks with a coverage profile that a test does run it. That it runs does not say the test checks everything it does |
| `live` | a CI test exercises it against the real operating system |

An entry shared by several systems can be compared on some of them only: `read:macos,windows`.
Its status is then about those systems. Where they differ, the row has the weaker status and the note
says which system it is about: translated on Windows and handwritten on macOS is `covered`.

Turning an upstream panic on a failed system call into an error is one rule of the port (see Panics in
ARCHITECTURE.md) and does not make a row `divergent`.

## Commands

```
go run ./tools/portledger check            # what CI runs; downloads the crates once
go run ./tools/portledger check -offline   # rows and Go references only
go run ./tools/portledger check -coverprofile cover.out   # and that `unit` rows are run by a test
go run ./tools/portledger check-regressions -base <commit>  # fail on status/evidence regressions vs merge-base
go run ./tools/portledger update           # after changing upstream.json: add rows, keep reviews
go run ./tools/portledger mark < rows.tsv  # file, id (with * wildcards), status, evidence, go, note, checker
go run ./tools/portledger list             # the entries as the scanner sees them, for counting by hand
go run ./tools/portledger export           # every row with Go references as file:line
go run ./tools/portledger summary          # write SUMMARY.md locally (ignored by git)
```

`check` fails when an upstream entry has no row, a row has no upstream entry, a row names a Go
file, symbol or token that does not exist, the upstream source of a row is not the one it was
reviewed for, or a reviewed row has no evidence. A `ported` row must point into `internal/port`, name a
checker and have no note; a `translated` row must point into `internal/port` too. A row whose `go`
column references `pkg/` without `internal/port/` is refused, except for the temporary per-file
shrinking caps in `tools/portledger/ledger.go` (`legacyPkgCap`: `tauri-runtime-wry/src/lib.rs`
for PR 239 and the five `tao` macOS files for PR 227); those caps may only go down, and an entry
must be removed once it reaches zero. With a profile from
`go test -coverpkg=./internal/port/... -coverprofile=cover.out ./internal/port/...` it also fails when no
test runs the `internal/port` code a `unit` row names, as CI does. `check` cannot tell
whether a review is right, nor whether the checker is really somebody else.

`check-regressions -base <commit>` compares against the `git merge-base` of `<commit>` and the
target (`HEAD` when `-target` is omitted; pass `-no-merge-base` for a raw diff against `<commit>`).
It fails when a row whose upstream `hash` did not change moves from a checked status
(`translated`, `ported`, `covered`, `divergent`, `not-applicable`) back to `unreviewed` or
`missing`, or loses evidence level or scope (for example `unit` to `read`, or
`read:macos,windows` to `read:macos`). Removed `.tsv` files and renamed row IDs (even with an
unchanged hash) are skipped. The Port ledger CI job runs it against the pull request base
(where the checked-out merge commit's merge-base with the base is the base itself). When such a
change is intentional, name it in a commit message line:
`Allow-Ledger-Regression: port/ledger/<crate>/<file>.tsv#<id>` (or just the `.tsv` path). Spaces
inside `<id>` are preserved.

`SUMMARY.md` is not committed (it is in `.gitignore`) so that parallel slices do not
conflict on it; run `go run ./tools/portledger summary` to generate it locally. CI
writes the counts to its job summary only.

## What is not counted

- Desktop counts leave out entries that only iOS or Android compile. They have rows, all
  `unreviewed`, in a separate table.
- Source files no module declares (`dead` in upstream.json) are never compiled upstream.
- Foreign function declarations (`extern "C"` imports) are bindings, not behaviour.
- Closures are part of the function that contains them unless something calls them later: a signal,
  handler, block, selector, completion, or a function run on another thread or queue. The scanner knows
  the names of the functions that do this (`laterCall` in `enumerate.go`); a new one has to be added there.
- An `if let Event::X = …` condition is part of its function, as opposed to a `match` arm.
- Macros of other crates are not expanded, apart from `define_class!` and the WebView2 and GTK forms the
  scanner knows. No function of these crates comes from one.
- Of the tauri crate only the files that own app, window, webview, IPC, menu and tray
  behaviour are listed; see `paths`.
- Kotlin, Swift and JavaScript sources; see "Outside the port" in ARCHITECTURE.md.

## Checking the scanner by hand

`check` compares the ledger with the same scanner that made it, so it cannot notice what the scanner
overlooks. Six files were therefore read from top to bottom and counted by hand, then compared with
`list`. They were picked because none of them was used in the review that found the earlier omissions:

| File | Counted by hand | Not listed |
|---|---|---|
| `wry/src/webview2/drag_drop.rs` | 12 functions | none |
| `wry/src/wkwebview/navigation.rs` | 6 functions, 1 block | none |
| `muda/src/platform_impl/windows/dark_menu_bar.rs` | 10 functions, 4 message branches | none |
| `tauri/src/webview/plugin.rs` | 21 functions, 13 of them made by macros | none |
| `tray-icon/src/platform_impl/windows/mod.rs` | 21 functions, 24 branches | none |
| `tao/src/platform_impl/windows/event_loop/runner.rs` | 26 functions, 1 event branch | none |

What the list has beyond the count are the headings of trait implementations and the macro
definitions, and in `runner.rs` the outer pattern of the one branch. Reading them did show one kind of
entry the scanner had no notion of, module-level statics computed by a closure
(`LazyLock::new(|| …)`); it lists those now.

A later review counted `tao/src/platform_impl/windows/window.rs` and found the closures passed to
`execute_in_thread` missing. The search for other functions of that kind, in all crates, added 218 rows.
The hand counts above are from before that and do not include such closures.

## Known gaps

Found in review and left for later. None of them hides a row; each says what the evidence does not cover.

- The regular CI step does not restart Explorer, so it does not show that a window keeps its state, or
  its absence from the taskbar, across a restart. The recorded sequence in `reference/` does it on demand.
- The recording has two answers to whether a window is enabled, that of Windows and that of the Tauri
  method. The Go test fills both from one call, so it does not compare the method on its own.
- The comparison is about changes. It does not compare the absolute position and size a window is created
  with, which differ (see `create_window`). W1 needs that comparison.
- The marker that keeps a fullscreen window's state through a frame refresh is a single bit, as upstream. One
  refresh inside another is not tested; that belongs to slice W2.
- `tauri-cli 2.12.6 src/icon.rs`: SVG input (`read_source` SVG branch, `rasterize_svg`, `Source::Svg`
  rendering, and the two SVG unit tests) is not translated yet because it needs a port of
  `resvg`/`usvg`/`tiny-skia`/`fontdb`. Supplying a `.svg` file returns `ErrSVGUnsupported`. The PNG path
  is implemented behind `gouri_port` with the `Source` interface kept in the upstream shape so SVG can be
  added later without rework.
