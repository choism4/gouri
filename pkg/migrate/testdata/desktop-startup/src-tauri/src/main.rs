use tauri::{
    http::{
        header::{ACCESS_CONTROL_ALLOW_ORIGIN, RANGE},
        Request, Response, StatusCode,
    },
    UriSchemeContext,
};

fn asset(view: UriSchemeContext<'_, tauri::Wry>, req: Request<Vec<u8>>) -> Response<Vec<u8>> {
    let response = Response::builder()
        .header(ACCESS_CONTROL_ALLOW_ORIGIN, "tauri://localhost")
        .header("Access-Control-Allow-Headers", "*")
        .header("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
        .header("Access-Control-Expose-Headers", "*")
        .header("X-Source", view.webview_label())
        .header("X-Source", req.method().as_str());
    if let Some(range) = req.headers().get(RANGE) {
        return response
            .status(StatusCode::PARTIAL_CONTENT)
            .header("X-Range", range)
            .header("Content-Range", "bytes 1-3/5")
            .body(b"\xff\x00\x80".to_vec())
            .unwrap();
    }
    if req.method().as_str() == "POST" {
        return response.status(201).body(req.into_body()).unwrap();
    }
    response.body(req.uri().path().as_bytes().to_vec()).unwrap()
}

#[tauri::command]
fn stream(output: tauri::ipc::Channel<Vec<u8>>) {
    output.send(vec![0, 197, 255]).unwrap();
    output.send(vec![1, 2, 3]).unwrap();
    output.send(vec![42; 4096]).unwrap();
}

#[tauri::command]
fn finish(text: String) {
    println!("__WIRE__{}", text);
    std::process::exit(0)
}

fn main() {
    let early = r#";window.boot = [document.readyState,typeof window.__TAURI__, '초기'];"#;
    let builder = tauri::Builder::default()
        .enable_macos_default_menu(false)
        .device_event_filter(tauri::DeviceEventFilter::Unfocused);
    #[cfg(target_os = "macos")]
    let builder = builder.activate_ignoring_other_apps(false);

    builder
        .append_invoke_initialization_script(early)
        .append_invoke_initialization_script(r#"window.boot.push("join"#)
        .append_invoke_initialization_script(r#"ed");"#)
        .append_invoke_initialization_script(include_str!("../intro.js"))
        .register_uri_scheme_protocol("notes", asset)
        .register_asynchronous_uri_scheme_protocol("media", |ctx, req, reply| {
            let result = asset(ctx, req);
            std::thread::spawn(move || reply.respond(result));
        })
        .channel_interceptor(|_, _, _, _| true)
        .channel_interceptor(|_, _, index, _| index == 1)
        .setup(|app| {
            tauri::WebviewWindowBuilder::new(
                app,
                "reader",
                tauri::WebviewUrl::App("reader.html".into()),
            )
            .initialization_script("window.boot.push('reader script')")
            .visible(false)
            .build()?;
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![finish, stream])
        .run(tauri::generate_context!())
        .unwrap();
}
