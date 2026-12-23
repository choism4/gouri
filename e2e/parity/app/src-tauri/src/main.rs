// The Tauri half of the parity sample app: the frontend in ../dist, two trace
// commands, and a stdin pipe that forwards driver commands to the page. It
// carries no window logic of its own, so everything the runner measures is
// Tauri's behaviour. ../main.go is the Gouri half and must stay equivalent.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::io::{BufRead, Write};

use serde_json::{json, Value};
use tauri::{Emitter, Manager, RunEvent, WindowEvent};

fn write_line(value: Value) {
    let mut line = value.to_string();
    line.push('\n');
    let mut out = std::io::stdout().lock();
    let _ = out.write_all(line.as_bytes());
    let _ = out.flush();
}

fn host(event: &str, data: Value) {
    write_line(json!({ "kind": "host", "event": event, "data": data }));
}

#[tauri::command]
fn trace_obs(window: tauri::WebviewWindow, seq: u64, event: String, data: Value) {
    write_line(json!({
        "kind": "page", "label": window.label(), "seq": seq, "event": event, "data": data
    }));
}

#[tauri::command]
fn trace_reply(id: u64, ok: bool, data: Value) {
    write_line(json!({ "kind": "reply", "id": id, "ok": ok, "data": data }));
}

#[derive(serde::Deserialize)]
struct Command {
    label: String,
}

fn main() {
    let mut context = tauri::generate_context!();
    // The driver may replace app.windows, so one binary serves every scenario.
    if let Ok(windows) = std::env::var("PARITY_WINDOWS") {
        context.config_mut().app.windows =
            serde_json::from_str(&windows).expect("PARITY_WINDOWS is not a window config list");
    }
    let app = tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![trace_obs, trace_reply])
        .setup(|app| {
            let handle = app.handle().clone();
            std::thread::spawn(move || {
                for line in std::io::stdin().lock().lines() {
                    let Ok(line) = line else { break };
                    let Ok(value) = serde_json::from_str::<Value>(&line) else {
                        continue;
                    };
                    let Ok(command) = serde_json::from_value::<Command>(value.clone()) else {
                        continue;
                    };
                    let _ = handle.emit_to(
                        tauri::EventTarget::webview_window(command.label),
                        "parity:cmd",
                        value,
                    );
                }
            });
            Ok(())
        })
        .build(context)
        .expect("build the parity app");
    host("started", json!({ "pid": std::process::id(), "windows": app.webview_windows().len() }));
    app.run(|_, event| match event {
        RunEvent::WindowEvent { label, event, .. } => match event {
            WindowEvent::CloseRequested { .. } => host("close-requested", json!({ "label": label })),
            WindowEvent::Destroyed => host("destroyed", json!({ "label": label })),
            _ => {}
        },
        RunEvent::ExitRequested { code, .. } => host("exit-requested", json!({ "code": code })),
        RunEvent::Exit => host("exit", json!({})),
        _ => {}
    });
}
