use tauri::{Emitter, Listener, Manager};

#[tauri::command]
fn finish(text: String) {
    println!("__WIRE__{}", text);
    std::process::exit(0);
}

fn main() {
    tauri::Builder::default()
        .setup(|app| {
            let main = app.get_webview_window("main").unwrap();
            let echo = app.handle().clone();
            app.listen("to-app", move |event| {
                let _ = echo.emit("reply", event.payload());
            });

            let window = main.clone();
            main.listen("to-view", move |event| {
                let _ = window.emit_str_to("main", "reply", event.payload().to_owned());
            });

            let global = app.handle().clone();
            app.listen_any("global", move |event| {
                let _ = global.emit_to("main", "reply", event.payload());
            });

            let first = app.handle().clone();
            main.once("first", move |event| {
                let _ = first.emit_str("reply", event.payload().to_string());
            });

            let any = app.handle().clone();
            app.once_any("any", move |event| {
                let _ = any.emit("reply", event.payload());
            });

            let stop = app.handle().clone();
            app.handle().listen("stop", move |event| {
                let _ = stop.emit("reply", event.payload());
                stop.unlisten(event.id());
            });

            let cancel = app.handle().clone();
            let id = app.listen("removed", move |_| {
                let _ = cancel.emit("reply", "unexpected");
            });
            main.unlisten(id);

            let marker = app.handle().clone();
            app.listen("flush", move |event| {
                let _ = marker.emit_str("flushed", event.payload().to_owned());
            });
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![finish])
        .run(tauri::generate_context!())
        .unwrap();
}
