const COMMANDS: &[&str] = &[
    "ping",
    "fail",
    "delayed",
    "emit_events",
    "send_large",
    "config",
    "check_permissions",
    "request_permissions",
    "register_listener",
    "remove_listener",
];

fn main() {
    tauri_plugin::Builder::new(COMMANDS)
        .android_path("android")
        .ios_path("ios")
        .build();
}
