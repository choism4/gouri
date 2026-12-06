use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ProjectSummary {
    pub name: String,
    pub file_count: u32,
    pub tags: Vec<String>,
}

#[tauri::command]
fn greet(name: String) -> String {
    format!("Hello, {}! You've been greeted from Rust.", name)
}

#[tauri::command]
async fn summarize_project(
    path: String,
    include_hidden: Option<bool>,
) -> Result<ProjectSummary, String> {
    if path.trim().is_empty() {
        return Err("path cannot be empty".to_string());
    }
    let _hidden = include_hidden.unwrap_or(false);
    Ok(ProjectSummary {
        name: path,
        file_count: 12,
        tags: vec!["tauri".to_string(), "legacy".to_string()],
    })
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![greet, summarize_project])
        .run(tauri::generate_context!())
        .expect("error while running tauri application");
}
