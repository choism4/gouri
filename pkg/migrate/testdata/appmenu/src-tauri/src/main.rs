use tauri::{
    menu::{CheckMenuItem, Menu, MenuItem, Submenu, SubmenuBuilder},
    Emitter,
};

#[tauri::command]
fn finish(text: String) {
    println!("__WIRE__{}", text);
    std::process::exit(0);
}

fn main() {
    tauri::Builder::default()
        .menu(|app| {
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
            let file = SubmenuBuilder::with_id(app, "file", "&File")
                .item(&save)
                .separator()
                .item(&view)
                .build()?;
            let edit = SubmenuBuilder::with_id(app, "edit", "Edit")
                .enabled(false)
                .copy_with_text("Copy")
                .paste_with_text("Paste")
                .build()?;
            Menu::with_id_and_items(app, "bar", &[&file, &edit])
        })
        .on_menu_event(|app, event| {
            let _ = app.emit("picked", event.id().as_ref());
        })
        .invoke_handler(tauri::generate_handler![finish])
        .run(tauri::generate_context!())
        .expect("run app");
}
