use serde_json::json;
use std::sync::{Arc, Mutex};
use tauri::{test::*, WebviewUrl, WebviewWindowBuilder};
use tauri_runtime::webview::{PendingWebview, WebviewAttributes};
fn main() {
    let order = Arc::new(Mutex::new(Vec::new()));
    let (a, b, c, d) = (order.clone(), order.clone(), order.clone(), order.clone());
    let plugin = tauri::plugin::Builder::<MockRuntime, ()>::new("trace")
        .on_window_ready(move |_| a.lock().unwrap().push("window"))
        .on_webview_ready(move |_| b.lock().unwrap().push("webview"))
        .build();
    let app = mock_builder()
        .plugin(plugin)
        .build(mock_context(noop_assets()))
        .unwrap();
    let win = WebviewWindowBuilder::new(&app, "main", WebviewUrl::default())
        .initialization_script("one")
        .initialization_script_for_all_frames("two")
        .initialization_script("three")
        .focused(false)
        .on_navigation(move |_| {
            c.lock().unwrap().push("navigation");
            true
        })
        .on_page_load(move |_, _| d.lock().unwrap().push("page"))
        .build()
        .unwrap();
    let attrs = WebviewAttributes::new(WebviewUrl::default())
        .initialization_script("one")
        .initialization_script_on_all_frames("two")
        .initialization_script("three")
        .focused(false)
        .auto_resize();
    let pending = PendingWebview::<(), MockRuntime>::new(attrs, "main").unwrap();
    let attrs = &pending.webview_attributes;
    let scripts: Vec<_> = attrs
        .initialization_scripts
        .iter()
        .map(|s| json!([s.script, s.for_main_frame_only]))
        .collect();
    println!(
        "{}",
        json!({"label":win.label(),"permission":pending.permission_request_handler.is_some(),"order":*order.lock().unwrap(),"scripts":scripts,"focus":attrs.focus,"auto":attrs.auto_resize,"src":win.convert_file_src("a b/c", Some("asset")).unwrap()})
    );
}
