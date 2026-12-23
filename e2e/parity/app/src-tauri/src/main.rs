// The Tauri half of the parity sample app: the frontend in ../dist, two trace
// commands, and a stdin pipe that forwards driver commands to the page. It
// carries no window logic of its own, so everything the runner measures is
// Tauri's behaviour. ../main.go is the Gouri half and must stay equivalent.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::io::{BufRead, Write};

use serde_json::{json, Value};
use tauri::{Emitter, RunEvent, WindowEvent};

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
fn trace_obs(window: tauri::WebviewWindow, doc: String, seq: u64, event: String, data: Value) {
    write_line(json!({
        "kind": "page", "label": window.label(), "doc": doc, "seq": seq, "event": event, "data": data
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
    let mut builder = tauri::Builder::default();
    if std::env::var_os("PARITY_MENU").is_some() {
        // The pages of the app a second time, but the first one takes a while.
        builder =
            builder.register_asynchronous_uri_scheme_protocol("slow", |ctx, request, responder| {
                let assets = ctx.app_handle().asset_resolver();
                let path = request.uri().path().to_string();
                std::thread::spawn(move || {
                    if path == "/index.html" {
                        host("slow-request", Value::Null);
                        std::thread::sleep(std::time::Duration::from_secs(4));
                        host("slow-answer", Value::Null);
                    }
                    let (status, mime, body) = match assets.get(path) {
                        Some(asset) => (200, asset.mime_type, asset.bytes),
                        None => (404, "text/plain".to_string(), Vec::new()),
                    };
                    let response = tauri::http::Response::builder()
                        .status(status)
                        .header("Content-Type", mime);
                    responder.respond(response.body(body).expect("a valid response"));
                });
            });
    }
    let app = builder
        .invoke_handler(tauri::generate_handler![trace_obs, trace_reply])
        .setup(|app| {
            if std::env::var_os("PARITY_MENU").is_some() {
                use tauri::menu::{Menu, MenuItem, Submenu};
                let item = MenuItem::with_id(app, "key", "Key", true, Some("CmdOrCtrl+Shift+K"))?;
                let keys = Submenu::with_items(app, "Keys", true, &[&item])?;
                app.set_menu(Menu::with_items(app, &[&keys])?)?;
                app.on_menu_event(|_, e| host("menu", json!({ "id": e.id().0 })));
            }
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
    host("started", json!({ "pid": std::process::id() }));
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
