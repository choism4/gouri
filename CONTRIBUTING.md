# Contributing to Gouri

Thanks for helping make Gouri the standard Zero-Cgo (`CGO_ENABLED=0`) Pure Go desktop runtime.

## Non-Negotiable Invariants

Every pull request must preserve Gouri's four core architectural boundaries:

1. **Zero Cgo (`CGO_ENABLED=0`)**
   - Never add `import "C"`, `#cgo` directives, `.c`/`.m`/`.mm`/`.h` files, or Go dependencies that require a C/C++ toolchain.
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

# Gate 2: Build ./examples/smoke-app + headless WebView --smoke-test (< 5s watchdog)
bash scripts/gate2.sh

# Gate 3 (macOS GUI): Live window --hold 3s + System Events + screencapture
bash scripts/gate3.sh
```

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

- [ ] `CGO_ENABLED=0` builds cleanly with zero `import "C"` or native C/C++ linker dependencies
- [ ] `pkg/core/interfaces.go` matches `pkg/core/interfaces.sha256`
- [ ] `bash scripts/gate1.sh` passes
- [ ] `bash scripts/gate2.sh` passes (on desktop hosts with a display server)
- [ ] Deterministic unit/regression tests cover the change
- [ ] All examples, skills, and docs remain generic and vendor-neutral
