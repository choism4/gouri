//! Registers public plugins on the default runtime (`tauri::Wry`). It is only
//! compiled: it shows the plugins accept the replaced runtime, not that they work.

pub fn builder() -> tauri::Builder<tauri::Wry> {
    tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|_app, _args, _cwd| {}))
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_process::init())
        .plugin(tauri_plugin_shell::init())
        .plugin(tauri_plugin_updater::Builder::new().build())
        .plugin(tauri_plugin_window_state::Builder::new().build())
}

/// Compiles only while the runtime enables the binding features tao enables.
#[cfg(target_os = "macos")]
pub fn inherited_features() {
    use objc2_app_kit::NSEvent;
    let _ = NSEvent::mouseEventWithType_location_modifierFlags_timestamp_windowNumber_context_eventNumber_clickCount_pressure;
}

/// Compiles only while the runtime enables the binding features tao enables.
#[cfg(windows)]
pub fn inherited_features() {
    let _ = windows::Win32::UI::HiDpi::GetDpiForWindow;
}
