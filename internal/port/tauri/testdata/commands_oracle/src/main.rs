// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

use std::collections::BTreeMap;
use std::fs;
use std::path::PathBuf;

use serde::Serialize;
use serde_json::{Value, json};
use tauri::ipc::{CallbackFn, InvokeBody, InvokeResponseBody};
use tauri::test::{INVOKE_KEY, mock_builder, mock_context, noop_assets};
use tauri::utils::acl::resolved::{Resolved, ResolvedCommand};
use tauri::webview::InvokeRequest;
use tauri::{WebviewWindow, WebviewWindowBuilder};

// Valid 1x1 red RGBA PNG (69 bytes).
const PNG_1X1_RED: &[u8] = &[
    0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
    0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
    0x89, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xcf, 0xc0, 0xf0,
    0x1f, 0x00, 0x05, 0x00, 0x01, 0xff, 0x89, 0x99, 0x3d, 0x1d, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45,
    0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
];

#[derive(Serialize)]
struct Recording {
    tauri_version: String,
    os: String,
    identifier: String,
    app_name: String,
    app_version: String,
    cases: Vec<Case>,
    dynamic: DynamicCases,
}

#[derive(Serialize)]
struct DynamicCases {
    image_new_rid: u32,
    image_from_bytes_rid: u32,
    image_from_path_rid: u32,
    image_rgba_raw: Vec<u8>,
    image_size_ok: Value,
    image_bad_rid_err: String,
    resources_close_ok: Value,
    resources_close_second_err: String,
    path_resolve_cwd: String,
    path_resolve_dir_temp: String,
    path_resolve_dir_app_config: String,
    path_resolve_dir_resource_up: String,
    path_resolve_dir_temp_empty: String,
}

#[derive(Serialize)]
struct Case {
    name: String,
    cmd: String,
    body_kind: String, // "json" | "raw"
    body: Value,
    ok: bool,
    response_kind: String, // "json" | "raw"
    value: Value,
}

fn invoke(
    webview: &WebviewWindow<tauri::test::MockRuntime>,
    cmd: &str,
    body: InvokeBody,
) -> Result<InvokeResponseBody, Value> {
    let url = if cfg!(any(windows, target_os = "android")) {
        "http://tauri.localhost".parse().unwrap()
    } else {
        "tauri://localhost".parse().unwrap()
    };
    tauri::test::get_ipc_response(
        webview,
        InvokeRequest {
            cmd: cmd.to_string(),
            callback: CallbackFn(0),
            error: CallbackFn(1),
            url,
            body,
            headers: Default::default(),
            invoke_key: INVOKE_KEY.to_string(),
        },
    )
    .map_err(|e| serde_json::to_value(&e).unwrap_or(Value::String(format!("{e:?}"))))
}

fn record_case(
    cases: &mut Vec<Case>,
    webview: &WebviewWindow<tauri::test::MockRuntime>,
    name: &str,
    cmd: &str,
    body: Value,
) {
    eprintln!("running {name}");
    let res = invoke(webview, cmd, InvokeBody::Json(body.clone()));
    let (ok, response_kind, value) = match res {
        Ok(InvokeResponseBody::Json(s)) => (
            true,
            "json".to_string(),
            serde_json::from_str(&s).unwrap_or(Value::String(s)),
        ),
        Ok(InvokeResponseBody::Raw(bytes)) => (
            true,
            "raw".to_string(),
            Value::Array(bytes.into_iter().map(Value::from).collect()),
        ),
        Err(err) => (false, "json".to_string(), err),
    };
    cases.push(Case {
        name: name.to_string(),
        cmd: cmd.to_string(),
        body_kind: "json".to_string(),
        body,
        ok,
        response_kind,
        value,
    });
}

fn allow_all_commands() -> Resolved {
    let commands: &[(&str, &[&str])] = &[
        (
            "app",
            &[
                "version",
                "name",
                "tauri_version",
                "identifier",
                "app_show",
                "app_hide",
                "exit",
                "fetch_data_store_identifiers",
                "remove_data_store",
                "default_window_icon",
                "set_app_theme",
                "set_dock_visibility",
                "bundle_type",
                "supports_multiple_windows",
            ],
        ),
        ("image", &["new", "from_bytes", "from_path", "rgba", "size"]),
        (
            "path",
            &[
                "resolve_directory",
                "resolve",
                "normalize",
                "join",
                "dirname",
                "extname",
                "basename",
                "is_absolute",
            ],
        ),
        ("resources", &["close"]),
        (
            "webview",
            &[
                "create_webview",
                "create_webview_window",
                "get_all_webviews",
                "webview_position",
                "webview_size",
                "webview_close",
                "set_webview_size",
                "set_webview_position",
                "set_webview_focus",
                "set_webview_auto_resize",
                "set_webview_zoom",
                "webview_hide",
                "webview_show",
                "print",
                "reparent",
                "clear_all_browsing_data",
                "set_webview_background_color",
                "internal_toggle_devtools",
            ],
        ),
    ];

    let mut allowed_commands: BTreeMap<String, Vec<ResolvedCommand>> = BTreeMap::new();
    for (plugin, cmds) in commands {
        for cmd in *cmds {
            let key = format!("plugin:{plugin}|{cmd}");
            allowed_commands.insert(
                key,
                vec![ResolvedCommand {
                    windows: vec!["*".parse().unwrap()],
                    ..Default::default()
                }],
            );
        }
    }
    Resolved {
        allowed_commands,
        ..Default::default()
    }
}

fn main() {
    let mut ctx = mock_context(noop_assets());
    ctx.config_mut().identifier = "com.example.commands".to_string();
    ctx.package_info_mut().name = "cmdtest".to_string();
    ctx.package_info_mut().version = "1.2.3".parse().unwrap();
    *ctx.runtime_authority_mut() =
        tauri::runtime_authority!(Default::default(), allow_all_commands());

    let app = mock_builder().build(ctx).expect("failed to build mock app");
    let webview = WebviewWindowBuilder::new(&app, "main", Default::default())
        .build()
        .expect("failed to build main webview");

    let mut cases = Vec::new();

    // --- plugin:app ---
    record_case(&mut cases, &webview, "app_version_ok", "plugin:app|version", json!({}));
    record_case(&mut cases, &webview, "app_name_ok", "plugin:app|name", json!({}));
    record_case(&mut cases, &webview, "app_tauri_version_ok", "plugin:app|tauri_version", json!({}));
    record_case(&mut cases, &webview, "app_identifier_ok", "plugin:app|identifier", json!({}));
    record_case(&mut cases, &webview, "app_bundle_type_ok", "plugin:app|bundle_type", json!({}));
    record_case(&mut cases, &webview, "app_supports_multiple_windows_ok", "plugin:app|supports_multiple_windows", json!({}));
    record_case(&mut cases, &webview, "app_default_window_icon_none", "plugin:app|default_window_icon", json!({}));
    record_case(&mut cases, &webview, "app_show_ok", "plugin:app|app_show", json!({}));
    record_case(&mut cases, &webview, "app_hide_ok", "plugin:app|app_hide", json!({}));
    record_case(&mut cases, &webview, "app_set_dock_visibility_true", "plugin:app|set_dock_visibility", json!({"visible": true}));
    record_case(&mut cases, &webview, "app_set_dock_visibility_missing", "plugin:app|set_dock_visibility", json!({}));
    record_case(&mut cases, &webview, "app_set_dock_visibility_null", "plugin:app|set_dock_visibility", json!({"visible": null}));
    record_case(&mut cases, &webview, "app_set_dock_visibility_wrong", "plugin:app|set_dock_visibility", json!({"visible": "yes"}));
    record_case(&mut cases, &webview, "app_exit_missing", "plugin:app|exit", json!({}));
    record_case(&mut cases, &webview, "app_exit_null", "plugin:app|exit", json!({"code": null}));
    record_case(&mut cases, &webview, "app_exit_wrong_str", "plugin:app|exit", json!({"code": "1"}));
    record_case(&mut cases, &webview, "app_exit_wrong_float", "plugin:app|exit", json!({"code": 1.5}));
    record_case(&mut cases, &webview, "app_remove_data_store_missing", "plugin:app|remove_data_store", json!({}));
    record_case(&mut cases, &webview, "app_remove_data_store_null", "plugin:app|remove_data_store", json!({"uuid": null}));
    record_case(&mut cases, &webview, "app_remove_data_store_short", "plugin:app|remove_data_store", json!({"uuid": [1, 2, 3]}));
    record_case(&mut cases, &webview, "app_remove_data_store_wrong", "plugin:app|remove_data_store", json!({"uuid": "abc"}));
    record_case(&mut cases, &webview, "app_set_app_theme_wrong_int", "plugin:app|set_app_theme", json!({"theme": 123}));
    record_case(&mut cases, &webview, "app_set_app_theme_wrong_obj", "plugin:app|set_app_theme", json!({"theme": {}}));

    // --- plugin:image (error cases) ---
    record_case(&mut cases, &webview, "image_new_missing", "plugin:image|new", json!({}));
    record_case(&mut cases, &webview, "image_new_null_rgba", "plugin:image|new", json!({"rgba": null, "width": 1, "height": 1}));
    record_case(&mut cases, &webview, "image_new_missing_width", "plugin:image|new", json!({"rgba": [255, 0, 0, 255]}));
    record_case(&mut cases, &webview, "image_new_wrong_height", "plugin:image|new", json!({"rgba": [255, 0, 0, 255], "width": 1, "height": -1}));
    record_case(&mut cases, &webview, "image_from_bytes_missing", "plugin:image|from_bytes", json!({}));
    record_case(&mut cases, &webview, "image_from_bytes_null", "plugin:image|from_bytes", json!({"bytes": null}));
    record_case(&mut cases, &webview, "image_from_bytes_wrong", "plugin:image|from_bytes", json!({"bytes": "nope"}));
    record_case(&mut cases, &webview, "image_from_bytes_bad_png", "plugin:image|from_bytes", json!({"bytes": [1, 2, 3, 4]}));
    record_case(&mut cases, &webview, "image_from_path_missing", "plugin:image|from_path", json!({}));
    record_case(&mut cases, &webview, "image_from_path_null", "plugin:image|from_path", json!({"path": null}));
    record_case(&mut cases, &webview, "image_from_path_wrong", "plugin:image|from_path", json!({"path": 42}));
    record_case(&mut cases, &webview, "image_rgba_missing", "plugin:image|rgba", json!({}));
    record_case(&mut cases, &webview, "image_rgba_null", "plugin:image|rgba", json!({"rid": null}));
    record_case(&mut cases, &webview, "image_rgba_wrong", "plugin:image|rgba", json!({"rid": "abc"}));
    record_case(&mut cases, &webview, "image_rgba_bad_rid", "plugin:image|rgba", json!({"rid": 999999}));
    record_case(&mut cases, &webview, "image_size_missing", "plugin:image|size", json!({}));
    record_case(&mut cases, &webview, "image_size_null", "plugin:image|size", json!({"rid": null}));
    record_case(&mut cases, &webview, "image_size_wrong", "plugin:image|size", json!({"rid": -5}));
    record_case(&mut cases, &webview, "image_size_bad_rid", "plugin:image|size", json!({"rid": 999999}));

    // --- plugin:path ---
    record_case(&mut cases, &webview, "path_normalize_empty", "plugin:path|normalize", json!({"path": ""}));
    record_case(&mut cases, &webview, "path_normalize_dot", "plugin:path|normalize", json!({"path": "."}));
    record_case(&mut cases, &webview, "path_normalize_dotdot", "plugin:path|normalize", json!({"path": ".."}));
    record_case(&mut cases, &webview, "path_normalize_rel", "plugin:path|normalize", json!({"path": "a/./b/../c/"}));
    record_case(&mut cases, &webview, "path_normalize_missing", "plugin:path|normalize", json!({}));
    record_case(&mut cases, &webview, "path_normalize_null", "plugin:path|normalize", json!({"path": null}));
    record_case(&mut cases, &webview, "path_normalize_wrong", "plugin:path|normalize", json!({"path": 7}));
    record_case(&mut cases, &webview, "path_join_empty", "plugin:path|join", json!({"paths": []}));
    record_case(&mut cases, &webview, "path_join_parts", "plugin:path|join", json!({"paths": ["a", "", "/b", "c"]}));
    record_case(&mut cases, &webview, "path_join_missing", "plugin:path|join", json!({}));
    record_case(&mut cases, &webview, "path_join_null", "plugin:path|join", json!({"paths": null}));
    record_case(&mut cases, &webview, "path_join_wrong", "plugin:path|join", json!({"paths": "a/b"}));
    record_case(&mut cases, &webview, "path_dirname_ok", "plugin:path|dirname", json!({"path": "/a/b/c.txt"}));
    record_case(&mut cases, &webview, "path_dirname_root", "plugin:path|dirname", json!({"path": "/"}));
    record_case(&mut cases, &webview, "path_dirname_missing", "plugin:path|dirname", json!({}));
    record_case(&mut cases, &webview, "path_dirname_null", "plugin:path|dirname", json!({"path": null}));
    record_case(&mut cases, &webview, "path_dirname_wrong", "plugin:path|dirname", json!({"path": true}));
    record_case(&mut cases, &webview, "path_extname_ok", "plugin:path|extname", json!({"path": "/a/b/c.tar.gz"}));
    record_case(&mut cases, &webview, "path_extname_none", "plugin:path|extname", json!({"path": "/a/b/noext"}));
    record_case(&mut cases, &webview, "path_extname_root", "plugin:path|extname", json!({"path": "/"}));
    record_case(&mut cases, &webview, "path_extname_missing", "plugin:path|extname", json!({}));
    record_case(&mut cases, &webview, "path_extname_null", "plugin:path|extname", json!({"path": null}));
    record_case(&mut cases, &webview, "path_extname_wrong", "plugin:path|extname", json!({"path": 1}));
    record_case(&mut cases, &webview, "path_basename_ok", "plugin:path|basename", json!({"path": "/a/b/file.json"}));
    record_case(&mut cases, &webview, "path_basename_ext", "plugin:path|basename", json!({"path": "/a/b/file.json", "ext": ".json"}));
    record_case(&mut cases, &webview, "path_basename_ext_null", "plugin:path|basename", json!({"path": "/a/b/file.json", "ext": null}));
    record_case(&mut cases, &webview, "path_basename_ext_wrong", "plugin:path|basename", json!({"path": "/a/b/file.json", "ext": 5}));
    record_case(&mut cases, &webview, "path_basename_none", "plugin:path|basename", json!({"path": "/"}));
    record_case(&mut cases, &webview, "path_basename_missing", "plugin:path|basename", json!({}));
    record_case(&mut cases, &webview, "path_is_absolute_true", "plugin:path|is_absolute", json!({"path": "/abs/path"}));
    record_case(&mut cases, &webview, "path_is_absolute_false", "plugin:path|is_absolute", json!({"path": "rel/path"}));
    record_case(&mut cases, &webview, "path_is_absolute_missing", "plugin:path|is_absolute", json!({}));
    record_case(&mut cases, &webview, "path_is_absolute_null", "plugin:path|is_absolute", json!({"path": null}));
    record_case(&mut cases, &webview, "path_is_absolute_wrong", "plugin:path|is_absolute", json!({"path": []}));
    record_case(&mut cases, &webview, "path_resolve_missing", "plugin:path|resolve", json!({}));
    record_case(&mut cases, &webview, "path_resolve_null", "plugin:path|resolve", json!({"paths": null}));
    record_case(&mut cases, &webview, "path_resolve_wrong", "plugin:path|resolve", json!({"paths": 9}));
    record_case(&mut cases, &webview, "path_resolve_abs", "plugin:path|resolve", json!({"paths": ["/foo/bar", "/tmp/file", "baz"]}));
    record_case(&mut cases, &webview, "path_resolve_directory_missing", "plugin:path|resolve_directory", json!({}));
    record_case(&mut cases, &webview, "path_resolve_directory_null", "plugin:path|resolve_directory", json!({"directory": null}));
    record_case(&mut cases, &webview, "path_resolve_directory_wrong_str", "plugin:path|resolve_directory", json!({"directory": "Temp"}));
    record_case(&mut cases, &webview, "path_resolve_directory_wrong_num", "plugin:path|resolve_directory", json!({"directory": 999}));
    record_case(&mut cases, &webview, "path_resolve_directory_wrong_path", "plugin:path|resolve_directory", json!({"directory": 12, "path": 123}));

    // --- plugin:resources ---
    record_case(&mut cases, &webview, "resources_close_missing", "plugin:resources|close", json!({}));
    record_case(&mut cases, &webview, "resources_close_null", "plugin:resources|close", json!({"rid": null}));
    record_case(&mut cases, &webview, "resources_close_wrong", "plugin:resources|close", json!({"rid": "1"}));
    record_case(&mut cases, &webview, "resources_close_bad_rid", "plugin:resources|close", json!({"rid": 999999}));

    // --- plugin:webview ---
    record_case(&mut cases, &webview, "webview_get_all_ok", "plugin:webview|get_all_webviews", json!({}));
    record_case(&mut cases, &webview, "webview_create_webview_unstable_err", "plugin:webview|create_webview", json!({}));
    record_case(&mut cases, &webview, "webview_create_webview_window_missing", "plugin:webview|create_webview_window", json!({}));
    record_case(&mut cases, &webview, "webview_create_webview_window_null", "plugin:webview|create_webview_window", json!({"options": null}));
    record_case(&mut cases, &webview, "webview_create_webview_window_wrong", "plugin:webview|create_webview_window", json!({"options": 42}));
    record_case(&mut cases, &webview, "webview_create_webview_window_dup", "plugin:webview|create_webview_window", json!({"options": {"label": "main"}}));
    record_case(&mut cases, &webview, "webview_position_ok", "plugin:webview|webview_position", json!({}));
    record_case(&mut cases, &webview, "webview_position_null", "plugin:webview|webview_position", json!({"label": null}));
    record_case(&mut cases, &webview, "webview_position_empty", "plugin:webview|webview_position", json!({"label": ""}));
    record_case(&mut cases, &webview, "webview_position_main", "plugin:webview|webview_position", json!({"label": "main"}));
    record_case(&mut cases, &webview, "webview_position_not_found", "plugin:webview|webview_position", json!({"label": "nope"}));
    record_case(&mut cases, &webview, "webview_position_wrong_label", "plugin:webview|webview_position", json!({"label": 123}));
    record_case(&mut cases, &webview, "webview_size_ok", "plugin:webview|webview_size", json!({}));
    record_case(&mut cases, &webview, "webview_size_not_found", "plugin:webview|webview_size", json!({"label": "nope"}));
    record_case(&mut cases, &webview, "webview_print_ok", "plugin:webview|print", json!({}));
    record_case(&mut cases, &webview, "webview_print_not_found", "plugin:webview|print", json!({"label": "nope"}));
    record_case(&mut cases, &webview, "webview_set_size_physical_ok", "plugin:webview|set_webview_size", json!({"value": {"Physical": {"width": 800, "height": 600}}}));
    record_case(&mut cases, &webview, "webview_set_size_logical_ok", "plugin:webview|set_webview_size", json!({"value": {"Logical": {"width": 800.5, "height": 600.0}}}));
    record_case(&mut cases, &webview, "webview_set_size_missing", "plugin:webview|set_webview_size", json!({}));
    record_case(&mut cases, &webview, "webview_set_size_null", "plugin:webview|set_webview_size", json!({"value": null}));
    record_case(&mut cases, &webview, "webview_set_size_wrong", "plugin:webview|set_webview_size", json!({"value": "big"}));
    record_case(&mut cases, &webview, "webview_set_size_arg_before_lookup", "plugin:webview|set_webview_size", json!({"label": "nope", "value": "big"}));
    record_case(&mut cases, &webview, "webview_set_position_physical_ok", "plugin:webview|set_webview_position", json!({"value": {"Physical": {"x": -10, "y": 20}}}));
    record_case(&mut cases, &webview, "webview_set_position_logical_ok", "plugin:webview|set_webview_position", json!({"value": {"Logical": {"x": 1.5, "y": 2.5}}}));
    record_case(&mut cases, &webview, "webview_set_position_missing", "plugin:webview|set_webview_position", json!({}));
    record_case(&mut cases, &webview, "webview_set_position_null", "plugin:webview|set_webview_position", json!({"value": null}));
    record_case(&mut cases, &webview, "webview_set_position_wrong", "plugin:webview|set_webview_position", json!({"value": {}}));
    record_case(&mut cases, &webview, "webview_set_focus_ok", "plugin:webview|set_webview_focus", json!({}));
    record_case(&mut cases, &webview, "webview_set_auto_resize_ok", "plugin:webview|set_webview_auto_resize", json!({"value": true}));
    record_case(&mut cases, &webview, "webview_set_auto_resize_missing", "plugin:webview|set_webview_auto_resize", json!({}));
    record_case(&mut cases, &webview, "webview_set_auto_resize_null", "plugin:webview|set_webview_auto_resize", json!({"value": null}));
    record_case(&mut cases, &webview, "webview_set_auto_resize_wrong", "plugin:webview|set_webview_auto_resize", json!({"value": "true"}));
    record_case(&mut cases, &webview, "webview_hide_ok", "plugin:webview|webview_hide", json!({}));
    record_case(&mut cases, &webview, "webview_show_ok", "plugin:webview|webview_show", json!({}));
    record_case(&mut cases, &webview, "webview_set_zoom_ok", "plugin:webview|set_webview_zoom", json!({"value": 1.25}));
    record_case(&mut cases, &webview, "webview_set_zoom_int", "plugin:webview|set_webview_zoom", json!({"value": 2}));
    record_case(&mut cases, &webview, "webview_set_zoom_missing", "plugin:webview|set_webview_zoom", json!({}));
    record_case(&mut cases, &webview, "webview_set_zoom_null", "plugin:webview|set_webview_zoom", json!({"value": null}));
    record_case(&mut cases, &webview, "webview_set_zoom_wrong", "plugin:webview|set_webview_zoom", json!({"value": "2"}));
    record_case(&mut cases, &webview, "webview_set_bg_missing", "plugin:webview|set_webview_background_color", json!({}));
    record_case(&mut cases, &webview, "webview_set_bg_null", "plugin:webview|set_webview_background_color", json!({"value": null}));
    record_case(&mut cases, &webview, "webview_set_bg_hex", "plugin:webview|set_webview_background_color", json!({"value": "#112233"}));
    record_case(&mut cases, &webview, "webview_set_bg_arr3", "plugin:webview|set_webview_background_color", json!({"value": [1, 2, 3]}));
    record_case(&mut cases, &webview, "webview_set_bg_arr4", "plugin:webview|set_webview_background_color", json!({"value": [1, 2, 3, 4]}));
    record_case(&mut cases, &webview, "webview_set_bg_obj", "plugin:webview|set_webview_background_color", json!({"value": {"red": 1, "green": 2, "blue": 3, "alpha": 4}}));
    record_case(&mut cases, &webview, "webview_set_bg_wrong", "plugin:webview|set_webview_background_color", json!({"value": 123}));
    record_case(&mut cases, &webview, "webview_clear_browsing_data_ok", "plugin:webview|clear_all_browsing_data", json!({}));
    record_case(&mut cases, &webview, "webview_reparent_missing_window_arg", "plugin:webview|reparent", json!({}));
    record_case(&mut cases, &webview, "webview_reparent_null_window_arg", "plugin:webview|reparent", json!({"window": null}));
    record_case(&mut cases, &webview, "webview_reparent_unknown_window_noop", "plugin:webview|reparent", json!({"window": "missing"}));
    record_case(&mut cases, &webview, "webview_reparent_not_found_webview", "plugin:webview|reparent", json!({"label": "nope", "window": "main"}));
    record_case(&mut cases, &webview, "webview_toggle_devtools_ok", "plugin:webview|internal_toggle_devtools", json!({}));
    record_case(&mut cases, &webview, "webview_toggle_devtools_not_found", "plugin:webview|internal_toggle_devtools", json!({"label": "nope"}));
    record_case(&mut cases, &webview, "webview_close_not_found", "plugin:webview|webview_close", json!({"label": "nope"}));

    // --- dynamic image + resources + path flows ---
    let img_new_rid: u32 = match invoke(
        &webview,
        "plugin:image|new",
        InvokeBody::Json(json!({"rgba": [255, 0, 0, 255], "width": 1, "height": 1})),
    )
    .expect("image|new failed")
    {
        InvokeResponseBody::Json(s) => serde_json::from_str(&s).unwrap(),
        _ => panic!("expected json rid"),
    };

    let img_from_bytes_rid: u32 = match invoke(
        &webview,
        "plugin:image|from_bytes",
        InvokeBody::Json(json!({"bytes": PNG_1X1_RED})),
    )
    .expect("image|from_bytes failed")
    {
        InvokeResponseBody::Json(s) => serde_json::from_str(&s).unwrap(),
        _ => panic!("expected json rid"),
    };

    let tmp_png = PathBuf::from("./.tmp_oracle_1x1.png");
    fs::write(&tmp_png, PNG_1X1_RED).expect("write temp png");
    let img_from_path_rid: u32 = match invoke(
        &webview,
        "plugin:image|from_path",
        InvokeBody::Json(json!({"path": tmp_png.to_string_lossy()})),
    )
    .expect("image|from_path failed")
    {
        InvokeResponseBody::Json(s) => serde_json::from_str(&s).unwrap(),
        _ => panic!("expected json rid"),
    };
    let _ = fs::remove_file(&tmp_png);

    let image_rgba_raw: Vec<u8> = match invoke(
        &webview,
        "plugin:image|rgba",
        InvokeBody::Json(json!({"rid": img_new_rid})),
    )
    .expect("image|rgba failed")
    {
        InvokeResponseBody::Raw(b) => b,
        other => panic!("expected raw bytes, got {other:?}"),
    };

    let image_size_ok: Value = match invoke(
        &webview,
        "plugin:image|size",
        InvokeBody::Json(json!({"rid": img_from_bytes_rid})),
    )
    .expect("image|size failed")
    {
        InvokeResponseBody::Json(s) => serde_json::from_str(&s).unwrap(),
        _ => panic!("expected json size"),
    };

    let image_bad_rid_err = invoke(
        &webview,
        "plugin:image|size",
        InvokeBody::Json(json!({"rid": 999999})),
    )
    .unwrap_err()
    .as_str()
    .unwrap()
    .to_string();

    let resources_close_ok: Value = match invoke(
        &webview,
        "plugin:resources|close",
        InvokeBody::Json(json!({"rid": img_new_rid})),
    )
    .expect("resources|close failed")
    {
        InvokeResponseBody::Json(s) => serde_json::from_str(&s).unwrap(),
        _ => panic!("expected json null"),
    };
    let resources_close_second_err = invoke(
        &webview,
        "plugin:resources|close",
        InvokeBody::Json(json!({"rid": img_new_rid})),
    )
    .unwrap_err()
    .as_str()
    .unwrap()
    .to_string();

    // Record webview_close last after dynamic calls finish on the live mock webview.
    record_case(&mut cases, &webview, "webview_close_ok", "plugin:webview|webview_close", json!({}));

    let cwd = std::env::current_dir().unwrap().to_string_lossy().into_owned();
    let temp = std::env::temp_dir().to_string_lossy().trim_end_matches('/').to_string();
    let home = std::env::var("HOME").unwrap_or_default();
    let norm = |s: String| -> String {
        let s = if !cwd.is_empty() { s.replace(&cwd, "<CWD>") } else { s };
        let s = if !temp.is_empty() { s.replace(&temp, "<TEMP>") } else { s };
        if !home.is_empty() { s.replace(&home, "<HOME>") } else { s }
    };

    let path_resolve_cwd: String = norm(match invoke(
        &webview,
        "plugin:path|resolve",
        InvokeBody::Json(json!({"paths": []})),
    )
    .expect("path|resolve failed")
    {
        InvokeResponseBody::Json(s) => serde_json::from_str(&s).unwrap(),
        _ => panic!("expected json string"),
    });

    let path_resolve_dir_temp: String = norm(match invoke(
        &webview,
        "plugin:path|resolve_directory",
        InvokeBody::Json(json!({"directory": 12, "path": "sub/file.txt"})),
    )
    .expect("resolve_directory Temp failed")
    {
        InvokeResponseBody::Json(s) => serde_json::from_str(&s).unwrap(),
        _ => panic!("expected json string"),
    });

    let path_resolve_dir_app_config: String = norm(match invoke(
        &webview,
        "plugin:path|resolve_directory",
        InvokeBody::Json(json!({"directory": 13, "path": null})),
    )
    .expect("resolve_directory AppConfig failed")
    {
        InvokeResponseBody::Json(s) => serde_json::from_str(&s).unwrap(),
        _ => panic!("expected json string"),
    });

    let path_resolve_dir_resource_up: String = match invoke(
        &webview,
        "plugin:path|resolve_directory",
        InvokeBody::Json(json!({"directory": 11, "path": "../a.txt"})),
    ) {
        Ok(InvokeResponseBody::Json(s)) => norm(serde_json::from_str(&s).unwrap()),
        Err(e) => format!("ERR:{}", e.as_str().unwrap_or("")),
        _ => panic!("unexpected response"),
    };

    let path_resolve_dir_temp_empty: String = norm(match invoke(
        &webview,
        "plugin:path|resolve_directory",
        InvokeBody::Json(json!({"directory": 12})),
    )
    .expect("resolve_directory Temp empty failed")
    {
        InvokeResponseBody::Json(s) => serde_json::from_str(&s).unwrap(),
        _ => panic!("expected json string"),
    });

    let rec = Recording {
        tauri_version: tauri::VERSION.to_string(),
        os: std::env::consts::OS.to_string(),
        identifier: "com.example.commands".to_string(),
        app_name: "cmdtest".to_string(),
        app_version: "1.2.3".to_string(),
        cases,
        dynamic: DynamicCases {
            image_new_rid: img_new_rid,
            image_from_bytes_rid: img_from_bytes_rid,
            image_from_path_rid: img_from_path_rid,
            image_rgba_raw,
            image_size_ok,
            image_bad_rid_err,
            resources_close_ok,
            resources_close_second_err,
            path_resolve_cwd,
            path_resolve_dir_temp,
            path_resolve_dir_app_config,
            path_resolve_dir_resource_up,
            path_resolve_dir_temp_empty,
        },
    };

    let out_path = PathBuf::from("../commands_recordings.json");
    let json_text = serde_json::to_string_pretty(&rec).expect("serialize recording");
    fs::write(&out_path, json_text + "\n").expect("write commands_recordings.json");
    eprintln!("wrote {} ({} cases)", out_path.display(), rec.cases.len());
}
