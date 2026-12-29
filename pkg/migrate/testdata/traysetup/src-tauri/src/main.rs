use tauri::{
    menu::{Menu, MenuItem},
    tray::TrayIconBuilder,
    Emitter,
};

#[tauri::command]
fn finish(text: String) {
    println!("__WIRE__{}", text);
    std::process::exit(0);
}

fn main() {
    tauri::Builder::default()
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
                .build(app)?;
            TrayIconBuilder::with_id("other").build(app.handle())?;
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![finish])
        .run(tauri::generate_context!())
        .expect("run app");
}
