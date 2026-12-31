#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

#[tauri::command]
fn ping(msg: String) -> String {
    if std::env::var_os("BENCH_PRINT_READY").is_some() {
        eprintln!("bench.ready");
    }
    format!("pong: {msg}")
}

#[tauri::command]
fn bench_marker() -> i32 {
    0
}

fn main() {
    tauri::Builder::default()
        .plugin(tauri_plugin_fs::init())
        .invoke_handler(tauri::generate_handler![ping, bench_marker])
        .run(tauri::generate_context!())
        .expect("error while running tauri application");
}
