// Unmodified Tauri with the page of ../page.html. Prints how much of each body reaches the application.
use tauri::{http::Response, WebviewUrl, WebviewWindowBuilder};

fn main() {
    std::thread::spawn(|| {
        std::thread::sleep(std::time::Duration::from_secs(60));
        eprintln!("the page has not finished");
        std::process::exit(1);
    });
    tauri::Builder::default()
        .register_uri_scheme_protocol("blobtest", |_ctx, request| {
            let query = request.uri().query().unwrap_or_default().to_string();
            let (mime, body) = match request.uri().path() {
                "/" => ("text/html", include_str!("../../page.html").to_string()),
                "/echo" => {
                    println!("RESULT {query} {} bytes", request.body().len());
                    ("text/plain", request.body().len().to_string())
                }
                _ => {
                    println!("PAGE {query}");
                    std::process::exit(0);
                }
            };
            Response::builder().header("content-type", mime).body(body.into_bytes()).unwrap()
        })
        .setup(|app| {
            let url = "blobtest://localhost/".parse().unwrap();
            WebviewWindowBuilder::new(app, "main", WebviewUrl::CustomProtocol(url)).build()?;
            Ok(())
        })
        .run(tauri::generate_context!())
        .unwrap();
}
