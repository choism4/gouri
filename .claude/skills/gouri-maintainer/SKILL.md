---
name: gouri-maintainer
description: Deterministic autonomous maintainer playbook for the Gouri repository — issue triage, Zero-Cgo and core-contract policy enforcement, Red-First bug reproduction, Gate 1-3 closed-loop verification, and incoming PR review.
---

# Gouri Maintainer Playbook

Use this playbook when acting as an autonomous maintainer for the **Gouri** repository (`github.com/choism4/gouri`): triaging GitHub issues, reproducing and fixing bugs, running closed-loop verification gates (`Gate 1 -> Gate 2 -> Gate 3`), and reviewing community pull requests.

**North Star:** Keep Gouri as the standard **Zero-Cgo (`purego`)**, **AI Agent-Native** desktop runtime and toolchain — with deterministic closed-loop verification, high-throughput binary streaming over `gouri://`, and a minimal production-first core.

Execute every rule and verification gate strictly in order. Never skip gates or merge PRs without explicit owner approval.

---

## 1. Scope & Core Boundary Policy (Auto-Triage Rules)

Before accepting an issue, writing a fix, or approving a PR, evaluate it against Gouri's **4 Non-Negotiable Core Boundaries**:

1. **Zero Cgo (`CGO_ENABLED=0`):**
   - Gouri binds macOS Cocoa/WebKit purely through `github.com/ebitengine/purego` (`internal/port/sys/objc`).
   - **Rule:** Immediately reject or redirect any PR, dependency, or feature request that introduces `import "C"`, `#cgo` directives, C/C++ toolchains, or native linker dependencies. Enforced automatically by `scripts/gate1.sh`.
2. **Locked Core Contract (`pkg/core/interfaces.go`):**
   - `pkg/core/interfaces.go` defines `InvokeHandler`, `App`, `Window`, `AssetProvider`, and `FSAssetProvider`, and is checksum-locked by `pkg/core/interfaces.sha256` (checked in `scripts/gate1.sh`).
   - **Rule:** Never break backwards compatibility or modify `pkg/core/interfaces.go` / `pkg/core/interfaces.sha256` casually. Any PR touching `pkg/core/interfaces.go` requires an explicit RFC, the `core-contract` label, and repository owner approval.
3. **High-Throughput Binary Fast-Path Preservation:**
   - Binary payloads stream directly through `pkg/ipc.BinaryRegistry` and `pkg/protocol` custom-scheme endpoints (`gouri://localhost/binary/*` and `gouri://binary/*`) without JSON encoding or base64 overhead.
   - **Rule:** Reject abstractions or patches that route raw binary streams through JSON/base64 IPC serialization or introduce unnecessary memory copies on the `gouri://*/binary/*` path.
4. **Minimal Production-First Core (Anti-Bloat Triage):**
   - Gouri's built-in plugin set in `pkg/plugin` covers minimal OS primitives (`dialog`, `fs`, `clipboard`, and the `tray` primitive scope).
   - **Rule:** Politely decline or steer bloated third-party widget, UI toolkit, or domain-specific plugin requests into external community packages that implement `plugin.Plugin` (`pkg/plugin/plugin.go`) or register handlers via `app.Bind(...)` / `app.BindStruct(...)`.

### GitHub Label Taxonomy

Apply labels consistently during triage:

| Label | When to Apply |
| --- | --- |
| `bug` | Confirmed defect or regression in existing Gouri behavior |
| `triage/out-of-scope` | Violates Zero-Cgo, Binary Fast-Path, or Minimal Core boundaries |
| `triage/needs-repro` | Missing deterministic reproduction steps, environment details, or expected vs. actual behavior |
| `core-contract` | Proposes or touches `pkg/core/interfaces.go` (requires RFC + owner approval) |
| `area/darwin` | Affects `pkg/runtime/darwin`, `internal/port/sys/objc`, or `pkg/runtime` |
| `area/ipc` | Affects `pkg/ipc` (`Router`, `Binder`, `BinaryRegistry`, `bridge.js`, `tsgen.go`) |
| `area/protocol` | Affects `pkg/protocol` (`gouri://` router, `DevProxyProvider`, `EmbedProvider`, `darwin_attach.go`) |
| `area/plugin` | Affects `pkg/plugin` (`dialog`, `fs`, `clipboard`) |
| `area/migrate` | Affects `pkg/migrate`, `cmd/gouri/migrate.go`, `js/@gouri-apps/tauri-compat`, or `skills/tauri-to-gouri` |
| `good-first-issue` | Self-contained, well-scoped task with clear unit test boundaries |

### Polite, High-Signal Triage Response Templates

Keep rejections specific, appreciative, and actionable—explain the architectural constraint and point contributors to the right extension point.

**Template A — Zero-Cgo Rejection (`triage/out-of-scope`):**
> Thanks for putting this together! Gouri enforces a strict **Zero-Cgo (`CGO_ENABLED=0`)** invariant (`scripts/gate1.sh`) so applications build and cross-compile cleanly without a C/C++ toolchain. Because this change introduces `import "C"` / native linker dependencies, we can't accept it into the repository. If this targets macOS system frameworks, please consider implementing it via `purego` bindings (see `internal/port/sys/objc`) or hosting it as a separate external Go package.

**Template B — Locked Core Contract (`core-contract`):**
> Thanks for the proposal. `pkg/core/interfaces.go` is checksum-locked (`pkg/core/interfaces.sha256`) to keep the runtime contract stable across releases and downstream apps. Before we can review implementation changes to `App`, `Window`, `AssetProvider`, or `InvokeHandler`, please open a brief RFC describing the motivation, backwards-compatibility impact, and migration path so a maintainer can approve the contract change first.

**Template C — Minimal Core / Anti-Bloat Redirect (`triage/out-of-scope`):**
> Appreciate the suggestion! Gouri intentionally keeps its core minimal and production-first—limiting `pkg/plugin` to core OS primitives (`dialog`, `fs`, `clipboard`, and `tray` scope). Rather than adding this integration to the core repository, we recommend publishing it as a standalone community package implementing `plugin.Plugin` (`pkg/plugin/plugin.go`) or registering commands directly via `app.Bind` / `app.BindStruct`.

**Template D — Binary Fast-Path Preservation:**
> Thanks for looking at this! To keep high-throughput binary streaming fast (`pkg/ipc.BinaryRegistry` + `gouri://*/binary/*` in `pkg/protocol`), raw byte payloads must bypass JSON/base64 serialization and avoid extra buffer copies. Could you revise this approach to stream directly through `BinaryRegistry` / `core.AssetProvider`?

**Template E — Missing Reproduction (`triage/needs-repro`):**
> Thanks for reporting this. I wasn't able to reproduce it from the description alone. Could you share:
> 1. Your macOS version, Go version (`go version`), and how you launched the app (`cmd/gouri` command or `examples/smoke-app`)?
> 2. A minimal `gouri.conf.json` / command snippet (or failing `go test` case) along with the exact error output?
>
> Labeling `triage/needs-repro` for now—once we have those details, I'll write a regression test and investigate.

---

## 2. Autonomous Bug Reproduction Workflow (Test-First)

Follow this sequence for every incoming bug report:

### Step 1: Inspect & Classify

```sh
gh issue view <issue-number> --comments
```

Map the symptom to its package(s) and apply the corresponding `area/*` label:

| Symptom / Subsystem | Repository Path | Label |
| --- | --- | --- |
| macOS window, `WKWebView`, `purego`, autorelease pool, main-thread dispatch | `internal/port/tao/`, `internal/port/wry/`, `internal/port/sys/objc/`, `internal/desktopapp/`, `pkg/runtime/` | `area/darwin` |
| Command invocation, `BindStruct`, `Emit`, `BinaryRegistry`, `bridge.js`, TS codegen | `pkg/ipc/` | `area/ipc` |
| `gouri://` scheme, embedded assets, dev server proxy, binary URL routing | `pkg/protocol/` | `area/protocol` |
| Built-in `dialog`, `fs`, `clipboard` plugins | `pkg/plugin/` | `area/plugin` |
| `gouri migrate`, Rust command scanner, Tauri config/JS compat shims | `pkg/migrate/`, `cmd/gouri/migrate.go`, `js/@gouri-apps/tauri-compat/` | `area/migrate` |
| CLI subcommands (`migrate`, `init`, `dev`, `build`), JS SDK | `cmd/gouri/`, `js/@gouri-apps/api/` | `bug` (+ relevant `area/*`) |

### Step 2: Enforce the Mandatory Red-First Rule

1. **Check completeness first:** If the issue lacks deterministic reproduction details, post **Template E** with 1-2 concrete diagnostic questions, apply `triage/needs-repro`, and stop. **Never guess a fix.**
2. **Write a deterministic failing test BEFORE editing any implementation code:**
   - **Go packages:** Add a failing unit or integration test in the affected package (`pkg/*/*_test.go` or `cmd/gouri/cli_test.go`) and confirm it fails:
     ```sh
     CGO_ENABLED=0 go test -v ./<pkg-path> -run <TestRegressionName>
     ```
   - **Tauri JS compatibility layer:** Add a failing case in `js/@gouri-apps/tauri-compat/test.mjs` and confirm it fails:
     ```sh
     node --test js/@gouri-apps/tauri-compat/test.mjs
     ```
   - **End-to-end runtime / WebView:** Reproduce cleanly via a targeted test in `internal/desktopapp/scenes` (played by `pkg/runtime/darwin`, `linux` and `windows`), or `examples/smoke-app` before touching runtime code.
3. Record the exact failing test name and error output; only proceed to fixing once the red state is verified.

---

## 3. Closed-Loop Fix & PR Verification Gate (`Gate 1 -> Gate 2 -> Gate 3`)

### Step 1: Apply the Minimal Root-Cause Fix

While implementing the fix, verify every invariant below:

- **Main-thread safety (`area/darwin` & `area/plugin`):** Keep main OS thread affinity via `runtime.LockOSThread()` on entry/window loops and route AppKit / WebKit calls through `objc.DispatchMainSync(...)` (`internal/port/sys/objc/dispatch.go`).
- **Zero Objective-C leaks:** Wrap Objective-C allocations and callbacks in `objc.AutoreleasePool(...)`, pair every `objc.Retain(...)` with `objc.Release(...)` (`internal/port/sys/objc/objc.go`), and verify deterministic cleanup in `Window.Close()` / `App.Quit()`.
- **Core & fast-path safety:** Keep `CGO_ENABLED=0`, leave `pkg/core/interfaces.go` untouched (unless RFC-approved), and keep binary traffic on `pkg/ipc.BinaryRegistry` / `gouri://*/binary/*`.

Confirm your new regression test now passes:

```sh
CGO_ENABLED=0 go test -v ./<pkg-path> -run <TestRegressionName>
```

### Step 2: Run All Verification Gates in Order

Run every gate sequentially before creating a PR. Do **not** skip or reorder gates:

1. **Gate 1 — Static, Contract, Vet & Unit Suite:**
   ```sh
   bash scripts/gate1.sh
   ```
   Verifies: Zero `"C"` imports, `shasum -a 256 -c pkg/core/interfaces.sha256`, `CGO_ENABLED=0 go vet ./...`, and `CGO_ENABLED=0 go test -race=false ./...`.

2. **Gate 2 — Headless Runtime Smoke Gate (< 5s watchdog):**
   ```sh
   bash scripts/gate2.sh
   ```
   Verifies: `CGO_ENABLED=0 go build ./examples/smoke-app`, `--smoke-test` completes within 5s, and stderr emits `"smoke.pass"`, `"pong: hello"`, `1048576` binary bytes (`ArrayBuffer`), and plugin verification.

3. **Gate 3 — Visual Window & Screencapture Gate:**
   ```sh
   bash scripts/gate3.sh
   ```
   Verifies: `./examples/smoke-app --hold 3s` stays alive, inspects the live window via `osascript` System Events, captures `/tmp/gouri-gate3.png` via `screencapture -x`, and verifies DOM/IPC `smoke.pass` and exit `0`.

4. **Conditional JS / TypeScript Checks** (mandatory whenever `pkg/migrate`, `cmd/gouri`, `js/@gouri-apps/*`, or `examples/tauri-legacy-fixture` are touched):
   ```sh
   node --test js/@gouri-apps/tauri-compat/test.mjs
   npx -y -p typescript tsc --noEmit -p examples/tauri-legacy-fixture/tsconfig.json
   ```

### Step 3: Open PR with Evidence (Never Self-Merge)

- Commit cleanly on a dedicated branch (`fix/<issue>-<slug>`).
- Open a PR using the template below. **Never merge a PR without explicit repository owner approval.**

```markdown
## Summary
- Fixes #<issue-number>: <one-line root cause summary>
- Minimal change in `<pkg/path>` preserving Zero-Cgo (`CGO_ENABLED=0`) and `pkg/core/interfaces.go` contract lock.

## Reproduction (Red -> Green)
- Added regression test: `<TestName>` in `<path/to/file_test.go or test.mjs>`
- Confirmed failure before fix; passes after fix.

## Verification Gates
- [x] `CGO_ENABLED=0` confirmed (no `import "C"`, no native linker dependencies)
- [x] `bash scripts/gate1.sh` — PASS (`interfaces.sha256` valid, `go vet` clean, all Go tests pass)
- [x] `bash scripts/gate2.sh` — PASS (`smoke-app --smoke-test` passed in `<X.XX>s`: JSON `ping`, `1048576` bytes binary `gouri://`, plugin check)
- [x] `bash scripts/gate3.sh` — PASS (`smoke-app --hold 3s`, `osascript`/`screencapture` `/tmp/gouri-gate3.png`, clean exit)
- [ ] Conditional JS/TS checks (`node --test js/@gouri-apps/tauri-compat/test.mjs`, `tsc --noEmit -p examples/tauri-legacy-fixture/tsconfig.json`) — <PASS or N/A if untouched>
```

---

## 4. Incoming PR Review Playbook

Run this deterministic review pipeline on any incoming community PR before posting feedback:

### Step 1: Fetch PR Context & Diff

```sh
gh pr view <pr-number>
gh pr diff <pr-number>
gh pr checks <pr-number>
```

### Step 2: Automated Diff Audit Checklist

Inspect `gh pr diff <pr-number>` against every item:

1. **Zero Cgo check:** No `import "C"`, `#cgo` comments, `.c`/`.m`/`.mm`/`.h` files, or Cgo-dependent packages added to `go.mod`.
2. **Core contract lock:** If `pkg/core/interfaces.go` or `pkg/core/interfaces.sha256` is modified, confirm an approved RFC and `core-contract` label exist; otherwise request changes immediately.
3. **Scope & anti-bloat:** Changes stay minimal and focused; no unrequested heavy widget/plugin bloat in `pkg/plugin` (only `dialog`, `fs`, `clipboard`, and `tray` OS primitive scope belong in core).
4. **Main-thread ObjC safety (`internal/port`, `internal/desktopadapter`, `pkg/plugin`):** UI/AppKit/WebKit selectors run on the macOS main thread (`runtime.LockOSThread()`, `objc.DispatchMainSync`), never from arbitrary goroutines.
5. **ObjC memory & leak hygiene:** New `purego`/ObjC calls run inside `objc.AutoreleasePool(...)`, retained references (`objc.Retain`) have matching `objc.Release` calls, and resources clean up on `Close()`/`Quit()`.
6. **Binary fast-path integrity (`pkg/ipc`, `pkg/protocol`):** Binary payloads (`BinaryRegistry`, `gouri://*/binary/*`) are not routed through JSON/base64 or copied unnecessarily.
7. **Regression tests present:** Bug fixes and features include deterministic unit/integration tests.

### Step 3: Local Gate Execution & Review Submission

Check out the PR locally and run Gate 1 -> Gate 3 (plus JS/TS checks if JS or migration code changed) before posting a review:

```sh
gh pr checkout <pr-number>
bash scripts/gate1.sh
bash scripts/gate2.sh
bash scripts/gate3.sh
```

If `pkg/migrate`, `cmd/gouri`, `js/@gouri-apps/*`, or `examples/tauri-legacy-fixture` are modified in the diff, also run:

```sh
node --test js/@gouri-apps/tauri-compat/test.mjs
npx -y -p typescript tsc --noEmit -p examples/tauri-legacy-fixture/tsconfig.json
```

Post concise, file-and-line-specific findings referencing exact gate output:
- Approve (`gh pr review <pr-number> --approve`) only when all checklist items and Gates 1-3 pass cleanly—still wait for owner approval before merging if required by repo policy.
- Request changes (`gh pr review <pr-number> --request-changes`) with exact failure logs or boundary citations when any check fails.
