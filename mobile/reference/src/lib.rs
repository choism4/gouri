use tauri::{Emitter, WindowEvent};

#[cfg(target_os = "android")]
fn record(value: &str) {
    use std::ffi::{c_char, CString};
    #[link(name = "log")]
    extern "C" {
        fn __android_log_write(level: i32, tag: *const c_char, message: *const c_char) -> i32;
    }
    let line = CString::new(value).unwrap();
    unsafe {
        __android_log_write(4, c"Probe".as_ptr(), line.as_ptr());
    }
}

#[cfg(target_os = "ios")]
fn record(value: &str) {
    use std::io::Write;
    let path =
        std::path::PathBuf::from(std::env::var_os("HOME").unwrap()).join("Documents/probe.log");
    let mut file = std::fs::OpenOptions::new()
        .create(true)
        .append(true)
        .open(path)
        .unwrap();
    writeln!(file, "{value}").unwrap();
}

#[tauri::command]
fn echo(app: tauri::AppHandle, value: String) -> String {
    #[cfg(target_os = "android")]
    {
        use tauri::Manager;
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

#[tauri::mobile_entry_point]
pub fn run() {
    tauri::Builder::default()
        .on_window_event(|_, event| match event {
            WindowEvent::Suspended => record("pause"),
            WindowEvent::Resumed => record("resume"),
            _ => {}
        })
        .invoke_handler(tauri::generate_handler![echo, report])
        .build(tauri::generate_context!())
        .unwrap()
        .run(|_app, _event| {
            #[cfg(target_os = "android")]
            match _event {
                tauri::RunEvent::Opened { urls }
                    if urls
                        .iter()
                        .any(|url| url.as_str() == "https://example.org/close") =>
                {
                    _app.exit(0)
                }
                tauri::RunEvent::Exit => record("closed"),
                _ => {}
            }
        });
}
