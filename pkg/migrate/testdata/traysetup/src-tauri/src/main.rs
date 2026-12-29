use tauri::{
    menu::{Menu, MenuItem},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    Emitter, Manager,
};

#[tauri::command]
fn finish(text: String) {
    println!("__WIRE__{}", text);
    std::process::exit(0);
}

fn main() {
    tauri::Builder::default()
        .on_tray_icon_event(|app, event| {
            let _ = app.emit("tray", &event);
        })
        .setup(|app| {
            let inspect = MenuItem::with_id(app, "inspect", "Details", true, None::<&str>)?;
            let menu = Menu::with_items(app, &[&inspect])?;
            let _tray = TrayIconBuilder::with_id("status")
                .icon(app.default_window_icon().unwrap().clone())
                .tooltip("Current status")
                .show_menu_on_left_click(false)
                .menu(&menu)
                .on_menu_event(|handle, event| {
                    let _ = handle.emit("picked", event.id().as_ref());
                })
                .on_tray_icon_event(|tray, event| {
                    if let TrayIconEvent::Click {
                        button: MouseButton::Left,
                        button_state: MouseButtonState::Up,
                        ..
                    } = event
                    {
                        let handle = tray.app_handle();
                        if let Some(window) = handle.get_webview_window("main") {
                            let _ = window.show();
                            let _ = window.unminimize();
                            let _ = window.set_focus();
                        }
                    }
                })
                .build(app)?;
            TrayIconBuilder::with_id("other").build(app.handle())?;
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![finish])
        .run(tauri::generate_context!())
        .expect("run app");
}
