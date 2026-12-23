// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//! Records the answers of tauri-runtime. It makes no event loop and no window.

use std::{collections::BTreeMap, fmt::Write as _, fs, path::PathBuf};

use serde::{de::DeserializeOwned, Serialize};
use serde_json::{json, Value};
use tauri_runtime::{
  dpi::{LogicalPosition, LogicalRect, LogicalSize, PhysicalPosition, PhysicalRect, PhysicalSize, PixelUnit, Rect},
  webview::{PageLoadEvent, PendingWebview, PermissionKind, PermissionResponse, ScrollBarStyle, WebviewAttributes},
  window::{is_label_valid, CursorIcon, WindowId, WindowSizeConstraints},
  ActivationPolicy, DeviceEventFilter, Error, ExitRequestedEventAction, ProgressBarState, ProgressBarStatus,
  ResizeDirection, RuntimeInitArgs, UserAttentionType,
};
use tauri_utils::config::{BackgroundThrottlingPolicy, Color, WebviewUrl, WindowConfig, WindowEffectsConfig};

type Pending = PendingWebview<(), tauri_runtime_wry::Wry<()>>;

fn attributes(a: &WebviewAttributes) -> Value {
  json!({
    "url": a.url,
    "userAgent": a.user_agent,
    "initializationScripts": a.initialization_scripts.iter().map(|s| json!([s.script, s.for_main_frame_only])).collect::<Vec<_>>(),
    "dataDirectory": a.data_directory,
    "dragDropHandlerEnabled": a.drag_drop_handler_enabled,
    "clipboard": a.clipboard,
    "acceptFirstMouse": a.accept_first_mouse,
    "additionalBrowserArgs": a.additional_browser_args,
    "windowEffects": a.window_effects,
    "incognito": a.incognito,
    "transparent": a.transparent,
    "focus": a.focus,
    "bounds": a.bounds,
    "autoResize": a.auto_resize,
    "proxyUrl": a.proxy_url.as_ref().map(|u| u.as_str()),
    "zoomHotkeysEnabled": a.zoom_hotkeys_enabled,
    "browserExtensionsEnabled": a.browser_extensions_enabled,
    "extensionsPath": a.extensions_path,
    "dataStoreIdentifier": a.data_store_identifier,
    "useHttpsScheme": a.use_https_scheme,
    "devtools": a.devtools,
    "backgroundColor": a.background_color,
    "trafficLightPosition": a.traffic_light_position,
    "backgroundThrottling": a.background_throttling,
    "javascriptDisabled": a.javascript_disabled,
    "allowLinkPreview": a.allow_link_preview,
    "scrollBarStyle": a.scroll_bar_style as i32,
    "generalAutofillEnabled": a.general_autofill_enabled,
    "webviewConfiguration": a.webview_configuration.is_some(),
  })
}

fn pending(p: &Pending) -> Value {
  json!({
    "label": p.label,
    "attributes": attributes(&p.webview_attributes),
    "uriSchemeProtocols": p.uri_scheme_protocols.len(),
    "url": p.url,
    "handlers": [
      p.ipc_handler.is_some(),
      p.navigation_handler.is_some(),
      p.new_window_handler.is_some(),
      p.document_title_changed_handler.is_some(),
      p.web_resource_request_handler.is_some(),
      p.on_page_load_handler.is_some(),
      p.download_handler.is_some(),
      p.permission_request_handler.is_some(),
      p.on_web_content_process_terminate_handler.is_some(),
    ],
  })
}

/// The attributes after each setter, one after the other.
fn setters() -> Vec<Value> {
  let mut steps = Vec::new();
  let mut a = WebviewAttributes::new(WebviewUrl::App("index.html".into()));
  macro_rules! step {
    ($method:ident $(, $arg:expr)*) => {
      a = a.$method($($arg),*);
      steps.push(json!([stringify!($method), attributes(&a)]));
    };
  }
  step!(user_agent, "agent");
  step!(initialization_script, "one");
  step!(initialization_script_on_all_frames, "two");
  step!(initialization_script, "three");
  step!(data_directory, PathBuf::from("data"));
  step!(disable_drag_drop_handler);
  step!(enable_clipboard_access);
  step!(accept_first_mouse, true);
  step!(additional_browser_args, "--flag");
  step!(window_effects, serde_json::from_str::<WindowEffectsConfig>(r##"{"effects":["blur"],"state":"inactive","radius":1.5,"color":"#010203"}"##).unwrap());
  step!(incognito, true);
  step!(transparent, true);
  step!(focused, false);
  step!(auto_resize);
  step!(proxy_url, "http://localhost:1".parse().unwrap());
  step!(zoom_hotkeys_enabled, true);
  step!(browser_extensions_enabled, true);
  step!(use_https_scheme, true);
  step!(devtools, Some(false));
  step!(background_color, Color(1, 2, 3, 4));
  step!(traffic_light_position, PhysicalPosition::new(5, -6).into());
  step!(allow_link_preview, false);
  step!(limit_navigations_to_app_bound_domains, true);
  step!(background_throttling, Some(BackgroundThrottlingPolicy::Throttle));
  step!(scroll_bar_style, ScrollBarStyle::Default);
  step!(general_autofill_enabled, false);
  step!(devtools, None);
  step!(background_throttling, None);
  steps
}

fn decode<T: DeserializeOwned>(inputs: &Value, show: impl Fn(T) -> Value) -> Vec<Value> {
  inputs
    .as_array()
    .unwrap()
    .iter()
    .map(|input| {
      let input = input.as_str().unwrap();
      match serde_json::from_str::<T>(input) {
        Ok(v) => json!([input, true, show(v)]),
        Err(_) => json!([input, false, null]),
      }
    })
    .collect()
}

fn text<T: Serialize>(v: &T) -> String {
  serde_json::to_string(v).unwrap()
}

fn cause() -> Box<dyn std::error::Error + Send + Sync> {
  "cause".into()
}

fn main() {
  let cases: Value = serde_json::from_str(include_str!("../cases.json")).unwrap();
  let mut out = BTreeMap::<&str, Value>::new();

  let new = |label: &str| Pending::new(WebviewAttributes::new(WebviewUrl::default()), label);
  let rect = Rect::default();
  let args = RuntimeInitArgs::default();
  let RuntimeInitArgs {} = args; // it has no field on macOS
  out.insert(
    "defaults",
    json!({
      "WebviewAttributes": attributes(&WebviewAttributes::new(WebviewUrl::default())),
      "PendingWebview": pending(&new("main").ok().unwrap()),
      "ScrollBarStyle": ScrollBarStyle::default() as i32,
      "DeviceEventFilter": DeviceEventFilter::default() as i32,
      "CursorIcon": CursorIcon::default() as i32,
      "PermissionResponse": PermissionResponse::default() as i32,
      "WindowSizeConstraints": text(&WindowSizeConstraints::default()),
      "Rect": text(&rect),
      "PhysicalRect": text(&PhysicalRect::<i32, u32>::default()),
      "LogicalRect": text(&LogicalRect::<f64, f64>::default()),
    }),
  );
  out.insert("setters", json!(setters()));

  let configs: Vec<Value> = cases["configs"]
    .as_array()
    .unwrap()
    .iter()
    .map(|c| {
      let config: WindowConfig = serde_json::from_value(c.clone()).unwrap();
      json!([c.to_string(), attributes(&WebviewAttributes::from(&config))])
    })
    .collect();
  out.insert("configs", json!(configs));

  let labels: Vec<Value> = cases["labels"]
    .as_array()
    .unwrap()
    .iter()
    .map(|l| {
      let l = l.as_str().unwrap();
      json!([l, is_label_valid(l), new(l).err().map(|e| e.to_string())])
    })
    .collect();
  out.insert("labels", json!(labels));

  // Every character on its own, through the function of the crate.
  let mut ranges: Vec<[u32; 2]> = Vec::new();
  for c in '\0'..=char::MAX {
    if !is_label_valid(c.encode_utf8(&mut [0; 4])) || "-/:_".contains(c) {
      continue;
    }
    match ranges.last_mut() {
      Some(r) if r[1] + 1 == c as u32 => r[1] = c as u32,
      _ => ranges.push([c as u32, c as u32]),
    }
  }
  let mut table = String::from(
    "// Copyright 2019-2024 Tauri Programme within The Commons Conservancy\n\
     // SPDX-License-Identifier: Apache-2.0\n\
     // SPDX-License-Identifier: MIT\n\
     //\n\
     // Code generated by testdata/recorder. DO NOT EDIT.\n\n\
     package tauriruntime\n\n\
     // alphanumericRanges are the characters that Rust calls alphanumeric, first and last of each range.\n\
     var alphanumericRanges = [...][2]rune{\n",
  );
  for line in ranges.chunks(6) {
    let line: Vec<String> = line.iter().map(|r| format!("{{0x{:X}, 0x{:X}}}", r[0], r[1])).collect();
    writeln!(table, "\t{},", line.join(", ")).unwrap();
  }
  table.push_str("}\n");
  out.insert("unicodeVersion", json!(char::UNICODE_VERSION));
  out.insert("alphanumericCount", json!(ranges.iter().map(|r| r[1] - r[0] + 1).sum::<u32>()));

  out.insert(
    "errors",
    json!({
      "CreateWebview": Error::CreateWebview(cause()).to_string(),
      "CreateWindow": Error::CreateWindow.to_string(),
      "InvalidWindowLabel": Error::InvalidWindowLabel.to_string(),
      "FailedToSendMessage": Error::FailedToSendMessage.to_string(),
      "FailedToReceiveMessage": Error::FailedToReceiveMessage.to_string(),
      "Json": Error::from(serde_json::from_str::<u8>("x").unwrap_err()).to_string(),
      "InvalidIcon": Error::InvalidIcon(cause()).to_string(),
      "FailedToGetMonitor": Error::FailedToGetMonitor.to_string(),
      "FailedToGetCursorPosition": Error::FailedToGetCursorPosition.to_string(),
      "InvalidHeaderName": Error::from(http::HeaderName::from_bytes(b"a b").unwrap_err()).to_string(),
      "InvalidHeaderValue": Error::from(http::HeaderValue::from_bytes(b"\n").unwrap_err()).to_string(),
      "InvalidStatusCode": Error::from(http::StatusCode::from_u16(1).unwrap_err()).to_string(),
      "InvalidMethod": Error::from(http::Method::from_bytes(b"a b").unwrap_err()).to_string(),
      "EventLoopClosed": Error::EventLoopClosed.to_string(),
      "InvalidProxyUrl": Error::InvalidProxyUrl.to_string(),
      "WindowNotFound": Error::WindowNotFound.to_string(),
      "FailedToRemoveDataStore": Error::FailedToRemoveDataStore.to_string(),
      "WebviewRuntimeNotInstalled": Error::WebviewRuntimeNotInstalled.to_string(),
    }),
  );
  let (tx, rx) = std::sync::mpsc::channel::<bool>();
  drop(rx);
  out.insert("sendError", json!(tx.send(true).unwrap_err().to_string()));
  out.insert(
    "labelPanic",
    json!(std::panic::catch_unwind(|| tauri_runtime::window::assert_label_is_valid("a b"))
      .unwrap_err()
      .downcast_ref::<&str>()
      .unwrap()),
  );

  use PermissionKind::*;
  let kinds = [
    Microphone, Camera, Geolocation, Notifications, ClipboardRead, DisplayCapture, Midi, Sensors, MediaKeySystemAccess,
    LocalFonts, WindowManagement, PointerLock, AutomaticDownloads, FileSystemAccess, Autoplay, Other,
  ];
  out.insert("permissionKinds", json!(kinds.map(|k| json!([k as i32, k.to_string()])).to_vec()));
  let responses = [PermissionResponse::Allow, PermissionResponse::Deny, PermissionResponse::Default];
  out.insert("permissionResponses", json!(responses.map(|r| json!([r as i32, r.to_string()]))));
  out.insert(
    "order",
    json!({
      "PageLoadEvent": [PageLoadEvent::Started as i32, PageLoadEvent::Finished as i32],
      "ActivationPolicy": [ActivationPolicy::Regular as i32, ActivationPolicy::Accessory as i32, ActivationPolicy::Prohibited as i32],
      "ExitRequestedEventAction": [ExitRequestedEventAction::Prevent as i32],
    }),
  );
  let ids = [WindowId::from(0), WindowId::from(1), WindowId::from(u32::MAX)];
  out.insert("windowIdOrder", json!([ids[0] < ids[1], ids[1] < ids[2], ids[1] == WindowId::from(1)]));

  let d = &cases["decode"];
  out.insert(
    "decode",
    json!({
      "CursorIcon": decode(&d["CursorIcon"], |v: CursorIcon| json!(v as i32)),
      "ProgressBarStatus": decode(&d["ProgressBarStatus"], |v: ProgressBarStatus| json!(v as i32)),
      "ProgressBarState": decode(&d["ProgressBarState"], |v: ProgressBarState| {
        json!([v.status.map(|s| s as i32), v.progress, v.desktop_filename])
      }),
      "UserAttentionType": decode(&d["UserAttentionType"], |v: UserAttentionType| json!(v as i32)),
      "DeviceEventFilter": decode(&d["DeviceEventFilter"], |v: DeviceEventFilter| json!(v as i32)),
      "ResizeDirection": decode(&d["ResizeDirection"], |v: ResizeDirection| json!(v as i32)),
      "WindowSizeConstraints": decode(&d["WindowSizeConstraints"], |v: WindowSizeConstraints| json!(text(&v))),
    }),
  );

  // Floats go by their bits, so that the comparison does not depend on how they are read.
  let encode: Vec<Value> = cases["floats"]
    .as_array()
    .unwrap()
    .iter()
    .map(|f| f.as_f64().unwrap())
    .chain([f64::NAN, f64::INFINITY, f64::NEG_INFINITY, -0.0])
    .map(|f| {
      let logical = Rect { position: LogicalPosition::new(f, -f).into(), size: LogicalSize::new(f, 1.0).into() };
      let constraints = WindowSizeConstraints { min_width: Some(PixelUnit::Logical(f.into())), ..Default::default() };
      let rect = LogicalRect { position: LogicalPosition::new(f, -f), size: LogicalSize::new(f, 1.0) };
      json!([f.to_bits().to_string(), text(&logical), text(&constraints), text(&rect)])
    })
    .collect();
  out.insert("encodeLogical", json!(encode));
  let encode: Vec<Value> = [(0, 0), (-1, 7), (i32::MIN, u32::MAX), (i32::MAX, 1)]
    .iter()
    .map(|&(p, s)| {
      let physical = Rect { position: PhysicalPosition::new(p, 1).into(), size: PhysicalSize::new(s, 2).into() };
      let constraints = WindowSizeConstraints { max_height: Some(PixelUnit::Physical(p.into())), ..Default::default() };
      let rect = PhysicalRect { position: PhysicalPosition::new(p, 1), size: PhysicalSize::new(s, 2) };
      json!([p, s, text(&physical), text(&constraints), text(&rect)])
    })
    .collect();
  out.insert("encodePhysical", json!(encode));

  fs::create_dir_all("out").unwrap();
  fs::write("out/recording.json", serde_json::to_string_pretty(&out).unwrap() + "\n").unwrap();
  fs::write("out/alphanumeric_table.go", table).unwrap();
}
