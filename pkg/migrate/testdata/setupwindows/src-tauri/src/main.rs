use tauri::{
    webview::ScrollBarStyle, window::Color, Manager, Theme, WebviewUrl, WebviewWindowBuilder,
};

#[tauri::command]
fn finish(text: String) {
    println!("__WIRE__{}", text);
    std::process::exit(0);
}

fn main() {
    tauri::Builder::default()
        .setup(|app| {
            WebviewWindowBuilder::new(app, "preview", WebviewUrl::default())
                .title("Preview")
                .visible(false)
                .disable_javascript()
                .build()?;

            WebviewWindowBuilder::from_config(app.handle(), &app.config().app.windows[1])?
                .title("Editor")
                .theme(Some(Theme::Dark))
                .background_color(Color(0x12, 34, 56, 255))
                .focused(false)
                .focused(true)
                .auto_resize()
                .devtools(false)
                .scroll_bar_style(ScrollBarStyle::Default)
                .initialization_script_for_all_frames(
                    r#"window.log = [window === window.top ? "main" : "frame"];"#,
                )
                .initialization_script(
                    "window.log.push(typeof window.__TAURI__, document.readyState)",
                )
                .initialization_script_for_all_frames("window.log.push('ready, (2)')")
                .build()?;
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![finish])
        .run(tauri::generate_context!())
        .expect("run window example");
}
