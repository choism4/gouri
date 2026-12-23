// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Headless oracle for tauri 2.12.7 src/window/mod.rs and src/window/plugin.rs.
// Uses the unmodified crate with its MockRuntime (no GUI window is created).
// Writes only to ../window_compare.jsonl.

use serde_json::{Value, json};
use std::io::Write;
use tauri::{
  LogicalPosition, LogicalSize, Manager, PhysicalPosition, PhysicalSize, Position, Size, Theme,
  WebviewWindowBuilder,
  ipc::{CallbackFn, InvokeBody},
  test::{INVOKE_KEY, MockRuntime, get_ipc_response, mock_builder, mock_context, noop_assets},
  utils::config::WindowConfig,
  webview::InvokeRequest,
  window::{Color, EffectsBuilder, Monitor},
};

fn invoke_win(
  webview: &tauri::WebviewWindow<MockRuntime>,
  cmd: &str,
  body: InvokeBody,
) -> (bool, Value) {
  let req = InvokeRequest {
    cmd: cmd.to_string(),
    callback: CallbackFn(0),
    error: CallbackFn(1),
    url: "tauri://localhost".parse().unwrap(),
    body,
    headers: Default::default(),
    invoke_key: INVOKE_KEY.to_string(),
  };
  match get_ipc_response(webview, req) {
    Ok(resp) => match resp.deserialize::<Value>() {
      Ok(v) => (true, v),
      Err(_) => (true, Value::Null),
    },
    Err(v) => (false, v),
  }
}

fn invoke_json(
  webview: &tauri::WebviewWindow<MockRuntime>,
  cmd: &str,
  payload: Value,
) -> (bool, Value) {
  invoke_win(webview, cmd, InvokeBody::Json(payload))
}

fn ipc_row(
  webview: &tauri::WebviewWindow<MockRuntime>,
  case_id: &str,
  cmd: &str,
  body: InvokeBody,
) -> Value {
  let (key, sent) = match &body {
    InvokeBody::Json(v) => ("json", v.clone()),
    InvokeBody::Raw(v) => ("raw", json!(v)),
  };
  let (ok, value) = invoke_win(webview, cmd, body);
  json!({ "kind": "ipc", "case": case_id, "cmd": cmd, key: sent, "ok": ok, "value": value })
}

fn decode_row<T: serde::de::DeserializeOwned + serde::Serialize>(name: &str, input: Value) -> Value {
  let (ok, value) = match serde_json::from_value::<T>(input.clone()) {
    Ok(v) => (true, serde_json::to_value(&v).unwrap()),
    Err(e) => (false, json!(e.to_string())),
  };
  json!({ "kind": "decode", "type": name, "input": input, "ok": ok, "value": value })
}

/// One value of every kind that JSON has, and the edges of the integers.
fn anything() -> Vec<Value> {
  vec![
    json!(null), json!(true), json!(0), json!(-1), json!(256), json!(2147483648u32),
    json!(4294967296u64), json!(u64::MAX), json!(i64::MIN), json!(1.5), json!(1e300), json!("x"),
    json!("a\"b\\\n\u{1}é"), json!([]), json!([1, 2]), json!({}), json!({"a": 1}),
  ]
}

fn argument_cases() -> Vec<(&'static str, Vec<Value>)> {
  let with = |more: Vec<Value>| anything().into_iter().chain(more).collect::<Vec<_>>();
  let pair = |tag: &str, a: &str, b: &str| {
    vec![
      json!({tag: {a: 1, b: 2}}), json!({tag: {a: 1.5, b: 2}}), json!({tag: {a: 1, b: -2}}),
      json!({tag: {a: 4294967296u64, b: 2}}), json!({tag: {a: "x", b: true}}), json!({tag: {a: 1}}),
      json!({tag: {b: 1}}), json!({tag: {a: 1, b: 2, "c": 3}}), json!({tag: [1, 2]}), json!({tag: [1]}),
      json!({tag: [1, 2, 3]}), json!({tag: []}), json!({tag: null}), json!({tag: "x"}), json!({tag: 7}),
      json!({tag: {a: null, b: 2}}),
    ]
  };
  let sizes: Vec<Value> = [pair("Physical", "width", "height"), pair("Logical", "width", "height")]
    .concat()
    .into_iter()
    .chain([json!("Physical"), json!("physical"), json!({"physical": {}}),
      json!({"Physical": {"width": 1, "height": 2}, "Logical": {"width": 1, "height": 2}})])
    .collect();
  let positions: Vec<Value> = [pair("Physical", "x", "y"), pair("Logical", "x", "y")].concat();
  let points: Vec<Value> = pair("p", "x", "y").into_iter().map(|v| v["p"].clone()).collect();
  let units = |key: &str| {
    vec![
      json!({key: {"Physical": 1}}), json!({key: {"Logical": 1.5}}), json!({key: {"Physical": 1.5}}),
      json!({key: {"Physical": 2147483648u32}}), json!({key: {"Physical": -0.0}}), json!({key: {"Logical": "x"}}),
      json!({key: {"Physical": null}}), json!({key: "Physical"}), json!({key: "x"}), json!({key: {}}),
      json!({key: {"Pixels": 1}}), json!({key: 1}), json!({key: null}),
    ]
  };
  vec![
    ("set_resizable", anything()),
    ("set_title", anything()),
    ("set_theme", anything()),
    ("set_title_bar_style", anything()),
    ("set_cursor_icon", with(vec![json!("NotAllowed"), json!("zoomin"), json!("ZOOMOUT")])),
    ("set_badge_count", anything()),
    ("set_size", with(sizes.clone())),
    ("set_min_size", with(sizes)),
    ("set_position", with(positions)),
    ("set_fullscreen_on_monitor", with(points)),
    ("set_size_constraints", with([units("minWidth"), units("maxHeight"), vec![
      json!({"minWidth": {"Physical": 1}, "minHeight": {"Physical": 2}, "maxWidth": {"Logical": 3}, "maxHeight": {"Logical": 4}}),
      json!([null, {"Physical": 2}, null, null]), json!([null, null, null, null, null]),
    ]].concat())),
    ("set_background_color", with(vec![
      json!("#ff"), json!("#12345678"), json!("fff"), json!([1, 2, 3]), json!([1, 2, 3, 4, 5]), json!([1, 2, 256]),
      json!([1, 2, "x"]), json!({"red": 1, "green": 2, "blue": 3}), json!({"red": 1, "green": 2, "blue": 3, "alpha": 4}),
      json!({"red": 1, "green": 2, "blue": 3, "alpha": null}), json!({"red": 1, "green": 2}),
      json!({"red": 1, "green": 2, "blue": 256}), json!({"red": 1, "green": 2, "blue": 3, "other": 4}),
    ])),
    ("request_user_attention", with(vec![
      json!({"type": "Critical"}), json!({"type": "Informational"}), json!({"type": "critical"}), json!({"type": 1}),
      json!({"type": null}), json!({"type": "Critical", "more": 1}), json!(["Critical"]), json!(["Critical", 1]), json!(["x"]),
    ])),
    ("start_resize_dragging", with(vec![
      json!("West"), json!("west"), json!({"East": null}), json!({"East": 1}), json!({"Up": null}), json!({"East": null, "West": null}),
    ])),
    ("set_progress_bar", with(vec![
      json!({"status": "none"}), json!({"status": "error", "progress": 3}), json!({"status": "Normal"}), json!({"status": 1}),
      json!({"status": null, "progress": null}), json!({"progress": -1}), json!({"progress": 1.5}), json!({"progress": "x"}),
      json!({"status": {"paused": null}}), json!({"desktop_filename": 1}), json!(["normal", 5]), json!(["normal"]), json!(["normal", 5, 6]),
    ])),
    ("set_icon", with(vec![
      json!({"rgba": [1, 2, 3, 4], "width": 1, "height": 1}), json!({"rgba": [1, 2, 3, 4], "width": 1}),
      json!({"rgba": [256], "width": 1, "height": 1}), json!([1, 2, 256]),
    ])),
    ("set_effects", vec![
      json!(true), json!("x"), json!(1), json!([]), json!({}), json!({"effects": null}), json!({"effects": "blur"}),
      json!({"effects": ["nope"]}), json!({"effects": [1]}), json!({"effects": [], "state": "nope"}),
      json!({"effects": [], "radius": "x"}), json!({"effects": [], "color": "#zz"}), json!({"effects": [], "color": {"red": 1}}),
      json!({"effects": [], "interactive": null}), json!({"effects": [], "more": 1}),
    ]),
    ("set_shadow", vec![json!(true), json!("x")]),
  ]
}

fn effects_values() -> Vec<Value> {
  vec![
    json!({"effects": ["blur", "mica"], "state": "active", "radius": 8, "color": [1, 2, 3, 4], "interactive": true}),
    json!({"effects": [], "color": {"red": 1, "green": 2, "blue": 3}}),
    json!({"effects": [], "color": {"red": 1, "green": 2, "blue": 3, "alpha": 4}}),
    json!({"effects": [], "color": "#010203"}),
    json!({"effects": [], "color": null, "radius": null, "state": null}),
    json!({"effects": [{"blur": null}], "state": {"inactive": null}}),
    json!([["blur"], "active", 8.5, [1, 2, 3], true]),
    json!([["blur"], "active", 8.5, [1, 2, 3]]),
    json!([["blur"], "active"]),
  ]
}

fn window_config_values() -> Vec<Value> {
  let mut out = vec![
    json!({}),
    json!({"label": "a", "backgroundColor": {"red": 1, "green": 2, "blue": 3}}),
    json!({"backgroundColor": {"red": 1, "green": 2, "blue": 3, "alpha": 4}, "windowEffects": {"effects": ["blur"], "color": {"red": 9, "green": 8, "blue": 7}}}),
    json!({"nope": 1}),
    json!({"windowClassname": "c", "window-classname": "c"}),
    json!({"minWidth": 1, "min-width": 2}),
    json!({"width": "x", "height": "y"}),
    json!({"preventOverflow": {"width": 1, "height": 2}}),
    json!({"preventOverflow": {"width": 1}}),
    json!({"trafficLightPosition": {"x": 1, "y": 2.5}}),
    json!({"trafficLightPosition": {"x": 1}}),
    json!({"trafficLightPosition": {"x": 1, "y": "b"}}),
    json!({"trafficLightPosition": {"x": 1, "y": 2, "z": 3}}),
    json!({"trafficLightPosition": [1, 2]}),
    json!({"windowEffects": {"radius": 1}}),
    json!({"dataStoreIdentifier": [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15]}),
    json!({"dataStoreIdentifier": [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16]}),
    json!({"dataStoreIdentifier": [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 256]}),
    json!({"proxyUrl": "http://localhost:1"}),
    json!({"scrollBarStyle": "fluentOverlay", "backgroundThrottling": "suspend"}),
    json!({"scrollBarStyle": {"fluentOverlay": null}, "titleBarStyle": "OVERLAY", "theme": "dark"}),
    json!({"url": "https://example.com/a"}),
    json!({"url": "a/b.html"}),
    json!(["a", false]),
  ];
  for field in WINDOW_CONFIG_FIELDS {
    for value in [json!(null), json!(true), json!(1), json!(-1), json!(1.5), json!("x"), json!([]), json!({})] {
      out.push(json!({ *field: value }));
    }
  }
  out
}

const WINDOW_CONFIG_FIELDS: &[&str] = &[
  "label", "create", "url", "userAgent", "user-agent", "dragDropEnabled", "drag-drop-enabled",
  "center", "x", "y", "width", "height", "minWidth", "min-width", "minHeight", "min-height",
  "maxWidth", "max-width", "maxHeight", "max-height", "preventOverflow", "prevent-overflow",
  "resizable", "maximizable", "minimizable", "closable", "title", "fullscreen", "focus",
  "focusable", "transparent", "maximized", "visible", "decorations", "alwaysOnBottom",
  "always-on-bottom", "alwaysOnTop", "always-on-top", "visibleOnAllWorkspaces",
  "visible-on-all-workspaces", "contentProtected", "content-protected", "skipTaskbar",
  "skip-taskbar", "windowClassname", "noRedirectionBitmap", "no-redirection-bitmap", "theme",
  "titleBarStyle", "title-bar-style", "trafficLightPosition", "traffic-light-position",
  "hiddenTitle", "hidden-title", "acceptFirstMouse", "accept-first-mouse", "tabbingIdentifier",
  "tabbing-identifier", "additionalBrowserArgs", "additional-browser-args", "shadow",
  "windowEffects", "window-effects", "incognito", "parent", "proxyUrl", "proxy-url",
  "zoomHotkeysEnabled", "zoom-hotkeys-enabled", "browserExtensionsEnabled",
  "browser-extensions-enabled", "useHttpsScheme", "use-https-scheme", "devtools",
  "backgroundColor", "background-color", "backgroundThrottling", "background-throttling",
  "javascriptDisabled", "javascript-disabled", "allowLinkPreview", "allow-link-preview",
  "disableInputAccessoryView", "disable-input-accessory-view", "disable_input_accessory_view",
  "dataDirectory", "data-directory", "dataStoreIdentifier", "data-store-identifier",
  "scrollBarStyle", "scroll-bar-style", "limitNavigationsToAppBoundDomains",
  "limit-navigations-to-app-bound-domains", "activityName", "activity-name",
  "createdByActivityName", "created-by-activity-name", "requestedBySceneIdentifier",
  "requested-by-scene-identifier", "generalAutofillEnabled", "general-autofill-enabled",
];

fn main() {
  let mut ctx = mock_context(noop_assets());
  for cmd in [
    "get_all_windows",
    "create",
    "scale_factor",
    "inner_position",
    "outer_position",
    "inner_size",
    "outer_size",
    "is_focused",
    "is_resizable",
    "is_visible",
    "is_enabled",
    "title",
    "theme",
    "set_resizable",
    "set_title",
    "show",
    "hide",
    "set_content_protected",
    "set_size",
    "set_min_size",
    "set_max_size",
    "set_position",
    "set_size_constraints",
    "set_focus",
    "set_focusable",
    "set_enabled",
    "set_background_color",
    "set_theme",
    "current_monitor",
    "primary_monitor",
    "monitor_from_point",
    "available_monitors",
    "is_fullscreen",
    "is_minimized",
    "is_maximized",
    "is_decorated",
    "is_maximizable",
    "is_minimizable",
    "is_closable",
    "cursor_position",
    "is_always_on_top",
    "center",
    "request_user_attention",
    "set_maximizable",
    "set_minimizable",
    "set_closable",
    "maximize",
    "unmaximize",
    "minimize",
    "unminimize",
    "set_decorations",
    "set_shadow",
    "set_effects",
    "set_always_on_top",
    "set_always_on_bottom",
    "set_fullscreen",
    "set_fullscreen_on_monitor",
    "set_simple_fullscreen",
    "set_skip_taskbar",
    "set_cursor_grab",
    "set_cursor_visible",
    "set_cursor_icon",
    "set_cursor_position",
    "set_ignore_cursor_events",
    "start_dragging",
    "start_resize_dragging",
    "set_progress_bar",
    "set_badge_count",
    "set_icon",
    "set_visible_on_all_workspaces",
    "set_title_bar_style",
    "toggle_maximize",
    "internal_toggle_maximize",
  ] {
    ctx.runtime_authority_mut().__allow_command(
      format!("plugin:window|{cmd}"),
      tauri_utils::acl::ExecutionContext::Local,
    );
  }
  let app = mock_builder().build(ctx).expect("build mock app");
  let wv = WebviewWindowBuilder::new(&app, "main", Default::default())
    .build()
    .expect("build main webview window");

  let mut lines: Vec<String> = Vec::new();
  let mut rec = |row: Value| {
    lines.push(serde_json::to_string(&row).unwrap());
  };

  // 1. Default WindowConfig snapshot used by WindowBuilder::from_config
  let def_cfg = WindowConfig::default();
  rec(json!({
    "kind": "window_config_default",
    "value": serde_json::to_value(&def_cfg).unwrap(),
  }));

  // 2. WebviewWindowBuilder::from_config (wraps WindowBuilder::from_config) missing parent -> WindowNotFound
  let mut bad_parent = WindowConfig::default();
  bad_parent.label = "child".into();
  bad_parent.parent = Some("nonexistent".into());
  let parent_err = WebviewWindowBuilder::from_config(&app, &bad_parent)
    .and_then(|b| b.build())
    .err()
    .map(|e| e.to_string());
  rec(json!({
    "kind": "from_config_missing_parent",
    "error": parent_err,
  }));

  // 3. Window equality (label only)
  let main_win = app.get_webview_window("main").expect("main window").as_ref().window().clone();
  let main_win2 = wv.as_ref().window().clone();
  let second_win = WebviewWindowBuilder::new(&app, "second", Default::default())
    .title("Second")
    .build()
    .expect("second window")
    .as_ref()
    .window()
    .clone();
  rec(json!({
    "kind": "window_equality",
    "same_label_eq": main_win == main_win2,
    "diff_label_eq": main_win == second_win,
    "main_label": main_win.label(),
    "second_label": second_win.label(),
  }));

  // 4. EffectsBuilder output
  let eff = EffectsBuilder::new()
    .effect(tauri::window::Effect::Blur)
    .effects([tauri::window::Effect::HudWindow])
    .clear_effects()
    .effect(tauri::window::Effect::Mica)
    .state(tauri::window::EffectState::Active)
    .radius(12.5)
    .color(Color(1, 2, 3, 4))
    .interactive(true)
    .build();
  rec(json!({
    "kind": "effects_builder",
    "value": serde_json::to_value(&eff).unwrap(),
  }));

  // 5. Monitor JSON shape (from runtime monitor)
  let rt_mon = tauri_runtime::monitor::Monitor {
    name: Some("Primary".into()),
    size: PhysicalSize::new(1920, 1080),
    position: PhysicalPosition::new(10, 20),
    work_area: tauri_runtime::dpi::PhysicalRect {
      position: PhysicalPosition::new(0, 24),
      size: PhysicalSize::new(1920, 1056),
    },
    scale_factor: 2.0,
  };
  let mon: Monitor = rt_mon.into();
  rec(json!({
    "kind": "monitor_json",
    "value": serde_json::to_value(&mon).unwrap(),
  }));

  // 6. dpi::Size and dpi::Position JSON shapes (externally tagged)
  rec(json!({
    "kind": "dpi_json",
    "size_logical": serde_json::to_value(Size::Logical(LogicalSize::new(800.0, 600.0))).unwrap(),
    "size_physical": serde_json::to_value(Size::Physical(PhysicalSize::new(1600, 1200))).unwrap(),
    "pos_logical": serde_json::to_value(Position::Logical(LogicalPosition::new(12.5, -4.0))).unwrap(),
    "pos_physical": serde_json::to_value(Position::Physical(PhysicalPosition::new(-10, 20))).unwrap(),
    "theme_dark": serde_json::to_value(Theme::Dark).unwrap(),
    "theme_light": serde_json::to_value(Theme::Light).unwrap(),
  }));

  // 7. Window plugin IPC cases (good and bad arguments)
  let ipc_cases: Vec<(&str, &str, InvokeBody)> = vec![
    ("get_all_windows_ok", "plugin:window|get_all_windows", InvokeBody::Json(json!({}))),
    ("scale_factor_ok", "plugin:window|scale_factor", InvokeBody::Json(json!({}))),
    ("scale_factor_empty_label", "plugin:window|scale_factor", InvokeBody::Json(json!({"label": ""}))),
    ("scale_factor_missing_label", "plugin:window|scale_factor", InvokeBody::Json(json!({"label": "nope"}))),
    ("scale_factor_bad_label_type", "plugin:window|scale_factor", InvokeBody::Json(json!({"label": 123}))),
    ("inner_position_ok", "plugin:window|inner_position", InvokeBody::Json(json!({}))),
    ("outer_position_ok", "plugin:window|outer_position", InvokeBody::Json(json!({}))),
    ("inner_size_ok", "plugin:window|inner_size", InvokeBody::Json(json!({}))),
    ("outer_size_ok", "plugin:window|outer_size", InvokeBody::Json(json!({}))),
    ("is_focused_ok", "plugin:window|is_focused", InvokeBody::Json(json!({}))),
    ("is_resizable_ok", "plugin:window|is_resizable", InvokeBody::Json(json!({}))),
    ("is_visible_ok", "plugin:window|is_visible", InvokeBody::Json(json!({}))),
    ("is_enabled_ok", "plugin:window|is_enabled", InvokeBody::Json(json!({}))),
    ("title_ok", "plugin:window|title", InvokeBody::Json(json!({}))),
    ("theme_ok", "plugin:window|theme", InvokeBody::Json(json!({}))),
    ("monitor_from_point_ok", "plugin:window|monitor_from_point", InvokeBody::Json(json!({"x": 10.0, "y": 20.0}))),
    ("monitor_from_point_missing_y", "plugin:window|monitor_from_point", InvokeBody::Json(json!({"x": 10.0}))),
    ("monitor_from_point_bad_x", "plugin:window|monitor_from_point", InvokeBody::Json(json!({"x": "bad", "y": 20.0}))),
    ("set_resizable_ok", "plugin:window|set_resizable", InvokeBody::Json(json!({"value": false}))),
    ("set_resizable_bad", "plugin:window|set_resizable", InvokeBody::Json(json!({"value": "no"}))),
    ("set_resizable_missing", "plugin:window|set_resizable", InvokeBody::Json(json!({}))),
    ("set_resizable_raw", "plugin:window|set_resizable", InvokeBody::Raw(vec![1, 2, 3])),
    ("set_title_ok", "plugin:window|set_title", InvokeBody::Json(json!({"value": "Hello"}))),
    ("set_title_bad", "plugin:window|set_title", InvokeBody::Json(json!({"value": 42}))),
    ("set_size_logical", "plugin:window|set_size", InvokeBody::Json(json!({"value": {"Logical": {"width": 640.0, "height": 480.0}}}))),
    ("set_size_physical", "plugin:window|set_size", InvokeBody::Json(json!({"value": {"Physical": {"width": 640, "height": 480}}}))),
    ("set_size_untagged_rejected", "plugin:window|set_size", InvokeBody::Json(json!({"value": {"width": 640, "height": 480}}))),
    ("set_size_bad_variant", "plugin:window|set_size", InvokeBody::Json(json!({"value": {"Pixels": {"width": 640, "height": 480}}}))),
    ("set_min_size_null", "plugin:window|set_min_size", InvokeBody::Json(json!({"value": null}))),
    ("set_min_size_absent", "plugin:window|set_min_size", InvokeBody::Json(json!({}))),
    ("set_max_size_null", "plugin:window|set_max_size", InvokeBody::Json(json!({"value": null}))),
    ("set_position_logical", "plugin:window|set_position", InvokeBody::Json(json!({"value": {"Logical": {"x": 10.0, "y": -5.0}}}))),
    ("set_position_physical", "plugin:window|set_position", InvokeBody::Json(json!({"value": {"Physical": {"x": 10, "y": -5}}}))),
    ("set_position_untagged_rejected", "plugin:window|set_position", InvokeBody::Json(json!({"value": {"x": 10, "y": 20}}))),
    ("set_background_color_hex3", "plugin:window|set_background_color", InvokeBody::Json(json!({"value": "#f0a"}))),
    ("set_background_color_arr4", "plugin:window|set_background_color", InvokeBody::Json(json!({"value": [1, 2, 3, 4]}))),
    ("set_background_color_obj", "plugin:window|set_background_color", InvokeBody::Json(json!({"value": {"red": 10, "green": 20, "blue": 30}}))),
    ("set_background_color_null", "plugin:window|set_background_color", InvokeBody::Json(json!({"value": null}))),
    ("set_background_color_bad", "plugin:window|set_background_color", InvokeBody::Json(json!({"value": "#zzzzzz"}))),
    ("set_theme_dark_upper", "plugin:window|set_theme", InvokeBody::Json(json!({"value": "DARK"}))),
    ("set_theme_other_is_light", "plugin:window|set_theme", InvokeBody::Json(json!({"value": "sepia"}))),
    ("set_theme_null", "plugin:window|set_theme", InvokeBody::Json(json!({"value": null}))),
    ("set_theme_bad_type", "plugin:window|set_theme", InvokeBody::Json(json!({"value": 1}))),
    ("set_effects_missing_effects", "plugin:window|set_effects", InvokeBody::Json(json!({"value": {"radius": 8.0}}))),
    ("set_title_bar_style_overlay", "plugin:window|set_title_bar_style", InvokeBody::Json(json!({"value": "overlay"}))),
    ("set_title_bar_style_unknown", "plugin:window|set_title_bar_style", InvokeBody::Json(json!({"value": "weird"}))),
    ("set_badge_count_ok", "plugin:window|set_badge_count", InvokeBody::Json(json!({"value": 5}))),
    ("set_badge_count_null", "plugin:window|set_badge_count", InvokeBody::Json(json!({"value": null}))),
    ("set_badge_count_float_rejected", "plugin:window|set_badge_count", InvokeBody::Json(json!({"value": 1.5}))),
    ("set_badge_count_neg_zero_rejected", "plugin:window|set_badge_count", InvokeBody::Json(json!({"value": -0.0}))),
    ("set_progress_bar_ok", "plugin:window|set_progress_bar", InvokeBody::Json(json!({"value": {"status": "normal", "progress": 50}}))),
    ("set_cursor_icon_ok", "plugin:window|set_cursor_icon", InvokeBody::Json(json!({"value": "pointer"}))),
    ("set_cursor_icon_bad", "plugin:window|set_cursor_icon", InvokeBody::Json(json!({"value": "not-a-cursor"}))),
    ("start_resize_dragging_ok", "plugin:window|start_resize_dragging", InvokeBody::Json(json!({"value": "NorthEast"}))),
    ("start_resize_dragging_bad", "plugin:window|start_resize_dragging", InvokeBody::Json(json!({"value": "Up"}))),
    ("request_user_attention_ok", "plugin:window|request_user_attention", InvokeBody::Json(json!({"value": "Critical"}))),
    ("request_user_attention_null", "plugin:window|request_user_attention", InvokeBody::Json(json!({"value": null}))),
    ("create_bad_options", "plugin:window|create", InvokeBody::Json(json!({"options": "nope"}))),
    ("create_bad_label", "plugin:window|create", InvokeBody::Json(json!({"options": {"label": "bad label!"}}))),
    ("create_ok", "plugin:window|create", InvokeBody::Json(json!({"options": {"label": "created-by-plugin", "title": "Created"}}))),
    ("toggle_maximize_ok", "plugin:window|toggle_maximize", InvokeBody::Json(json!({}))),
    ("internal_toggle_maximize_ok", "plugin:window|internal_toggle_maximize", InvokeBody::Json(json!({}))),
  ];

  for (case_id, cmd, body) in ipc_cases {
    rec(ipc_row(&wv, case_id, cmd, body));
  }

  // The same for every kind of argument, with many bad values each, and with the errors verbatim.
  for (cmd, values) in argument_cases() {
    for (i, value) in values.into_iter().enumerate() {
      rec(ipc_row(
        &wv,
        &format!("{cmd}/{i}"),
        &format!("plugin:window|{cmd}"),
        InvokeBody::Json(json!({ "value": value })),
      ));
    }
  }
  for cmd in [
    "is_fullscreen", "is_minimized", "is_maximized", "is_decorated", "is_maximizable",
    "is_minimizable", "is_closable", "is_always_on_top", "cursor_position", "current_monitor",
    "primary_monitor", "available_monitors", "show", "hide", "set_focus", "center", "maximize",
    "unmaximize", "minimize", "unminimize", "start_dragging",
  ] {
    rec(ipc_row(&wv, cmd, &format!("plugin:window|{cmd}"), InvokeBody::Json(json!({}))));
  }
  // Both arguments are decoded before the window is looked up, label first.
  for (i, (cmd, body)) in [
    ("set_title", json!({"label": "missing", "value": 42})),
    ("set_title", json!({"label": "missing", "value": "x"})),
    ("set_title", json!({"label": "missing"})),
    ("set_title", json!({"label": 1, "value": 42})),
    ("set_title", json!({"label": null, "value": "x"})),
    ("set_title", json!({"label": "second", "value": "x"})),
    ("set_title", json!([1, 2])),
    ("set_title", json!("x")),
    ("set_min_size", json!({"label": "missing", "value": 42})),
    ("monitor_from_point", json!({"x": "bad", "y": 20})),
    ("monitor_from_point", json!({"label": "missing", "x": "bad", "y": 20})),
    ("monitor_from_point", json!({"label": "missing", "x": 1, "y": null})),
    ("monitor_from_point", json!({"label": "missing", "x": 1, "y": 2})),
    ("monitor_from_point", json!({"label": 7, "x": "bad", "y": 2})),
    ("set_icon", json!({"label": "missing", "value": true})),
    ("set_icon", json!({"label": "missing", "value": 9})),
    ("create", json!({})),
    ("create", json!({"options": {"label": "missing-parent", "parent": "nope"}})),
    ("create", json!({"options": {"label": "main"}})),
    ("create", json!({"options": {"label": "coloured", "backgroundColor": {"red": 1, "green": 2, "blue": 3}}})),
  ]
  .into_iter()
  .enumerate()
  {
    rec(ipc_row(&wv, &format!("order/{i}"), &format!("plugin:window|{cmd}"), InvokeBody::Json(body)));
  }

  // What serde_json makes of the two config types. set_effects with effects is not called: on macOS
  // it gives the null NSWindow of MockRuntime to window-vibrancy, which crashes.
  for value in effects_values() {
    rec(decode_row::<tauri::utils::config::WindowEffectsConfig>("WindowEffectsConfig", value));
  }
  for value in window_config_values() {
    rec(decode_row::<WindowConfig>("WindowConfig", value));
  }

    // 8. Check windows list after create_ok
  let (ok, wins) = invoke_json(&wv, "plugin:window|get_all_windows", json!({}));
  let mut win_labels: Vec<String> = wins
    .as_array()
    .unwrap_or(&vec![])
    .iter()
    .filter_map(|v| v.as_str().map(str::to_string))
    .collect();
  win_labels.sort();
  rec(json!({
    "kind": "ipc_after_create",
    "ok": ok,
    "labels": win_labels,
  }));

  let out_path = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../window_compare.jsonl");
  let mut file = std::fs::File::create(&out_path).expect("create window_compare.jsonl");
  for line in lines {
    writeln!(file, "{line}").expect("write jsonl line");
  }
  eprintln!("wrote {} lines to {}", std::fs::read_to_string(&out_path).unwrap().lines().count(), out_path.display());
}
