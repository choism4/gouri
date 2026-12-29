use tauri::{
    menu::{CheckMenuItem, Menu, MenuItem, PredefinedMenuItem, Submenu, SubmenuBuilder},
    Emitter,
};

#[tauri::command]
fn finish(text: String) {
    println!("__WIRE__{}", text);
    std::process::exit(0);
}

fn main() {
    tauri::Builder::default()
        .menu(|app| Menu::with_id(app, "initial"))
        .setup(|app| {
            let bar = Menu::with_id(app, "bar")?;
            let file = Submenu::with_id(app, "file", "&File", true)?;
            let save = MenuItem::with_id(app, "save", "Save", false, Some("CmdOrCtrl+S"))?;
            let guides = CheckMenuItem::with_id(
                app,
                "guides",
                "눈금자",
                true,
                false,
                Some("CmdOrCtrl+Shift+K"),
            )?;
            let view = Submenu::with_id_and_items(app, "view", "View", true, &[&guides])?;
            file.append_items(&[&save, &PredefinedMenuItem::separator(app)?, &view])?;
            let edit = SubmenuBuilder::with_id(app, "edit", "Edit")
                .enabled(false)
                .copy_with_text("Copy")
                .paste_with_text("Paste")
                .build()?;
            bar.append(&file)?;
            bar.append(&edit)?;
            app.set_menu(bar)?;
            app.on_menu_event(|app, event| {
                let _ = app.emit("picked", event.id().as_ref());
            });
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![finish])
        .run(tauri::generate_context!())
        .expect("run app");
}
