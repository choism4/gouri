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
  window::{Color, EffectsBuilder, Monitor, ProgressBarState},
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

fn main() {
  let mut ctx = mock_context(noop_assets());
  for cmd in [
    "plugin:window|get_all_windows",
    "plugin:window|create",
    "plugin:window|scale_factor",
    "plugin:window|inner_position",
    "plugin:window|outer_position",
    "plugin:window|inner_size",
    "plugin:window|outer_size",
    "plugin:window|is_focused",
    "plugin:window|is_resizable",
    "plugin:window|is_visible",
    "plugin:window|is_enabled",
    "plugin:window|title",
    "plugin:window|theme",
    "plugin:window|monitor_from_point",
    "plugin:window|set_resizable",
    "plugin:window|set_title",
    "plugin:window|set_size",
    "plugin:window|set_min_size",
    "plugin:window|set_max_size",
    "plugin:window|set_position",
    "plugin:window|set_background_color",
    "plugin:window|set_theme",
    "plugin:window|set_effects",
    "plugin:window|set_title_bar_style",
    "plugin:window|set_badge_count",
    "plugin:window|set_progress_bar",
    "plugin:window|set_cursor_icon",
    "plugin:window|start_resize_dragging",
    "plugin:window|request_user_attention",
    "plugin:window|toggle_maximize",
    "plugin:window|internal_toggle_maximize",
  ] {
    ctx.runtime_authority_mut().__allow_command(
      cmd.to_string(),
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
  let mut ipc_cases: Vec<(&str, &str, InvokeBody)> = vec![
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

  // Check WindowEffectsConfig deserialization directly (MockRuntime returns a
  // null native NSWindow handle, so calling apply_vibrancy via set_effects
  // with non-null effects crashes inside window-vibrancy on macOS).
  let eff_cfg_ok = serde_json::from_value::<tauri::utils::config::WindowEffectsConfig>(json!({
    "effects": ["blur"],
    "state": "active",
    "radius": 8.0,
    "color": [1, 2, 3, 4],
    "interactive": true
  }))
  .is_ok();
  rec(json!({
    "kind": "ipc_serde_only",
    "case": "set_effects_ok",
    "cmd": "plugin:window|set_effects",
    "ok": eff_cfg_ok,
  }));

  let eff_cfg_null_ok =
    serde_json::from_value::<Option<tauri::utils::config::WindowEffectsConfig>>(Value::Null)
      .is_ok();
  rec(json!({
    "kind": "ipc_serde_only",
    "case": "set_effects_null",
    "cmd": "plugin:window|set_effects",
    "ok": eff_cfg_null_ok,
  }));
  // Check ProgressBarState deserialization explicitly
  let _ = serde_json::from_value::<ProgressBarState>(json!({"status": "normal", "progress": 50})).unwrap();

  for (case_id, cmd, body) in ipc_cases.drain(..) {
    let (ok, val) = invoke_win(&wv, cmd, body);
    rec(json!({
      "kind": "ipc",
      "case": case_id,
      "cmd": cmd,
      "ok": ok,
      "value": val,
    }));
  }

  let _ = invoke_json(&wv, "plugin:window|get_all_windows", json!({}));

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
