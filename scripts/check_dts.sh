#!/usr/bin/env bash
set -euo pipefail

# Verify generated Router .d.ts files with a real TypeScript compiler.
# Usage: bash scripts/check_dts.sh
# Optional: set GOURI_TS_PROBE_DIR to a directory with node_modules containing
# typescript@5.8.3 and @tauri-apps/api@2.5.0 to skip npm install.

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/gouri-dts-check.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

if [[ -n "${GOURI_TS_PROBE_DIR:-}" && -x "$GOURI_TS_PROBE_DIR/node_modules/.bin/tsc" ]]; then
  PROBE="$GOURI_TS_PROBE_DIR"
else
  PROBE="$WORK/probe"
  mkdir -p "$PROBE"
  (
    cd "$PROBE"
    npm init -y >/dev/null 2>&1
    npm install --no-audit --no-fund --save-dev typescript@5.8.3 @tauri-apps/api@2.5.0 >/dev/null
  )
fi
TSC="$PROBE/node_modules/.bin/tsc"

cat >"$WORK/gen.go" <<'EOF'
package main

import (
	"context"
	"encoding/json"
	"os"

	"github.com/choism4/gouri/pkg/ipc"
)

type PingArgs struct {
	Msg string `json:"msg"`
}

func main() {
	r := ipc.NewRouter()
	ipc.HandleValue(r, "ping", func(_ context.Context, a PingArgs) string {
		return "pong: " + a.Msg
	})
	ipc.HandleNoArgsValue(r, "version", func(_ context.Context) string {
		return "1.0.0"
	})
	ipc.HandleVoid(r, "logMsg", func(_ context.Context, _ PingArgs) error {
		return nil
	})
	ipc.HandleAction(r, "reset", func(_ context.Context) error {
		return nil
	})
	r.Bind("rawCmd", func(_ context.Context, _ json.RawMessage) (any, error) {
		return nil, nil
	})
	if err := ipc.WriteRouterDTS(os.Args[1], r); err != nil {
		panic(err)
	}
}
EOF

DTS="$WORK/gouri-commands.d.ts"
(cd "$ROOT" && CGO_ENABLED=0 go run "$WORK/gen.go" "$DTS")

# Link node_modules so @tauri-apps/api/core resolves cleanly.
ln -s "$PROBE/node_modules" "$WORK/node_modules"

cat >"$WORK/valid.ts" <<'EOF'
import { invoke as coreInvoke } from "@tauri-apps/api/core";
import type { GouriInvoke } from "./gouri-commands";

export async function runValid(): Promise<void> {
  const a: string = await window.__GOURI__.invoke("ping", { msg: "hi" });
  const b: string = await window.__GOURI__.invoke("version");
  const c: void = await window.__GOURI__.invoke("logMsg", { msg: "ok" });
  const d: void = await window.__GOURI__.invoke("reset");
  const e: unknown = await window.__GOURI__.invoke("rawCmd");
  const f: unknown = await window.__GOURI__.invoke("rawCmd", { any: 1 });

  const g: string = await coreInvoke("ping", { msg: "hi" });
  const h: string = await coreInvoke("version");

  const strictInvoke: GouriInvoke = coreInvoke;
  const i: string = await strictInvoke("ping", { msg: "hi" });
  const j: string = await strictInvoke("version");

  void [a, b, c, d, e, f, g, h, i, j];
}
EOF

echo "Checking valid page with tsc..."
"$TSC" --noEmit --strict --target ES2022 --module ESNext --moduleResolution bundler "$DTS" "$WORK/valid.ts"

expect_fail() {
  local name="$1"
  local expected_code="$2"
  local body="$3"
  local file="$WORK/bad_${name}.ts"
  printf '%s\n' "$body" >"$file"
  set +e
  local out
  out="$("$TSC" --noEmit --strict --target ES2022 --module ESNext --moduleResolution bundler "$DTS" "$file" 2>&1)"
  local status=$?
  set -e
  if [[ "$status" -eq 0 ]]; then
    echo "FAIL: expected tsc error ($expected_code) for case '$name', but compilation succeeded" >&2
    exit 1
  fi
  if [[ "$out" != *"$expected_code"* ]]; then
    echo "FAIL: expected '$expected_code' for case '$name', got:" >&2
    echo "$out" >&2
    exit 1
  fi
  echo "OK (rejected as expected): $name ($expected_code)"
  if [[ "$name" == "wrong_arg" ]]; then
    echo "--- sample tsc output (wrong_arg) ---"
    echo "$out"
    echo "--- end sample ---"
  fi
}

expect_fail "wrong_cmd" "TS2345" 'export async function f() { return window.__GOURI__.invoke("wrong"); }'
expect_fail "wrong_arg" "TS2322" 'export async function f() { return window.__GOURI__.invoke("ping", { msg: 123 }); }'
expect_fail "wrong_result" "TS2322" 'export async function f() { const x: number = await window.__GOURI__.invoke("ping", { msg: "hi" }); return x; }'
expect_fail "extra_arg_on_noargs" "TS2554" 'export async function f() { return window.__GOURI__.invoke("version", { extra: true }); }'
expect_fail "raw_bind_result_not_string" "TS2322" 'export async function f() { const x: string = await window.__GOURI__.invoke("rawCmd"); return x; }'
expect_fail "core_wrong_result" "TS2322" 'import { invoke } from "@tauri-apps/api/core"; export async function f() { const x: number = await invoke("ping", { msg: "hi" }); return x; }'
expect_fail "core_strict_wrong_cmd" "TS2345" 'import { invoke as raw } from "@tauri-apps/api/core"; import type { GouriInvoke } from "./gouri-commands"; const invoke: GouriInvoke = raw; export async function f() { return invoke("wrong"); }'
expect_fail "core_strict_wrong_arg" "TS2322" 'import { invoke as raw } from "@tauri-apps/api/core"; import type { GouriInvoke } from "./gouri-commands"; const invoke: GouriInvoke = raw; export async function f() { return invoke("ping", { msg: 123 }); }'

# Also verify the generated .d.ts compiles cleanly in a minimal global-only check.
cat >"$WORK/valid_global.ts" <<'EOF'
export async function f() {
  const s: string = await window.__GOURI__.invoke("ping", { msg: "hi" });
  return s;
}
EOF
"$TSC" --noEmit --strict --target ES2022 --module ESNext --moduleResolution bundler "$DTS" "$WORK/valid_global.ts"
echo "All TypeScript verification checks passed."
