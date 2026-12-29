use tauri::{
    webview::ScrollBarStyle, window::Color, Emitter, Manager, Theme, WebviewUrl, WebviewWindowBuilder,
};

const BOOT: &str = include_str!("frame.js");

#[tauri::command]
fn finish(text: String) {
    println!("__WIRE__{}", text);
    std::process::exit(0);
}

fn main() {
    tauri::Builder::default()
        .on_window_event(|window, event| {
            if window.label() == "preview" {
                match event {
                    tauri::WindowEvent::CloseRequested { api, .. } => {
                        api.prevent_close();
                        let _ = window.emit_to("editor", "preview-close", window.label());
                    }
                    tauri::WindowEvent::Resized(size) => {
                        let _ = window.emit("preview-size", size);
                    }
                    _ => {}
                }
            }
        })
        .setup(|app| {
            let splash = WebviewWindowBuilder::new(app, "splash", WebviewUrl::default())
                .disable_javascript()
                .build()?;

            WebviewWindowBuilder::new(app, "preview", WebviewUrl::default())
                .title("Preview")
                .disable_javascript()
                .build()?;

            let preview = app.get_webview_window("preview").unwrap();
            let copy = preview.clone();
            preview.on_window_event(move |event| {
                if let tauri::WindowEvent::CloseRequested { .. } = event {
                    let _ = copy.hide();
                }
            });
            preview.close()?;

            let editor =
                WebviewWindowBuilder::from_config(app.handle(), &app.config().app.windows[1])?
                    .title("Opening");
            #[cfg(target_os = "linux")]
            let editor = editor.theme(Some(Theme::Dark));
            let editor = editor
                .background_color(Color(0x12, 34, 56, 255))
                .focused(false)
                .focused(true)
                .auto_resize()
                .devtools(false)
                .scroll_bar_style(ScrollBarStyle::Default)
                .initialization_script_for_all_frames(BOOT)
                .initialization_script(
                    "window.log.push(typeof window.__TAURI__, document.readyState)",
                )
                .initialization_script_for_all_frames("window.log.push('ready, (2)')")
                .build()?;
            editor.set_title("\u{45}ditor")?;
            splash.close()?;
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![finish])
        .run(tauri::generate_context!())
        .expect("run window example");
}
