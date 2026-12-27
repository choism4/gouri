#[derive(serde::Serialize, serde::Deserialize)]
struct Record {
    name: String,
    score: Option<i32>,
}
#[tauri::command(rename = "open-item", rename_all = "snake_case")]
fn open_record(item_id: u32, note: Option<String>) -> String {
    format!("{item_id}-{}", note.unwrap_or_default())
}
#[tauri::command]
fn save_item(first_name: String, enabled: bool, count: i32) -> String {
    format!("{first_name}-{enabled}-{count}")
}
#[tauri::command]
fn echo_record(record: Record) -> Record {
    record
}
#[tauri::command]
fn list_bytes(data: Vec<u8>) -> Vec<u8> {
    data
}
#[tauri::command]
fn ping() -> String {
    "ready".to_string()
}
#[tauri::command]
fn optional(flag: Option<bool>) -> Option<bool> {
    flag
}
#[tauri::command]
fn finish(text: String) {
    println!("__WIRE__{}", text);
    std::process::exit(0);
}
fn main() {
    tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![
            open_record,
            save_item,
            echo_record,
            list_bytes,
            ping,
            optional,
            finish
        ])
        .run(tauri::generate_context!())
        .expect("test window");
}
