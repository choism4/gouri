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
TSC_FLAGS=(--noEmit --strict --target ES2022 --module ESNext --moduleResolution bundler)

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

// Reserved JS/TS keyword struct names must be renamed into valid TS interfaces.
type class struct {
	Name string `json:"name"`
}

type enum struct {
	Val int `json:"val"`
}

type new struct {
	OK bool `json:"ok"`
}

type delete struct {
	ID int `json:"id"`
}

type in struct {
	Key string `json:"key"`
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
	ipc.Handle(r, "reserved", func(_ context.Context, _ class) (enum, error) {
		return enum{}, nil
	})
	ipc.Handle(r, "reserved2", func(_ context.Context, _ new) (delete, error) {
		return delete{}, nil
	})
	ipc.HandleValue(r, "reserved3", func(_ context.Context, _ in) bool {
		return true
	})
	r.Bind("rawCmd", func(_ context.Context, _ json.RawMessage) (any, error) {
		return nil, nil
	})
	if err := ipc.WriteRouterDTS(os.Args[1], r); err != nil {
		panic(err)
	}
}
EOF

# Generate into standalone dir (NO node_modules at all).
STANDALONE="$WORK/standalone"
mkdir -p "$STANDALONE"
STANDALONE_DTS="$STANDALONE/gouri-commands.d.ts"
(cd "$ROOT" && CGO_ENABLED=0 go run "$WORK/gen.go" "$STANDALONE_DTS")

# Separate dir with node_modules symlinked for @tauri-apps/api/core tests.
WITH_TAURI="$WORK/with-tauri"
mkdir -p "$WITH_TAURI"
cp "$STANDALONE_DTS" "$WITH_TAURI/gouri-commands.d.ts"
ln -s "$PROBE/node_modules" "$WITH_TAURI/node_modules"
DTS="$WITH_TAURI/gouri-commands.d.ts"
GOURI_API_DTS="$ROOT/js/@gouri-apps/api/index.d.ts"

expect_fail() {
  local name="$1"
  local expected_re="$2"
  shift 2
  set +e
  local out
  out="$("$TSC" "${TSC_FLAGS[@]}" "$@" 2>&1)"
  local status=$?
  set -e
  if [[ "$status" -eq 0 ]]; then
    echo "FAIL: expected tsc error ($expected_re) for case '$name', but compilation succeeded" >&2
    exit 1
  fi
  if ! grep -Eq "$expected_re" <<<"$out"; then
    echo "FAIL: expected /$expected_re/ for case '$name', got:" >&2
    echo "$out" >&2
    exit 1
  fi
  echo "OK (rejected as expected): $name"
  if [[ "$name" == "wrong_arg" ]]; then
    echo "--- sample tsc output (wrong_arg) ---"
    echo "$out"
    echo "--- end sample ---"
  fi
}

# 1. Standalone (NO node_modules, NO @tauri-apps/api installed).
cat >"$STANDALONE/valid_standalone.ts" <<'EOF'
export async function runStandalone(): Promise<void> {
  const s: string = await window.__GOURI__.invoke("ping", { msg: "hi" });
  const s2: string = await window.__GOURI__.invoke("ping", { msg: "hi" }, { headers: { "x-req": "1" } });
  const v: string = await window.__GOURI__.invoke("version");
  const v2: string = await window.__GOURI__.invoke("version", undefined, { headers: { "x-req": "1" } });
  const v3: string = await window.__GOURI__.invoke("version", {}, { headers: { "x-req": "1" } });
  const r: unknown = await window.__GOURI__.invoke("rawCmd", { any: 1 }, { headers: { "x-req": "1" } });
  const ePing: string = await window.__GOURI__.invoke<string>("ping", { msg: "hi" });
  const eAny = await window.__GOURI__.invoke<any>("ping", { msg: "hi" });
  const eRaw: number = await window.__GOURI__.invoke<number>("rawCmd");
  const eReset: void = await window.__GOURI__.invoke<void>("reset");
  const rsv = await window.__GOURI__.invoke("reserved", { name: "x" });
  const val: number = rsv.val;
  const rsv2 = await window.__GOURI__.invoke("reserved2", { ok: true });
  const id: number = rsv2.id;
  const rsv3: boolean = await window.__GOURI__.invoke("reserved3", { key: "k" });
  const unlisten = await window.__GOURI__.listen<number>("tick", (ev) => {
    const n: number = ev.payload;
    void n;
  });
  unlisten();
  await window.__GOURI__.emit("x", { ok: true });
  await window.__GOURI__.emitTo("main", "x", 1);
  await window.__GOURI__.emitTo({ label: "main" }, "x");
  const lbl: string = window.__GOURI__.currentWindowLabel();
  const buf1: ArrayBuffer = await window.__GOURI__.fetchBinary("a", { k: 1 });
  const buf2: ArrayBuffer = await window.__GOURI__.invokeBinary("b");
  const ac = new AbortController();
  const s3: string = await window.__GOURI__.invoke("ping", { msg: "hi" }, { signal: ac.signal });
  void [s, s2, s3, v, v2, v3, r, ePing, eAny, eRaw, eReset, val, id, rsv3, lbl, buf1, buf2];
}
EOF
echo "Checking standalone app (no node_modules, no @tauri-apps/api)..."
"$TSC" "${TSC_FLAGS[@]}" "$STANDALONE_DTS" "$STANDALONE/valid_standalone.ts"
printf '%s\n' 'export async function f() { return window.__GOURI__.invoke("wrong"); }' >"$STANDALONE/bad_standalone.ts"
expect_fail "standalone_wrong_cmd" "TS2345|TS2769" "$STANDALONE_DTS" "$STANDALONE/bad_standalone.ts"

# 2. Generated .d.ts + @tauri-apps/api/core (strict checks + options).
cat >"$WITH_TAURI/valid.ts" <<'EOF'
import { invoke as coreInvoke } from "@tauri-apps/api/core";
import type { GouriInvoke } from "./gouri-commands";

export async function runValid(): Promise<void> {
  const a: string = await window.__GOURI__.invoke("ping", { msg: "hi" });
  const a2: string = await window.__GOURI__.invoke("ping", { msg: "hi" }, { headers: { "x-req": "1" } });
  const b: string = await window.__GOURI__.invoke("version");
  const b2: string = await window.__GOURI__.invoke("version", undefined, { headers: { "x-req": "1" } });
  const b3: string = await window.__GOURI__.invoke("version", {}, { headers: { "x-req": "1" } });
  const c: void = await window.__GOURI__.invoke("logMsg", { msg: "ok" });
  const d: void = await window.__GOURI__.invoke("reset");
  const e: unknown = await window.__GOURI__.invoke("rawCmd");
  const f: unknown = await window.__GOURI__.invoke("rawCmd", { any: 1 }, { headers: { "x-req": "1" } });

  const g: string = await coreInvoke("ping", { msg: "hi" });
  const g2: string = await coreInvoke("ping", { msg: "hi" }, { headers: { "x-req": "1" } });
  const g3: string = await coreInvoke<string>("ping", { msg: "hi" });
  const gAny = await coreInvoke<any>("ping", { msg: "hi" });
  const gRaw: number = await coreInvoke<number>("rawCmd");
  const gReset: void = await coreInvoke<void>("reset");
  const h: string = await coreInvoke("version");
  const h2: string = await coreInvoke("version", undefined, { headers: { "x-req": "1" } });

  const strictInvoke: GouriInvoke = coreInvoke;
  const i: string = await strictInvoke("ping", { msg: "hi" }, { headers: { "x-req": "1" } });
  const i2: string = await strictInvoke<string>("ping", { msg: "hi" });
  const iAny = await strictInvoke<any>("ping", { msg: "hi" });
  const iRaw: number = await strictInvoke<number>("rawCmd");
  const iReset: void = await strictInvoke<void>("reset");
  const j: string = await strictInvoke("version", {}, { headers: { "x-req": "1" } });

  const unlisten = await window.__GOURI__.listen<string>("ev", (ev) => { void ev.payload; });
  unlisten();
  await window.__GOURI__.emit("ev", 1);
  await window.__GOURI__.emitTo("main", "ev", 1);
  const lbl: string = window.__GOURI__.currentWindowLabel();
  const buf1: ArrayBuffer = await window.__GOURI__.fetchBinary("a");
  const buf2: ArrayBuffer = await window.__GOURI__.invokeBinary("b", { n: 2 });

  void [a, a2, b, b2, b3, c, d, e, f, g, g2, g3, gAny, gRaw, gReset, h, h2, i, i2, iAny, iRaw, iReset, j, lbl, buf1, buf2];
}
EOF
echo "Checking generated .d.ts with @tauri-apps/api/core..."
"$TSC" "${TSC_FLAGS[@]}" "$DTS" "$WITH_TAURI/valid.ts"

printf '%s\n' 'export async function f() { return window.__GOURI__.invoke("wrong"); }' >"$WITH_TAURI/bad_wrong_cmd.ts"
expect_fail "wrong_cmd" "TS2345" "$DTS" "$WITH_TAURI/bad_wrong_cmd.ts"

printf '%s\n' 'export async function f() { return window.__GOURI__.invoke<string>("wrong"); }' >"$WITH_TAURI/bad_wrong_cmd_typed.ts"
expect_fail "wrong_cmd_explicit_type" "TS2345" "$DTS" "$WITH_TAURI/bad_wrong_cmd_typed.ts"

printf '%s\n' 'export async function f() { return window.__GOURI__.invoke("ping", { msg: 123 }); }' >"$WITH_TAURI/bad_wrong_arg.ts"
expect_fail "wrong_arg" "TS2322" "$DTS" "$WITH_TAURI/bad_wrong_arg.ts"

printf '%s\n' 'export async function f() { const x: number = await window.__GOURI__.invoke("ping", { msg: "hi" }); return x; }' >"$WITH_TAURI/bad_wrong_result.ts"
expect_fail "wrong_result" "TS2322" "$DTS" "$WITH_TAURI/bad_wrong_result.ts"

printf '%s\n' 'export async function f() { return window.__GOURI__.invoke("version", { extra: true }); }' >"$WITH_TAURI/bad_extra_arg_noargs.ts"
expect_fail "extra_arg_on_noargs" "TS2322|TS2345" "$DTS" "$WITH_TAURI/bad_extra_arg_noargs.ts"

printf '%s\n' 'export async function f() { return window.__GOURI__.invoke("version", { extra: true }, { headers: { "x-req": "1" } }); }' >"$WITH_TAURI/bad_extra_arg_noargs_opts.ts"
expect_fail "extra_arg_on_noargs_with_options" "TS2322|TS2345" "$DTS" "$WITH_TAURI/bad_extra_arg_noargs_opts.ts"

printf '%s\n' 'export async function f() { const x: string = await window.__GOURI__.invoke("rawCmd"); return x; }' >"$WITH_TAURI/bad_raw_bind_result.ts"
expect_fail "raw_bind_result_not_string" "TS2322" "$DTS" "$WITH_TAURI/bad_raw_bind_result.ts"

printf '%s\n' 'import { invoke } from "@tauri-apps/api/core"; export async function f() { const x: number = await invoke("ping", { msg: "hi" }); return x; }' >"$WITH_TAURI/bad_core_wrong_result.ts"
expect_fail "core_wrong_result" "TS2322" "$DTS" "$WITH_TAURI/bad_core_wrong_result.ts"

printf '%s\n' 'import { invoke as raw } from "@tauri-apps/api/core"; import type { GouriInvoke } from "./gouri-commands"; const invoke: GouriInvoke = raw; export async function f() { return invoke("wrong"); }' >"$WITH_TAURI/bad_core_strict_wrong_cmd.ts"
expect_fail "core_strict_wrong_cmd" "TS2345" "$DTS" "$WITH_TAURI/bad_core_strict_wrong_cmd.ts"

printf '%s\n' 'import { invoke as raw } from "@tauri-apps/api/core"; import type { GouriInvoke } from "./gouri-commands"; const invoke: GouriInvoke = raw; export async function f() { return invoke("ping", { msg: 123 }); }' >"$WITH_TAURI/bad_core_strict_wrong_arg.ts"
expect_fail "core_strict_wrong_arg" "TS2322" "$DTS" "$WITH_TAURI/bad_core_strict_wrong_arg.ts"

printf '%s\n' 'import { invoke as raw } from "@tauri-apps/api/core"; import type { GouriInvoke } from "./gouri-commands"; const invoke: GouriInvoke = raw; export async function f() { return invoke("version", { extra: true }, { headers: { "x-req": "1" } }); }' >"$WITH_TAURI/bad_core_strict_noargs.ts"
expect_fail "core_strict_extra_arg_noargs" "TS2322|TS2345" "$DTS" "$WITH_TAURI/bad_core_strict_noargs.ts"

# 3. Coexistence with js/@gouri-apps/api/index.d.ts in BOTH orders (no skipLibCheck).
COEXIST="$WORK/coexist"
mkdir -p "$COEXIST"
cp "$STANDALONE_DTS" "$COEXIST/gouri-commands.d.ts"
cp "$GOURI_API_DTS" "$COEXIST/gouri-api.d.ts"
cat >"$COEXIST/valid_coexist.ts" <<'EOF'
import { invoke } from "./gouri-api";
import type { GouriInvoke } from "./gouri-commands";

export async function runCoexist(): Promise<void> {
  const a: string = await window.__GOURI__.invoke("ping", { msg: "hi" });
  const a2: string = await window.__GOURI__.invoke("ping", { msg: "hi" }, { headers: { "x-req": "1" } });
  const b: string = await window.__GOURI__.invoke("version");
  const b2: string = await window.__GOURI__.invoke("version", undefined, { headers: { "x-req": "1" } });
  const b3: string = await window.__GOURI__.invoke("version", {}, { headers: { "x-req": "1" } });
  const c: string = await invoke("ping", { msg: "hi" });
  const c2: string = await invoke<string>("ping", { msg: "hi" });
  const cAny = await invoke<any>("ping", { msg: "hi" });
  const cRaw: number = await invoke<number>("rawCmd");
  const cReset: void = await invoke<void>("reset");
  const d: string = await invoke("version", {}, { headers: { "x-req": "1" } });
  const strictApi: GouriInvoke = invoke;
  const e: string = await strictApi("ping", { msg: "hi" });
  const unlisten = await window.__GOURI__.listen<number>("tick", (ev) => { void ev.payload; });
  unlisten();
  await window.__GOURI__.emit("x", 1);
  await window.__GOURI__.emitTo("main", "x", 1);
  const lbl: string = window.__GOURI__.currentWindowLabel();
  const buf1: ArrayBuffer = await window.__GOURI__.fetchBinary("a");
  const buf2: ArrayBuffer = await window.__GOURI__.invokeBinary("b");
  void [a, a2, b, b2, b3, c, c2, cAny, cRaw, cReset, d, e, lbl, buf1, buf2];
}
EOF
echo "Checking coexistence with @gouri-apps/api (order 1: api, generated)..."
"$TSC" "${TSC_FLAGS[@]}" "$COEXIST/gouri-api.d.ts" "$COEXIST/gouri-commands.d.ts" "$COEXIST/valid_coexist.ts"
echo "Checking coexistence with @gouri-apps/api (order 2: generated, api)..."
"$TSC" "${TSC_FLAGS[@]}" "$COEXIST/gouri-commands.d.ts" "$COEXIST/gouri-api.d.ts" "$COEXIST/valid_coexist.ts"

printf '%s\n' 'export async function f() { return window.__GOURI__.invoke("wrong"); }' >"$COEXIST/bad_win_wrong_cmd.ts"
expect_fail "coexist_win_wrong_cmd" "TS2769|TS2345" "$COEXIST/gouri-api.d.ts" "$COEXIST/gouri-commands.d.ts" "$COEXIST/bad_win_wrong_cmd.ts"

printf '%s\n' 'import { invoke } from "./gouri-api"; export async function f() { return invoke("wrong"); }' >"$COEXIST/bad_api_wrong_cmd.ts"
expect_fail "coexist_api_wrong_cmd" "TS2769|TS2345" "$COEXIST/gouri-api.d.ts" "$COEXIST/gouri-commands.d.ts" "$COEXIST/bad_api_wrong_cmd.ts"

printf '%s\n' 'import { invoke } from "./gouri-api"; export async function f() { return invoke<string>("wrong"); }' >"$COEXIST/bad_api_wrong_cmd_typed.ts"
expect_fail "coexist_api_wrong_cmd_explicit_type" "TS2769|TS2345" "$COEXIST/gouri-api.d.ts" "$COEXIST/gouri-commands.d.ts" "$COEXIST/bad_api_wrong_cmd_typed.ts"

printf '%s\n' 'import { invoke } from "./gouri-api"; export async function f() { const n: number = await invoke("ping", { msg: "x" }); return n; }' >"$COEXIST/bad_api_wrong_res.ts"
expect_fail "coexist_api_wrong_result_order1" "TS2322" "$COEXIST/gouri-api.d.ts" "$COEXIST/gouri-commands.d.ts" "$COEXIST/bad_api_wrong_res.ts"
expect_fail "coexist_api_wrong_result_order2" "TS2322" "$COEXIST/gouri-commands.d.ts" "$COEXIST/gouri-api.d.ts" "$COEXIST/bad_api_wrong_res.ts"

# 4. @gouri-apps/api alone (no generated .d.ts): generic and inferred invoke<T> keep working.
API_ONLY="$WORK/api-only"
mkdir -p "$API_ONLY"
cp "$GOURI_API_DTS" "$API_ONLY/gouri-api.d.ts"
cat >"$API_ONLY/valid_api_only.ts" <<'EOF'
import { invoke } from "./gouri-api";

export async function runApiOnly(): Promise<void> {
  const res = await invoke<{ saved: boolean }>("saveNote", { id: "1" });
  const saved: boolean = res.saved;
  const s: string = await invoke("x");
  const s2: string = await invoke<string>("anyCmd", undefined, { headers: { "x-req": "1" } });
  const n: number = await window.__GOURI__.invoke<number>("count");
  await window.__GOURI__.emitTo("main", "x");
  const lbl: string = window.__GOURI__.currentWindowLabel();
  void [saved, s, s2, n, lbl];
}
EOF
echo "Checking @gouri-apps/api alone (no generated .d.ts)..."
"$TSC" "${TSC_FLAGS[@]}" "$API_ONLY/gouri-api.d.ts" "$API_ONLY/valid_api_only.ts"

# 5. Generated .d.ts with js/@gouri-apps/tauri-compat standing in for @tauri-apps/api.
WITH_COMPAT="$WORK/with-compat"
mkdir -p "$WITH_COMPAT/node_modules/@tauri-apps"
cp "$STANDALONE_DTS" "$WITH_COMPAT/gouri-commands.d.ts"
ln -s "$ROOT/js/@gouri-apps/tauri-compat" "$WITH_COMPAT/node_modules/@tauri-apps/api"
cat >"$WITH_COMPAT/valid_compat.ts" <<'EOF'
import { invoke } from "@tauri-apps/api/core";
import type { GouriInvoke } from "./gouri-commands";

export async function runCompat(): Promise<void> {
  const a: string = await invoke("ping", { msg: "hi" });
  const b: string = await invoke<string>("ping", { msg: "hi" });
  const c: number = await invoke<number>("rawCmd");
  const d: void = await invoke<void>("reset");
  const e = await invoke<any>("ping", { msg: "hi" });
  const f: string = await invoke("version", undefined, { headers: { "x-req": "1" } });
  const strictInvoke: GouriInvoke = invoke;
  const g: string = await strictInvoke("ping", { msg: "hi" });
  const h: string = await strictInvoke<string>("ping", { msg: "hi" });
  void [a, b, c, d, e, f, g, h];
}
EOF
echo "Checking generated .d.ts with js/@gouri-apps/tauri-compat..."
"$TSC" "${TSC_FLAGS[@]}" "$WITH_COMPAT/gouri-commands.d.ts" "$WITH_COMPAT/valid_compat.ts"
printf '%s\n' 'import { invoke } from "@tauri-apps/api/core"; export async function f() { const n: number = await invoke("ping", { msg: "x" }); return n; }' >"$WITH_COMPAT/bad_compat_res.ts"
expect_fail "compat_wrong_result" "TS2322" "$WITH_COMPAT/gouri-commands.d.ts" "$WITH_COMPAT/bad_compat_res.ts"
printf '%s\n' 'import { invoke as raw } from "@tauri-apps/api/core"; import type { GouriInvoke } from "./gouri-commands"; const invoke: GouriInvoke = raw; export async function f() { return invoke<string>("wrong"); }' >"$WITH_COMPAT/bad_compat_cmd.ts"
expect_fail "compat_strict_wrong_cmd" "TS2345" "$WITH_COMPAT/gouri-commands.d.ts" "$WITH_COMPAT/bad_compat_cmd.ts"

echo "All TypeScript verification checks passed."
