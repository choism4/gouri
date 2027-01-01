#!/usr/bin/env bash
# Compare official Tauri v2 plugins on real Tauri vs migrated Gouri using the
# exact same react-ts app and src/. Fails on any unexpected diff, value diff,
# missing call/baseline, effect failure, or stale known exception.
#
# Runs only when GOURI_GUI_TESTS=1 (CI only; opens native windows).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HARNESS="$REPO_ROOT/scripts/first_plugins_harness.py"
VERSIONS_FILE="$REPO_ROOT/scripts/first_plugins_versions.json"
KNOWN_FILE="$REPO_ROOT/scripts/first_plugins_known.json"
OUT_DIR="${FIRST_PLUGINS_OUT:-$REPO_ROOT/first-plugins-out}"
mkdir -p "$OUT_DIR"

PY_BIN="python3"; command -v "$PY_BIN" >/dev/null 2>&1 || PY_BIN="python"
if [ "${GOURI_GUI_TESTS:-}" != "1" ]; then
  echo "SKIP: first_plugins.sh opens native windows; set GOURI_GUI_TESTS=1."
  exit 0
fi

GOOS="$(go env GOOS)"
EXE=""; [ "$GOOS" = "windows" ] && EXE=".exe"
# Use a non-symlink temp root (on macOS /var is a symlink to /private/var,
# which makes tauri-utils StartingBinary reject updater.check()).
WORK_BASE="${RUNNER_TEMP:-${TMPDIR:-/tmp}}"
if [ "$GOOS" = "darwin" ] && [ -n "${RUNNER_TEMP:-}" ]; then
  WORK_BASE="$(cd "$RUNNER_TEMP" && pwd -P)"
fi
WORK="$(mktemp -d "$WORK_BASE/gouri-fp-XXXXXX")"
WORK="$(cd "$WORK" && pwd -P)"
if [ "$GOOS" = "windows" ]; then
  WORK="$(cd "$WORK" && pwd -W)"
  REPO_ROOT="$(cd "$REPO_ROOT" && pwd -W)"
  OUT_DIR="$(cd "$OUT_DIR" && pwd -W)"
  HARNESS="$REPO_ROOT/scripts/first_plugins_harness.py"
  VERSIONS_FILE="$REPO_ROOT/scripts/first_plugins_versions.json"
  KNOWN_FILE="$REPO_ROOT/scripts/first_plugins_known.json"
fi
[ "${GOURI_KEEP_WORK:-0}" = "1" ] || trap 'rm -rf "$WORK"' EXIT
export CGO_ENABLED=0
export GOURI_REPO_PATH="$REPO_ROOT"

# Resolve plugin versions: pinned file for PR/manual runs, newest on weekly schedule.
# npm packages and Rust crates are queried separately and written to GITHUB_STEP_SUMMARY.
RESOLVED_VERSIONS="$WORK/versions.json"
"$PY_BIN" - "$VERSIONS_FILE" "$RESOLVED_VERSIONS" "${FIRST_PLUGINS_UPDATE_VERSIONS:-0}" <<'PYEOF'
import json, os, shutil, subprocess, sys, urllib.request
src, dst, update = sys.argv[1], sys.argv[2], sys.argv[3] == "1"
v = json.load(open(src, encoding="utf-8"))

def latest_crate(name: str) -> str:
    req = urllib.request.Request(f"https://crates.io/api/v1/crates/tauri-plugin-{name}", headers={"User-Agent": "gouri-fp"})
    with urllib.request.urlopen(req, timeout=15) as resp:
        return json.loads(resp.read())["crate"]["max_stable_version"]

if update:
    npm = shutil.which("npm") or "npm"
    for p in list(v["plugins"]):
        r = subprocess.run([npm, "view", f"@tauri-apps/plugin-{p}", "version"], capture_output=True, text=True)
        if r.returncode == 0 and r.stdout.strip():
            v["plugins"][p]["npm"] = r.stdout.strip()
        v["plugins"][p]["crate"] = latest_crate(p)
    for p in list(v["rustOnly"]):
        v["rustOnly"][p] = latest_crate(p)

json.dump(v, open(dst, "w", encoding="utf-8"), indent=2)
mode = "weekly-latest" if update else "pinned"
print(f"versions mode={mode} create-tauri-app={v['create-tauri-app']} plugins={len(v['plugins'])}")
lines = [
    f"### Official Plugins Versions ({mode}, create-tauri-app `{v['create-tauri-app']}`)",
    "",
    "| Plugin | npm | crate |",
    "| --- | --- | --- |",
]
for p, vers in sorted(v["plugins"].items()):
    lines.append(f"| `{p}` | `{vers['npm']}` | `{vers['crate']}` |")
for p, cver in sorted(v["rustOnly"].items()):
    lines.append(f"| `{p}` | _(rust only)_ | `{cver}` |")
summary = "\n".join(lines) + "\n"
print(summary)
sum_path = os.environ.get("GITHUB_STEP_SUMMARY")
if sum_path:
    with open(sum_path, "a", encoding="utf-8") as sf:
        sf.write(summary)
PYEOF

CTA_VER="$("$PY_BIN" -c 'import json,sys; print(json.load(open(sys.argv[1]))["create-tauri-app"])' "$RESOLVED_VERSIONS")"
# Windows bisect (run 53098024443, job 164424341287) proved tauri-plugin-stronghold
# 2.4.0 alone crashes real Tauri with 0xC0000005 on Windows; omit it from both apps there.
INCLUDE_STRONGHOLD=1; [ "$GOOS" = "windows" ] && INCLUDE_STRONGHOLD=0

GOURI_BIN="$WORK/gouri$EXE"
(cd "$REPO_ROOT" && go build -o "$GOURI_BIN" ./cmd/gouri)
(cd "$WORK" && npx --yes "create-tauri-app@${CTA_VER}" first-plugins-demo \
  --template react-ts --manager npm --yes --identifier com.example.firstplugins)
APP="$WORK/first-plugins-demo"
# Fixed loopback port so a cached Tauri binary matches probe-config.json and
# plugins.updater.endpoints across runs.
PORT="${FIRST_PLUGINS_PORT:-18931}"
mkdir -p "$APP/public"
printf '{"port":%s,"os":"%s","stronghold":%s}\n' "$PORT" "$GOOS" "$([ "$INCLUDE_STRONGHOLD" = 1 ] && echo true || echo false)" > "$APP/public/probe-config.json"

NPM_ARGS="$("$PY_BIN" - "$RESOLVED_VERSIONS" "$INCLUDE_STRONGHOLD" <<'PYEOF'
import json, sys
v = json.load(open(sys.argv[1]))
inc_sh = sys.argv[2] == "1"
print(" ".join(f"@tauri-apps/plugin-{k}@{ver['npm']}" for k, ver in sorted(v["plugins"].items()) if inc_sh or k != "stronghold"))
PYEOF
)"
# shellcheck disable=SC2086
(cd "$APP" && npm install --no-audit --no-fund $NPM_ARGS)

# Build a tiny cross-platform sidecar binary matching the Rust host target triple.
TARGET_TRIPLE="$(rustc --print host-tuple 2>/dev/null || rustc -vV | sed -n 's/^host: //p')"
mkdir -p "$APP/src-tauri/binaries"
cat > "$WORK/sidecar_main.go" <<'GOEOF'
package main

import "fmt"

func main() { fmt.Println("sidecar-ok") }
GOEOF
(cd "$WORK" && go build -o "$APP/src-tauri/binaries/my-sidecar-${TARGET_TRIPLE}${EXE}" sidecar_main.go)

# Generate Cargo.toml, lib.rs, capabilities/default.json, and patch tauri.conf.json.
"$PY_BIN" - "$APP" "$RESOLVED_VERSIONS" "$PORT" "$INCLUDE_STRONGHOLD" <<'PYEOF'
import base64, json, pathlib, sys
app, ver_path, port, inc_sh = pathlib.Path(sys.argv[1]), sys.argv[2], int(sys.argv[3]), sys.argv[4] == "1"
v = json.load(open(ver_path, encoding="utf-8"))
pl, ro = v["plugins"], v["rustOnly"]

feat_deps = {
    "fs": f'tauri-plugin-fs = {{ version = "={pl["fs"]["crate"]}", features = ["watch"] }}',
    "sql": f'tauri-plugin-sql = {{ version = "={pl["sql"]["crate"]}", features = ["sqlite"] }}',
    "positioner": f'tauri-plugin-positioner = {{ version = "={pl["positioner"]["crate"]}", features = ["tray-icon"] }}',
}
deps = [f'tauri-plugin-single-instance = {{ version = "={ro["single-instance"]}", features = ["deep-link"] }}']
for k, ver in sorted(pl.items()):
    if k == "stronghold" and not inc_sh:
        continue
    deps.append(feat_deps.get(k, f'tauri-plugin-{k} = "={ver["crate"]}"'))

cargo = (
    '[package]\nname = "first-plugins-demo"\nversion = "0.1.0"\nedition = "2021"\n\n'
    '[lib]\nname = "first_plugins_demo_lib"\ncrate-type = ["staticlib", "cdylib", "rlib"]\n\n'
    '[build-dependencies]\ntauri-build = { version = "2", features = [] }\n\n'
    '[dependencies]\ntauri = { version = "2", features = ["tray-icon", "custom-protocol"] }\n'
    'serde = { version = "1", features = ["derive"] }\nserde_json = "1"\n' + "\n".join(deps) + "\n"
)
(app / "src-tauri" / "Cargo.toml").write_text(cargo, encoding="utf-8")

sh_block = ""
if inc_sh:
    sh_block = """        .plugin(tauri_plugin_stronghold::Builder::new(|p| {
            let mut k = vec![0u8; 32];
            for (i, b) in p.as_bytes().iter().enumerate() { k[i % 32] ^= *b; }
            k
        }).build())\n"""

lib_rs = f"""use tauri_plugin_autostart::MacosLauncher;
use tauri_plugin_log::{{Target, TargetKind}};
#[tauri::command]
fn greet(name: &str) -> String {{ format!("Hello, {{}}! You've been greeted from Rust!", name) }}
#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {{
    tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|_a, _args, _cwd| {{}}))
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_opener::init())
        .plugin(tauri_plugin_updater::Builder::new().build())
        .plugin(tauri_plugin_process::init())
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_fs::init())
        .plugin(tauri_plugin_shell::init())
        .plugin(tauri_plugin_clipboard_manager::init())
        .plugin(tauri_plugin_deep_link::init())
        .plugin(tauri_plugin_http::init())
        .plugin(tauri_plugin_autostart::init(MacosLauncher::LaunchAgent, Some(vec!["--autostart"])))
        .plugin(tauri_plugin_os::init())
        .plugin(tauri_plugin_store::Builder::new().build())
        .plugin(tauri_plugin_log::Builder::new().targets([
            Target::new(TargetKind::LogDir {{ file_name: Some("first-plugins".into()) }}),
            Target::new(TargetKind::Stdout),
        ]).build())
        .plugin(tauri_plugin_global_shortcut::Builder::new().build())
        .plugin(tauri_plugin_sql::Builder::new().build())
        .plugin(tauri_plugin_window_state::Builder::new().build())
        .plugin(tauri_plugin_websocket::init())
        .plugin(tauri_plugin_upload::init())
        .plugin(tauri_plugin_positioner::init())
        .plugin(tauri_plugin_cli::init())
{sh_block}        .invoke_handler(tauri::generate_handler![greet])
        .run(tauri::generate_context!())
        .expect("error while running tauri application");
}}
"""
(app / "src-tauri" / "src" / "lib.rs").write_text(lib_rs, encoding="utf-8")

perms = [
    "core:default", "dialog:default", "opener:default", "updater:default",
    "process:default", "notification:default",
    "clipboard-manager:allow-read-text", "clipboard-manager:allow-read-image",
    "clipboard-manager:allow-write-text", "clipboard-manager:allow-write-html",
    "clipboard-manager:allow-write-image", "clipboard-manager:allow-write-secret",
    "clipboard-manager:allow-clear",
    "deep-link:default", "deep-link:allow-register", "deep-link:allow-unregister", "deep-link:allow-is-registered",
    {"identifier": "http:default", "allow": [{"url": "http://127.0.0.1:*"}]},
    "autostart:default", "os:default", "os:allow-hostname", "store:default", "log:default",
    "global-shortcut:allow-register", "global-shortcut:allow-unregister",
    "global-shortcut:allow-unregister-all", "global-shortcut:allow-is-registered",
    "sql:default", "sql:allow-execute", "window-state:default",
    "websocket:default", "upload:default", "positioner:default", "cli:default",
    "fs:read-all", "fs:write-all", "fs:allow-size", "fs:allow-watch", "fs:allow-unwatch",
    {"identifier": "fs:scope", "allow": [{"path": f"${d}{s}"} for d in ("APPDATA", "APPLOCALDATA", "APPLOG", "TEMP") for s in ("", "/**")]},
    "shell:allow-kill", "shell:allow-stdin-write",
    {"identifier": "shell:allow-execute", "allow": [{"name": "probe-sh", "cmd": "sh", "args": True}, {"name": "probe-cmd", "cmd": "cmd", "args": True}, {"name": "binaries/my-sidecar", "sidecar": True, "args": True}]},
    {"identifier": "shell:allow-spawn", "allow": [{"name": "probe-sh", "cmd": "sh", "args": True}, {"name": "probe-cmd", "cmd": "cmd", "args": True}]},
]
if inc_sh:
    perms.append("stronghold:default")
cap_dir = app / "src-tauri" / "capabilities"
cap_dir.mkdir(parents=True, exist_ok=True)
(cap_dir / "default.json").write_text(json.dumps({"$schema": "../gen/schemas/desktop-schema.json", "identifier": "default", "windows": ["main"], "permissions": perms}, indent=2), encoding="utf-8")

cfg_path = app / "src-tauri" / "tauri.conf.json"
cfg = json.loads(cfg_path.read_text(encoding="utf-8"))
cfg.setdefault("plugins", {})
cfg["plugins"]["cli"] = {"description": "First plugins probe", "args": [{"name": "probe-flag"}, {"name": "probe-value", "takesValue": True}]}
cfg["plugins"]["deep-link"] = {"desktop": {"schemes": ["firstplugins"]}}
key_b64 = base64.b64encode(b"Ed" + b"\x00" * 40).decode("ascii")
pub = base64.b64encode(f"untrusted comment: minisign public key: 0000000000000000\n{key_b64}\n".encode("ascii")).decode("ascii")
cfg["plugins"]["updater"] = {"pubkey": pub, "endpoints": [f"http://127.0.0.1:{port}/updater/check"], "dangerousInsecureTransportProtocol": True}
cfg.setdefault("bundle", {})
cfg["bundle"]["externalBin"] = ["binaries/my-sidecar"]
cfg_path.write_text(json.dumps(cfg, indent=2), encoding="utf-8")
PYEOF

# Test page (identical for Tauri and Gouri). Keep Stronghold import conditional
# when omitted on Windows so Cargo and npm never see it there.
SH_IMPORT=""
SH_CALL=""
if [ "$INCLUDE_STRONGHOLD" = "1" ]; then
  SH_IMPORT='import { Stronghold } from "@tauri-apps/plugin-stronghold";'
  SH_CALL='await record("stronghold", "loadInsertGetSave", async () => {
        const sh = await Stronghold.load(await join(dataDir, "first-plugins.hold"), "probe-pass");
        const store = (await sh.createClient("probe-client")).getStore();
        await store.insert("k", Array.from(new TextEncoder().encode("v")));
        const got = await store.get("k");
        await sh.save();
        return got ? new TextDecoder().decode(new Uint8Array(got)) : null;
      });'
fi
cat > "$APP/src/App.tsx" <<TSXEOF
import { useEffect, useState } from "react";
import { appConfigDir, appDataDir, appLogDir, join } from "@tauri-apps/api/path";
import { Image as TauriImage } from "@tauri-apps/api/image";
import * as autostart from "@tauri-apps/plugin-autostart";
import * as cli from "@tauri-apps/plugin-cli";
import * as clipboard from "@tauri-apps/plugin-clipboard-manager";
import * as deepLink from "@tauri-apps/plugin-deep-link";
import * as fs from "@tauri-apps/plugin-fs";
import * as globalShortcut from "@tauri-apps/plugin-global-shortcut";
import { fetch as tauriFetch } from "@tauri-apps/plugin-http";
import * as log from "@tauri-apps/plugin-log";
import * as notification from "@tauri-apps/plugin-notification";
import * as os from "@tauri-apps/plugin-os";
import { moveWindow, moveWindowConstrained, Position } from "@tauri-apps/plugin-positioner";
import { Command } from "@tauri-apps/plugin-shell";
import Database from "@tauri-apps/plugin-sql";
import { getStore, LazyStore, load as loadStore } from "@tauri-apps/plugin-store";
${SH_IMPORT}
import { check as checkUpdate } from "@tauri-apps/plugin-updater";
import { download, upload, HttpMethod } from "@tauri-apps/plugin-upload";
import WebSocket from "@tauri-apps/plugin-websocket";
import { filename as wsFilename, restoreState, restoreStateCurrent, saveWindowState, StateFlags } from "@tauri-apps/plugin-window-state";

type Call = { plugin: string; call: string; ok: boolean; value?: unknown; error?: string };
declare global { interface Window { __FP_DONE__?: boolean } }

export default function App() {
  const [status, setStatus] = useState("running...");
  useEffect(() => {
    if (window.__FP_DONE__) return;
    window.__FP_DONE__ = true;
    (async () => {
      const calls: Call[] = [];
      const paths: Record<string, string> = {};
      const record = async (plugin: string, call: string, fn: () => unknown) => {
        try {
          const val = await Promise.resolve().then(() => fn());
          calls.push({ plugin, call, ok: true, value: val === undefined ? null : val });
          return { ok: true as const, value: val };
        } catch (err) {
          calls.push({ plugin, call, ok: false, error: err instanceof Error ? err.message : String(err) });
          return { ok: false as const };
        }
      };
      const cfg = (await (await window.fetch("/probe-config.json")).json()) as { port: number; os: string };
      const base = \`http://127.0.0.1:\${cfg.port}\`;
      const [configDir, dataDir, logDir] = await Promise.all([appConfigDir(), appDataDir(), appLogDir()]);
      Object.assign(paths, { appConfigDir: configDir, appDataDir: dataDir, appLogDir: logDir });

      await record("os", "eol", () => os.eol());
      await record("os", "platform", () => os.platform());
      await record("os", "family", () => os.family());
      await record("os", "version", () => os.version());
      await record("os", "type", () => os.type());
      await record("os", "arch", () => os.arch());
      await record("os", "exeExtension", () => os.exeExtension());
      await record("os", "locale", () => os.locale());
      await record("os", "hostname", () => os.hostname());
      await record("cli", "getMatches", () => cli.getMatches());

      const fsDir = await join(dataDir, "first-plugins-fs");
      const fsFile = await join(fsDir, "probe.txt");
      const fsCopy = await join(fsDir, "probe-copy.txt");
      const fsRenamed = await join(fsDir, "probe-renamed.txt");
      paths.fsFile = fsFile;
      await record("fs", "mkdir", () => fs.mkdir(fsDir, { recursive: true }));
      await record("fs", "writeTextFile", () => fs.writeTextFile(fsFile, "hello-from-first-plugins"));
      await record("fs", "exists", () => fs.exists(fsFile));
      await record("fs", "readTextFile", () => fs.readTextFile(fsFile));
      await record("fs", "size", () => fs.size(fsFile));
      await record("fs", "stat", async () => { const s = await fs.stat(fsFile); return { isFile: s.isFile, size: s.size }; });
      await record("fs", "lstat", async () => { const s = await fs.lstat(fsFile); return { isFile: s.isFile, size: s.size }; });
      await record("fs", "readDir", async () => (await fs.readDir(fsDir)).map((e) => e.name).sort());
      await record("fs", "copyFile", () => fs.copyFile(fsFile, fsCopy));
      await record("fs", "rename", () => fs.rename(fsCopy, fsRenamed));
      await record("fs", "remove", () => fs.remove(fsRenamed));
      await record("fs", "writeReadFileBinary", async () => {
        const p = await join(fsDir, "bin.dat");
        await fs.writeFile(p, new Uint8Array([1, 2, 3, 255]));
        const r = await fs.readFile(p);
        await fs.remove(p);
        return Array.from(r);
      });
      await record("fs", "readTextFileLines", async () => {
        const p = await join(fsDir, "lines.txt");
        await fs.writeTextFile(p, "a\nb\n");
        const out: string[] = [];
        for await (const ln of await fs.readTextFileLines(p)) out.push(ln);
        await fs.remove(p);
        return out;
      });
      await record("fs", "createOpenHandle", async () => {
        const p = await join(fsDir, "handle.txt");
        const f = await fs.open(p, { read: true, write: true, create: true, truncate: true });
        await f.write(new TextEncoder().encode("abcdef"));
        await f.truncate(3);
        const s = await f.stat();
        await f.seek(0, fs.SeekMode.Start);
        const buf = new Uint8Array(3);
        const n = await f.read(buf);
        await f.close();
        await fs.remove(p);
        return { size: s.size, n, text: new TextDecoder().decode(buf) };
      });
      await record("fs", "baseDirAppDataExists", () => fs.exists("first-plugins-fs/probe.txt", { baseDir: fs.BaseDirectory.AppData }));

      const storePath = "first-plugins-store.json";
      paths.storeFile = await join(dataDir, storePath);
      await record("store", "loadSetSaveReloadGet", async () => {
        const st = await loadStore(storePath, { autoSave: false });
        await st.set("probeKey", "stored-value-42");
        await st.save(); await st.reload();
        const v2 = await (await getStore(storePath))?.get("probeKey");
        const res = { v: await st.get("probeKey"), v2, has: await st.has("probeKey"), keys: await st.keys(), values: await st.values(), entries: await st.entries(), len: await st.length() };
        await st.close();
        return res;
      });
      await record("store", "deleteClearResetLazyStore", async () => {
        const lz = new LazyStore("first-plugins-lazy.json", { autoSave: false, defaults: { d: 1 } });
        await lz.set("x", 2); await lz.delete("x");
        const afterDel = await lz.has("x");
        await lz.reset();
        const dVal = await lz.get("d");
        await lz.clear();
        const len = await lz.length();
        await lz.close();
        return { afterDel, dVal, len };
      });

      paths.sqlDbFile = await join(configDir, "first-plugins.db");
      paths.sqlDbDataFile = await join(dataDir, "first-plugins.db");
      await record("sql", "loadExecuteSelectClose", async () => {
        const db = await Database.load("sqlite:first-plugins.db");
        await db.execute("CREATE TABLE IF NOT EXISTS probe_items (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL)");
        await db.execute("DELETE FROM probe_items");
        const ins = await db.execute("INSERT INTO probe_items (name) VALUES (\$1)", ["alpha"]);
        const rows = await db.select("SELECT name FROM probe_items ORDER BY id");
        const rows2 = await Database.get("sqlite:first-plugins.db").select("SELECT name FROM probe_items ORDER BY id");
        return { rowsAffected: ins.rowsAffected, rows, rows2, closed: await db.close() };
      });

      await record("http", "fetchGet", async () => { const r = await tauriFetch(\`\${base}/http/get?foo=bar\`, { headers: { "X-Probe-Header": "gouri-probe" } }); return { status: r.status, json: await r.json() }; });
      await record("http", "fetchPost", async () => { const r = await tauriFetch(\`\${base}/http/post\`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ hello: "world" }) }); return { status: r.status, json: await r.json() }; });

      paths.downloadFile = await join(fsDir, "downloaded.txt");
      await record("upload", "upload", () => upload(\`\${base}/upload/up\`, fsFile, undefined, undefined, HttpMethod.Post));
      await record("upload", "download", async () => { await download(\`\${base}/upload/down\`, paths.downloadFile); return await fs.readTextFile(paths.downloadFile); });

      await record("websocket", "connectSendEchoDisconnect", async () => {
        const ws = await WebSocket.connect(\`ws://127.0.0.1:\${cfg.port}/ws\`);
        const reply = await new Promise<string>((resolve, reject) => {
          const t = setTimeout(() => reject(new Error("ws echo timeout")), 5000);
          ws.addListener((m) => { if (m.type === "Text") { clearTimeout(t); resolve(m.data); } });
          ws.send("ws-ping-123").catch(reject);
        });
        await ws.disconnect();
        return reply;
      });

      paths.logFile = await join(logDir, "first-plugins.log");
      await record("log", "infoWarnErrorDebugTrace", async () => {
        await log.trace("FIRST_PLUGINS_TRACE"); await log.debug("FIRST_PLUGINS_DEBUG");
        await log.info("FIRST_PLUGINS_LOG_MARKER"); await log.warn("FIRST_PLUGINS_WARN");
        await log.error("FIRST_PLUGINS_ERROR"); return "logged";
      });

      await record("clipboard-manager", "writeAndReadText", async () => { await clipboard.writeText("clipboard-probe-text"); return await clipboard.readText(); });
      await record("clipboard-manager", "writeHtmlAndReadText", async () => { await clipboard.writeHtml("<b>hi</b>", "hi-alt"); return await clipboard.readText(); });
      await record("clipboard-manager", "writeSecret", () => clipboard.writeSecret("secret-probe"));
      await record("clipboard-manager", "writeAndReadImage", async () => {
        const i = await TauriImage.new(new Uint8Array([255, 0, 0, 255]), 1, 1);
        await clipboard.writeImage(i); await i.close();
        const o = await clipboard.readImage();
        const res = { w: (await o.size()).width, h: (await o.size()).height, len: (await o.rgba()).length };
        await o.close(); return res;
      });
      await record("clipboard-manager", "clear", () => clipboard.clear());

      await record("autostart", "enableDisableCycle", async () => {
        const before = await autostart.isEnabled();
        await autostart.enable(); const afterEnable = await autostart.isEnabled();
        await autostart.disable(); return { before, afterEnable, afterDisable: await autostart.isEnabled() };
      });
      await record("notification", "isPermissionGranted", () => notification.isPermissionGranted());
      await record("notification", "requestPermission", () => notification.requestPermission());
      await record("updater", "check204", async () => { const u = await checkUpdate(); return u === null ? null : { version: u.version }; });
      await record("deep-link", "getCurrent", () => deepLink.getCurrent());
      await record("deep-link", "isRegistered", () => deepLink.isRegistered("firstplugins"));
      await record("global-shortcut", "registerCheckUnregister", async () => {
        const ch = "CommandOrControl+Shift+Alt+F12";
        await globalShortcut.register(ch, () => {});
        const reg = await globalShortcut.isRegistered(ch);
        await globalShortcut.unregister(ch);
        return { reg, after: await globalShortcut.isRegistered(ch) };
      });
      await record("global-shortcut", "unregisterAll", () => globalShortcut.unregisterAll());
      await record("shell", "commandExecute", async () => {
        const out = cfg.os === "windows"
          ? await Command.create("probe-cmd", ["/C", "echo", "shell-ok"]).execute()
          : await Command.create("probe-sh", ["-c", "echo shell-ok"]).execute();
        return { code: out.code, stdout: out.stdout.trim() };
      });
      await record("shell", "commandSidecar", async () => {
        const out = await Command.sidecar("binaries/my-sidecar").execute();
        return { code: out.code, stdout: out.stdout.trim() };
      });
      await record("positioner", "moveWindowCenter", () => moveWindow(Position.Center));
      await record("positioner", "moveWindowConstrained", () => moveWindowConstrained(Position.TopLeft));

      const wsName = await record("window-state", "filename", () => wsFilename());
      if (wsName.ok && typeof wsName.value === "string") {
        paths.windowStateFile = await join(configDir, wsName.value);
        paths.windowStateDataFile = await join(dataDir, wsName.value);
      }
      await record("window-state", "saveWindowState", () => saveWindowState(StateFlags.ALL));
      await record("window-state", "restoreState", () => restoreState("main", StateFlags.ALL));
      await record("window-state", "restoreStateCurrent", () => restoreStateCurrent(StateFlags.ALL));
      ${SH_CALL}

      setStatus(\`done (\${calls.filter((c) => c.ok).length}/\${calls.length} ok)\`);
      await window.fetch(\`\${base}/__report\`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ calls, paths }) });
    })().catch((e) => setStatus("fatal: " + String(e)));
  }, []);
  return <main style={{ padding: 24 }}>{status}</main>;
}
TSXEOF

# Write expected call list derived from App.tsx so strict compare catches skipped calls.
"$PY_BIN" - "$APP/src/App.tsx" "$WORK/expected.json" <<'PYEOF'
import json, re, sys
src = open(sys.argv[1], encoding="utf-8").read()
calls = [f"{a}.{b}" for a, b in re.findall(r'record\("([^"]+)",\s*"([^"]+)"', src)]
json.dump(calls, open(sys.argv[2], "w", encoding="utf-8"), indent=2)
print(f"expected calls: {len(calls)}")
PYEOF

(cd "$APP" && npm run build)

# Reuse cached Tauri release binary when present.
CACHED_TAURI="${FIRST_PLUGINS_TAURI_BIN:-}"
if [ -n "$CACHED_TAURI" ] && [ -f "$CACHED_TAURI" ]; then
  TAURI_BIN="$CACHED_TAURI"
else
  (cd "$APP/src-tauri" && cargo build --release 2>&1 | tail -n 20)
  SEARCH_T="${CARGO_TARGET_DIR:-$APP/src-tauri/target}"
  [ "$GOOS" = "windows" ] && command -v cygpath >/dev/null 2>&1 && SEARCH_T="$(cygpath -u "$SEARCH_T")"
  TAURI_BIN="$(find "$SEARCH_T/release" -maxdepth 1 -type f \( -name 'first-plugins-demo' -o -name 'first-plugins-demo.exe' \) | head -n 1)"
  [ -n "$TAURI_BIN" ] || { echo "ERROR: Tauri binary not found" >&2; exit 1; }
  if [ -n "$CACHED_TAURI" ]; then
    mkdir -p "$(dirname "$CACHED_TAURI")"
    cp "$TAURI_BIN" "$CACHED_TAURI"
    TAURI_BIN="$CACHED_TAURI"
  fi
fi
[ "$GOOS" = "windows" ] && command -v cygpath >/dev/null 2>&1 && TAURI_BIN="$(cygpath -m "$TAURI_BIN")"
cp "$APP/src-tauri/binaries/my-sidecar-${TARGET_TRIPLE}${EXE}" "$(dirname "$TAURI_BIN")/my-sidecar${EXE}"
echo "==> Running real Tauri ($TAURI_BIN)..."
"$PY_BIN" "$HARNESS" run --app tauri --binary "$TAURI_BIN" --port "$PORT" --out-dir "$OUT_DIR" -- --probe-flag --probe-value hello || true

# Clean app data/config/log artifacts created by Tauri so Gouri's checks prove Gouri wrote them.
"$PY_BIN" - "$OUT_DIR/tauri-results.json" <<'PYEOF'
import json, pathlib, shutil, sys
p = pathlib.Path(sys.argv[1])
if not p.is_file():
    raise SystemExit(0)
paths = (json.loads(p.read_text(encoding="utf-8")).get("paths") or {})
for key in ("fsFile", "storeFile", "sqlDbFile", "sqlDbDataFile", "downloadFile", "logFile", "windowStateFile", "windowStateDataFile"):
    v = paths.get(key)
    if not v:
        continue
    fp = pathlib.Path(v)
    if key == "fsFile" and fp.parent.is_dir():
        shutil.rmtree(fp.parent, ignore_errors=True)
    elif fp.is_file():
        fp.unlink(missing_ok=True)
if paths.get("appDataDir"):
    for extra in ("first-plugins-lazy.json", "first-plugins.hold"):
        (pathlib.Path(paths["appDataDir"]) / extra).unlink(missing_ok=True)
PYEOF

run_logged() {
  local log_file="$1" label="$2"
  shift 2
  if ! "$@" > "$log_file" 2>&1; then
    echo "ERROR: $label failed; output:" >&2
    cat "$log_file" >&2
    return 1
  fi
}

echo "==> Running gouri migrate, smoke test, and build..."
(cd "$APP" && run_logged "$OUT_DIR/migrate-output.txt" "gouri migrate" "$GOURI_BIN" migrate .)
if [ "$GOOS" = "linux" ]; then
  (cd "$APP" && run_logged "$OUT_DIR/gouri-smoke.txt" "gouri dev --smoke-test" dbus-run-session -- xvfb-run -a -s '-screen 0 1280x800x24' "$GOURI_BIN" dev --dir ./gouri-backend --smoke-test)
else
  (cd "$APP" && run_logged "$OUT_DIR/gouri-smoke.txt" "gouri dev --smoke-test" "$GOURI_BIN" dev --dir ./gouri-backend --smoke-test)
fi
(cd "$APP" && run_logged "$OUT_DIR/gouri-build.json" "gouri build" "$GOURI_BIN" build --dir ./gouri-backend --json)
GOURI_BUILT="$("$PY_BIN" - "$OUT_DIR/gouri-build.json" <<'PYEOF'
import json, sys
t, dec = open(sys.argv[1], errors="replace").read(), json.JSONDecoder()
i = len(t)
while (i := t.rfind("{", 0, i)) >= 0:
    try:
        o, _ = dec.raw_decode(t[i:])
        if isinstance(o, dict) and "binaryPath" in o:
            print(o["binaryPath"]); break
    except Exception:
        pass
PYEOF
)"
echo "==> Running migrated Gouri ($GOURI_BUILT)..."
"$PY_BIN" "$HARNESS" run --app gouri --binary "$GOURI_BUILT" --port "$PORT" --out-dir "$OUT_DIR" -- --probe-flag --probe-value hello || true

"$PY_BIN" "$HARNESS" compare --out-dir "$OUT_DIR" --os "$GOOS/$(go env GOARCH)" --known "$KNOWN_FILE" --expected "$WORK/expected.json"
