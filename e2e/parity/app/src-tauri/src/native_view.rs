//! A view of the app itself that lies with the webview, as the picture of a
//! video player does. The page says where, in CSS pixels, and says it again
//! whenever its layout changes. ../../nativeview.go is the other half: the view
//! is the same there, only the way to the window differs.
//!
//! The files for the systems know nothing of Tauri. They get the native window
//! from here, through `ns_view`, `with_webview` and `hwnd`.

use std::sync::mpsc;

use serde_json::{json, Value};

use crate::host;

#[cfg(target_os = "macos")]
#[path = "native_view_macos.rs"]
mod platform;
#[cfg(windows)]
#[path = "native_view_windows.rs"]
mod platform;

pub struct View {
    pub label: String,
    pub name: String,
    /// "above" the webview and takes clicks, "through" is above it and lets them
    /// pass, "below" lies under it, and "beside" takes the `leave` logical
    /// pixels at the right edge that the webview gives up.
    pub mode: String,
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
    /// Height of the viewport.
    pub inner: f64,
    pub leave: f64,
}

/// Red, green and blue. The runner looks for them on the screen.
pub fn color(mode: &str) -> [u8; 3] {
    match mode {
        "above" => [0x20, 0x60, 0xe0],
        "through" => [0xe0, 0x80, 0x20],
        "below" => [0x20, 0xa0, 0x40],
        _ => [0xa0, 0x30, 0xc0],
    }
}

/// Reported by the view itself: a press that reached it.
pub fn pressed(label: &str, name: &str) {
    host("native-view-down", json!({ "label": label, "name": name }));
}

/// Reported by the view itself: it left its window.
pub fn gone(label: &str, name: &str) {
    host("native-view-gone", json!({ "label": label, "name": name }));
}

// Not async: a method that Gouri binds runs on the main thread, and there an answer can still reach
// a page whose window is closing. The answer of an async command comes too late for that.
#[allow(clippy::too_many_arguments)]
#[tauri::command]
pub fn native_view(
    window: tauri::WebviewWindow,
    name: String,
    mode: String,
    x: f64,
    y: f64,
    w: f64,
    h: f64,
    inner: f64,
    leave: f64,
) -> Result<Value, String> {
    if !["above", "through", "below", "beside"].contains(&mode.as_str()) {
        return Err(format!("unknown mode {mode:?}"));
    }
    let view = View {
        label: window.label().to_string(),
        name,
        mode,
        x,
        y,
        w,
        h,
        inner,
        leave,
    };
    let (tx, rx) = mpsc::channel();
    place_on_main(&window, view, tx).map_err(|e| e.to_string())?;
    let clicks = rx
        .recv()
        .map_err(|_| "the main thread did not run the call".to_string())??;
    Ok(json!({ "clicks": clicks }))
}

type Answer = mpsc::Sender<Result<&'static str, String>>;

#[cfg(target_os = "macos")]
fn place_on_main(window: &tauri::WebviewWindow, view: View, tx: Answer) -> tauri::Result<()> {
    let target = window.clone();
    window.with_webview(move |webview| {
        let placed = target
            .ns_view()
            .map_err(|e| e.to_string())
            .and_then(|content| unsafe { platform::place(content, webview.inner(), &view) });
        let _ = tx.send(placed);
    })
}

#[cfg(windows)]
fn place_on_main(window: &tauri::WebviewWindow, view: View, tx: Answer) -> tauri::Result<()> {
    let target = window.clone();
    window.run_on_main_thread(move || {
        let placed = target
            .hwnd()
            .map_err(|e| e.to_string())
            .and_then(|hwnd| unsafe { platform::place(hwnd.0 as _, &view) });
        let _ = tx.send(placed);
    })
}

#[cfg(not(any(target_os = "macos", windows)))]
fn place_on_main(_: &tauri::WebviewWindow, view: View, tx: Answer) -> tauri::Result<()> {
    let _ = (
        view.x,
        view.y,
        view.w,
        view.h,
        view.inner,
        view.leave,
        color(&view.mode),
        pressed,
        gone,
    );
    let _ = tx.send(Err(
        "the parity app has a native view on macOS and Windows only".into(),
    ));
    Ok(())
}
