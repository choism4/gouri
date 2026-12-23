# Port ledger

Gouri is being changed from "written against a Tauri-shaped API" to a Go translation of
Tauri's own native layer. This directory records, for every upstream function, whether that
has happened.

| File | Content |
|---|---|
| [upstream.json](upstream.json) | the pinned crates: version, sha256 of the published archive, and which paths count |
| [ledger/](ledger) | one TSV file per upstream source file, one row per entry |
| [SUMMARY.md](SUMMARY.md) | generated counts by crate, system and status |
| [ARCHITECTURE.md](ARCHITECTURE.md) | package layout, translation rules, matched upstream quirks, slice order and checklist |
| [reference/](reference) | what real Tauri does, recorded on CI runners, and the programs that record it |

## Rows

`tools/portledger` downloads the pinned crates, checks their sha256, walks the module tree from
`src/lib.rs` with the `cfg` of every module, and lists each function, method, trait
implementation, Objective-C selector, event-handler branch (`WM_*`, user messages, also in tuple and
`|` patterns), GTK signal, WebView2 handler, Objective-C block, closure handed over for a later call,
static computed by a closure, macro and test. Macros of the crate that make functions are expanded, so
`getter!(title, String)` gives a row for `title` next to the row for the macro itself. Nobody types the
list by hand, and the scanner fails if a source file has an `fn` it did not account for.

| Column | Meaning |
|---|---|
| `line` | line in the upstream file |
| `os` | systems the entry is compiled for, from its `cfg` |
| `kind`, `id` | what it is; `id` is unique in the file, `#2` marks a second `cfg` variant |
| `hash` | of the upstream source the row is about, without comments and spacing. A review belongs to this source: when an update of the crates changes it, or swaps two `cfg` variants, `update` sets the row back to `unreviewed` |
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
| `unit` | a headless test runs the Go code, with the operating system replaced by a fake |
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
go run ./tools/portledger update           # after changing upstream.json: add rows, keep reviews
go run ./tools/portledger mark < rows.tsv  # file, id (with * wildcards), status, evidence, go, note, checker
go run ./tools/portledger list             # the entries as the scanner sees them, for counting by hand
go run ./tools/portledger export           # every row with Go references as file:line
go run ./tools/portledger summary          # rewrite SUMMARY.md
```

`check` fails when an upstream entry has no row, a row has no upstream entry, a row names a Go
file, symbol or token that does not exist, the upstream source of a row is not the one it was
reviewed for, or a reviewed row has no evidence. A `ported` row must point into `internal/port`, name a
checker and have no note; a `translated` row must point into `internal/port` too. `check` cannot tell
whether a review is right, nor whether the checker is really somebody else.

SUMMARY.md is regenerated by whoever merges last; CI only warns when it is stale, so that
parallel slices do not conflict on it.

## What is not counted

- Desktop counts leave out entries that only iOS or Android compile. They have rows, all
  `unreviewed`, in a separate table.
- Source files no module declares (`dead` in upstream.json) are never compiled upstream.
- Foreign function declarations (`extern "C"` imports) are bindings, not behaviour.
- Closures are part of the function that contains them unless something calls them later: a signal,
  handler, block, selector, completion, or a function run on another thread or queue.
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
