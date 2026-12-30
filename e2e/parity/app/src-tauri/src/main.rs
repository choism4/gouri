// The Tauri half of the parity sample app: the frontend in ../dist, two trace
// commands, a native view the page can place, and a stdin pipe that forwards
// driver commands to the page. It carries no window logic of its own, so
// everything the runner measures is Tauri's behaviour. ../main.go is the Gouri
// half and must stay equivalent.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

#[cfg(not(target_os="linux"))]
mod native_view;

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

pub(crate) fn host(event: &str, data: Value) {
    write_line(json!({ "kind": "host", "event": event, "data": data }));
}

#[tauri::command]
fn popup_case() -> usize { std::env::var("POPUP_CASE").unwrap().parse().unwrap() }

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

/// What Rust code of an application does with the plugins. nativePlugins of ../../native_plugins.go does the same.
#[tauri::command]
async fn native_plugins(app: tauri::AppHandle, step: String) -> Result<Value, String> {
    use tauri_plugin_autostart::ManagerExt;
    use tauri_plugin_global_shortcut::{GlobalShortcutExt, ShortcutState};
    use tauri_plugin_positioner::{Position, WindowExt};
    use tauri_plugin_store::StoreExt;

    const KEYS: &str = "CommandOrControl+Alt+Shift+K";
    let store = || {
        app.store_builder("native.json")
            .default("d", 1)
            .disable_auto_save()
            .build()
            .map_err(|e| e.to_string())
    };
    let window = || app.get_webview_window("main").ok_or("no window");
    match step.as_str() {
        "autostart" => {
            let auto = app.autolaunch();
            let enabled = || auto.is_enabled().map_err(|e| e.to_string());
            let mut seen = vec![enabled()?];
            auto.enable().map_err(|e| e.to_string())?;
            seen.push(enabled()?);
            auto.disable().map_err(|e| e.to_string())?;
            seen.push(enabled()?);
            Ok(json!(seen))
        }
        "store" => {
            let store = store()?;
            store.set("k", json!({ "a": [1, null, "한국어"] }));
            let deleted = [store.delete("d"), store.delete("d")];
            store.save().map_err(|e| e.to_string())?;
            Ok(json!({ "k": store.get("k"), "none": store.get("none"), "deleted": deleted, "keys": store.keys() }))
        }
        "store-set" => {
            store()?.set("k", 2.5);
            Ok(Value::Null)
        }
        "store-reload" => {
            let store = store()?;
            store.reload().map_err(|e| e.to_string())?;
            Ok(json!({ "k": store.get("k") }))
        }
        "store-reset" => {
            let store = store()?;
            store.reset();
            Ok(json!({ "keys": store.keys() }))
        }
        "store-close" => {
            store()?.close_resource();
            Ok(json!({ "k": store()?.get("k") }))
        }
        "shortcut" => app
            .global_shortcut()
            .on_shortcut(KEYS, |_, _, event| {
                host("native-shortcut", json!({ "pressed": event.state == ShortcutState::Pressed }));
            })
            .map(|_| Value::Null)
            .map_err(|e| e.to_string()),
        "shortcut-end" => {
            app.global_shortcut().unregister(KEYS).map(|_| Value::Null).map_err(|e| e.to_string())
        }
        "move" => window()?.move_window(Position::BottomLeft).map(|_| Value::Null).map_err(|e| e.to_string()),
        "tray" => {
            let rect = tauri::Rect {
                position: tauri::PhysicalPosition::new(700, 40).into(),
                size: tauri::PhysicalSize::new(24, 22).into(),
            };
            tauri_plugin_positioner::on_tray_event(
                &app,
                &tauri::tray::TrayIconEvent::Enter { id: "x".into(), position: Default::default(), rect },
            );
            window()?.move_window(Position::TrayBottomCenter).map(|_| Value::Null).map_err(|e| e.to_string())
        }
        "tray-constrained" => window()?
            .move_window_constrained(Position::TrayLeft)
            .map(|_| Value::Null)
            .map_err(|e| e.to_string()),
        _ => Err("unknown step".into()),
    }
}

#[derive(serde::Deserialize)]
struct Command {
    label: String,
}

fn tray_click(listener: &str, event: tauri::tray::TrayIconEvent) {
    if let tauri::tray::TrayIconEvent::Click { id, button, button_state, .. } = event {
        host(listener, json!({ "id": id, "button": button, "state": button_state }));
    }
}

fn setup_tray(app: &tauri::App) -> tauri::Result<()> {
    use tauri::menu::{Menu, MenuItem};
    let first = MenuItem::with_id(app, "first", "First item", true, None::<&str>)?;
    let second = MenuItem::with_id(app, "second", "Second item", true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&first, &second])?;
    let icon = tauri::image::Image::from_bytes(include_bytes!("../../dist/tray.png"))?;
    tauri::tray::TrayIconBuilder::with_id("parity-tray")
        .icon(icon)
        .tooltip("Parity tray")
        .menu(&menu)
        .show_menu_on_left_click(true)
        .on_tray_icon_event(|_, event| tray_click("tray-local", event))
        .on_menu_event(|_, event| host("tray-menu", json!({ "id": event.id() })))
        .build(app)?;
    Ok(())
}

fn main() {
    let mut context = tauri::generate_context!();
    // The driver may replace app.windows, so one binary serves every scenario.
    if let Ok(windows) = std::env::var("PARITY_WINDOWS") {
        context.config_mut().app.windows =
            serde_json::from_str(&windows).expect("PARITY_WINDOWS is not a window config list");
    }
    if let Ok(endpoint) = std::env::var("PARITY_UPDATER_ENDPOINT") {
        let mut updater_cfg = context
            .config()
            .plugins
            .0
            .get("updater")
            .cloned()
            .unwrap_or_else(|| json!({}));
        if let Some(obj) = updater_cfg.as_object_mut() {
            obj.insert("endpoints".to_string(), json!([endpoint]));
            obj.insert("dangerousInsecureTransportProtocol".to_string(), json!(true));
            if let Ok(pk) = std::env::var("PARITY_UPDATER_PUBKEY") {
                obj.insert("pubkey".to_string(), json!(pk));
            }
        }
        context
            .config_mut()
            .plugins
            .0
            .insert("updater".to_string(), updater_cfg);
    }
    let mut builder = tauri::Builder::default();
    let with_tray = std::env::var("PARITY_SETUP_TRAY").as_deref() == Ok("1");
    if with_tray {
        builder = builder.on_tray_icon_event(|_, event| tray_click("tray-global", event));
    }
    if std::env::var("PARITY_SINGLE_INSTANCE").as_deref() == Ok("1") {
        builder = builder.plugin(tauri_plugin_single_instance::init(|_app, args, cwd| {
            host("single-instance", json!({ "args": args, "cwd": cwd }));
        }));
        builder = builder.plugin(tauri_plugin_deep_link::init());
    }
    if std::env::var("PARITY_WINDOW_STATE").as_deref() == Ok("1") {
        builder = builder.plugin(tauri_plugin_window_state::Builder::new().build());
    }
    if std::env::var("PARITY_PLUGINS").as_deref() == Ok("1") {
        use tauri_plugin_log::{Target, TargetKind};
        use tauri_plugin_sql::{Migration, MigrationKind};
        builder = builder
            .plugin(tauri_plugin_autostart::init(
                tauri_plugin_autostart::MacosLauncher::LaunchAgent,
                Some(vec!["--quiet", "two words"]),
            ))
            .plugin(tauri_plugin_cli::init())
            .plugin(tauri_plugin_deep_link::init())
            .plugin(tauri_plugin_fs::init())
            .plugin(tauri_plugin_persisted_scope::init())
            .plugin(tauri_plugin_os::init())
            .plugin(tauri_plugin_positioner::init())
            .plugin(tauri_plugin_store::Builder::new().build())
            .plugin(
                tauri_plugin_sql::Builder::default()
                    .add_migrations(
                        "sqlite:parity.db",
                        vec![
                            Migration { version: 1, description: "people", sql: "CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT UNIQUE, size REAL, data)", kind: MigrationKind::Up },
                            Migration { version: 2, description: "the first two", sql: "INSERT INTO people (name) VALUES ('한국어');\nINSERT INTO people (name, size) VALUES ('b', 2)", kind: MigrationKind::Up },
                            Migration { version: 3, description: "back", sql: "DROP TABLE people", kind: MigrationKind::Down },
                        ],
                    )
                    .build(),
            )
            .plugin(tauri_plugin_upload::init())
            .plugin(tauri_plugin_websocket::init())
            .plugin(tauri_plugin_http::init())
            .plugin(tauri_plugin_global_shortcut::Builder::new().build())
            .plugin(
                // The libraries of the two halves write lines of their own.
                tauri_plugin_log::Builder::new()
                    .filter(|m| m.target().starts_with("webview"))
                    .targets([
                        Target::new(TargetKind::LogDir { file_name: None }),
                        Target::new(TargetKind::Webview),
                    ])
                    .build(),
            );
    }
    if let Some(port) = std::env::var("PARITY_LOCALHOST").ok().and_then(|p| p.parse().ok()) {
        builder = builder.plugin(
            tauri_plugin_localhost::Builder::new(port)
                .on_request(|request, response| {
                    response.add_header("X-Parity", request.url());
                    if request.url().contains("keep") {
                        response.add_header("Cache-Control", "max-age=1");
                    }
                })
                .build(),
        );
    }
    let app = builder
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_shell::init())
        .plugin(tauri_plugin_opener::init())
        .plugin(tauri_plugin_process::init())
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_clipboard_manager::init())
        .plugin(tauri_plugin_updater::Builder::new().build())
        .invoke_handler(tauri::generate_handler![popup_case, trace_obs, trace_reply, native_plugins])
        .setup(move |app| {
            let calls = std::cell::Cell::new(0);
            tauri::WebviewWindowBuilder::new(app, "main", tauri::WebviewUrl::App("popup.html".into()))
                .title("opener")
                .on_new_window(move |url,_| {
                    calls.set(calls.get()+1);
                    host("handler",json!({"url":url.as_str(),"call":calls.get()}));
                    if popup_case()==5 {tauri::webview::NewWindowResponse::Deny} else {tauri::webview::NewWindowResponse::Allow}
                }).build()?;
            if with_tray {
                setup_tray(app)?;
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
    if let Ok(marker) = std::env::var("PARITY_RELAUNCH_MARKER") {
        if let Ok(mut f) = std::fs::OpenOptions::new()
            .create(true)
            .append(true)
            .open(marker)
        {
            let _ = writeln!(f, "{}", std::process::id());
        }
    }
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
