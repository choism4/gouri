//! A small Tauri 2 app written the usual way: commands taking `AppHandle`,
//! `State` and `WebviewWindow`, events, `run_on_main_thread`, a second window
//! built from Rust, close and exit handling.

use std::sync::{
    atomic::{AtomicBool, AtomicU32, Ordering},
    mpsc, Mutex,
};

use serde::Serialize;
use tauri::{
    AppHandle, Emitter, Manager, PhysicalSize, RunEvent, State, WebviewUrl, WebviewWindow,
    WebviewWindowBuilder, WindowEvent,
};

#[derive(Default)]
struct Greetings(Mutex<u32>);

/// While set, closing the main window is refused (an "unsaved changes" guard).
#[derive(Default)]
struct CloseGuard(AtomicBool);

#[derive(Default)]
struct ResizeCount(AtomicU32);

#[derive(Clone, Serialize)]
struct Greeted {
    message: String,
    count: u32,
}

#[tauri::command]
fn greet(app: AppHandle, greetings: State<'_, Greetings>, name: String) -> Result<String, String> {
    let mut count = greetings.0.lock().unwrap();
    *count += 1;
    let message = format!("Hello, {name}, from Rust!");
    app.emit("greeted", Greeted { message: message.clone(), count: *count })
        .map_err(|e| e.to_string())?;
    Ok(message)
}

#[derive(Serialize)]
struct Threads {
    caller: u64,
    main: u64,
}

#[tauri::command]
async fn main_thread_probe(app: AppHandle) -> Result<Threads, String> {
    let (tx, rx) = mpsc::channel();
    app.run_on_main_thread(move || {
        let _ = tx.send(os_thread_id());
    })
    .map_err(|e| e.to_string())?;
    let main = rx.recv().map_err(|e| e.to_string())?;
    Ok(Threads { caller: os_thread_id(), main })
}

#[tauri::command]
async fn open_second(app: AppHandle) -> Result<String, String> {
    let window = WebviewWindowBuilder::new(&app, "second", WebviewUrl::App("index.html".into()))
        .title("Second, built in Rust")
        .inner_size(480., 320.)
        .build()
        .map_err(|e| e.to_string())?;
    Ok(window.label().to_string())
}

#[tauri::command]
fn whoami(window: WebviewWindow) -> String {
    window.label().to_string()
}

fn second(app: &AppHandle) -> Result<WebviewWindow, String> {
    app.get_webview_window("second").ok_or_else(|| "no second window".to_string())
}

#[tauri::command]
async fn update_second(app: AppHandle) -> Result<(), String> {
    let window = second(&app)?;
    window.set_title("Renamed by Rust").map_err(|e| e.to_string())?;
    window.set_size(PhysicalSize::new(520, 360)).map_err(|e| e.to_string())
}

#[tauri::command]
async fn notify_second(app: AppHandle) -> Result<(), String> {
    app.emit_to("second", "private", "for second only").map_err(|e| e.to_string())
}

#[tauri::command]
async fn close_second(app: AppHandle) -> Result<(), String> {
    second(&app)?.close().map_err(|e| e.to_string())
}

#[derive(Serialize)]
struct WindowInfo {
    label: String,
    title: String,
    width: u32,
    height: u32,
    /// `ns_window()` / `hwnd()`, as a decimal string.
    window: String,
    /// `with_webview`: WKWebView / ICoreWebView2Controller, as a decimal string.
    webview: String,
    /// Resize events seen by this app for all windows.
    resizes: u32,
}

#[tauri::command]
async fn windows(app: AppHandle) -> Result<Vec<WindowInfo>, String> {
    let mut list = Vec::new();
    for (label, window) in app.webview_windows() {
        let (tx, rx) = mpsc::channel();
        window
            .with_webview(move |webview| {
                #[cfg(target_os = "macos")]
                let ptr = webview.inner() as usize;
                #[cfg(windows)]
                // SAFETY: a COM interface is one pointer wide; only its value is read.
                let ptr = unsafe { std::mem::transmute_copy::<_, usize>(&webview.controller()) };
                let _ = tx.send(ptr);
            })
            .map_err(|e| e.to_string())?;
        #[cfg(target_os = "macos")]
        let native = window.ns_window().map_err(|e| e.to_string())? as usize;
        #[cfg(windows)]
        let native = window.hwnd().map_err(|e| e.to_string())?.0 as usize;
        let size = window.inner_size().map_err(|e| e.to_string())?;
        list.push(WindowInfo {
            label,
            title: window.title().map_err(|e| e.to_string())?,
            width: size.width,
            height: size.height,
            window: native.to_string(),
            webview: rx.recv().map_err(|e| e.to_string())?.to_string(),
            resizes: app.state::<ResizeCount>().0.load(Ordering::SeqCst),
        });
    }
    list.sort_by(|a, b| a.label.cmp(&b.label));
    Ok(list)
}

#[tauri::command]
fn set_close_guard(guard: State<'_, CloseGuard>, on: bool) {
    guard.0.store(on, Ordering::SeqCst);
}

#[cfg(target_os = "macos")]
fn os_thread_id() -> u64 {
    extern "C" {
        fn pthread_threadid_np(thread: usize, id: *mut u64) -> i32;
    }
    let mut id = 0;
    // SAFETY: a null thread means the calling thread.
    unsafe { pthread_threadid_np(0, &mut id) };
    id
}

#[cfg(windows)]
fn os_thread_id() -> u64 {
    #[link(name = "kernel32")]
    extern "system" {
        fn GetCurrentThreadId() -> u32;
    }
    // SAFETY: no preconditions.
    unsafe { GetCurrentThreadId() }.into()
}

pub fn run() {
    tauri::Builder::default()
        .manage(Greetings::default())
        .manage(CloseGuard::default())
        .manage(ResizeCount::default())
        .invoke_handler(tauri::generate_handler![
            greet,
            main_thread_probe,
            open_second,
            whoami,
            update_second,
            notify_second,
            close_second,
            windows,
            set_close_guard
        ])
        .on_window_event(|window, event| match event {
            WindowEvent::CloseRequested { api, .. }
                if window.label() == "main" && window.state::<CloseGuard>().0.load(Ordering::SeqCst) =>
            {
                println!("sample: close of main prevented");
                api.prevent_close();
            }
            WindowEvent::Resized(_) => {
                window.state::<ResizeCount>().0.fetch_add(1, Ordering::SeqCst);
            }
            WindowEvent::Destroyed => println!("sample: {} destroyed", window.label()),
            _ => {}
        })
        .build(tauri::generate_context!())
        .expect("error while building tauri application")
        .run(|_app, event| match event {
            RunEvent::Ready => println!("sample: ready"),
            RunEvent::ExitRequested { code, .. } => println!("sample: exit requested {code:?}"),
            RunEvent::Exit => println!("sample: exit"),
            _ => {}
        });
}

/// The one line a cdylib needs so a host process can start the app.
#[no_mangle]
pub extern "C" fn app_main() {
    run()
}
