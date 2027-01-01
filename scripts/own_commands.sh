#!/usr/bin/env bash
# Compare real Tauri v2 vs migrated (+ hand-finished) Gouri on the app-owned
# Rust command/event/state/menu/tray/resource/sidecar patterns from Tauri v2's
# official documentation. Reuses scripts/first_plugins_harness.py.
#
# Runs GUI steps only when GOURI_GUI_TESTS=1 (CI Linux only).
# Set OWN_COMMANDS_MIGRATE_ONLY=1 to scaffold and run `gouri migrate .` headless.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HARNESS="$REPO_ROOT/scripts/first_plugins_harness.py"
GO_OVERLAY="$REPO_ROOT/scripts/own_commands_go"
OUT_DIR="${OWN_COMMANDS_OUT:-$REPO_ROOT/own-commands-out}"
mkdir -p "$OUT_DIR"

PY_BIN="python3"; command -v "$PY_BIN" >/dev/null 2>&1 || PY_BIN="python"
MIGRATE_ONLY="${OWN_COMMANDS_MIGRATE_ONLY:-0}"
if [ "$MIGRATE_ONLY" != "1" ] && [ "${GOURI_GUI_TESTS:-}" != "1" ]; then
  echo "SKIP: own_commands.sh opens native windows; set GOURI_GUI_TESTS=1 (or OWN_COMMANDS_MIGRATE_ONLY=1)."
  exit 0
fi

GOOS="$(go env GOOS)"
EXE=""; [ "$GOOS" = "windows" ] && EXE=".exe"
WORK_BASE="${RUNNER_TEMP:-${TMPDIR:-/tmp}}"
WORK="$(mktemp -d "$WORK_BASE/gouri-own-XXXXXX")"
WORK="$(cd "$WORK" && pwd -P)"
[ "${GOURI_KEEP_WORK:-0}" = "1" ] || trap 'rm -rf "$WORK"' EXIT
export CGO_ENABLED=0
export GOURI_REPO_PATH="$REPO_ROOT"

CTA_VER="4.7.5"
PORT="${OWN_COMMANDS_PORT:-18941}"
GOURI_BIN="${OWN_COMMANDS_GOURI_BIN:-$WORK/gouri$EXE}"
if [ ! -x "$GOURI_BIN" ]; then
  (cd "$REPO_ROOT" && go build -o "$GOURI_BIN" ./cmd/gouri)
fi

(cd "$WORK" && npx --yes "create-tauri-app@${CTA_VER}" own-commands-demo \
  --template react-ts --manager npm --yes --identifier com.example.owncommands)
APP="$WORK/own-commands-demo"
mkdir -p "$APP/public" "$APP/src-tauri/lang" "$APP/src-tauri/binaries"
printf '{"port":%s,"os":"%s"}\n' "$PORT" "$GOOS" > "$APP/public/probe-config.json"

# Install shell plugin (for sidecar) at pinned version matching first_plugins_versions.json.
(cd "$APP" && npm install --no-audit --no-fund @tauri-apps/plugin-shell@2.6.0)

# Resource file verbatim from https://v2.tauri.app/develop/resources/
cat > "$APP/src-tauri/lang/de.json" <<'JSONEOF'
{
  "hello": "Guten Tag!",
  "bye": "Auf Wiedersehen!"
}
JSONEOF

# Minimal POSIX sidecar script matching host target triple on Linux/macOS.
TARGET_TRIPLE="x86_64-unknown-linux-gnu"
if command -v rustc >/dev/null 2>&1; then
  TARGET_TRIPLE="$(rustc --print host-tuple 2>/dev/null || rustc -vV | sed -n 's/^host: //p')"
fi
cat > "$APP/src-tauri/binaries/my-sidecar-${TARGET_TRIPLE}" <<'SHEOF'
#!/bin/sh
echo "sidecar-stdout-ok"
SHEOF
chmod +x "$APP/src-tauri/binaries/my-sidecar-${TARGET_TRIPLE}"

# Cargo.toml with only deps required by the official doc patterns.
cat > "$APP/src-tauri/Cargo.toml" <<'TOMLEOF'
[package]
name = "own-commands-demo"
version = "0.1.0"
edition = "2021"

[lib]
name = "own_commands_demo_lib"
crate-type = ["staticlib", "cdylib", "rlib"]

[build-dependencies]
tauri-build = { version = "2", features = [] }

[dependencies]
tauri = { version = "2", features = ["tray-icon", "custom-protocol"] }
tauri-plugin-shell = "=2.6.0"
serde = { version = "1", features = ["derive"] }
serde_json = "1"
thiserror = "2"
tokio = { version = "1", features = ["sync", "time"] }
TOMLEOF

# Module command verbatim from https://v2.tauri.app/develop/calling-rust/
cat > "$APP/src-tauri/src/commands.rs" <<'RSEOF'
#[tauri::command]
pub fn mod_cmd() -> String {
    "Hello from commands module!".into()
}
RSEOF

# lib.rs covering the official doc patterns from:
# - https://v2.tauri.app/develop/calling-rust/ (2026-12-09)
# - https://v2.tauri.app/develop/calling-frontend/ (2026-09-09)
# - https://v2.tauri.app/develop/state-management/ (2026-11-25)
# - https://v2.tauri.app/learn/window-menu/ (2026-12-22)
# - https://v2.tauri.app/learn/system-tray/ (2026-12-23)
# - https://v2.tauri.app/develop/resources/ (2026-12-15)
# - https://v2.tauri.app/develop/sidecar/ (2026-12-06)
cat > "$APP/src-tauri/src/lib.rs" <<'RSEOF'
mod commands;

use std::sync::Mutex;
use tauri::{
    ipc::{Channel, InvokeBody, Request, Response},
    menu::{Menu, MenuBuilder, MenuItem, SubmenuBuilder},
    path::BaseDirectory,
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    AppHandle, Emitter, EventTarget, Listener, Manager, State, WebviewWindow, Window, WindowEvent,
};
use tauri_plugin_shell::process::CommandEvent;
use tauri_plugin_shell::ShellExt;

pub struct AppData {
    pub welcome_message: &'static str,
}

#[derive(Default)]
pub struct AppState {
    pub counter: u32,
    pub window_events: u32,
    pub thread_emitted: bool,
    pub rust_heard: Vec<String>,
    pub rust_once: Option<String>,
    pub menu_events: Vec<String>,
}

pub struct AsyncState {
    pub counter: u32,
}

pub struct MyState(pub String);
pub struct Database;

#[derive(serde::Serialize)]
struct CustomResponse {
    message: String,
    other_val: usize,
}

#[derive(Debug, thiserror::Error)]
enum StrError {
    #[error(transparent)]
    Io(#[from] std::io::Error),
}
impl serde::Serialize for StrError {
    fn serialize<S>(&self, serializer: S) -> Result<S::Ok, S::Error>
    where
        S: serde::ser::Serializer,
    {
        serializer.serialize_str(self.to_string().as_ref())
    }
}

#[derive(Debug, thiserror::Error)]
enum TaggedError {
    #[error(transparent)]
    Io(#[from] std::io::Error),
    #[error("failed to parse as string: {0}")]
    Utf8(#[from] std::str::Utf8Error),
}
#[derive(serde::Serialize)]
#[serde(tag = "kind", content = "message")]
#[serde(rename_all = "camelCase")]
enum ErrorKind {
    Io(String),
    Utf8(String),
}
impl serde::Serialize for TaggedError {
    fn serialize<S>(&self, serializer: S) -> Result<S::Ok, S::Error>
    where
        S: serde::ser::Serializer,
    {
        let error_message = self.to_string();
        let error_kind = match self {
            Self::Io(_) => ErrorKind::Io(error_message),
            Self::Utf8(_) => ErrorKind::Utf8(error_message),
        };
        error_kind.serialize(serializer)
    }
}

#[derive(Debug, thiserror::Error)]
enum UploadError {
    #[error("unexpected request body")]
    RequestBodyMustBeRaw,
    #[error("missing `{0}` header")]
    MissingHeader(&'static str),
}
impl serde::Serialize for UploadError {
    fn serialize<S>(&self, serializer: S) -> Result<S::Ok, S::Error>
    where
        S: serde::ser::Serializer,
    {
        serializer.serialize_str(self.to_string().as_ref())
    }
}

#[derive(Clone, serde::Serialize)]
#[serde(rename_all = "camelCase")]
struct DownloadStarted<'a> {
    url: &'a str,
    download_id: usize,
    content_length: usize,
}

#[derive(Clone, serde::Serialize)]
#[serde(
    rename_all = "camelCase",
    rename_all_fields = "camelCase",
    tag = "event",
    content = "data"
)]
enum DownloadEvent<'a> {
    Started {
        url: &'a str,
        download_id: usize,
        content_length: usize,
    },
    Progress {
        download_id: usize,
        chunk_length: usize,
    },
    Finished {
        download_id: usize,
    },
}

#[tauri::command]
fn basic_cmd() {}

#[tauri::command]
fn camel_arg(invoke_message: String) -> String {
    format!("camel:{invoke_message}")
}

#[tauri::command(rename_all = "snake_case")]
fn snake_arg(invoke_message: String) -> String {
    format!("snake:{invoke_message}")
}

#[tauri::command]
fn return_string() -> String {
    "Hello from Rust!".into()
}

#[tauri::command]
fn return_bytes() -> Response {
    let data = vec![1u8, 2, 3, 255];
    Response::new(data)
}

#[tauri::command]
fn login(user: String, password: String) -> Result<String, String> {
    if user == "tauri" && password == "tauri" {
        Ok("logged_in".to_string())
    } else {
        Err("invalid credentials".to_string())
    }
}

#[tauri::command]
fn result_unit_err() -> Result<(), String> {
    Err("unit failure".to_string())
}

#[tauri::command]
fn thiserror_str() -> Result<(), StrError> {
    Err(StrError::Io(std::io::Error::new(
        std::io::ErrorKind::NotFound,
        "missing file",
    )))
}

#[tauri::command]
fn thiserror_tagged(kind: String) -> Result<Vec<u8>, TaggedError> {
    if kind == "utf8" {
        let bad = vec![0xffu8];
        let _ = std::str::from_utf8(&bad)?;
    }
    Err(TaggedError::Io(std::io::Error::new(
        std::io::ErrorKind::NotFound,
        "missing resource",
    )))
}

#[tauri::command]
async fn async_owned(value: String) -> String {
    tokio::time::sleep(std::time::Duration::from_millis(10)).await;
    format!("async:{value}")
}

#[tauri::command]
async fn async_borrowed(value: &str) -> Result<String, ()> {
    tokio::time::sleep(std::time::Duration::from_millis(10)).await;
    Ok(format!("borrowed:{value}"))
}

#[tauri::command]
async fn channel_bytes(reader: Channel<Vec<u8>>) {
    for chunk in [vec![1u8, 2, 3], vec![4u8, 5]] {
        reader.send(chunk).unwrap();
    }
}

#[tauri::command]
async fn cmd_with_window(webview_window: WebviewWindow) -> String {
    webview_window.label().to_string()
}

#[tauri::command]
async fn cmd_with_app_handle(app_handle: AppHandle) -> bool {
    app_handle.path().app_data_dir().is_ok()
}

#[tauri::command]
fn cmd_with_state(state: State<'_, MyState>) -> String {
    state.0.clone()
}

#[tauri::command]
fn raw_request(request: Request) -> Result<Vec<u8>, UploadError> {
    let InvokeBody::Raw(upload_data) = request.body() else {
        return Err(UploadError::RequestBodyMustBeRaw);
    };
    let Some(auth) = request.headers().get("Authorization") else {
        return Err(UploadError::MissingHeader("Authorization"));
    };
    let mut out = auth.as_bytes().to_vec();
    out.push(b':');
    out.extend_from_slice(upload_data);
    Ok(out)
}

#[tauri::command]
fn cmd_a() -> String {
    "Command a".into()
}

#[tauri::command]
fn cmd_b() -> String {
    "Command b".into()
}

#[tauri::command]
async fn combined_custom_resp(
    window: WebviewWindow,
    number: usize,
    _database: State<'_, Database>,
) -> Result<CustomResponse, String> {
    Ok(CustomResponse {
        message: format!("from:{}", window.label()),
        other_val: 42 + number,
    })
}

#[tauri::command]
fn emit_download(app: AppHandle, url: String) {
    app.emit(
        "download-started",
        DownloadStarted {
            url: &url,
            download_id: 1,
            content_length: 1000,
        },
    )
    .unwrap();
    for chunk_length in [15, 50, 100] {
        app.emit("download-progress", chunk_length).unwrap();
    }
    app.emit("download-finished", &url).unwrap();
}

#[tauri::command]
fn emit_to_window(app: AppHandle, user: String, password: String) {
    let authenticated = user == "tauri-apps" && password == "tauri";
    let result = if authenticated {
        "loggedIn"
    } else {
        "invalidCredentials"
    };
    app.emit_to("main", "login-result", result).unwrap();
}

#[tauri::command]
fn emit_filter_window(app: AppHandle, path: String) {
    app.emit_filter("open-file", path, |target| match target {
        EventTarget::WebviewWindow { label } => label == "main" || label == "file-viewer",
        _ => false,
    })
    .unwrap();
}

#[tauri::command]
fn channel_tagged_enum(url: String, on_event: Channel<DownloadEvent>) {
    on_event
        .send(DownloadEvent::Started {
            url: &url,
            download_id: 1,
            content_length: 1000,
        })
        .unwrap();
    for chunk_length in [15, 150] {
        on_event
            .send(DownloadEvent::Progress {
                download_id: 1,
                chunk_length,
            })
            .unwrap();
    }
    on_event
        .send(DownloadEvent::Finished { download_id: 1 })
        .unwrap();
}

#[tauri::command]
fn read_app_data(app: AppHandle) -> String {
    app.state::<AppData>().welcome_message.to_string()
}

#[tauri::command]
fn increase_counter(state: State<'_, Mutex<AppState>>) -> u32 {
    let mut s = state.lock().unwrap();
    s.counter += 1;
    s.counter
}

#[tauri::command]
async fn increase_async_counter(state: State<'_, tokio::sync::Mutex<AsyncState>>) -> Result<u32, ()> {
    let mut s = state.lock().await;
    s.counter += 1;
    Ok(s.counter)
}

#[tauri::command]
fn get_diagnostics(app: AppHandle, state: State<'_, Mutex<AppState>>) -> serde_json::Value {
    let s = state.lock().unwrap();
    serde_json::json!({
        "windowEventsGt0": s.window_events > 0,
        "threadEmitted": s.thread_emitted,
        "rustHeard": s.rust_heard,
        "rustOnce": s.rust_once,
        "hasTray": app.tray_by_id("main-tray").is_some(),
        "hasMenu": app.menu().is_some(),
    })
}

#[tauri::command]
fn read_resource_hello(handle: AppHandle) -> Result<String, String> {
    let resource_path = handle
        .path()
        .resolve("lang/de.json", BaseDirectory::Resource)
        .map_err(|e| e.to_string())?;
    let json = std::fs::read_to_string(&resource_path).map_err(|e| e.to_string())?;
    let lang_de: serde_json::Value = serde_json::from_str(&json).map_err(|e| e.to_string())?;
    lang_de
        .get("hello")
        .and_then(|v| v.as_str())
        .map(|s| s.to_string())
        .ok_or_else(|| "missing hello".to_string())
}

#[tauri::command]
async fn call_my_sidecar(app: AppHandle) -> Result<String, String> {
    let output = app
        .shell()
        .sidecar("my-sidecar")
        .map_err(|e| e.to_string())?
        .output()
        .await
        .map_err(|e| e.to_string())?;
    Ok(String::from_utf8_lossy(&output.stdout).trim().to_string())
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_shell::init())
        .manage(MyState("some state value".into()))
        .manage(Database {})
        .manage(tokio::sync::Mutex::new(AsyncState { counter: 0 }))
        .setup(|app| {
            app.manage(AppData {
                welcome_message: "Welcome to Tauri!",
            });
            app.manage(Mutex::new(AppState::default()));

            // Window menu with events (learn/window-menu)
            let file_menu = SubmenuBuilder::new(app, "File")
                .text("open", "Open")
                .text("close", "Close")
                .build()?;
            let menu = MenuBuilder::new(app).items(&[&file_menu]).build()?;
            app.set_menu(menu)?;
            app.on_menu_event(|app_handle: &AppHandle, event| {
                if let Some(st) = app_handle.try_state::<Mutex<AppState>>() {
                    if let Ok(mut s) = st.lock() {
                        s.menu_events.push(event.id().0.clone());
                    }
                }
            });

            // System tray with menu (learn/system-tray)
            let quit_i = MenuItem::with_id(app, "quit", "Quit", true, None::<&str>)?;
            let tray_menu = Menu::with_items(app, &[&quit_i])?;
            let _tray = TrayIconBuilder::with_id("main-tray")
                .menu(&tray_menu)
                .show_menu_on_left_click(true)
                .on_menu_event(|app, event| {
                    if event.id.as_ref() == "quit" {
                        app.exit(0);
                    }
                })
                .on_tray_icon_event(|tray, event| {
                    if let TrayIconEvent::Click {
                        button: MouseButton::Left,
                        button_state: MouseButtonState::Up,
                        ..
                    } = event
                    {
                        if let Some(window) = tray.app_handle().get_webview_window("main") {
                            let _ = window.unminimize();
                            let _ = window.show();
                            let _ = window.set_focus();
                        }
                    }
                })
                .build(app)?;

            // Rust listen, unlisten, and once (develop/calling-frontend)
            let h1 = app.handle().clone();
            app.listen("rust-ping", move |event| {
                let p = event.payload().to_string();
                if let Some(st) = h1.try_state::<Mutex<AppState>>() {
                    if let Ok(mut s) = st.lock() {
                        s.rust_heard.push(p.clone());
                    }
                }
                if p == "\"stop\"" {
                    h1.unlisten(event.id());
                }
            });
            let h2 = app.handle().clone();
            app.once("rust-once", move |event| {
                if let Some(st) = h2.try_state::<Mutex<AppState>>() {
                    if let Ok(mut s) = st.lock() {
                        s.rust_once = Some(event.payload().to_string());
                    }
                }
            });

            // eval from setup (develop/calling-frontend)
            if let Some(webview) = app.get_webview_window("main") {
                let _ = webview.eval("window.__EVAL_FROM_SETUP__ = 'hello from Rust';");
            }

            // Spawned thread in setup that emits (state + event)
            let h3 = app.handle().clone();
            std::thread::spawn(move || {
                std::thread::sleep(std::time::Duration::from_millis(150));
                if let Some(st) = h3.try_state::<Mutex<AppState>>() {
                    if let Ok(mut s) = st.lock() {
                        s.thread_emitted = true;
                    }
                }
                let _ = h3.emit("setup-thread-ping", "from-thread");
            });

            // Verify sidecar spawns and reads stdout from setup (develop/sidecar)
            let h4 = app.handle().clone();
            if let Ok(sidecar_cmd) = app.shell().sidecar("my-sidecar") {
                if let Ok((mut rx, _child)) = sidecar_cmd.spawn() {
                    tauri::async_runtime::spawn(async move {
                        while let Some(event) = rx.recv().await {
                            if let CommandEvent::Stdout(line_bytes) = event {
                                let line = String::from_utf8_lossy(&line_bytes).trim().to_string();
                                let _ = h4.emit("sidecar-line", line);
                            }
                        }
                    });
                }
            }

            // Verify resource resolves in setup (develop/resources)
            let _ = app.path().resolve("lang/de.json", BaseDirectory::Resource);

            Ok(())
        })
        .on_window_event(|window: &Window, event: &WindowEvent| {
            let app_handle = window.app_handle();
            if let Some(st) = app_handle.try_state::<Mutex<AppState>>() {
                if let Ok(mut s) = st.lock() {
                    s.window_events += 1;
                }
            }
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = app_handle.emit("close-prevented", "stay-open");
            }
        })
        .invoke_handler(tauri::generate_handler![
            commands::mod_cmd,
            basic_cmd,
            camel_arg,
            snake_arg,
            return_string,
            return_bytes,
            login,
            result_unit_err,
            thiserror_str,
            thiserror_tagged,
            async_owned,
            async_borrowed,
            channel_bytes,
            cmd_with_window,
            cmd_with_app_handle,
            cmd_with_state,
            raw_request,
            cmd_a,
            cmd_b,
            combined_custom_resp,
            emit_download,
            emit_to_window,
            emit_filter_window,
            channel_tagged_enum,
            read_app_data,
            increase_counter,
            increase_async_counter,
            get_diagnostics,
            read_resource_hello,
            call_my_sidecar,
        ])
        .run(tauri::generate_context!())
        .expect("error while running tauri application");
}
RSEOF

# Capabilities & tauri.conf.json
cat > "$APP/src-tauri/capabilities/default.json" <<'JSONEOF'
{
  "$schema": "../gen/schemas/desktop-schema.json",
  "identifier": "default",
  "windows": ["main"],
  "permissions": [
    "core:default",
    "core:window:allow-close",
    {
      "identifier": "shell:allow-execute",
      "allow": [
        {
          "name": "binaries/my-sidecar",
          "sidecar": true,
          "args": true
        }
      ]
    }
  ]
}
JSONEOF

"$PY_BIN" - "$APP/src-tauri/tauri.conf.json" <<'PYEOF'
import json, pathlib, sys
p = pathlib.Path(sys.argv[1])
cfg = json.loads(p.read_text(encoding="utf-8"))
cfg.setdefault("bundle", {})
cfg["bundle"]["resources"] = ["lang/*"]
cfg["bundle"]["externalBin"] = ["binaries/my-sidecar"]
p.write_text(json.dumps(cfg, indent=2), encoding="utf-8")
PYEOF

# Test page (identical on Tauri and Gouri).
cat > "$APP/src/App.tsx" <<'TSXEOF'
import { useEffect, useState } from "react";
import { Channel, invoke } from "@tauri-apps/api/core";
import { emit, listen } from "@tauri-apps/api/event";
import { resolveResource } from "@tauri-apps/api/path";
import { getCurrentWindow } from "@tauri-apps/api/window";
import { Command } from "@tauri-apps/plugin-shell";

type Call = { plugin: string; call: string; ok: boolean; value?: unknown; error?: string };
declare global {
  interface Window {
    __OWN_DONE__?: boolean;
    __EVAL_FROM_SETUP__?: string;
  }
}

export default function App() {
  const [status, setStatus] = useState("running...");
  useEffect(() => {
    if (window.__OWN_DONE__) return;
    window.__OWN_DONE__ = true;
    (async () => {
      const calls: Call[] = [];
      const record = async (group: string, call: string, fn: () => unknown) => {
        try {
          const val = await Promise.resolve().then(() => fn());
          calls.push({ plugin: group, call, ok: true, value: val === undefined ? null : val });
          return { ok: true as const, value: val };
        } catch (err) {
          const e = err && typeof err === "object" && !(err instanceof Error)
            ? JSON.stringify(err)
            : err instanceof Error ? err.message : String(err);
          calls.push({ plugin: group, call, ok: false, error: e });
          return { ok: false as const, error: e };
        }
      };

      const cfg = (await (await window.fetch("/probe-config.json")).json()) as { port: number };
      const base = `http://127.0.0.1:${cfg.port}`;

      // calling-rust
      await record("calling-rust", "basic_cmd", () => invoke("basic_cmd"));
      await record("calling-rust", "mod_cmd", () => invoke("mod_cmd"));
      await record("calling-rust", "camel_arg", () => invoke("camel_arg", { invokeMessage: "Hello!" }));
      await record("calling-rust", "snake_arg", () => invoke("snake_arg", { invoke_message: "Hello!" }));
      await record("calling-rust", "return_string", () => invoke("return_string"));
      await record("calling-rust", "return_bytes", async () => {
        const buf = await invoke<ArrayBuffer>("return_bytes");
        return Array.from(new Uint8Array(buf));
      });
      await record("calling-rust", "login_ok", () => invoke("login", { user: "tauri", password: "tauri" }));
      await record("calling-rust", "login_err", () => invoke("login", { user: "tauri", password: "bad" }));
      await record("calling-rust", "result_unit_err", () => invoke("result_unit_err"));
      await record("calling-rust", "thiserror_str", () => invoke("thiserror_str"));
      await record("calling-rust", "thiserror_tagged_io", () => invoke("thiserror_tagged", { kind: "io" }));
      await record("calling-rust", "thiserror_tagged_utf8", () => invoke("thiserror_tagged", { kind: "utf8" }));
      await record("calling-rust", "async_owned", () => invoke("async_owned", { value: "Hello, Async!" }));
      await record("calling-rust", "async_borrowed", () => invoke("async_borrowed", { value: "Hi" }));
      await record("calling-rust", "channel_bytes", async () => {
        const chunks: number[][] = [];
        const reader = new Channel<number[]>();
        reader.onmessage = (m) => chunks.push(Array.from(m));
        await invoke("channel_bytes", { reader });
        return chunks;
      });
      await record("calling-rust", "cmd_with_window", () => invoke("cmd_with_window"));
      await record("calling-rust", "cmd_with_app_handle", () => invoke("cmd_with_app_handle"));
      await record("calling-rust", "cmd_with_state", () => invoke("cmd_with_state"));
      await record("calling-rust", "raw_request_ok", async () => {
        const data = new Uint8Array([1, 2, 3]);
        const res = await invoke<number[]>("raw_request", data, { headers: { Authorization: "apikey" } });
        return Array.from(res);
      });
      await record("calling-rust", "raw_request_no_header", () =>
        invoke("raw_request", new Uint8Array([1, 2, 3]))
      );
      await record("calling-rust", "raw_request_non_raw", () =>
        invoke("raw_request", { not: "raw" }, { headers: { Authorization: "apikey" } })
      );
      await record("calling-rust", "multi_handler", async () => [await invoke("cmd_a"), await invoke("cmd_b")]);
      await record("calling-rust", "combined_custom_resp", () => invoke("combined_custom_resp", { number: 42 }));

      // calling-frontend
      await record("calling-frontend", "emit_download", async () => {
        const seen: Record<string, unknown[]> = { started: [], progress: [], finished: [] };
        const u1 = await listen("download-started", (e) => seen.started.push(e.payload));
        const u2 = await listen("download-progress", (e) => seen.progress.push(e.payload));
        const u3 = await listen("download-finished", (e) => seen.finished.push(e.payload));
        await invoke("emit_download", { url: "https://example.invalid/a" });
        await new Promise((r) => setTimeout(r, 150));
        u1(); u2(); u3();
        return seen;
      });
      await record("calling-frontend", "emit_to_window", async () => {
        const got = await new Promise<unknown>((resolve) => {
          let done = false;
          const t = setTimeout(() => { if (!done) { done = true; resolve("timeout"); } }, 1500);
          listen("login-result", (e) => {
            if (!done) { done = true; clearTimeout(t); resolve(e.payload); }
          }).then(() => invoke("emit_to_window", { user: "tauri-apps", password: "tauri" }));
        });
        return got;
      });
      await record("calling-frontend", "emit_filter_window", async () => {
        const got = await new Promise<unknown>((resolve) => {
          let done = false;
          const t = setTimeout(() => { if (!done) { done = true; resolve("timeout"); } }, 1500);
          listen("open-file", (e) => {
            if (!done) { done = true; clearTimeout(t); resolve(e.payload); }
          }).then(() => invoke("emit_filter_window", { path: "/tmp/demo.txt" }));
        });
        return got;
      });
      await record("calling-frontend", "channel_tagged_enum", async () => {
        const events: unknown[] = [];
        const onEvent = new Channel<unknown>();
        onEvent.onmessage = (m) => events.push(m);
        await invoke("channel_tagged_enum", { url: "https://example.invalid/b", onEvent });
        return events;
      });
      await record("calling-frontend", "eval_in_setup", async () => {
        for (let i = 0; i < 20 && !window.__EVAL_FROM_SETUP__; i++) {
          await new Promise((r) => setTimeout(r, 100));
        }
        return window.__EVAL_FROM_SETUP__ ?? null;
      });

      // state-management
      await record("state", "manage_appdata", () => invoke("read_app_data"));
      await record("state", "mutex_state_cmd", async () => [await invoke("increase_counter"), await invoke("increase_counter")]);
      await record("state", "async_mutex_cmd", async () => [await invoke("increase_async_counter"), await invoke("increase_async_counter")]);

      // Rust listen/unlisten/once
      await emit("rust-ping", "first");
      await emit("rust-ping", "stop");
      await emit("rust-ping", "after-stop");
      await emit("rust-once", "only-one");
      await emit("rust-once", "second-ignored");
      await new Promise((r) => setTimeout(r, 250));

      // on_window_event + prevent_close
      await record("window-event", "prevent_close", async () => {
        let prevented = false;
        const u = await listen("close-prevented", (e) => { if (e.payload === "stay-open") prevented = true; });
        await getCurrentWindow().close();
        await new Promise((r) => setTimeout(r, 300));
        u();
        return { prevented, stillAlive: true };
      });

      await record("setup-lifecycle", "diagnostics", () => invoke("get_diagnostics"));

      // resources
      await record("resources", "read_resource_hello", () => invoke("read_resource_hello"));
      await record("resources", "js_resolveResource", async () => {
        const p = await resolveResource("lang/de.json");
        return p.endsWith("lang/de.json") || p.endsWith("lang\\de.json");
      });

      // sidecar
      await record("sidecar", "rust_sidecar_output", () => invoke("call_my_sidecar"));
      await record("sidecar", "js_command_sidecar", async () => {
        const out = await Command.sidecar("binaries/my-sidecar").execute();
        return { code: out.code, stdout: out.stdout.trim() };
      });

      setStatus(`done (${calls.filter((c) => c.ok).length}/${calls.length} ok)`);
      await window.fetch(`${base}/__report`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ calls, paths: {} }),
      });
    })().catch((e) => setStatus("fatal: " + String(e)));
  }, []);
  return <main style={{ padding: 24 }}>{status}</main>;
}
TSXEOF

# Run gouri migrate . and capture exact output!
(cd "$APP" && "$GOURI_BIN" migrate .) > "$OUT_DIR/migrate-output.txt" 2>&1 || true
if [ "$MIGRATE_ONLY" = "1" ]; then
  echo "=== MIGRATE OUTPUT ==="
  cat "$OUT_DIR/migrate-output.txt"
  echo "=== GENERATED FILES ==="
  find "$APP/gouri-backend" -maxdepth 3 -type f | sort
  mkdir -p "$OUT_DIR/generated"
  cp -R "$APP/gouri-backend" "$OUT_DIR/generated/"
  exit 0
fi

# Expected call list derived from App.tsx
"$PY_BIN" - "$APP/src/App.tsx" "$WORK/expected.json" <<'PYEOF'
import json, re, sys
src = open(sys.argv[1], encoding="utf-8").read()
calls = [f"{a}.{b}" for a, b in re.findall(r'record\("([^"]+)",\s*"([^"]+)"', src)]
json.dump(calls, open(sys.argv[2], "w", encoding="utf-8"), indent=2)
print(f"expected calls: {len(calls)}")
PYEOF

(cd "$APP" && npm run build)

CACHED_TAURI="${OWN_COMMANDS_TAURI_BIN:-}"
if [ -n "$CACHED_TAURI" ] && [ -f "$CACHED_TAURI" ]; then
  TAURI_BIN="$CACHED_TAURI"
else
  (cd "$APP/src-tauri" && cargo build --release 2>&1 | tail -n 30)
  SEARCH_T="${CARGO_TARGET_DIR:-$APP/src-tauri/target}"
  TAURI_BIN="$(find "$SEARCH_T/release" -maxdepth 1 -type f -name 'own-commands-demo' | head -n 1)"
  [ -n "$TAURI_BIN" ] || { echo "ERROR: Tauri binary not found" >&2; exit 1; }
  if [ -n "$CACHED_TAURI" ]; then
    mkdir -p "$(dirname "$CACHED_TAURI")"
    cp "$TAURI_BIN" "$CACHED_TAURI"
    TAURI_BIN="$CACHED_TAURI"
  fi
fi
cp "$APP/src-tauri/binaries/my-sidecar-${TARGET_TRIPLE}" "$(dirname "$TAURI_BIN")/my-sidecar"
chmod +x "$(dirname "$TAURI_BIN")/my-sidecar"

echo "==> Running real Tauri ($TAURI_BIN)..."
"$PY_BIN" "$HARNESS" run --app tauri --binary "$TAURI_BIN" --port "$PORT" --out-dir "$OUT_DIR" || true

if [ -d "$GO_OVERLAY" ]; then
  echo "==> Applying hand-finished Go overlay from $GO_OVERLAY..."
  cp "$GO_OVERLAY"/*.go "$APP/gouri-backend/"
fi

# Print smoke-test and build logs on failure
run_logged() {
  local log_file="$1" label="$2"
  shift 2
  if ! "$@" > "$log_file" 2>&1; then
    echo "ERROR: $label failed; output:" >&2
    cat "$log_file" >&2
    return 1
  fi
}

echo "==> Building and running Gouri..."
(cd "$APP" && run_logged "$OUT_DIR/gouri-smoke.txt" "gouri dev --smoke-test" dbus-run-session -- xvfb-run -a -s '-screen 0 1280x800x24' "$GOURI_BIN" dev --dir ./gouri-backend --smoke-test) || true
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
"$PY_BIN" "$HARNESS" run --app gouri --binary "$GOURI_BUILT" --port "$PORT" --out-dir "$OUT_DIR" || true

# Print full side-by-side table (do not fail CI for expected diffs — we are measuring!)
"$PY_BIN" - "$OUT_DIR" <<'PYEOF'
import json, pathlib, sys
d = pathlib.Path(sys.argv[1])
t = json.loads((d / "tauri-results.json").read_text(encoding="utf-8"))
g = json.loads((d / "gouri-results.json").read_text(encoding="utf-8"))
tm = {f"{c['plugin']}.{c['call']}": c for c in (t.get("calls") or [])}
gm = {f"{c['plugin']}.{c['call']}": c for c in (g.get("calls") or [])}
keys = list(dict.fromkeys(list(tm) + list(gm)))
def fmt(c):
    if c is None: return "MISSING"
    if c.get("ok"): return "OK `" + json.dumps(c.get("value"), ensure_ascii=False) + "`"
    return "ERR `" + str(c.get("error", "")).replace("\n", " ").replace("|", "/") + "`"
lines = [
    f"## Own Commands Comparison (linux/amd64)",
    f"- Tauri error: {t.get('error')}",
    f"- Gouri error: {g.get('error')}",
    "",
    "| Group | Pattern | Tauri | Gouri | Match |",
    "| --- | --- | --- | --- | --- |",
]
for k in keys:
    grp, call = k.split(".", 1)
    tc, gc = tm.get(k), gm.get(k)
    match = (tc is not None and gc is not None and tc.get("ok") == gc.get("ok") and (tc.get("value") == gc.get("value") if tc.get("ok") else tc.get("error") == gc.get("error")))
    lines.append(f"| `{grp}` | `{call}` | {fmt(tc)} | {fmt(gc)} | {'MATCH' if match else 'DIFF'} |")
md = "\n".join(lines) + "\n"
(d / "comparison.md").write_text(md, encoding="utf-8")
print(md)
PYEOF
