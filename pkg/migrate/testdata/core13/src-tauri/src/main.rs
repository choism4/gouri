#[tauri::command]
fn exe_dir() -> String {
    std::env::current_exe().unwrap().parent().unwrap().to_str().unwrap().to_owned()
}

#[tauri::command]
fn finish(text: String) {
    println!("__WIRE__{}", text);
    std::process::exit(0);
}

fn main() {
    tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![exe_dir, finish])
        .run(tauri::generate_context!())
        .expect("error running application");
}
