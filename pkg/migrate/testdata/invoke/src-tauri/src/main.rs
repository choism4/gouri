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
#[derive(serde::Serialize, serde::Deserialize)]
struct Packet {
    id: u16,
    body: Vec<u8>,
    tail: Option<Vec<u8>>,
    offsets: Vec<i16>,
    parts: Vec<Vec<u8>>,
}
#[tauri::command]
fn echo_packet(packet: Packet) -> Packet {
    packet
}
#[tauri::command]
fn optional_bytes(data: Option<Vec<u8>>) -> Option<Vec<u8>> {
    data
}
#[tauri::command]
fn echo_parts(parts: Vec<Vec<u8>>) -> Vec<Vec<u8>> {
    parts
}
#[tauri::command]
fn echo_counts(counts: Vec<Option<u32>>) -> Vec<Option<u32>> {
    counts
}
#[tauri::command]
fn echo_sizes(
    sizes: std::collections::BTreeMap<String, u16>,
) -> std::collections::BTreeMap<String, u16> {
    sizes
}
#[tauri::command]
fn inspect_request(request: tauri::ipc::Request<'_>) -> serde_json::Value {
    let header = request
        .headers()
        .get("X-Example")
        .and_then(|v| v.to_str().ok());
    match request.body() {
        tauri::ipc::InvokeBody::Json(value) => {
            serde_json::json!({"kind":"json","value":value,"header":header})
        }
        tauri::ipc::InvokeBody::Raw(value) => {
            serde_json::json!({"kind":"raw","value":value,"header":header})
        }
    }
}
#[tauri::command]
fn raw_reply(request: tauri::ipc::Request<'_>) -> tauri::ipc::Response {
    match request.body() {
        tauri::ipc::InvokeBody::Raw(bytes) => tauri::ipc::Response::new(bytes.to_owned()),
        tauri::ipc::InvokeBody::Json(_) => tauri::ipc::Response::new(vec![1u8, 0, 255]),
    }
}
#[tauri::command]
fn inspect_mixed(name: String, request: tauri::ipc::Request<'_>) -> String {
    let v = request
        .headers()
        .get("x-example")
        .and_then(|v| v.to_str().ok())
        .unwrap_or("");
    format!("{name}:{v}")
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
            echo_packet,
            optional_bytes,
            echo_parts,
            echo_counts,
            echo_sizes,
            inspect_request,
            raw_reply,
            inspect_mixed,
            ping,
            optional,
            finish
        ])
        .run(tauri::generate_context!())
        .expect("test window");
}
