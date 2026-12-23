# Contributing to Gouri

Thanks for helping make Gouri the standard Zero-Cgo (`CGO_ENABLED=0`) Pure Go desktop runtime.

## Start here: port an app, report where you got stuck

The most valuable contribution right now is not code. It is evidence from
real apps.

1. **Port a Tauri v2 app** (yours, or any open-source one) using the
   migration path in the README ("Coming from Rust Tauri?"), or just run the
   30-second quickstart on your machine.
2. **Open a migration report**:
   https://github.com/choism4/gouri/issues/new?template=migration_report.yml
   Tell us where you got stuck — a missing Tauri API, a plugin that behaves
   differently, a confusing error, a build that failed. "It worked" reports
   count too, especially with build times before/after and the conditions
   you measured them under (app, machine, OS, versions).
3. That report becomes a parity issue or a docs fix. You do not need to fix
   it yourself, and you do not need to share private code — the shape of
   the problem is enough.

Prefer writing code? Issue #3 (additional Tauri v2 plugin bindings) is
labelled `good first issue` and is scoped for first-time contributors.

## Non-Negotiable Invariants

Every pull request must preserve Gouri's four core architectural boundaries:

1. **Zero Cgo (`CGO_ENABLED=0`)**
   - The [mobile experiment](mobile/README.md) permits cgo and native sources only in its mobile ABI boundary.
   - On desktop, never add `import "C"`, `#cgo` directives, `.c`/`.m`/`.mm`/`.h` files, or Go dependencies that require a C/C++ toolchain.
   - macOS and Linux native bindings use `github.com/ebitengine/purego`; Windows uses pure-Go `syscall` COM vtables.
2. **Locked Core Contracts (`pkg/core/interfaces.go`)**
   - `pkg/core/interfaces.go` is checksum-locked by `pkg/core/interfaces.sha256` and verified in CI and `scripts/gate1.sh`.
   - Do not modify `pkg/core/interfaces.go` or `pkg/core/interfaces.sha256` without a prior RFC issue and explicit maintainer approval.
3. **High-Throughput Binary Fast Path**
   - Raw byte payloads stream directly via `pkg/ipc.BinaryRegistry` and `gouri://*/binary/*` (`pkg/protocol`) with RFC 7233 HTTP 206 Range support.
   - Do not route raw binary streams through JSON/base64 IPC serialization.
4. **Minimal Production-First Core**
   - Built-in plugins in `pkg/plugin` cover core OS primitives (`dialog`, `fs`, `clipboard`, `shell`, `window`, `path`, `app`, `process`, `os`, `notification`, `single-instance`, `updater`).
   - App-specific business logic belongs in `app.Bind` / `app.BindStruct` services or external packages implementing `plugin.Plugin`.

## Development Workflow

1. Fork the repository and create a focused branch (`fix/<issue>-<slug>` or `feat/<slug>`).
2. Write a deterministic failing test first (`_test.go` or `js/@gouri-apps/tauri-compat/test.mjs`) before modifying implementation code.
3. Run the verification gates in order before opening a pull request:

```sh
# Gate 1: Zero-Cgo check + interfaces.sha256 lock + go vet + go test ./...
bash scripts/gate1.sh

# Gate 2 (CI only, see below): Build ./examples/smoke-app + headless WebView --smoke-test (< 5s watchdog)
bash scripts/gate2.sh

# Gate 3 (macOS GUI, CI only): Live window --hold 3s + System Events + screencapture
bash scripts/gate3.sh
```

### GUI tests are CI-only

Tests and scripts that open native windows or send OS input (the self-relaunching WebView tests in `pkg/runtime/*`, `pkg/protocol` and `pkg/plugin`, Gate 2, Gate 3 and Gate 4) take over the desktop of whoever runs them: windows steal focus, the system clipboard is overwritten, and injected clicks and keys land wherever the pointer is. They skip with a message unless `GOURI_GUI_TESTS=1` is set. Only the CI workflows set it. Locally, Gate 1 then runs everything else and Gates 2 to 4 print `SKIP`; push a branch and let CI run the GUI parts. The one local exception is a disposable display inside a container (for example Linux Gate 4 under Xvfb in Docker), where you pass `-e GOURI_GUI_TESTS=1` to the container.

A new GUI test calls `guitest.Require(t)` (package `internal/guitest`) before it opens anything. `TestGUITestsAreGuarded` in `internal/guitest` runs in Gate 1 and fails when a `Test`, `Benchmark` or `Fuzz` function, or any same-package test helper or method it reaches, does one of these without that call: re-executes the test binary (`os.Executable`), calls `NewApp` or `CreateWindow*` (any arguments, `CreateWindowExW` included), runs a binary the package's tests built (`go build -o <var>`), passes a `--smoke-test` argument to anything other than a `parse*` helper, calls into package `osinput`, or calls or looks up `SendInput`, `keybd_event`, `mouse_event`, `XTestFake*` or `CGEventPost*`. A `Require` call in the test or in a helper covers everything below it. For a test that only runs an app as its last step, wrap that step in `if !guitest.Enabled() { t.Log(...) } else { ... }` (or return early) so the rest still runs locally. A test that only uses something with such a name, a fake runtime with `CreateWindow` or a copy of the test binary as a plain helper process, starts with `guitest.Headless(t, "reason")` instead. That excuses `NewApp`, `CreateWindow` and `os.Executable`, nothing else from the list; `guitest.Require` fails in such a test, and packages that have or import real windows cannot use it. The exception is `internal/port/tauriruntimewry`: a test there may use it with a fake `System`, and must not reach `NativeSystem` or anything else from a file that can call the system. In `TestMain`, only the child dispatch behind an `os.Getenv` or `guitest.Enabled` condition is exempt.

`go test` runs several packages at once on one desktop. On Windows, a GUI test that presses keys, or whose result would change if another test did, also calls `guitest.LockDesktop(t)`.

If you modify `pkg/migrate`, `cmd/gouri`, `js/@gouri-apps/*`, or `examples/tauri-legacy-fixture`, also run:

```sh
node --test js/@gouri-apps/tauri-compat/test.mjs
npx -y -p typescript tsc --noEmit -p examples/tauri-legacy-fixture/tsconfig.json
```

If you modify any file under `skills/` or `.claude/skills/`, also run:

```sh
bash scripts/lint_skill_pr.sh
```

## Pull Request Checklist

- [ ] Desktop `CGO_ENABLED=0` builds cleanly with zero `import "C"` or native C/C++ linker dependencies
- [ ] `pkg/core/interfaces.go` matches `pkg/core/interfaces.sha256`
- [ ] `bash scripts/gate1.sh` passes
- [ ] Gate 2 passes in CI (it skips locally unless `GOURI_GUI_TESTS=1`)
- [ ] New tests that open windows or send OS input call `guitest.Require(t)`; `guitest.Headless` is only for fakes
- [ ] Deterministic unit/regression tests cover the change
- [ ] All examples, skills, and docs remain generic and vendor-neutral
