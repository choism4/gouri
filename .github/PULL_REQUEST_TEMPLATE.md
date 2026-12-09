## Summary

- What changed and why:
- Affected packages (`cmd/gouri`, `pkg/runtime/*`, `pkg/ipc`, `pkg/protocol`, `pkg/plugin`, `pkg/migrate`, `js/*`, `docs/*`):

## Verification Gates

Run `bash scripts/gate1.sh` and `bash scripts/gate2.sh` before requesting review.

- [ ] **Zero-Cgo (`CGO_ENABLED=0`) confirmed:** No `import "C"`, `#cgo`, or native C/C++ linker dependencies added
- [ ] **Core contract lock:** `pkg/core/interfaces.go` matches `pkg/core/interfaces.sha256` (or RFC + `core-contract` approval included)
- [ ] **`bash scripts/gate1.sh`** — PASS (`go vet` clean, all Go unit tests pass)
- [ ] **`bash scripts/gate2.sh`** — PASS (`examples/smoke-app --smoke-test` emits `smoke.pass`, `pong: hello`, `1048576` binary bytes)
- [ ] **Regression tests added:** Deterministic unit/integration tests cover new or fixed behavior
- [ ] **Conditional checks (if applicable):** `node --test js/@gouri-apps/tauri-compat/tests/*.test.mjs` / `tsc --noEmit` / `bash scripts/lint_skill_pr.sh`
