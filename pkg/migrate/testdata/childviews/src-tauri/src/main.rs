use tauri::WebviewWindow as Whole;
type Host = Whole;

#[tauri::command]
fn calling_view(window: tauri::Window, webview: tauri::Webview) -> String {
    webview
        .eval("window.__commandHits = (window.__commandHits || 0) + 1")
        .unwrap();
    format!("{}/{}", window.label(), webview.label())
}

#[tauri::command]
fn need_whole(frame: tauri::WebviewWindow) -> String {
    frame.label().to_owned()
}

#[tauri::command]
fn need_before(frame: Host, number: u8) -> String {
    format!("{}:{}", frame.label(), number)
}

#[tauri::command]
fn need_after(number: u8, frame: Whole) -> String {
    format!("{}:{}", frame.label(), number)
}

#[tauri::command]
fn exe_dir() -> String {
    std::env::current_exe()
        .unwrap()
        .parent()
        .unwrap()
        .to_str()
        .unwrap()
        .to_owned()
}

#[tauri::command]
fn finish(text: String) {
    println!("__WIRE__{}", text);
    std::process::exit(0);
}

fn main() {
    tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![
            exe_dir,
            calling_view,
            need_whole,
            need_before,
            need_after,
            finish
        ])
        .run(tauri::generate_context!())
        .expect("error running application");
}
