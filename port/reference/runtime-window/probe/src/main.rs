// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//! Takes the unmodified tauri-runtime-wry through the steps of run.go and writes the same trace.
//! It opens windows: see README.md. The two files are kept line for line alike where the languages
//! allow it.

#[cfg(target_os = "macos")]
mod macos;
mod recorder;

use std::{
  borrow::Cow,
  sync::{Arc, Mutex},
  thread::sleep,
  time::Duration,
};

use serde_json::{json, Value};
use tauri_runtime::{
  dpi::{LogicalPosition, LogicalSize, PhysicalPosition, PhysicalSize, Rect},
  webview::{DetachedWebview, PageLoadEvent, PendingWebview, WebviewAttributes},
  window::{DetachedWindow, PendingWindow, RawWindow, WindowBuilder, WindowEvent},
  EventLoopProxy, ExitRequestedEventAction, Result, RunEvent, Runtime, RuntimeHandle,
  RuntimeInitArgs, WebviewDispatch, WindowDispatch,
};
use tauri_runtime_wry::{WindowBuilderWrapper, Wry, WryHandle};
use tauri_utils::config::WebviewUrl;

use recorder::*;

#[cfg(windows)]
mod graphics;
mod states;

type Rt = Wry<String>;
type Window = DetachedWindow<String, Rt>;
type Webview = DetachedWebview<String, Rt>;

<<<<<<< HEAD
/// The third argument asks for the steps of macos.rs.
fn macos_scenario() -> bool {
  cfg!(target_os = "macos") && std::env::args().nth(3).as_deref() == Some("macos")
=======
/// How long nothing may happen before a step is over, and how long to wait at most.
const QUIET: Duration = Duration::from_millis(500);
const PATIENCE: Duration = Duration::from_secs(20);
const WHOLE_RUN: Duration = Duration::from_secs(180);

/// The third argument names the scenario.
fn scenario() -> String {
  std::env::args().nth(3).unwrap_or_else(|| "common".into())
>>>>>>> 4297386fc4e027b83f73ed6af1e1922643197702
}

fn page(path: &str) -> String {
  let name = path.trim_start_matches('/').trim_end_matches(".html");
  format!(
    "<!doctype html><title>{name}</title><body>{name}<script>window.ipc.postMessage('loaded {name}')</script>"
  )
}

fn address(file: &str) -> String {
  if cfg!(windows) {
    format!("http://probe.localhost/{file}")
  } else {
    format!("probe://localhost/{file}")
  }
}

<<<<<<< HEAD
=======
struct Trace {
  steps: Vec<Value>,
  name: String,
  events: Vec<Value>,
  last: Instant,
  facts: BTreeMap<String, Value>,
  complete: bool,
}

#[derive(Clone)]
struct Recorder(Arc<Mutex<Trace>>);

impl Recorder {
  fn event(&self, name: &str, data: Value) {
    let mut t = self.0.lock().unwrap();
    t.last = Instant::now();
    let mut event = Map::new();
    event.insert("name".into(), name.into());
    if !data.is_null() {
      event.insert("data".into(), data);
    }
    t.events.push(event.into());
  }

  fn fact<T: Into<Value>>(&self, name: &str, value: Result<T>) {
    let value = value.map_or_else(|_| "(error)".into(), Into::into);
    self.0.lock().unwrap().facts.insert(name.into(), value);
  }

  /// Ends the step and begins the next.
  fn cut(&self, next: &str) {
    let mut t = self.0.lock().unwrap();
    let (events, facts) = (std::mem::take(&mut t.events), std::mem::take(&mut t.facts));
    let name = std::mem::replace(&mut t.name, next.into());
    let step = json!({"name": name, "streams": {"host": events}, "facts": facts, "millis": 0});
    t.steps.push(step);
    t.last = Instant::now();
  }

  /// Waits for the event, and then until nothing more happens.
  fn settle(&self, event: Option<(&str, Value)>) {
    let begin = Instant::now();
    while begin.elapsed() < PATIENCE {
      sleep(Duration::from_millis(20));
      let t = self.0.lock().unwrap();
      let seen = event.as_ref().is_none_or(|(name, data)| {
        t.events.iter().any(|e| e["name"] == *name && (data.is_null() || e["data"] == *data))
      });
      if seen && t.last.elapsed() > QUIET {
        return;
      }
    }
    self.event("the probe gave up waiting", Value::Null);
  }

  fn save(&self) {
    let t = self.0.lock().unwrap();
    let run = std::env::args().nth(2).and_then(|n| n.parse().ok()).unwrap_or(1);
    let id = format!("tauri-{}-{run}", std::process::id());
    let trace = json!({
      "format": 2, "runtime": "tauri", "os": std::env::consts::OS.replace("macos", "darwin"),
      "scenario": if scenario() == "common" { "runtime-window".into() } else { format!("runtime-window-{}", scenario()) }, "run": run, "runId": id, "recording": id, "build": "tauri",
      "steps": t.steps, "complete": t.complete,
    });
    let file = std::env::args().nth(1).expect("the file to write");
    std::fs::write(file, serde_json::to_string_pretty(&trace).unwrap() + "\n").unwrap();
  }
}

>>>>>>> 4297386fc4e027b83f73ed6af1e1922643197702
fn pair(a: impl Into<Value>, b: impl Into<Value>) -> Value {
  json!([a.into(), b.into()])
}

fn window_event(event: &WindowEvent) -> (&'static str, Value) {
  match event {
    WindowEvent::Resized(s) => ("Resized", pair(s.width, s.height)),
    WindowEvent::Moved(p) => ("Moved", pair(p.x, p.y)),
    WindowEvent::CloseRequested { .. } => ("CloseRequested", Value::Null),
    WindowEvent::Destroyed => ("Destroyed", Value::Null),
    WindowEvent::Focused(f) => ("Focused", (*f).into()),
    WindowEvent::ScaleFactorChanged { scale_factor, .. } => ("ScaleFactorChanged", (*scale_factor).into()),
    WindowEvent::ThemeChanged(t) => ("ThemeChanged", t.to_string().into()),
    _ => ("other", Value::Null),
  }
}

fn pending_webview(rec: &Recorder, label: &str, file: &str) -> PendingWebview<String, Rt> {
  let mut p = PendingWebview::new(WebviewAttributes::new(WebviewUrl::default()), label).unwrap();
  p.url = address(file);
  let r = rec.clone();
  p.register_uri_scheme_protocol("probe", move |label, request, respond| {
    r.event("protocol", json!({"label": label, "method": request.method().as_str(), "uri": request.uri().to_string()}));
    let body = page(request.uri().path()).into_bytes();
    respond(http::Response::builder().header("Content-Type", "text/html").body(Cow::Owned(body)).unwrap());
  });
  let r = rec.clone();
  p.ipc_handler = Some(Box::new(move |webview: Webview, request| {
    r.event("ipc", json!({"label": webview.label, "body": request.body(), "uri": request.uri().to_string()}));
    if request.body() == "close me" {
      r.event("close returned", webview_window_close().into());
    }
  }));
  let (r, l) = (rec.clone(), label.to_string());
  p.navigation_handler = Some(Box::new(move |url| {
    r.event("navigation", json!({"label": l, "url": url.to_string()}));
    !url.path().contains("forbidden")
  }));
  let (r, l) = (rec.clone(), label.to_string());
  p.on_page_load_handler = Some(Box::new(move |url, event| {
    let event = match event {
      PageLoadEvent::Started => "started",
      PageLoadEvent::Finished => "finished",
    };
    r.event("page load", json!({"label": l, "url": url.to_string(), "event": event}));
  }));
  let (r, l) = (rec.clone(), label.to_string());
  p.document_title_changed_handler = Some(Box::new(move |title| {
    r.event("title", json!({"label": l, "title": title}));
  }));
  p
}

/// The window that a page closes from inside its message handler.
static CLOSE: Mutex<Option<Box<dyn Fn() -> bool + Send>>> = Mutex::new(None);

fn webview_window_close() -> bool {
  CLOSE.lock().unwrap().take().is_some_and(|close| close())
}

fn listen(rec: &Recorder, window: &Window) {
  let (r, l) = (rec.clone(), window.label.clone());
  window.dispatcher.on_window_event(move |event| {
    let (name, _) = window_event(event);
    if matches!(event, WindowEvent::CloseRequested { .. } | WindowEvent::Destroyed) {
      r.event("listener", json!({"label": l, "event": name}));
    }
  });
}

fn window_facts(rec: &Recorder, w: &Window) {
  let (d, l) = (&w.dispatcher, &w.label);
  let fact = |name: &str, value: Result<Value>| rec.fact(&format!("{l}.{name}"), value);
  fact("title", d.title().map(Into::into));
  fact("scale", d.scale_factor().map(Into::into));
  fact("inner size", d.inner_size().map(|s| pair(s.width, s.height)));
  fact("outer size", d.outer_size().map(|s| pair(s.width, s.height)));
  fact("inner position", d.inner_position().map(|p| pair(p.x, p.y)));
  fact("outer position", d.outer_position().map(|p| pair(p.x, p.y)));
  fact("fullscreen", d.is_fullscreen().map(Into::into));
  fact("minimized", d.is_minimized().map(Into::into));
  fact("maximized", d.is_maximized().map(Into::into));
  fact("decorated", d.is_decorated().map(Into::into));
  fact("resizable", d.is_resizable().map(Into::into));
  fact("maximizable", d.is_maximizable().map(Into::into));
  fact("minimizable", d.is_minimizable().map(Into::into));
  fact("closable", d.is_closable().map(Into::into));
  fact("visible", d.is_visible().map(Into::into));
  fact("enabled", d.is_enabled().map(Into::into));
  fact("always on top", d.is_always_on_top().map(Into::into));
  fact("theme", d.theme().map(|t| t.to_string().into()));
  fact("monitor", d.current_monitor().map(|m| m.map_or(Value::Null, |m| {
    json!([m.position.x, m.position.y, m.size.width, m.size.height, m.scale_factor,
      m.work_area.position.x, m.work_area.position.y, m.work_area.size.width, m.work_area.size.height])
  })));
}

fn webview_facts(rec: &Recorder, name: &str, w: &Webview) {
  let d = &w.dispatcher;
  rec.fact(&format!("{name}.url"), d.url());
  rec.fact(&format!("{name}.position"), d.position().map(|p| pair(p.x, p.y)));
  rec.fact(&format!("{name}.size"), d.size().map(|s| pair(s.width, s.height)));
}

type NoHook = fn(RawWindow);

/// What the application does, on a thread of its own.
fn script(rec: Recorder, handle: WryHandle<String>, main: Window) {
  let page = main.webview.as_ref().map(|w| &w.webview);
  let loaded = |name: &str, label: &str, file: &str| {
    ("ipc", json!({"label": label, "body": format!("loaded {name}"), "uri": address(file)}))
  };
  let ok = |name: &str, r: Result<()>| rec.fact(name, r.map(|()| "ok"));

  if cfg!(target_os = "linux") && !with_webkitgtk() { rec.settle(None); } else { rec.settle(Some(loaded("first", "main", "first.html"))); }
  window_facts(&rec, &main);
  if let Some(page) = page { webview_facts(&rec, "main page", page); }
  rec.cut("setters");

  let d = &main.dispatcher;
  ok("set title", d.set_title("Second"));
  ok("set size", d.set_size(LogicalSize::new(500.0, 400.0).into()));
  if cfg!(target_os = "linux") { rec.settle(None); }
  ok("set position", d.set_position(LogicalPosition::new(120.0, 90.0).into()));
  ok("set min size", d.set_min_size(Some(LogicalSize::new(300.0, 200.0).into())));
  ok("set maximizable", d.set_maximizable(false));
  ok("set minimizable", d.set_minimizable(false));
  ok("set always on top", d.set_always_on_top(true));
  rec.settle(None);
  window_facts(&rec, &main);
  if let Some(page) = page { webview_facts(&rec, "main page", page); }
  if cfg!(target_os = "linux") {
    ok("disable", d.set_enabled(false));
    rec.fact("enabled after disable", d.is_enabled());
    ok("enable", d.set_enabled(true));
    ok("center", d.center());
    rec.settle(None);
    rec.fact("centered", d.outer_position().map(|p| pair(p.x, p.y)));
  }
  rec.cut("main thread");

  let (r, h) = (rec.clone(), handle.clone());
  ok("run", handle.run_on_main_thread(move || {
    r.event("task 1 begins", Value::Null);
    let inner = r.clone();
    let result = h.run_on_main_thread(move || inner.event("task 2", Value::Null));
    r.event("task 1 ends", result.is_ok().into());
  }));
  let r = rec.clone();
  ok("run again", handle.run_on_main_thread(move || r.event("task 3", Value::Null)));
  ok("user event", handle.create_proxy().send_event("hello".to_string()));
  rec.settle(Some(("UserEvent", "hello".into())));
  if let Some(page) = page {
    rec.cut("scripts");

    let r = rec.clone();
    ok("eval", page.dispatcher.eval_script_with_callback("[1 + 1, document.title]", move |result| {
      r.event("result", result.into());
    }));
    ok("post", page.dispatcher.eval_script("window.ipc.postMessage('evaluated')"));
    rec.settle(Some(("result", Value::Null)));
    rec.settle(Some(("ipc", json!({"label": "main", "body": "evaluated", "uri": address("first.html")}))));
    rec.cut("navigation");

    ok("forbidden", page.dispatcher.navigate(address("forbidden.html").parse().unwrap()));
    rec.settle(Some(("navigation", json!({"label": "main", "url": address("forbidden.html")}))));
    ok("navigate", page.dispatcher.navigate(address("second.html").parse().unwrap()));
    rec.settle(Some(loaded("second", "main", "second.html")));
    webview_facts(&rec, "main page", page);
  }
  rec.cut("window from the main thread");

  // Made inside a task of the main thread, as tauri does in a command.
  let (tx, rx) = std::sync::mpsc::channel();
  let (r, h) = (rec.clone(), handle.clone());
  ok("run", handle.run_on_main_thread(move || {
    let builder = WindowBuilderWrapper::new().title("Other").inner_size(420.0, 300.0).position(200.0, 150.0);
    let made = h.create_window(PendingWindow::new(builder, "other").unwrap(), None::<NoHook>);
    r.event("create returned", made.is_ok().into());
    let _ = tx.send(made);
  }));
  let mut other = rx.recv().unwrap().unwrap();
  listen(&rec, &other);
  rec.settle(None);
  window_facts(&rec, &other);
  if page.is_some() {
    rec.cut("child web view");

    let mut p = pending_webview(&rec, "child", "child.html");
    p.webview_attributes.bounds = Some(Rect {
      position: LogicalPosition::new(20.0, 10.0).into(),
      size: LogicalSize::new(200.0, 150.0).into(),
    });
    p.webview_attributes.auto_resize = true;
    let child = other.dispatcher.create_webview(p).unwrap();
    rec.settle(Some(loaded("child", "child", "child.html")));
    webview_facts(&rec, "child", &child);
    ok("resize", other.dispatcher.set_size(LogicalSize::new(840.0, 600.0).into()));
    rec.settle(None);
    rec.fact("child.position after", child.dispatcher.position().map(|p: PhysicalPosition<i32>| pair(p.x, p.y)));
    rec.fact("child.size after", child.dispatcher.size().map(|s: PhysicalSize<u32>| pair(s.width, s.height)));
    rec.cut("reparent");

    ok("bounds", child.dispatcher.set_bounds(Rect {
      position: PhysicalPosition::new(30, 40).into(),
      size: PhysicalSize::new(120, 110).into(),
    }));
    ok("hide", child.dispatcher.hide());
    ok("show", child.dispatcher.show());
    ok("reparent", child.dispatcher.reparent(main.id));
    rec.settle(None);
    webview_facts(&rec, "child", &child);
    ok("post", child.dispatcher.eval_script("window.ipc.postMessage('still here')"));
    rec.settle(Some(("ipc", json!({"label": "child", "body": "still here", "uri": address("child.html")}))));
    ok("close child", child.dispatcher.close());
    rec.settle(None);
    webview_facts(&rec, "child", &child);
  }
  rec.cut("close other");

  // The first request is refused by the application, see main.
  ok("close", other.dispatcher.close());
  rec.settle(Some(("listener", json!({"label": "other", "event": "CloseRequested"}))));
  rec.fact("other.title", other.dispatcher.title());
  ok("close again", other.dispatcher.close());
  rec.settle(Some(("listener", json!({"label": "other", "event": "Destroyed"}))));
  rec.fact("other.title after", other.dispatcher.title());
  rec.cut("close inside a callback");

  let (r, w) = (rec.clone(), main.clone());
  *CLOSE.lock().unwrap() = Some(Box::new(move || {
    let closed = w.dispatcher.close().is_ok();
    // The request waits for the loop, so the window is still there.
    r.event("title inside", w.dispatcher.title().unwrap_or_else(|_| "(error)".into()).into());
    closed
  }));
  if let Some(page) = page {
    ok("post", page.dispatcher.eval_script("window.ipc.postMessage('close me')"));
  } else {
    let r = rec.clone();
    ok("post", handle.run_on_main_thread(move || r.event("close returned", webview_window_close().into())));
  }
  rec.settle(Some(("ExitRequested", Value::Null)));
  rec.fact("main.title after", main.dispatcher.title());
  if let Some(page) = page { rec.fact("main page.url after", page.dispatcher.url()); }
  rec.cut("destroy a late window");

  let builder = WindowBuilderWrapper::new().title("Late").inner_size(300.0, 200.0).visible(false);
  let mut pending = PendingWindow::new(builder, "late").unwrap();
  if !cfg!(target_os = "linux") || with_webkitgtk() { pending.set_webview(pending_webview(&rec, "late", "late.html")); }
  let late = handle.create_window(pending, None::<NoHook>).unwrap();
  listen(&rec, &late);
  if cfg!(target_os = "linux") && !with_webkitgtk() { rec.settle(None); } else { rec.settle(Some(loaded("late", "late", "late.html"))); }
  rec.fact("late.visible", late.dispatcher.is_visible());
  ok("destroy", late.dispatcher.destroy());
  rec.settle(Some(("ExitRequested", Value::Null)));
  #[cfg(windows)]
  graphics::step(&rec, &handle);
  rec.cut("exit");

  ok("exit", handle.request_exit(7));
}

fn with_webkitgtk() -> bool {
  cfg!(target_os = "linux") && std::env::var("GOURI_PROBE_WEBKITGTK").as_deref() == Ok("1")
}

fn main() {
  if std::env::var("GOURI_GUI_TESTS").as_deref() != Ok("1") {
    eprintln!("this opens windows: set GOURI_GUI_TESTS=1 on a machine that is made for it");
    std::process::exit(2);
  }
  let steps = match scenario().as_str() {
    "common" | "macos" => script,
    // On Linux the windows have no web view so far.
    "states" if !cfg!(target_os = "linux") => states::script,
    other => {
      eprintln!("there is no scenario {other:?}");
      std::process::exit(2);
    }
  };
  let rec = Recorder::new(if macos_scenario() {
    "runtime-window-macos"
  } else if scenario() == "states" {
    "runtime-window-states"
  } else if with_webkitgtk() {
    "runtime-window-webkitgtk"
  } else {
    "runtime-window"
  });
  let r = rec.clone();
  std::thread::spawn(move || {
    sleep(WHOLE_RUN);
    r.cut("the run took too long");
    r.save();
    std::process::exit(3);
  });

  let mut args = RuntimeInitArgs::default();
  #[cfg(target_os = "linux")]
  { args.app_id = Some("org.example.RuntimeProbe".into()); }
  let runtime = Rt::new(args).unwrap();
  let builder = WindowBuilderWrapper::new().title("First").inner_size(640.0, 480.0).position(60.0, 80.0);
  #[cfg(target_os = "macos")]
  let builder = if macos_scenario() { macos::first_window(builder) } else { builder };
  let mut pending = PendingWindow::new(builder, "main").unwrap();
  if !cfg!(target_os = "linux") || with_webkitgtk() { pending.set_webview(pending_webview(&rec, "main", "first.html")); }
  let r = rec.clone();
  let window = runtime
    .create_window(pending, Some(move |_raw: RawWindow| {
      #[cfg(windows)]
      states::MAIN.store(_raw.hwnd, std::sync::atomic::Ordering::SeqCst);
      #[cfg(target_os = "linux")]
      {
        // gtk_window is a non-null reference in RawWindow.
        r.fact("GTK window", Ok(true));
        r.fact("default box", Ok(_raw.default_vbox.is_some()));
      }
      r.event("after window creation", Value::Null)
    }))
    .unwrap();
  listen(&rec, &window);

  let (r, handle) = (rec.clone(), runtime.handle());
<<<<<<< HEAD
  let mut start = Some(move || std::thread::spawn(move || {
    #[cfg(target_os = "macos")]
    if macos_scenario() {
      return macos::script(r, handle, window);
    }
    script(r, handle, window)
  }));
=======
  let mut start = Some(move || std::thread::spawn(move || steps(r, handle, window)));
>>>>>>> 4297386fc4e027b83f73ed6af1e1922643197702
  let r = rec.clone();
  let mut refused = false;
  let code = runtime.run_return(move |event| match event {
    RunEvent::Ready => {
      r.event("Ready", Value::Null);
      if let Some(start) = start.take() {
        start();
      }
    }
    RunEvent::WindowEvent { label, event } => {
      let (name, value) = window_event(&event);
      r.event("WindowEvent", json!({"label": label, "event": name, "value": value}));
      if let WindowEvent::CloseRequested { signal_tx } = event {
        if label == "other" && !refused {
          refused = true;
          signal_tx.send(true).unwrap();
        }
      }
    }
    RunEvent::ExitRequested { code, tx } => {
      r.event("ExitRequested", code.map_or(Value::Null, Into::into));
      if code.is_none() {
        tx.send(ExitRequestedEventAction::Prevent).unwrap();
      }
    }
    RunEvent::UserEvent(event) => r.event("UserEvent", event.into()),
    RunEvent::Exit => r.event("Exit", Value::Null),
    RunEvent::Resumed => r.event("Resumed", Value::Null),
    _ => {}
  });
  rec.fact("exit code", Ok(code));
  rec.cut("");
  rec.0.lock().unwrap().complete = true;
  rec.save();
}
