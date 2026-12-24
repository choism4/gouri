// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//! The scenario "macos": what only macOS has. The steps are those of run_macos.go, line for line.

use std::sync::mpsc::channel;

use objc2::{
  class, msg_send,
  runtime::{AnyClass, AnyObject},
  Encode, Encoding,
};
use tauri_runtime::ActivationPolicy;
use tauri_utils::{config::Color, Theme, TitleBarStyle};

use super::*;

#[repr(C)]
#[derive(Clone, Copy)]
struct Point {
  x: f64,
  y: f64,
}
#[repr(C)]
#[derive(Clone, Copy)]
struct Extent {
  width: f64,
  height: f64,
}
#[repr(C)]
#[derive(Clone, Copy)]
struct Area {
  origin: Point,
  size: Extent,
}
unsafe impl Encode for Point {
  const ENCODING: Encoding = Encoding::Struct("CGPoint", &[f64::ENCODING, f64::ENCODING]);
}
unsafe impl Encode for Extent {
  const ENCODING: Encoding = Encoding::Struct("CGSize", &[f64::ENCODING, f64::ENCODING]);
}
unsafe impl Encode for Area {
  const ENCODING: Encoding = Encoding::Struct("CGRect", &[Point::ENCODING, Extent::ENCODING]);
}

fn area(a: Area) -> Value {
  json!([a.origin.x, a.origin.y, a.size.width, a.size.height])
}

/// What AppKit says about the window of the web view, on the main thread.
unsafe fn native(webview: *mut AnyObject, window: *mut AnyObject) -> Vec<(&'static str, Value)> {
  let mut out = Vec::new();
  let first: *mut AnyObject = msg_send![window, firstResponder];
  let view: &AnyClass = class!(NSView);
  out.push(("first responder", if first.is_null() {
    "none"
  } else if first == webview {
    "page"
  } else if first == window {
    "window"
  } else if msg_send![first, isKindOfClass: view] {
    "other view"
  } else {
    "other"
  }.into()));
  let flag: bool = msg_send![window, isKeyWindow];
  out.push(("key", flag.into()));
  let flag: bool = msg_send![window, canBecomeKeyWindow];
  out.push(("can become key", flag.into()));
  let flag: bool = msg_send![window, titlebarAppearsTransparent];
  out.push(("transparent title bar", flag.into()));
  let flag: bool = msg_send![window, hasShadow];
  out.push(("shadow", flag.into()));
  let n: isize = msg_send![window, titleVisibility];
  out.push(("title visibility", (n as i64).into()));
  let n: isize = msg_send![window, level];
  out.push(("level", (n as i64).into()));
  let n: usize = msg_send![window, styleMask];
  out.push(("style mask", (n as u64).into()));
  let n: usize = msg_send![window, collectionBehavior];
  out.push(("collection behavior", (n as u64).into()));
  let n: usize = msg_send![window, sharingType];
  out.push(("sharing", (n as u64).into()));
  let sheet: *mut AnyObject = msg_send![window, attachedSheet];
  out.push(("sheet", (!sheet.is_null()).into()));
  let content: *mut AnyObject = msg_send![window, contentView];
  let frame: Area = msg_send![content, frame];
  out.push(("content view", area(frame)));
  let frame: Area = msg_send![webview, frame];
  out.push(("page view", area(frame)));
  for (name, kind) in [("close button", 0usize), ("minimize button", 1), ("zoom button", 2)] {
    let button: *mut AnyObject = msg_send![window, standardWindowButton: kind];
    if button.is_null() {
      out.push((name, Value::Null));
      continue;
    }
    let bounds: Area = msg_send![button, bounds];
    let none: *mut AnyObject = std::ptr::null_mut();
    let place: Area = msg_send![button, convertRect: bounds, toView: none];
    let enabled: bool = msg_send![button, isEnabled];
    let hidden: bool = msg_send![button, isHidden];
    out.push((name, json!([area(place), enabled, hidden])));
  }
  let app: *mut AnyObject = msg_send![class!(NSApplication), sharedApplication];
  let n: isize = msg_send![app, activationPolicy];
  out.push(("activation policy", (n as i64).into()));
  let flag: bool = msg_send![app, isHidden];
  out.push(("application hidden", flag.into()));
  let dock: *mut AnyObject = msg_send![app, dockTile];
  let label: *mut AnyObject = msg_send![dock, badgeLabel];
  out.push(("badge", if label.is_null() {
    Value::Null
  } else {
    let text: *const std::ffi::c_char = msg_send![label, UTF8String];
    std::ffi::CStr::from_ptr(text).to_string_lossy().into_owned().into()
  }));
  out
}

fn facts(rec: &Recorder, w: &Window) {
  window_facts(rec, w);
  let (tx, rx) = channel();
  let page = &w.webview.as_ref().unwrap().webview;
  let sent = page.dispatcher.with_webview(move |v| {
    let v = v.downcast::<tauri_runtime_wry::Webview>().unwrap();
    let _ = tx.send(unsafe { native(v.webview.cast(), v.ns_window.cast()) });
  });
  match (sent, rx.recv()) {
    (Ok(()), Ok(values)) => {
      for (name, value) in values {
        rec.fact(&format!("{}.{name}", w.label), Ok(value));
      }
    }
    _ => rec.fact(&format!("{}.native", w.label), Ok("(error)")),
  }
}

pub fn first_window(builder: WindowBuilderWrapper) -> WindowBuilderWrapper {
  builder
    .title_bar_style(TitleBarStyle::Overlay)
    .hidden_title(true)
    .traffic_light_position(LogicalPosition::new(20.0, 30.0))
}

type Step<'a> = (&'a str, u64, Box<dyn Fn() -> Result<()> + 'a>);

/// What the application does, on a thread of its own.
pub fn script(rec: Recorder, handle: WryHandle<String>, main: Window) {
  let loaded = |label: &str, file: &str| {
    ("ipc", json!({"label": label, "body": format!("loaded {}", file.trim_end_matches(".html")), "uri": address(file)}))
  };
  rec.settle(Some(loaded("main", "first.html")));
  facts(&rec, &main);

  let d = &main.dispatcher;
  let page = &main.webview.as_ref().unwrap().webview.dispatcher;
  // Name, the milliseconds that an animation takes, and the call.
  let steps: Vec<Step> = vec![
    ("title", 0, Box::new(|| d.set_title("Second"))),
    ("not resizable", 0, Box::new(|| d.set_resizable(false))),
    ("resizable", 0, Box::new(|| d.set_resizable(true))),
    ("not minimizable", 0, Box::new(|| d.set_minimizable(false))),
    ("minimizable", 0, Box::new(|| d.set_minimizable(true))),
    ("not closable", 0, Box::new(|| d.set_closable(false))),
    ("closable", 0, Box::new(|| d.set_closable(true))),
    ("not maximizable", 0, Box::new(|| d.set_maximizable(false))),
    ("maximizable", 0, Box::new(|| d.set_maximizable(true))),
    ("focus the page", 0, Box::new(|| page.set_focus())),
    ("undecorated", 0, Box::new(|| d.set_decorations(false))),
    ("decorated", 0, Box::new(|| d.set_decorations(true))),
    ("transparent bar", 0, Box::new(|| d.set_title_bar_style(TitleBarStyle::Transparent))),
    ("visible bar", 0, Box::new(|| d.set_title_bar_style(TitleBarStyle::Visible))),
    ("overlay bar", 0, Box::new(|| d.set_title_bar_style(TitleBarStyle::Overlay))),
    ("traffic lights", 0, Box::new(|| d.set_traffic_light_position(LogicalPosition::new(12.0, 18.0).into()))),
    ("size", 0, Box::new(|| d.set_size(LogicalSize::new(500.0, 400.0).into()))),
    ("focus the page again", 0, Box::new(|| page.set_focus())),
    ("maximize", 1000, Box::new(|| d.maximize())),
    ("unmaximize", 1000, Box::new(|| d.unmaximize())),
    ("fullscreen", 3000, Box::new(|| d.set_fullscreen(true))),
    ("leave fullscreen", 3000, Box::new(|| d.set_fullscreen(false))),
    ("simple fullscreen", 1000, Box::new(|| d.set_simple_fullscreen(true))),
    ("leave simple fullscreen", 1000, Box::new(|| d.set_simple_fullscreen(false))),
    ("minimize", 1500, Box::new(|| d.minimize())),
    ("unminimize", 1500, Box::new(|| d.unminimize())),
    ("hide", 0, Box::new(|| d.hide())),
    ("show", 0, Box::new(|| d.show())),
    ("focus", 0, Box::new(|| d.set_focus())),
    ("no shadow", 0, Box::new(|| d.set_shadow(false))),
    ("shadow", 0, Box::new(|| d.set_shadow(true))),
    ("on top", 0, Box::new(|| d.set_always_on_top(true))),
    ("at the bottom", 0, Box::new(|| d.set_always_on_bottom(true))),
    ("in the middle", 0, Box::new(|| d.set_always_on_bottom(false))),
    ("all workspaces", 0, Box::new(|| d.set_visible_on_all_workspaces(true))),
    ("one workspace", 0, Box::new(|| d.set_visible_on_all_workspaces(false))),
    ("protected", 0, Box::new(|| d.set_content_protected(true))),
    ("not protected", 0, Box::new(|| d.set_content_protected(false))),
    ("disabled", 1000, Box::new(|| d.set_enabled(false))),
    ("enabled", 1000, Box::new(|| d.set_enabled(true))),
    ("not focusable", 0, Box::new(|| d.set_focusable(false))),
    ("focusable", 0, Box::new(|| d.set_focusable(true))),
    ("badge count", 0, Box::new(|| d.set_badge_count(Some(3), None))),
    ("badge label", 0, Box::new(|| d.set_badge_label(Some("new".into())))),
    ("no badge", 0, Box::new(|| d.set_badge_label(None))),
    ("dark", 0, Box::new(|| d.set_theme(Some(Theme::Dark)))),
    ("theme of the system", 0, Box::new(|| d.set_theme(None))),
    ("background", 0, Box::new(|| d.set_background_color(Some(Color(10, 20, 30, 255))))),
    ("center", 0, Box::new(|| d.center())),
    ("accessory", 1000, Box::new(|| handle.set_activation_policy(ActivationPolicy::Accessory))),
    ("regular", 1000, Box::new(|| handle.set_activation_policy(ActivationPolicy::Regular))),
    ("application hidden", 1000, Box::new(|| handle.hide())),
    ("application shown", 1000, Box::new(|| handle.show())),
  ];
  for (name, millis, call) in steps {
    rec.cut(name);
    rec.fact("call", call().map(|()| "ok"));
    match name {
      "minimize" => rec.until("minimized", || d.is_minimized()),
      "unminimize" => rec.until("not minimized", || d.is_minimized().map(|minimized| !minimized)),
      _ => {}
    }
    sleep(Duration::from_millis(millis));
    rec.settle(None);
    facts(&rec, &main);
  }

  // How a window begins.
  let new = || WindowBuilderWrapper::new().inner_size(420.0, 300.0).position(200.0, 150.0);
  let builders = vec![
    ("plain", 0, new()),
    ("centered", 0, new().center()),
    ("undecorated", 0, new().decorations(false)),
    ("transparent-bar", 0, new().title_bar_style(TitleBarStyle::Transparent)),
    ("fullscreen", 3000, new().fullscreen(true)),
    ("maximized", 1000, new().maximized(true)),
    ("fixed", 0, new().resizable(false).minimizable(false)),
    ("unfocused", 0, new().focused(false)),
  ];
  for (label, millis, builder) in builders {
    rec.cut(&format!("window {label}"));
    let mut pending = PendingWindow::new(builder, label).unwrap();
    pending.set_webview(pending_webview(&rec, label, "second.html"));
    let w = handle.create_window(pending, None::<NoHook>).unwrap();
    listen(&rec, &w);
    rec.settle(Some(loaded(label, "second.html")));
    sleep(Duration::from_millis(millis));
    rec.settle(None);
    facts(&rec, &w);
    rec.cut(&format!("window {label} ends"));
    rec.fact("call", w.dispatcher.destroy().map(|()| "ok"));
    rec.settle(Some(("listener", json!({"label": label, "event": "Destroyed"}))));
    if label == "fullscreen" {
      // Its space goes away with an animation, and only then the first window gets the focus.
      sleep(Duration::from_millis(3000));
      rec.settle(None);
    }
  }

  // The red button.
  rec.cut("close button");
  let sent = page.with_webview(|v| {
    let v = v.downcast::<tauri_runtime_wry::Webview>().unwrap();
    let (window, none): (*mut AnyObject, *mut AnyObject) = (v.ns_window.cast(), std::ptr::null_mut());
    unsafe { let () = msg_send![window, performClose: none]; }
  });
  rec.fact("call", sent.map(|()| "ok"));
  rec.settle(Some(("ExitRequested", Value::Null)));
  rec.cut("exit");
  rec.fact("exit", handle.request_exit(7).map(|()| "ok"));
}
