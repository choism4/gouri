// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

use std::sync::Mutex;
use tauri::{test::*, Manager, RunEvent};
static TRACE: Mutex<Vec<String>> = Mutex::new(Vec::new());
fn log(s: impl Into<String>) {
    TRACE.lock().unwrap().push(s.into());
}
fn event(e: &RunEvent) -> Option<&'static str> {
    match e {
        RunEvent::Ready => Some("ready"),
        RunEvent::WindowEvent {
            event: tauri::WindowEvent::CloseRequested { .. },
            ..
        } => Some("close"),
        RunEvent::ExitRequested { .. } => Some("request"),
        RunEvent::Exit => Some("exit"),
        _ => None,
    }
}
fn plugin(name: &'static str) -> tauri::plugin::TauriPlugin<MockRuntime> {
    tauri::plugin::Builder::new(name)
        .setup(move |_, _| {
            log(format!("{name}:init"));
            if name == "bad" {
                return Err("bad".into());
            }
            Ok(())
        })
        .on_window_ready(move |w| log(format!("{name}:window:{}", w.label())))
        .on_webview_ready(move |w| log(format!("{name}:view:{}", w.label())))
        .on_event(move |_, e| {
            if let Some(k) = event(e) {
                log(format!("{name}:{k}"))
            }
        })
        .on_drop(move |_| log(format!("{name}:drop")))
        .build()
}
fn main() {
    let mut rows = Vec::new();
    for case in ["close", "replace", "dynamic", "failure", "veto"] {
        let mut ctx = mock_context(noop_assets());
        ctx.config_mut().app.windows.push(Default::default());
        if case == "replace" || case == "dynamic" {
            let raw = if case == "replace" {
                "https://example.org/a/../b?x=1#"
            } else {
                "https://example.org:443/c%20d"
            };
            ctx.config_mut().app.windows[0].url = tauri::WebviewUrl::External(raw.parse().unwrap());
        }
        let b = mock_builder();
        #[cfg(target_os = "macos")]
        let b = b.enable_macos_default_menu(false);
        let mut b = b.plugin(plugin("a")).plugin(plugin("b"));
        if case == "replace" {
            b = b.plugin(plugin("a"));
        }
        if case == "failure" {
            b = b.plugin(plugin("bad"));
        }
        let app = b
            .setup(move |app| {
                if case == "replace" || case == "dynamic" {
                    log(format!(
                        "url:{}",
                        app.get_webview_window("main").unwrap().url()?
                    ));
                }
                log(format!("setup:{}", app.webview_windows().len()));
                Ok(())
            })
            .build(ctx);
        if let Ok(app) = app {
            if case == "dynamic" {
                app.handle().plugin(plugin("a")).unwrap();
                app.handle().remove_plugin("b");
            }
            let mut veto = case == "veto";
            let code = app.run_return(move |h, e| {
                if let Some(k) = event(&e) {
                    log(k)
                }
                match e {
                    RunEvent::Ready => h.get_webview_window("main").unwrap().close().unwrap(),
                    RunEvent::WindowEvent {
                        event: tauri::WindowEvent::CloseRequested { api, .. },
                        ..
                    } if veto => {
                        veto = false;
                        api.prevent_close();
                        h.get_webview_window("main").unwrap().close().unwrap();
                    }
                    _ => (),
                }
            });
            log(format!("code:{code}"));
        } else {
            log("failed");
        }
        rows.push(
            serde_json::json!({"case":case,"trace":std::mem::take(&mut *TRACE.lock().unwrap())}),
        );
    }
    println!("{}", serde_json::to_string_pretty(&rows).unwrap());
}
