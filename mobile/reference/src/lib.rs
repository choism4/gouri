use std::sync::atomic::{AtomicBool, Ordering};
use tauri::{webview::PageLoadEvent, Emitter, Manager, WindowEvent};

static REDIRECTED: AtomicBool = AtomicBool::new(false);

#[cfg(target_os = "android")]
fn record_tag(tag: &std::ffi::CStr, value: &str) {
    use std::ffi::{c_char, CString};
    #[link(name = "log")]
    extern "C" {
        fn __android_log_write(level: i32, tag: *const c_char, message: *const c_char) -> i32;
    }
    let line = CString::new(value).unwrap();
    unsafe {
        __android_log_write(4, tag.as_ptr(), line.as_ptr());
    }
}

#[cfg(target_os = "android")]
fn record(value: &str) {
    record_tag(c"Probe", value);
}

#[cfg(target_os = "android")]
fn record_plugin(value: &str) {
    record_tag(c"EchoPlugin", value);
}

#[cfg(target_os = "ios")]
fn record_file(name: &str, value: &str) {
    use std::io::Write;
    let path = std::path::PathBuf::from(std::env::var_os("HOME").unwrap())
        .join("Documents")
        .join(name);
    let mut file = std::fs::OpenOptions::new()
        .create(true)
        .append(true)
        .open(path)
        .unwrap();
    writeln!(file, "{value}").unwrap();
}

#[cfg(target_os = "ios")]
fn record(value: &str) {
    record_file("probe.log", value);
}

#[cfg(target_os = "ios")]
fn record_plugin(value: &str) {
    record_file("plugin.log", value);
}

fn read_scenario(app: &tauri::AppHandle) -> Option<String> {
    #[cfg(target_os = "android")]
    let path = app.path().app_data_dir().ok()?.join("scenario.txt");
    #[cfg(target_os = "ios")]
    let path = std::path::PathBuf::from(std::env::var_os("HOME")?).join("Documents/scenario.txt");
    #[cfg(not(any(target_os = "android", target_os = "ios")))]
    let path = {
        let _ = app;
        return None;
    };
    let raw = std::fs::read_to_string(path).ok()?;
    let mode = raw.trim().to_string();
    if mode.is_empty() {
        None
    } else {
        Some(mode)
    }
}

#[tauri::command]
fn echo(app: tauri::AppHandle, value: String) -> String {
    #[cfg(target_os = "android")]
    {
        app.get_webview_window("main")
            .unwrap()
            .eval_with_callback("6 * 7", |result| {
                record(if result == "42" { "eval-42" } else { "FAIL" });
            })
            .unwrap();
    }
    app.emit("pulse", 42).unwrap();
    value
}

#[tauri::command]
fn report(value: String) {
    match value.as_str() {
        "hello/42 tall" => record("PASS hello/42 tall"),
        "hello/42 wide" => record("PASS hello/42 wide"),
        _ => record("FAIL"),
    }
}

#[tauri::command]
fn plugin_record(value: String) {
    record_plugin(&value);
}

#[tauri::mobile_entry_point]
pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_echo::init())
        .on_page_load(|webview, payload| {
            if payload.event() != PageLoadEvent::Finished {
                return;
            }
            if payload.url().path() == "/plugin.html" {
                return;
            }
            if let Some(mode) = read_scenario(webview.app_handle()) {
                if !REDIRECTED.swap(true, Ordering::SeqCst) {
                    let target = format!("/plugin.html?scenario={mode}");
                    let _ = webview.eval(&format!("location.replace({target:?})"));
                }
            }
        })
        .on_window_event(|_, event| match event {
            WindowEvent::Suspended => record("pause"),
            WindowEvent::Resumed => record("resume"),
            WindowEvent::Destroyed => record_plugin("WINDOW destroyed"),
            _ => {}
        })
        .invoke_handler(tauri::generate_handler![echo, report, plugin_record])
        .run(tauri::generate_context!())
        .unwrap();
}
