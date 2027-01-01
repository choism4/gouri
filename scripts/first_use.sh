#!/usr/bin/env bash
# First-use newcomer check for Gouri (macOS, Windows, Linux).
#
# Follows README.md and docs/migrate-from-tauri/index.html literally:
#   A. Build gouri from this checkout, `gouri init demo`, `gouri dev --smoke-test`,
#      `gouri build`, and launch the built app with --smoke-test.
#   B. Scaffold real apps with pinned `npm create tauri-app` (vanilla, react-ts,
#      vue-ts, svelte-ts; manager npm). For each template run `gouri migrate`,
#      apply the guide's Vite/TypeScript aliases (and, separately for JS/TS
#      templates, also run a no-alias variant matching `gouri migrate`'s own
#      output), fill in the Go body of `greet`, run `gouri dev --smoke-test`,
#      `gouri build`, launch the built app, verify in the real webview that the
#      page itself calls `greet` and renders the returned text, and assert
#      `src/` is unchanged via git diff.
#
# Every step prints its status and elapsed seconds. A failing step does NOT stop
# the remaining templates; all results are printed in a summary table at the end.
#
# GUI launches only run when GOURI_GUI_TESTS=1 (set in CI; do not set on a
# desktop someone is using).
set -uo pipefail

CREATE_TAURI_APP_VERSION="4.7.5"
EXPECTED_GREET="Hello, Gouri! You've been greeted from Rust!"
SMOKE_TIMEOUT="${GOURI_SMOKE_TIMEOUT:-30s}"
STEP_TIMEOUT="${GOURI_FIRST_USE_STEP_TIMEOUT:-300}"
GUI="${GOURI_GUI_TESTS:-}"

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/gouri-first-use-XXXXXX")"
if [ "${GOURI_KEEP_WORK:-0}" != "1" ]; then
  trap 'rm -rf "$WORK"' EXIT
fi

export CGO_ENABLED=0
export GOURI_SMOKE_TIMEOUT="$SMOKE_TIMEOUT"

GOOS="$(go env GOOS)"
EXE=""
if [ "$GOOS" = "windows" ]; then
  EXE=".exe"
  WORK="$(cd "$WORK" && pwd -W)"
  REPO_ROOT="$(cd "$REPO_ROOT" && pwd -W)"
fi
export GOURI_REPO_PATH="$REPO_ROOT"

GOURI_BIN="$WORK/gouri$EXE"
RESULTS_TSV="$WORK/results.tsv"
FAILURES_LOG="$WORK/failures.log"
: > "$RESULTS_TSV"
: > "$FAILURES_LOG"

PY_BIN="python3"
if ! command -v "$PY_BIN" >/dev/null 2>&1; then
  PY_BIN="python"
fi

RUN_STEP_PY="$WORK/run_step.py"
cat > "$RUN_STEP_PY" <<'PYEOF'
import os, shutil, signal, subprocess, sys, time

cwd = sys.argv[1]
timeout_s = float(sys.argv[2])
logfile = sys.argv[3]
cmd = sys.argv[4:]
resolved = shutil.which(cmd[0])
if resolved:
    cmd = [resolved] + cmd[1:]

t0 = time.monotonic()
rc = 0
with open(logfile, "wb") as f:
    kwargs = {"cwd": cwd, "stdout": f, "stderr": subprocess.STDOUT}
    if os.name != "nt":
        kwargs["start_new_session"] = True
    try:
        p = subprocess.Popen(cmd, **kwargs)
        try:
            rc = p.wait(timeout=timeout_s)
        except subprocess.TimeoutExpired:
            if os.name != "nt":
                try:
                    os.killpg(p.pid, signal.SIGTERM)
                except ProcessLookupError:
                    pass
                time.sleep(1.0)
                try:
                    os.killpg(p.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
            else:
                p.kill()
            p.wait(timeout=5)
            f.write(f"\n[first_use] timed out after {timeout_s}s\n".encode())
            rc = 124
    except Exception as e:
        f.write(f"\n[first_use] launch error: {e}\n".encode())
        rc = 127
elapsed = time.monotonic() - t0
print(f"{rc} {elapsed:.2f}")
PYEOF

# Run a command with a wall-clock timeout and capture elapsed seconds and exit code.
# Usage: run_step <variant> <step> <cwd> <timeout_secs> <gui:0|1> <expect_substr> -- <cmd...>
LAST_STATUS=""
LAST_SECS=""
LAST_LOG=""
run_step() {
  local variant="$1" step="$2" cwd="$3" timeout_s="$4" is_gui="$5" expect="$6"
  shift 6
  if [ "$1" = "--" ]; then shift; fi

  if [ "$is_gui" = "1" ] && [ "$GUI" != "1" ]; then
    LAST_STATUS="skip"
    LAST_SECS="0.00"
    LAST_LOG=""
    printf '%s\t%s\t%s\t%s\t%s\n' "$variant" "$step" "skip" "0.00" "GOURI_GUI_TESTS!=1" >> "$RESULTS_TSV"
    printf '[%-18s] %-14s SKIP   (0.00s) GOURI_GUI_TESTS!=1\n' "$variant" "$step"
    return 0
  fi

  local slug
  slug="$(printf '%s_%s' "$variant" "$step" | tr -c 'A-Za-z0-9_.-' '_')"
  local logfile="$WORK/log_${slug}.txt"
  LAST_LOG="$logfile"

  local cmd=("$@")
  if [ "$is_gui" = "1" ] && [ "$GOOS" = "linux" ]; then
    cmd=(xvfb-run -a "${cmd[@]}")
  fi

  local py_out rc secs
  py_out="$("$PY_BIN" "$RUN_STEP_PY" "$cwd" "$timeout_s" "$logfile" "${cmd[@]}")" || py_out="127 0.00"
  read -r rc secs <<< "$py_out"
  rc="${rc:-127}"
  secs="${secs:-0.00}"

  local note=""
  local status="ok"
  if [ "$rc" -ne 0 ]; then
    status="fail"
    note="exit=$rc"
  elif [ -n "$expect" ] && ! grep -Fq -- "$expect" "$logfile"; then
    status="fail"
    note="missing expected output: $expect"
  fi

  LAST_STATUS="$status"
  LAST_SECS="$secs"
  printf '%s\t%s\t%s\t%s\t%s\n' "$variant" "$step" "$status" "$secs" "$note" >> "$RESULTS_TSV"
  printf '[%-18s] %-14s %-6s (%6ss)%s\n' "$variant" "$step" "$(printf '%s' "$status" | tr '[:lower:]' '[:upper:]')" "$secs" "${note:+ $note}"

  if [ "$status" = "fail" ]; then
    {
      echo "=== FAIL: [$variant] $step ($secs s) — $note ==="
      echo "Command: ${cmd[*]}"
      echo "CWD: $cwd"
      echo "--- output (last 120 lines) ---"
      tail -n 120 "$logfile" || true
      echo ""
    } >> "$FAILURES_LOG"
    echo "--- [$variant] $step failure output (last 40 lines) ---"
    tail -n 40 "$logfile" || true
    echo "---"
    return 1
  fi
  return 0
}

record_skip() {
  local variant="$1" step="$2" reason="$3"
  printf '%s\t%s\t%s\t%s\t%s\n' "$variant" "$step" "skip" "0.00" "$reason" >> "$RESULTS_TSV"
  printf '[%-18s] %-14s SKIP   (  0.00s) %s\n' "$variant" "$step" "$reason"
}

read_binary_path() {
  local report="$1"
  "$PY_BIN" - "$report" <<'PYEOF'
import json, sys
text = open(sys.argv[1], "r", encoding="utf-8", errors="replace").read()
dec = json.JSONDecoder()
# gouri build --json prints the report to stdout; stderr lines may precede it.
idx = len(text)
while True:
    idx = text.rfind("{", 0, idx)
    if idx < 0:
        break
    try:
        obj, _ = dec.raw_decode(text[idx:])
        if isinstance(obj, dict) and "binaryPath" in obj:
            print(obj["binaryPath"])
            break
    except Exception:
        continue
PYEOF
}

prepare_greet_probe() {
  local src_backend="$1" probe_dir="$2"
  rm -rf "$probe_dir"
  "$PY_BIN" - "$src_backend" "$probe_dir" "$EXPECTED_GREET" <<'PYEOF'
import os, shutil, sys

src_backend, probe_dir, expected = sys.argv[1], sys.argv[2], sys.argv[3]
shutil.copytree(src_backend, probe_dir)
main_go = os.path.join(probe_dir, "main.go")
src = open(main_go, "r", encoding="utf-8").read()

# Reuse the generated __gouri_smoke_done IPC callback mechanism in main.go
# (same WithInitScript + invoke pattern as internal/desktopapp/scenes/all.go)
# so the page itself handles the form submit via @tauri-apps/api and renders
# the returned greeting before reporting back to Go.
probe_js = r'''const greetProbeScript = `(() => {
  const EXPECTED = __EXPECTED_JSON__;
  let started = false;
  let reported = false;
  function report(ok, text, err) {
    if (reported) return;
    reported = true;
    const payload = {
      ok: !!ok,
      readyState: "complete",
      version: ok ? String(text || "") : "",
      title: String(document.title || ""),
      error: err ? String(err) : ""
    };
    const send = () => {
      if (window.__GOURI__ && typeof window.__GOURI__.invoke === "function") {
        window.__GOURI__.invoke("__gouri_smoke_done", payload).catch(() => {});
      } else {
        setTimeout(send, 50);
      }
    };
    send();
  }
  function drive() {
    if (started) return;
    const input = document.querySelector("#greet-input");
    const form = input && (input.form || input.closest("form"));
    if (!input || !form) {
      return;
    }
    started = true;
    try {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, "value").set;
      setter.call(input, "Gouri");
      input.dispatchEvent(new Event("input", { bubbles: true }));
      input.dispatchEvent(new Event("change", { bubbles: true }));
      const btn = form.querySelector('button[type="submit"], button');
      if (btn) {
        btn.click();
      } else if (typeof form.requestSubmit === "function") {
        form.requestSubmit();
      } else {
        form.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      }
    } catch (e) {
      report(false, "", "drive error: " + String(e));
      return;
    }
    const deadline = Date.now() + 10000;
    const poll = setInterval(() => {
      const text = (document.body && document.body.innerText) || "";
      if (text.includes(EXPECTED)) {
        clearInterval(poll);
        report(true, EXPECTED, "");
      } else if (Date.now() > deadline) {
        clearInterval(poll);
        const snippet = text.replace(/\s+/g, " ").slice(0, 200);
        report(false, "", "timed out waiting for greet text; body=" + snippet);
      }
    }, 100);
  }
  const wait = setInterval(() => {
    drive();
    if (started) clearInterval(wait);
  }, 100);
  setTimeout(() => {
    clearInterval(wait);
    if (!started) {
      const snippet = ((document.body && document.body.innerText) || "").replace(/\s+/g, " ").slice(0, 200);
      report(false, "", "greet form never appeared; href=" + location.href + " body=" + snippet);
    }
  }, 10000);
})();`
'''
import json
probe_js = probe_js.replace("__EXPECTED_JSON__", json.dumps(expected))

target = "opts = append(opts, gourirt.WithInitScript(smokeProbeScript))"
if target not in src:
    raise SystemExit(f"smokeProbeScript hook not found in {main_go}")
src = src.replace(target, "opts = append(opts, gourirt.WithInitScript(greetProbeScript))", 1)

# Insert greetProbeScript constant right before func main()
main_idx = src.find("\nfunc main() {")
if main_idx < 0:
    raise SystemExit(f"func main() not found in {main_go}")
src = src[:main_idx] + "\n" + probe_js + src[main_idx:]
open(main_go, "w", encoding="utf-8").write(src)
print(f"prepared greet probe in {probe_dir}")
PYEOF
}

echo "Gouri first-use check"
echo "  OS:               $GOOS/$(go env GOARCH)"
echo "  Go:               $(go version)"
echo "  Node:             $(node --version 2>/dev/null || echo missing)"
echo "  npm:              $(npm --version 2>/dev/null || echo missing)"
echo "  create-tauri-app: $CREATE_TAURI_APP_VERSION"
echo "  GOURI_GUI_TESTS:  ${GUI:-<unset>}"
echo "  Work dir:         $WORK"
echo ""

# ==============================================================================
# Part A: Build gouri from checkout, `gouri init demo`, dev --smoke-test, build, launch
# ==============================================================================
echo "=== Part A: gouri init demo ==="
if run_step "init-demo" "build-gouri" "$REPO_ROOT" "$STEP_TIMEOUT" 0 "" -- go build -o "$GOURI_BIN" ./cmd/gouri; then
  INIT_PARENT="$WORK/init"
  mkdir -p "$INIT_PARENT"
  INIT_APP="$INIT_PARENT/demo"

  if run_step "init-demo" "init" "$INIT_PARENT" 60 0 "" -- "$GOURI_BIN" init demo; then
    run_step "init-demo" "dev-smoke" "$INIT_PARENT" "$STEP_TIMEOUT" 1 "smoke.pass" -- \
      "$GOURI_BIN" dev --dir "$INIT_APP" --smoke-test --timeout "$SMOKE_TIMEOUT" || true

    if run_step "init-demo" "build" "$INIT_PARENT" "$STEP_TIMEOUT" 0 "" -- \
      "$GOURI_BIN" build --dir "$INIT_APP" --json; then
      BUILT_BIN="$(read_binary_path "$LAST_LOG")"
      if [ -n "$BUILT_BIN" ] && [ -e "$BUILT_BIN" ]; then
        run_step "init-demo" "run-built" "$INIT_APP" 60 1 "smoke.pass" -- "$BUILT_BIN" --smoke-test || true
      else
        run_step "init-demo" "run-built" "$INIT_APP" 10 0 "" -- "$PY_BIN" -c "import sys; print('missing binaryPath from build report'); sys.exit(1)" || true
      fi
    else
      record_skip "init-demo" "run-built" "build failed"
    fi
  else
    record_skip "init-demo" "dev-smoke" "init failed"
    record_skip "init-demo" "build" "init failed"
    record_skip "init-demo" "run-built" "init failed"
  fi
else
  echo "FATAL: failed to build gouri CLI from checkout" >&2
  cat "$RESULTS_TSV"
  exit 1
fi

echo ""

# ==============================================================================
# Part B: Real `npm create tauri-app` templates
# ==============================================================================
run_template_variant() {
  local tpl="$1" mode="$2"
  local variant="${tpl}:${mode}"
  local slug="${tpl}_${mode}"
  local parent="$WORK/t_${slug}"
  local app="$parent/tauri-demo"
  mkdir -p "$parent"

  echo "=== Part B: $variant ==="
  if ! run_step "$variant" "scaffold" "$parent" 180 0 "" -- \
    npx --yes "create-tauri-app@${CREATE_TAURI_APP_VERSION}" "tauri-demo" \
    --template "$tpl" --manager npm --yes --identifier "com.example.demo"; then
    for s in npm-install migrate aliases port-greet dev-smoke build run-built greet-webview src-unchanged; do
      record_skip "$variant" "$s" "scaffold failed"
    done
    return
  fi

  # Initialize baseline git repo so we can verify `src/` is untouched.
  (
    cd "$app" || exit 1
    git init -q &&
      git config user.email "ci@example.com" &&
      git config user.name "ci" &&
      git add -A &&
      git commit -q -m "template baseline"
  ) || true

  run_step "$variant" "npm-install" "$app" 240 0 "" -- npm install --no-audit --no-fund || true

  if ! run_step "$variant" "migrate" "$app" 120 0 "" -- "$GOURI_BIN" migrate .; then
    for s in aliases port-greet dev-smoke build run-built greet-webview src-unchanged; do
      record_skip "$variant" "$s" "migrate failed"
    done
    return
  fi

  # Step 3 of docs/migrate-from-tauri/index.html: Vite and TypeScript aliases.
  if [ "$mode" = "guide" ] && { [ -f "$app/vite.config.ts" ] || [ -f "$app/vite.config.js" ] || [ -f "$app/tsconfig.json" ]; }; then
    local alias_script="$WORK/apply_aliases_${slug}.py"
    cat > "$alias_script" <<'PYEOF'
import os, re, sys
app_dir = sys.argv[1]
vite_path = None
for cand in ("vite.config.ts", "vite.config.js"):
    p = os.path.join(app_dir, cand)
    if os.path.exists(p):
        vite_path = p
        break
if vite_path:
    src = open(vite_path, "r", encoding="utf-8").read()
    alias_header = (
        'import path from "node:path";\n'
        'const compat = path.resolve(__dirname, ".gouri/tauri-compat");\n'
    )
    alias_block = (
        '  resolve: {\n'
        '    alias: {\n'
        '      "@tauri-apps/api/core": path.join(compat, "api/core.ts"),\n'
        '      "@tauri-apps/api/event": path.join(compat, "api/event.ts"),\n'
        '      "@tauri-apps/api": path.join(compat, "api/index.ts"),\n'
        '      "@tauri-apps/plugin-opener": path.join(compat, "plugin-opener.ts"),\n'
        '      "@tauri-apps/plugin-dialog": path.join(compat, "plugin-dialog.ts"),\n'
        '      "@tauri-apps/plugin-fs": path.join(compat, "plugin-fs.ts"),\n'
        '      "@tauri-apps/plugin-clipboard-manager": path.join(compat, "plugin-clipboard.ts")\n'
        '    }\n'
        '  },\n'
    )
    m = re.search(r"export\s+default\s+defineConfig\s*\(\s*\(\s*\)\s*=>\s*\(\s*\{", src)
    if not m:
        raise SystemExit(f"could not locate defineConfig object in {vite_path}")
    src = alias_header + src[:m.end()] + "\n" + alias_block + src[m.end():]
    open(vite_path, "w", encoding="utf-8").write(src)
    print(f"updated {os.path.basename(vite_path)}")
tsconfig_path = os.path.join(app_dir, "tsconfig.json")
if os.path.exists(tsconfig_path):
    ts = open(tsconfig_path, "r", encoding="utf-8").read()
    paths_block = (
        '\n    "paths": {\n'
        '      "@tauri-apps/api": ["./.gouri/tauri-compat/api/index.ts"],\n'
        '      "@tauri-apps/api/*": ["./.gouri/tauri-compat/api/*"],\n'
        '      "@tauri-apps/plugin-*": ["./.gouri/tauri-compat/plugin-*.ts"]\n'
        '    },'
    )
    m = re.search(r'"compilerOptions"\s*:\s*\{', ts)
    if not m:
        raise SystemExit(f"could not locate compilerOptions in {tsconfig_path}")
    ts = ts[:m.end()] + paths_block + ts[m.end():]
    open(tsconfig_path, "w", encoding="utf-8").write(ts)
    print("updated tsconfig.json")
PYEOF
    run_step "$variant" "aliases" "$app" 30 0 "" -- "$PY_BIN" "$alias_script" "$app" || true
  elif [ "$mode" = "no-alias" ]; then
    record_skip "$variant" "aliases" "skipped (CLI output says keep original imports)"
  else
    record_skip "$variant" "aliases" "no vite.config or tsconfig.json"
  fi

  # Step 4: Port the one command `greet` in gouri-backend/backend_migrated.go.
  local port_script="$WORK/port_greet_${slug}.py"
  cat > "$port_script" <<'PYEOF'
import sys
path = sys.argv[1]
src = open(path, "r", encoding="utf-8").read()
marker = "func (b *MigratedBackend) Greet("
idx = src.find(marker)
if idx < 0:
    raise SystemExit(f"Greet method not found in {path}")
open_brace = src.find("{\n", idx)
if open_brace < 0:
    raise SystemExit(f"Greet body opening brace not found in {path}")
close_brace = src.find("\n}", open_brace)
if close_brace < 0:
    raise SystemExit(f"Greet body closing brace not found in {path}")
body = '\treturn fmt.Sprintf("Hello, %s! You\'ve been greeted from Rust!", args.Name), nil'
src = src[:open_brace + 2] + body + src[close_brace:]
open(path, "w", encoding="utf-8").write(src)
print(f"ported Greet in {path}")
PYEOF
  run_step "$variant" "port-greet" "$app" 30 0 "" -- "$PY_BIN" "$port_script" "$app/gouri-backend/backend_migrated.go" || true

  # Step 5: `gouri dev --dir ./gouri-backend --smoke-test` (verbatim from docs).
  run_step "$variant" "dev-smoke" "$app" "$STEP_TIMEOUT" 1 "smoke.pass" -- \
    "$GOURI_BIN" dev --dir ./gouri-backend --smoke-test --timeout "$SMOKE_TIMEOUT" || true

  # Step 6: `gouri build --dir ./gouri-backend --json`.
  local build_ok=0
  if run_step "$variant" "build" "$app" "$STEP_TIMEOUT" 0 "" -- \
    "$GOURI_BIN" build --dir ./gouri-backend --json; then
    build_ok=1
    local built_bin
    built_bin="$(read_binary_path "$LAST_LOG")"
    if [ -n "$built_bin" ] && [ -e "$built_bin" ]; then
      run_step "$variant" "run-built" "$app/gouri-backend" 60 1 "smoke.pass" -- "$built_bin" --smoke-test || true
    else
      run_step "$variant" "run-built" "$app/gouri-backend" 10 0 "" -- \
        "$PY_BIN" -c "import sys; print('missing binaryPath from build report'); sys.exit(1)" || true
    fi
  else
    record_skip "$variant" "run-built" "build failed"
  fi

  # Real-webview proof: in a temporary copy of gouri-backend (only if staged dist exists),
  # drive the template's own greet form in the real webview and verify the rendered text.
  if [ "$build_ok" = "1" ] && [ -f "$app/gouri-backend/dist/index.html" ]; then
    local probe_dir="$WORK/probe_${slug}"
    local probe_bin="$WORK/probe_bin_${slug}$EXE"
    if prepare_greet_probe "$app/gouri-backend" "$probe_dir"; then
      if run_step "$variant" "greet-build" "$probe_dir" "$STEP_TIMEOUT" 0 "" -- go build -o "$probe_bin" .; then
        run_step "$variant" "greet-webview" "$probe_dir" 60 1 "$EXPECTED_GREET" -- "$probe_bin" --smoke-test || true
      else
        record_skip "$variant" "greet-webview" "probe build failed"
      fi
    else
      record_skip "$variant" "greet-webview" "probe preparation failed"
    fi
  else
    record_skip "$variant" "greet-webview" "no built dist/index.html"
  fi

  # Verify template src/ is untouched.
  run_step "$variant" "src-unchanged" "$app" 30 0 "" -- \
    "${BASH:-bash}" -c 'git diff --exit-code -- src/ && test -z "$(git status --porcelain -- src/)"' || true
  echo ""
}

run_template_variant "vanilla"   "guide"
run_template_variant "react-ts"  "guide"
run_template_variant "react-ts"  "no-alias"
run_template_variant "vue-ts"    "guide"
run_template_variant "vue-ts"    "no-alias"
run_template_variant "svelte-ts" "guide"
run_template_variant "svelte-ts" "no-alias"

# ==============================================================================
# Summary table
# ==============================================================================
echo "=============================================================================="
echo "SUMMARY TABLE ($GOOS/$(go env GOARCH))"
echo "=============================================================================="
FAIL_COUNT=0
"$PY_BIN" - "$RESULTS_TSV" <<'PYEOF'
import sys
rows = [line.rstrip("\n").split("\t") for line in open(sys.argv[1], encoding="utf-8") if line.strip()]
fmt = "{:<20} {:<15} {:<8} {:>8}  {}"
print(fmt.format("VARIANT", "STEP", "STATUS", "SECS", "NOTE"))
print("-" * 78)
fails = 0
for r in rows:
    while len(r) < 5:
        r.append("")
    if r[2] == "fail":
        fails += 1
    print(fmt.format(r[0], r[1], r[2].upper(), r[3], r[4]))
print("-" * 78)
print(f"Total steps: {len(rows)}, failed: {fails}")
if fails:
    sys.exit(1)
PYEOF
if [ $? -ne 0 ]; then
  FAIL_COUNT=1
fi

if [ -s "$FAILURES_LOG" ]; then
  echo ""
  echo "=============================================================================="
  echo "FAILURE DETAILS"
  echo "=============================================================================="
  cat "$FAILURES_LOG"
fi

exit "$FAIL_COUNT"
