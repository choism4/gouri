use serde::Deserialize;
use serde_json::{json, Value};
use tauri::{
    ipc::Channel,
    plugin::{Builder, PluginHandle, TauriPlugin},
    Manager, Runtime,
};

#[cfg(target_os = "ios")]
tauri::ios_plugin_binding!(init_plugin_echo);

pub struct Echo<R: Runtime>(PluginHandle<R>);

#[derive(Deserialize)]
pub struct Config {
    #[allow(dead_code)]
    pub greeting: String,
}

#[tauri::command]
async fn ping<R: Runtime>(app: tauri::AppHandle<R>, value: String, count: i32) -> Result<Value, String> {
    app.state::<Echo<R>>()
        .0
        .run_mobile_plugin_async("ping", json!({ "value": value, "count": count }))
        .await
        .map_err(|e| e.to_string())
}

#[tauri::command]
async fn fail<R: Runtime>(app: tauri::AppHandle<R>) -> Result<Value, String> {
    app.state::<Echo<R>>()
        .0
        .run_mobile_plugin_async("fail", json!({}))
        .await
        .map_err(|e| e.to_string())
}

#[tauri::command]
async fn delayed<R: Runtime>(
    app: tauri::AppHandle<R>,
    value: String,
    delay_ms: u64,
) -> Result<Value, String> {
    app.state::<Echo<R>>()
        .0
        .run_mobile_plugin_async("delayed", json!({ "value": value, "delayMs": delay_ms }))
        .await
        .map_err(|e| e.to_string())
}

#[tauri::command]
async fn emit_events<R: Runtime>(app: tauri::AppHandle<R>) -> Result<Value, String> {
    app.state::<Echo<R>>()
        .0
        .run_mobile_plugin_async("emitEvents", json!({}))
        .await
        .map_err(|e| e.to_string())
}

#[tauri::command]
async fn send_large<R: Runtime>(
    app: tauri::AppHandle<R>,
    size: usize,
    on_data: Channel<Value>,
) -> Result<Value, String> {
    app.state::<Echo<R>>()
        .0
        .run_mobile_plugin_async("sendLarge", json!({ "size": size, "onData": on_data }))
        .await
        .map_err(|e| e.to_string())
}

#[tauri::command]
async fn config<R: Runtime>(app: tauri::AppHandle<R>) -> Result<Value, String> {
    app.state::<Echo<R>>()
        .0
        .run_mobile_plugin_async("config", json!({}))
        .await
        .map_err(|e| e.to_string())
}

#[tauri::command]
async fn check_permissions<R: Runtime>(app: tauri::AppHandle<R>) -> Result<Value, String> {
    app.state::<Echo<R>>()
        .0
        .run_mobile_plugin_async("checkPermissions", json!({}))
        .await
        .map_err(|e| e.to_string())
}

#[tauri::command]
async fn request_permissions<R: Runtime>(app: tauri::AppHandle<R>) -> Result<Value, String> {
    app.state::<Echo<R>>()
        .0
        .run_mobile_plugin_async("requestPermissions", json!({}))
        .await
        .map_err(|e| e.to_string())
}

#[tauri::command]
async fn register_listener<R: Runtime>(
    app: tauri::AppHandle<R>,
    event: String,
    handler: Channel<Value>,
) -> Result<Value, String> {
    app.state::<Echo<R>>()
        .0
        .run_mobile_plugin_async("registerListener", json!({ "event": event, "handler": handler }))
        .await
        .map_err(|e| e.to_string())
}

#[tauri::command]
async fn remove_listener<R: Runtime>(
    app: tauri::AppHandle<R>,
    event: String,
    channel_id: u64,
) -> Result<Value, String> {
    app.state::<Echo<R>>()
        .0
        .run_mobile_plugin_async(
            "removeListener",
            json!({ "event": event, "channelId": channel_id }),
        )
        .await
        .map_err(|e| e.to_string())
}

pub fn init<R: Runtime>() -> TauriPlugin<R, Config> {
    Builder::<R, Config>::new("echo")
        .invoke_handler(tauri::generate_handler![
            ping,
            fail,
            delayed,
            emit_events,
            send_large,
            config,
            check_permissions,
            request_permissions,
            register_listener,
            remove_listener,
        ])
        .setup(|app, api| {
            #[cfg(target_os = "android")]
            let handle = api.register_android_plugin("org.example.echo", "EchoPlugin")?;
            #[cfg(target_os = "ios")]
            let handle = api.register_ios_plugin(init_plugin_echo)?;
            #[cfg(not(any(target_os = "android", target_os = "ios")))]
            let handle: PluginHandle<R> = {
                let _ = api;
                panic!("tauri-plugin-echo is mobile-only")
            };
            app.manage(Echo(handle));
            Ok(())
        })
        .build()
}
