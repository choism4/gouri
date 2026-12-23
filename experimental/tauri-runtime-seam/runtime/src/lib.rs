// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Adapted from tauri-runtime-wry 2.12.5, src/lib.rs: the public surface and the
// event ordering are upstream's; the native work is replaced by host calls.

//! EXPERIMENT: `tauri-runtime-wry` without tao and wry.
//!
//! Patched in with `[patch.crates-io]`, it makes `tauri::Wry` a client of a Go
//! process that owns the application object, the event loop, every window and
//! every webview. App code keeps compiling against the stock `tauri` crate.

#[cfg(not(any(target_os = "macos", windows)))]
compile_error!("the Go-hosted runtime prototype covers macOS and Windows only");

mod builder;
mod compat;
mod host;
mod webview;

pub use builder::WindowBuilderWrapper;
pub use compat::{
  Context, Message, Plugin, PluginBuilder, TaoWindowBuilder, TaoWindowId, Window, WindowMessage,
};
pub use host::{GuestTable, HostTable, gouri_runtime_attach};
pub use webview::Webview;

use std::{
  collections::HashMap,
  fmt,
  sync::{
    Arc, Mutex, Weak,
    atomic::{AtomicBool, AtomicI32, AtomicU32, Ordering},
    mpsc::channel,
  },
};

use host::{HostEvent, get, on_main, post, send, unsupported};
use raw_window_handle::{DisplayHandle, HandleError, RawWindowHandle, WindowHandle};
use serde::Deserialize;
use serde_json::{Value, json};
#[cfg(target_os = "macos")]
use tauri_runtime::ActivationPolicy;
use tauri_runtime::{
  Cookie, DeviceEventFilter, Error, EventLoopProxy, ExitRequestedEventAction, Icon,
  ProgressBarState, ResizeDirection, Result, RunEvent, Runtime, RuntimeHandle, RuntimeInitArgs,
  UserAttentionType, UserEvent, WebviewDispatch, WebviewEventId, WindowDispatch, WindowEventId,
  dpi::{PhysicalPosition, PhysicalRect, PhysicalSize, Position, Rect, Size},
  monitor::Monitor,
  webview::{DetachedWebview, PageLoadEvent, PendingWebview},
  window::{
    CursorIcon, DetachedWindow, DetachedWindowWebview, PendingWindow, RawWindow, WebviewEvent,
    WindowEvent, WindowId, WindowSizeConstraints,
  },
};
use tauri_utils::{Theme, config::Color};
use url::Url;

type Callback<T> = Box<dyn FnMut(RunEvent<T>)>;
type WindowEventHandler = Box<dyn Fn(&WindowEvent) + Send>;
type Listeners = Arc<Mutex<HashMap<WindowEventId, WindowEventHandler>>>;

/// Version of the system webview.
pub fn webview_version() -> std::result::Result<String, String> {
  get(json!({ "op": "webview_version" })).map_err(|e| e.to_string())
}

#[derive(Clone)]
struct WindowEntry {
  label: String,
  listeners: Listeners,
}

/// State shared by the runtime, its handles and its dispatchers.
struct Core<T: UserEvent> {
  /// Main thread only; taken out while it runs, so it is never re-entered.
  callback: Mutex<Option<MainThreadCell<Callback<T>>>>,
  windows: Mutex<HashMap<WindowId, WindowEntry>>,
  next_id: AtomicU32,
  exiting: AtomicBool,
  exit_code: AtomicI32,
}

struct MainThreadCell<C>(C);
// SAFETY: only `Core::fire` and `Wry::run_return` touch the value, on the main thread.
unsafe impl<C> Send for MainThreadCell<C> {}

impl<T: UserEvent> Core<T> {
  fn next_id(&self) -> u32 {
    self.next_id.fetch_add(1, Ordering::Relaxed)
  }

  /// Delivers one event. The task queue never nests, so neither does this.
  fn fire(&self, event: RunEvent<T>) {
    let taken = self.callback.lock().unwrap().take();
    if let Some(mut callback) = taken {
      (callback.0)(event);
      *self.callback.lock().unwrap() = Some(callback);
    }
  }

  fn find(&self, label: &str) -> Option<(WindowId, WindowEntry)> {
    let windows = self.windows.lock().unwrap();
    let (id, entry) = windows.iter().find(|(_, w)| w.label == label)?;
    Some((*id, entry.clone()))
  }

  fn window_event(&self, label: &str, event: WindowEvent) {
    let Some((_, entry)) = self.find(label) else {
      return;
    };
    self.fire(RunEvent::WindowEvent {
      label: entry.label,
      event: event.clone(),
    });
    for handler in entry.listeners.lock().unwrap().values() {
      handler(&event);
    }
  }

  /// tauri-runtime-wry `on_close_requested`: listeners first, then the app, and
  /// the window goes unless one of them prevented it.
  fn close_requested(&self, label: &str) {
    let Some((_, entry)) = self.find(label) else {
      return;
    };
    let (tx, rx) = channel();
    for handler in entry.listeners.lock().unwrap().values() {
      handler(&WindowEvent::CloseRequested {
        signal_tx: tx.clone(),
      });
    }
    self.fire(RunEvent::WindowEvent {
      label: entry.label.clone(),
      event: WindowEvent::CloseRequested { signal_tx: tx },
    });
    if !matches!(rx.try_recv(), Ok(true)) {
      let _ = send(json!({ "op": "destroy", "label": entry.label }));
    }
  }

  fn destroyed(&self, label: &str) {
    let Some((id, _)) = self.find(label) else {
      return;
    };
    self.window_event(label, WindowEvent::Destroyed);
    host::remove_webview(label);
    let last = {
      let mut windows = self.windows.lock().unwrap();
      windows.remove(&id);
      windows.is_empty()
    };
    if last {
      self.exit_requested(None);
    }
  }

  fn exit_requested(&self, code: Option<i32>) {
    let (tx, rx) = channel();
    self.fire(RunEvent::ExitRequested { code, tx });
    if !matches!(rx.try_recv(), Ok(ExitRequestedEventAction::Prevent)) {
      self.exit(code.unwrap_or(0));
    }
  }

  /// tao `LoopDestroyed`: `RunEvent::Exit` runs while the windows still exist.
  fn exit(&self, code: i32) {
    if self.exiting.swap(true, Ordering::SeqCst) {
      return;
    }
    self.exit_code.store(code, Ordering::SeqCst);
    self.fire(RunEvent::Exit);
    let _ = send(json!({ "op": "quit" }));
  }

  fn handle(&self, event: HostEvent) {
    match event {
      HostEvent::Resized {
        label,
        width,
        height,
      } => self.window_event(
        &label,
        WindowEvent::Resized(PhysicalSize::new(width, height)),
      ),
      HostEvent::Focused { label, focused } => {
        self.window_event(&label, WindowEvent::Focused(focused))
      }
      HostEvent::ScaleFactor {
        label,
        scale,
        width,
        height,
      } => self.window_event(
        &label,
        WindowEvent::ScaleFactorChanged {
          scale_factor: scale,
          new_inner_size: PhysicalSize::new(width, height),
        },
      ),
      HostEvent::CloseRequested { label } => self.close_requested(&label),
      HostEvent::Destroyed { label } => self.destroyed(&label),
      HostEvent::PageLoad {
        label,
        url,
        finished,
      } => {
        let hooks = host::webview(&label);
        if let (Some(handler), Ok(url)) = (
          hooks.as_ref().and_then(|h| h.page_load.as_ref()),
          url.parse(),
        ) {
          handler(
            url,
            if finished {
              PageLoadEvent::Finished
            } else {
              PageLoadEvent::Started
            },
          );
        }
      }
      HostEvent::Reopen { visible } => {
        #[cfg(target_os = "macos")]
        self.fire(RunEvent::Reopen {
          has_visible_windows: visible,
        });
        #[cfg(not(target_os = "macos"))]
        let _ = visible;
      }
      HostEvent::Opened { urls } => {
        #[cfg(target_os = "macos")]
        self.fire(RunEvent::Opened {
          urls: urls.iter().filter_map(|u| u.parse().ok()).collect(),
        });
        #[cfg(not(target_os = "macos"))]
        drop(urls);
      }
      HostEvent::Terminate => self.exit(0),
    }
  }
}

/// Queues a loop event behind everything already pending, like a tao proxy.
fn post_event<T: UserEvent>(
  core: &Arc<Core<T>>,
  f: impl FnOnce(&Core<T>) + Send + 'static,
) -> Result<()> {
  let core = core.clone();
  post(move || {
    if !core.exiting.load(Ordering::SeqCst) {
      f(&core);
    }
  })
}

struct LoopEvents<T: UserEvent>(Weak<Core<T>>);

impl<T: UserEvent> host::EventSink for LoopEvents<T> {
  fn host_event(&self, event: HostEvent) {
    if let Some(core) = self.0.upgrade() {
      let _ = post_event(&core, |core| core.handle(event));
    }
  }
}

macro_rules! opaque_debug {
  ($($name:ident),*) => {$(
    impl<T: UserEvent> fmt::Debug for $name<T> {
      fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct(stringify!($name)).finish_non_exhaustive()
      }
    }
  )*};
}
opaque_debug!(
  EventProxy,
  Wry,
  WryHandle,
  WryWindowDispatcher,
  WryWebviewDispatcher
);

#[derive(Clone)]
pub struct EventProxy<T: UserEvent>(Arc<Core<T>>);

impl<T: UserEvent> EventLoopProxy<T> for EventProxy<T> {
  fn send_event(&self, event: T) -> Result<()> {
    post_event(&self.0, |core| core.fire(RunEvent::UserEvent(event)))
      .map_err(|_| Error::EventLoopClosed)
  }
}

/// The Tauri [`Runtime`]. Same name as upstream, so `tauri::Wry` and every default
/// type parameter keep meaning the same type to app code.
pub struct Wry<T: UserEvent> {
  core: Arc<Core<T>>,
}

#[derive(Clone)]
pub struct WryHandle<T: UserEvent> {
  core: Arc<Core<T>>,
}

impl<T: UserEvent> WryHandle<T> {
  pub fn create_tao_window<F: FnOnce() -> (String, TaoWindowBuilder) + Send + 'static>(
    &self,
    _f: F,
  ) -> Result<Weak<Window>> {
    unsupported("create_tao_window")
  }

  pub fn window_id(&self, window_id: TaoWindowId) -> WindowId {
    match window_id.0 {}
  }

  pub fn send_event(&self, message: Message<T>) -> Result<()> {
    match message {
      Message::UserEvent(event) => EventProxy(self.core.clone()).send_event(event),
      Message::Window(..) => unsupported("WindowMessage"),
    }
  }

  pub fn plugin<P: PluginBuilder<T> + 'static>(&mut self, _plugin: P)
  where
    <P as PluginBuilder<T>>::Plugin: Send,
  {
    log::error!("tauri-runtime-wry plugins observe tao events and do not run on the Go host");
  }
}

#[derive(Deserialize)]
struct Xy<N> {
  x: N,
  y: N,
}

#[derive(Deserialize)]
struct Wh {
  width: u32,
  height: u32,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct Area {
  position: Xy<i32>,
  size: Wh,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct HostMonitor {
  name: Option<String>,
  position: Xy<i32>,
  size: Wh,
  work_area: Area,
  scale_factor: f64,
}

impl From<HostMonitor> for Monitor {
  fn from(m: HostMonitor) -> Self {
    Self {
      name: m.name,
      size: PhysicalSize::new(m.size.width, m.size.height),
      position: PhysicalPosition::new(m.position.x, m.position.y),
      work_area: PhysicalRect {
        position: PhysicalPosition::new(m.work_area.position.x, m.work_area.position.y),
        size: PhysicalSize::new(m.work_area.size.width, m.work_area.size.height),
      },
      scale_factor: m.scale_factor,
    }
  }
}

fn monitor(op: Value) -> Result<Option<Monitor>> {
  Ok(get::<Option<HostMonitor>>(op)?.map(Into::into))
}

fn monitors() -> Result<Vec<Monitor>> {
  let list: Option<Vec<HostMonitor>> = get(json!({ "op": "available_monitors" }))?;
  Ok(
    list
      .unwrap_or_default()
      .into_iter()
      .map(Into::into)
      .collect(),
  )
}

fn point(op: Value) -> Result<PhysicalPosition<i32>> {
  get::<Xy<i32>>(op).map(|p| PhysicalPosition::new(p.x, p.y))
}

fn extent(op: Value) -> Result<PhysicalSize<u32>> {
  get::<Wh>(op).map(|s| PhysicalSize::new(s.width, s.height))
}

fn cursor() -> Result<PhysicalPosition<f64>> {
  get::<Xy<f64>>(json!({ "op": "cursor_position" })).map(|p| PhysicalPosition::new(p.x, p.y))
}

fn theme_name(theme: Option<Theme>) -> &'static str {
  match theme {
    None => "",
    Some(Theme::Dark) => "dark",
    Some(_) => "light",
  }
}

fn size_op(op: &str, label: &str, size: Size) -> Value {
  let (w, h, logical) = match size {
    Size::Physical(s) => (s.width.into(), s.height.into(), false),
    Size::Logical(s) => (s.width, s.height, true),
  };
  json!({ "op": op, "label": label, "x": w, "y": h, "logical": logical })
}

/// Attributes the prototype does not forward, so nothing is dropped silently.
fn ignored_webview_attributes<T: UserEvent>(
  pending: &PendingWebview<T, Wry<T>>,
) -> Vec<&'static str> {
  let a = &pending.webview_attributes;
  [
    (a.data_directory.is_some(), "data_directory"),
    (a.incognito, "incognito"),
    (a.proxy_url.is_some(), "proxy_url"),
    (
      a.additional_browser_args.is_some(),
      "additional_browser_args",
    ),
    (a.window_effects.is_some(), "window_effects"),
    (a.bounds.is_some(), "bounds"),
    (a.zoom_hotkeys_enabled, "zoom_hotkeys_enabled"),
    (a.browser_extensions_enabled, "browser_extensions_enabled"),
    (a.data_store_identifier.is_some(), "data_store_identifier"),
    (a.use_https_scheme, "use_https_scheme"),
    (a.javascript_disabled, "javascript_disabled"),
    (a.devtools == Some(true), "devtools"),
    (
      a.initialization_scripts
        .iter()
        .any(|s| !s.for_main_frame_only),
      "initialization scripts in subframes",
    ),
    (pending.new_window_handler.is_some(), "new_window_handler"),
    (
      pending.document_title_changed_handler.is_some(),
      "document_title_changed_handler",
    ),
    (pending.download_handler.is_some(), "download_handler"),
    (
      pending.permission_request_handler.is_some(),
      "permission_request_handler",
    ),
  ]
  .into_iter()
  .filter_map(|(set, name)| set.then_some(name))
  .collect()
}

/// Builds the window natively. Main thread only.
fn build_window<T: UserEvent, F: Fn(RawWindow) + Send + 'static>(
  label: &str,
  builder: WindowBuilderWrapper,
  webview: Option<PendingWebview<T, Wry<T>>>,
  after_window_creation: Option<F>,
) -> std::result::Result<(), String> {
  let mut ignored = builder.ignored().to_vec();
  #[cfg(windows)]
  let icon = builder.icon_ref().cloned();
  let mut op = builder.into_json(label);
  op["op"] = "create_window".into();
  // The Go runtime always pairs a window with a webview.
  let mut pending = webview.ok_or("windows without a webview are not supported")?;
  ignored.extend(ignored_webview_attributes(&pending));
  if !ignored.is_empty() {
    log::warn!("window {label}: attributes not forwarded to the Go host: {ignored:?}");
  }

  let attributes = &pending.webview_attributes;
  let options = &mut op["options"];
  options["url"] = pending.url.clone().into();
  options["acceptFirstMouse"] = attributes.accept_first_mouse.into();
  options["dragDropEnabled"] = attributes.drag_drop_handler_enabled.into();
  if let Some(user_agent) = &attributes.user_agent {
    options["userAgent"] = user_agent.clone().into();
  }
  if let Some(policy) = &attributes.background_throttling {
    options["backgroundThrottling"] = json!(policy);
  }
  if let Some(color) = attributes.background_color {
    options["backgroundColor"] = builder::hex(color).into();
  }
  op["scripts"] = attributes
    .initialization_scripts
    .iter()
    .map(|s| s.script.as_str())
    .collect();
  op["schemes"] = pending.uri_scheme_protocols.keys().cloned().collect();

  // Before creation: the page may request its first resource while it is built.
  host::set_webview(
    label,
    host::WebviewHooks {
      protocols: std::mem::take(&mut pending.uri_scheme_protocols),
      navigation: pending.navigation_handler.take(),
      page_load: pending.on_page_load_handler.take(),
    },
  );
  let created = host::call(&op)?;
  #[cfg(windows)]
  if let Some((rgba, width, height)) = icon {
    host::call(&json!({
      "op": "set_icon", "label": label, "rgba": rgba, "x": width, "y": height
    }))?;
  }
  if let Some(handler) = after_window_creation {
    #[cfg(not(windows))]
    let _ = &created;
    handler(RawWindow {
      #[cfg(windows)]
      hwnd: created["handle"].as_i64().unwrap_or_default() as isize,
      _marker: &std::marker::PhantomData,
    });
  }
  Ok(())
}

impl<T: UserEvent> WryHandle<T> {
  fn new_window<F: Fn(RawWindow) + Send + 'static>(
    &self,
    pending: PendingWindow<T, Wry<T>>,
    after_window_creation: Option<F>,
  ) -> Result<DetachedWindow<T, Wry<T>>> {
    let PendingWindow {
      label,
      window_builder,
      webview,
    } = pending;
    let id = WindowId::from(self.core.next_id());
    let listeners = Listeners::default();
    let entry = WindowEntry {
      label: label.clone(),
      listeners: listeners.clone(),
    };
    self.core.windows.lock().unwrap().insert(id, entry);

    let detached_webview = webview.as_ref().map(|w| DetachedWindowWebview {
      webview: DetachedWebview {
        label: w.label.clone(),
        dispatcher: WryWebviewDispatcher {
          core: self.core.clone(),
          label: label.clone(),
        },
      },
      use_https_scheme: w.webview_attributes.use_https_scheme,
    });

    // Like upstream, creation is queued when called off the main thread and a
    // failure there is only logged; on the main thread it is returned.
    let core = self.core.clone();
    let failed = Arc::new(AtomicBool::new(false));
    let failure = failed.clone();
    let name = label.clone();
    on_main(move || {
      if let Err(e) = build_window(&name, window_builder, webview, after_window_creation) {
        log::error!("creating window {name} failed: {e}");
        host::remove_webview(&name);
        core.windows.lock().unwrap().remove(&id);
        failure.store(true, Ordering::SeqCst);
      }
    })?;
    if host::on_main_thread() && failed.load(Ordering::SeqCst) {
      return Err(Error::CreateWindow);
    }

    Ok(DetachedWindow {
      id,
      label: label.clone(),
      dispatcher: WryWindowDispatcher {
        core: self.core.clone(),
        label,
        listeners,
      },
      webview: detached_webview,
    })
  }
}

impl<T: UserEvent> RuntimeHandle<T> for WryHandle<T> {
  type Runtime = Wry<T>;

  fn create_proxy(&self) -> EventProxy<T> {
    EventProxy(self.core.clone())
  }

  #[cfg(target_os = "macos")]
  fn set_activation_policy(&self, activation_policy: ActivationPolicy) -> Result<()> {
    let policy = match activation_policy {
      ActivationPolicy::Accessory => 1,
      ActivationPolicy::Prohibited => 2,
      _ => 0,
    };
    send(json!({ "op": "set_activation_policy", "x": policy }))
  }

  #[cfg(target_os = "macos")]
  fn set_dock_visibility(&self, _visible: bool) -> Result<()> {
    unsupported("set_dock_visibility")
  }

  fn request_exit(&self, code: i32) -> Result<()> {
    post_event(&self.core, move |core| core.exit_requested(Some(code)))
  }

  fn create_window<F: Fn(RawWindow) + Send + 'static>(
    &self,
    pending: PendingWindow<T, Self::Runtime>,
    after_window_creation: Option<F>,
  ) -> Result<DetachedWindow<T, Self::Runtime>> {
    self.new_window(pending, after_window_creation)
  }

  fn create_webview(
    &self,
    _window_id: WindowId,
    _pending: PendingWebview<T, Self::Runtime>,
  ) -> Result<DetachedWebview<T, Self::Runtime>> {
    unsupported("create_webview (child webviews)")
  }

  fn run_on_main_thread<F: FnOnce() + Send + 'static>(&self, f: F) -> Result<()> {
    on_main(f)
  }

  fn display_handle(&self) -> std::result::Result<DisplayHandle<'_>, HandleError> {
    #[cfg(target_os = "macos")]
    return Ok(DisplayHandle::appkit());
    #[cfg(windows)]
    return Ok(DisplayHandle::windows());
  }

  fn primary_monitor(&self) -> Result<Option<Monitor>> {
    monitor(json!({ "op": "primary_monitor" }))
  }

  fn monitor_from_point(&self, x: f64, y: f64) -> Result<Option<Monitor>> {
    monitor(json!({ "op": "monitor_from_point", "x": x, "y": y }))
  }

  fn available_monitors(&self) -> Result<Vec<Monitor>> {
    monitors()
  }

  fn cursor_position(&self) -> Result<PhysicalPosition<f64>> {
    cursor()
  }

  fn set_theme(&self, theme: Option<Theme>) {
    let _ = send(json!({ "op": "set_app_theme", "text": theme_name(theme) }));
  }

  #[cfg(target_os = "macos")]
  fn show(&self) -> Result<()> {
    send(json!({ "op": "show_app" }))
  }

  #[cfg(target_os = "macos")]
  fn hide(&self) -> Result<()> {
    send(json!({ "op": "hide_app" }))
  }

  fn set_device_event_filter(&self, _filter: DeviceEventFilter) {
    // Raw device events are a tao feature; the Go host never produces them.
  }

  #[cfg(target_os = "macos")]
  fn fetch_data_store_identifiers<F: FnOnce(Vec<[u8; 16]>) + Send + 'static>(
    &self,
    _cb: F,
  ) -> Result<()> {
    unsupported("fetch_data_store_identifiers")
  }

  #[cfg(target_os = "macos")]
  fn remove_data_store<F: FnOnce(Result<()>) + Send + 'static>(
    &self,
    _uuid: [u8; 16],
    _cb: F,
  ) -> Result<()> {
    unsupported("remove_data_store")
  }
}

impl<T: UserEvent> Runtime<T> for Wry<T> {
  type WindowDispatcher = WryWindowDispatcher<T>;
  type WebviewDispatcher = WryWebviewDispatcher<T>;
  type Handle = WryHandle<T>;
  type EventLoopProxy = EventProxy<T>;

  fn new(args: RuntimeInitArgs) -> Result<Self> {
    if !host::attached() || !host::on_main_thread() {
      log::error!("the Tauri app must be built on the Go host's main thread after it attached");
      return Err(Error::CreateWindow);
    }
    #[cfg(windows)]
    if let Some(hook) = args.msg_hook {
      host::set_message_hook(hook);
    }
    #[cfg(not(windows))]
    let _ = args;

    let core = Arc::new(Core {
      callback: Mutex::new(None),
      windows: Mutex::default(),
      next_id: AtomicU32::new(1),
      exiting: AtomicBool::new(false),
      exit_code: AtomicI32::new(0),
    });
    host::set_event_sink(Arc::new(LoopEvents(Arc::downgrade(&core))));
    Ok(Self { core })
  }

  #[cfg(windows)]
  fn new_any_thread(args: RuntimeInitArgs) -> Result<Self> {
    Self::new(args)
  }

  fn create_proxy(&self) -> EventProxy<T> {
    EventProxy(self.core.clone())
  }

  fn handle(&self) -> WryHandle<T> {
    WryHandle {
      core: self.core.clone(),
    }
  }

  fn create_window<F: Fn(RawWindow) + Send + 'static>(
    &self,
    pending: PendingWindow<T, Self>,
    after_window_creation: Option<F>,
  ) -> Result<DetachedWindow<T, Self>> {
    self.handle().new_window(pending, after_window_creation)
  }

  fn create_webview(
    &self,
    window_id: WindowId,
    pending: PendingWebview<T, Self>,
  ) -> Result<DetachedWebview<T, Self>> {
    self.handle().create_webview(window_id, pending)
  }

  fn primary_monitor(&self) -> Option<Monitor> {
    self.handle().primary_monitor().ok().flatten()
  }

  fn monitor_from_point(&self, x: f64, y: f64) -> Option<Monitor> {
    self.handle().monitor_from_point(x, y).ok().flatten()
  }

  fn available_monitors(&self) -> Vec<Monitor> {
    monitors().unwrap_or_default()
  }

  fn cursor_position(&self) -> Result<PhysicalPosition<f64>> {
    cursor()
  }

  fn set_theme(&self, theme: Option<Theme>) {
    self.handle().set_theme(theme);
  }

  #[cfg(target_os = "macos")]
  fn set_activation_policy(&mut self, activation_policy: ActivationPolicy) {
    let _ = self.handle().set_activation_policy(activation_policy);
  }

  #[cfg(target_os = "macos")]
  fn set_activate_ignoring_other_apps(&mut self, _ignore: bool) {
    let _ = unsupported::<()>("set_activate_ignoring_other_apps");
  }

  #[cfg(target_os = "macos")]
  fn set_dock_visibility(&mut self, visible: bool) {
    let _ = self.handle().set_dock_visibility(visible);
  }

  #[cfg(target_os = "macos")]
  fn show(&self) {
    let _ = self.handle().show();
  }

  #[cfg(target_os = "macos")]
  fn hide(&self) {
    let _ = self.handle().hide();
  }

  fn set_device_event_filter(&mut self, filter: DeviceEventFilter) {
    self.handle().set_device_event_filter(filter);
  }

  fn run_iteration<F: FnMut(RunEvent<T>) + 'static>(&mut self, _callback: F) {
    let _ = unsupported::<()>("run_iteration");
  }

  fn run_return<F: FnMut(RunEvent<T>) + 'static>(self, callback: F) -> i32 {
    *self.core.callback.lock().unwrap() = Some(MainThreadCell(Box::new(callback)));
    if post_event(&self.core, |core| core.fire(RunEvent::Ready)).is_err() {
      return 1;
    }
    let status = host::run_loop();
    let callback = self.core.callback.lock().unwrap().take();
    drop(callback);
    if status != 0 {
      return status;
    }
    self.core.exit_code.load(Ordering::SeqCst)
  }

  fn run<F: FnMut(RunEvent<T>) + 'static>(self, callback: F) {
    // tao's `EventLoop::run` never returns either.
    std::process::exit(self.run_return(callback))
  }
}

#[derive(Clone)]
pub struct WryWebviewDispatcher<T: UserEvent> {
  core: Arc<Core<T>>,
  label: String,
}

/// `fn name(&self) { host op }` for operations that only need the label.
macro_rules! label_ops {
  ($($name:ident => $op:literal),* $(,)?) => {$(
    fn $name(&self) -> Result<()> {
      send(json!({ "op": $op, "label": self.label }))
    }
  )*};
}

/// `fn name(&self, on: bool)` for boolean operations.
macro_rules! bool_ops {
  ($($name:ident => $op:literal),* $(,)?) => {$(
    fn $name(&self, on: bool) -> Result<()> {
      send(json!({ "op": $op, "label": self.label, "on": on }))
    }
  )*};
}

/// Per-window switches sharing the host's `set_flag` operation.
macro_rules! flag_setters {
  ($($name:ident => $flag:literal),* $(,)?) => {$(
    fn $name(&self, on: bool) -> Result<()> {
      send(json!({ "op": "set_flag", "label": self.label, "text": $flag, "on": on }))
    }
  )*};
}

macro_rules! bool_getters {
  ($($name:ident => $op:literal),* $(,)?) => {$(
    fn $name(&self) -> Result<bool> {
      get(json!({ "op": $op, "label": self.label }))
    }
  )*};
}

macro_rules! flag_getters {
  ($($name:ident => $flag:literal),* $(,)?) => {$(
    fn $name(&self) -> Result<bool> {
      get(json!({ "op": "get_flag", "label": self.label, "text": $flag }))
    }
  )*};
}

#[derive(Deserialize)]
struct NativeWebview {
  /// WKWebView, or ICoreWebView2Controller (0 until WebView2 has created it).
  webview: usize,
  /// NSWindow, or ICoreWebView2Environment.
  owner: usize,
}

#[cfg(target_os = "macos")]
fn platform_webview(native: &NativeWebview) -> Option<Webview> {
  use objc2::{msg_send, runtime::AnyObject};
  let webview = native.webview as *mut AnyObject;
  if webview.is_null() {
    return None;
  }
  // SAFETY: the host returned its live WKWebView and this runs on the main thread.
  let manager: *mut AnyObject = unsafe {
    let configuration: *mut AnyObject = msg_send![webview, configuration];
    msg_send![configuration, userContentController]
  };
  Some(Webview {
    webview: webview.cast(),
    manager: manager.cast(),
    ns_window: native.owner as _,
  })
}

#[cfg(windows)]
fn platform_webview(native: &NativeWebview) -> Option<Webview> {
  use windows::core::Interface;
  let (controller, environment) = (native.webview as _, native.owner as _);
  // SAFETY: the host lends live COM pointers; `cloned` takes our own references.
  unsafe {
    Some(Webview {
      controller: Interface::from_raw_borrowed(&controller).cloned()?,
      environment: Interface::from_raw_borrowed(&environment).cloned()?,
    })
  }
}

/// WebView2 creates controllers asynchronously, so the closure waits its turn.
fn with_native_webview(label: String, f: Box<dyn FnOnce(Webview) + Send>) {
  let native = host::call(&json!({ "op": "native_webview", "label": label }))
    .and_then(|v| serde_json::from_value::<NativeWebview>(v).map_err(|e| e.to_string()));
  match native {
    Err(e) => log::error!("with_webview({label}): {e}"),
    Ok(native) => match platform_webview(&native) {
      Some(webview) => f(webview),
      None => {
        std::thread::spawn(move || {
          std::thread::sleep(std::time::Duration::from_millis(10));
          let _ = post(move || with_native_webview(label, f));
        });
      }
    },
  }
}

impl<T: UserEvent> WebviewDispatch<T> for WryWebviewDispatcher<T> {
  type Runtime = Wry<T>;

  fn run_on_main_thread<F: FnOnce() + Send + 'static>(&self, f: F) -> Result<()> {
    on_main(f)
  }

  fn on_webview_event<F: Fn(&WebviewEvent) + Send + 'static>(&self, _f: F) -> WebviewEventId {
    // Only child webviews emit webview events upstream (drag and drop).
    self.core.next_id()
  }

  fn with_webview<F: FnOnce(Box<dyn std::any::Any>) + Send + 'static>(&self, f: F) -> Result<()> {
    let label = self.label.clone();
    on_main(move || with_native_webview(label, Box::new(|webview| f(Box::new(webview)))))
  }

  #[cfg(any(debug_assertions, feature = "devtools"))]
  fn open_devtools(&self) {
    let _ = unsupported::<()>("open_devtools");
  }

  #[cfg(any(debug_assertions, feature = "devtools"))]
  fn close_devtools(&self) {
    let _ = unsupported::<()>("close_devtools");
  }

  #[cfg(any(debug_assertions, feature = "devtools"))]
  fn is_devtools_open(&self) -> Result<bool> {
    unsupported("is_devtools_open")
  }

  fn url(&self) -> Result<String> {
    get(json!({ "op": "url", "label": self.label }))
  }

  fn bounds(&self) -> Result<Rect> {
    Ok(Rect {
      position: self.position()?.into(),
      size: self.size()?.into(),
    })
  }

  fn position(&self) -> Result<PhysicalPosition<i32>> {
    // The webview always fills its window here.
    Ok(PhysicalPosition::new(0, 0))
  }

  fn size(&self) -> Result<PhysicalSize<u32>> {
    extent(json!({ "op": "inner_size", "label": self.label }))
  }

  fn navigate(&self, url: Url) -> Result<()> {
    send(json!({ "op": "navigate", "label": self.label, "text": url.as_str() }))
  }

  label_ops!(reload => "reload", set_focus => "focus");

  fn print(&self) -> Result<()> {
    unsupported("print")
  }

  fn close(&self) -> Result<()> {
    unsupported("closing a webview without its window")
  }

  fn set_bounds(&self, _bounds: Rect) -> Result<()> {
    unsupported("Webview::set_bounds")
  }

  fn set_size(&self, _size: Size) -> Result<()> {
    unsupported("Webview::set_size")
  }

  fn set_position(&self, _position: Position) -> Result<()> {
    unsupported("Webview::set_position")
  }

  fn hide(&self) -> Result<()> {
    unsupported("Webview::hide")
  }

  fn show(&self) -> Result<()> {
    unsupported("Webview::show")
  }

  fn eval_script<S: Into<String>>(&self, script: S) -> Result<()> {
    send(json!({ "op": "eval", "label": self.label, "text": script.into() }))
  }

  fn eval_script_with_callback<S: Into<String>>(
    &self,
    _script: S,
    _callback: impl Fn(String) + Send + 'static,
  ) -> Result<()> {
    unsupported("eval_script_with_callback")
  }

  fn reparent(&self, _window_id: WindowId) -> Result<()> {
    unsupported("reparent")
  }

  fn cookies_for_url(&self, _url: Url) -> Result<Vec<Cookie<'static>>> {
    unsupported("cookies_for_url")
  }

  fn cookies(&self) -> Result<Vec<Cookie<'static>>> {
    unsupported("cookies")
  }

  fn set_cookie(&self, _cookie: Cookie<'_>) -> Result<()> {
    unsupported("set_cookie")
  }

  fn delete_cookie(&self, _cookie: Cookie<'_>) -> Result<()> {
    unsupported("delete_cookie")
  }

  fn set_auto_resize(&self, _auto_resize: bool) -> Result<()> {
    unsupported("set_auto_resize")
  }

  fn set_zoom(&self, scale_factor: f64) -> Result<()> {
    send(json!({ "op": "set_zoom", "label": self.label, "x": scale_factor }))
  }

  fn set_background_color(&self, color: Option<Color>) -> Result<()> {
    set_background(&self.label, color)
  }

  fn clear_all_browsing_data(&self) -> Result<()> {
    unsupported("clear_all_browsing_data")
  }
}

/// The host paints one colour behind the window and its webview.
fn set_background(label: &str, color: Option<Color>) -> Result<()> {
  match color {
    Some(Color(r, g, b, a)) => {
      let rgba = [r, g, b, a].map(|c| f64::from(c) / 255.);
      send(json!({ "op": "set_background_color", "label": label, "color": rgba }))
    }
    None => unsupported("resetting the background colour"),
  }
}

#[derive(Clone)]
pub struct WryWindowDispatcher<T: UserEvent> {
  core: Arc<Core<T>>,
  label: String,
  listeners: Listeners,
}

impl<T: UserEvent> WryWindowDispatcher<T> {
  fn handle(&self) -> WryHandle<T> {
    WryHandle {
      core: self.core.clone(),
    }
  }

  fn op(&self, op: &str) -> Value {
    json!({ "op": op, "label": self.label })
  }
}

impl<T: UserEvent> WindowDispatch<T> for WryWindowDispatcher<T> {
  type Runtime = Wry<T>;
  type WindowBuilder = WindowBuilderWrapper;

  fn run_on_main_thread<F: FnOnce() + Send + 'static>(&self, f: F) -> Result<()> {
    on_main(f)
  }

  fn on_window_event<F: Fn(&WindowEvent) + Send + 'static>(&self, f: F) -> WindowEventId {
    let id = self.core.next_id();
    let listeners = self.listeners.clone();
    let _ = on_main(move || {
      listeners.lock().unwrap().insert(id, Box::new(f));
    });
    id
  }

  fn scale_factor(&self) -> Result<f64> {
    get(self.op("scale_factor"))
  }

  fn inner_position(&self) -> Result<PhysicalPosition<i32>> {
    point(self.op("inner_position"))
  }

  fn outer_position(&self) -> Result<PhysicalPosition<i32>> {
    point(self.op("outer_position"))
  }

  fn inner_size(&self) -> Result<PhysicalSize<u32>> {
    extent(self.op("inner_size"))
  }

  fn outer_size(&self) -> Result<PhysicalSize<u32>> {
    extent(self.op("outer_size"))
  }

  bool_getters!(
    is_fullscreen => "is_fullscreen",
    is_minimized => "is_minimized",
    is_maximized => "is_maximized",
    is_focused => "is_focused",
    is_visible => "is_visible",
  );

  flag_getters!(
    is_decorated => "decorated",
    is_resizable => "resizable",
    is_maximizable => "maximizable",
    is_minimizable => "minimizable",
    is_closable => "closable",
    is_enabled => "enabled",
    is_always_on_top => "alwaysOnTop",
  );

  fn title(&self) -> Result<String> {
    get(self.op("title"))
  }

  fn current_monitor(&self) -> Result<Option<Monitor>> {
    monitor(self.op("current_monitor"))
  }

  fn primary_monitor(&self) -> Result<Option<Monitor>> {
    self.handle().primary_monitor()
  }

  fn monitor_from_point(&self, x: f64, y: f64) -> Result<Option<Monitor>> {
    self.handle().monitor_from_point(x, y)
  }

  fn available_monitors(&self) -> Result<Vec<Monitor>> {
    monitors()
  }

  fn window_handle(&self) -> std::result::Result<WindowHandle<'_>, HandleError> {
    let handle: usize = get(self.op("window_handle")).map_err(|_| HandleError::Unavailable)?;
    #[cfg(target_os = "macos")]
    let raw = RawWindowHandle::AppKit(raw_window_handle::AppKitWindowHandle::new(
      std::ptr::NonNull::new(handle as *mut std::ffi::c_void).ok_or(HandleError::Unavailable)?,
    ));
    #[cfg(windows)]
    let raw = RawWindowHandle::Win32(raw_window_handle::Win32WindowHandle::new(
      std::num::NonZeroIsize::new(handle as isize).ok_or(HandleError::Unavailable)?,
    ));
    // SAFETY: the host just returned the live native handle; as upstream, it is
    // only valid while the window exists.
    Ok(unsafe { WindowHandle::borrow_raw(raw) })
  }

  fn theme(&self) -> Result<Theme> {
    let theme: String = get(self.op("theme"))?;
    Ok(if theme == "dark" {
      Theme::Dark
    } else {
      Theme::Light
    })
  }

  label_ops!(
    center => "center",
    maximize => "maximize",
    unmaximize => "unmaximize",
    minimize => "minimize",
    unminimize => "unminimize",
    show => "show",
    hide => "hide",
    set_focus => "focus",
    start_dragging => "start_dragging",
  );

  bool_ops!(
    set_resizable => "set_resizable",
    set_decorations => "set_decorations",
    set_always_on_top => "set_always_on_top",
    set_fullscreen => "set_fullscreen",
  );

  flag_setters!(
    set_enabled => "enabled",
    set_maximizable => "maximizable",
    set_minimizable => "minimizable",
    set_closable => "closable",
    set_focusable => "focusable",
    set_always_on_bottom => "alwaysOnBottom",
    set_visible_on_all_workspaces => "visibleOnAllWorkspaces",
    set_content_protected => "contentProtected",
    set_skip_taskbar => "skipTaskbar",
    set_ignore_cursor_events => "ignoreCursorEvents",
  );

  fn close(&self) -> Result<()> {
    // Queued like upstream: closing from inside a handler must not re-enter it.
    let label = self.label.clone();
    post_event(&self.core, move |core| core.close_requested(&label))
  }

  fn destroy(&self) -> Result<()> {
    let op = self.op("destroy");
    post_event(&self.core, move |_| {
      let _ = send(op);
    })
  }

  fn create_window<F: Fn(RawWindow) + Send + 'static>(
    &mut self,
    pending: PendingWindow<T, Self::Runtime>,
    after_window_creation: Option<F>,
  ) -> Result<DetachedWindow<T, Self::Runtime>> {
    self.handle().new_window(pending, after_window_creation)
  }

  fn create_webview(
    &mut self,
    _pending: PendingWebview<T, Self::Runtime>,
  ) -> Result<DetachedWebview<T, Self::Runtime>> {
    unsupported("create_webview (child webviews)")
  }

  fn set_title<S: Into<String>>(&self, title: S) -> Result<()> {
    send(json!({ "op": "set_title", "label": self.label, "text": title.into() }))
  }

  fn set_background_color(&self, color: Option<Color>) -> Result<()> {
    set_background(&self.label, color)
  }

  fn set_size(&self, size: Size) -> Result<()> {
    send(size_op("set_size", &self.label, size))
  }

  fn set_min_size(&self, size: Option<Size>) -> Result<()> {
    let size = size.unwrap_or(Size::Physical(PhysicalSize::new(0, 0)));
    send(size_op("set_min_size", &self.label, size))
  }

  fn set_position(&self, position: Position) -> Result<()> {
    let (x, y, logical) = match position {
      Position::Physical(p) => (p.x.into(), p.y.into(), false),
      Position::Logical(p) => (p.x, p.y, true),
    };
    send(json!({
      "op": "set_position", "label": self.label, "x": x, "y": y, "logical": logical
    }))
  }

  fn set_theme(&self, theme: Option<Theme>) -> Result<()> {
    send(json!({ "op": "set_theme", "label": self.label, "text": theme_name(theme) }))
  }

  #[cfg(windows)]
  fn set_icon(&self, icon: Icon) -> Result<()> {
    send(json!({
      "op": "set_icon", "label": self.label, "rgba": icon.rgba, "x": icon.width, "y": icon.height
    }))
  }

  #[cfg(not(windows))]
  fn set_icon(&self, _icon: Icon) -> Result<()> {
    Ok(()) // macOS windows have no icon; tao ignores it too.
  }

  fn set_shadow(&self, _enable: bool) -> Result<()> {
    unsupported("set_shadow")
  }

  fn set_max_size(&self, _size: Option<Size>) -> Result<()> {
    unsupported("set_max_size")
  }

  fn set_size_constraints(&self, _constraints: WindowSizeConstraints) -> Result<()> {
    unsupported("set_size_constraints")
  }

  fn set_fullscreen_on_monitor(&self, _position: PhysicalPosition<f64>) -> Result<()> {
    unsupported("set_fullscreen_on_monitor")
  }

  #[cfg(target_os = "macos")]
  fn set_simple_fullscreen(&self, _enable: bool) -> Result<()> {
    unsupported("set_simple_fullscreen")
  }

  fn request_user_attention(&self, _request_type: Option<UserAttentionType>) -> Result<()> {
    unsupported("request_user_attention")
  }

  fn set_cursor_grab(&self, _grab: bool) -> Result<()> {
    unsupported("set_cursor_grab")
  }

  fn set_cursor_visible(&self, _visible: bool) -> Result<()> {
    unsupported("set_cursor_visible")
  }

  fn set_cursor_icon(&self, _icon: CursorIcon) -> Result<()> {
    unsupported("set_cursor_icon")
  }

  fn set_cursor_position<Pos: Into<Position>>(&self, _position: Pos) -> Result<()> {
    unsupported("set_cursor_position")
  }

  fn start_resize_dragging(&self, _direction: ResizeDirection) -> Result<()> {
    unsupported("start_resize_dragging")
  }

  fn set_badge_count(&self, _count: Option<i64>, _desktop_filename: Option<String>) -> Result<()> {
    unsupported("set_badge_count")
  }

  fn set_badge_label(&self, _label: Option<String>) -> Result<()> {
    unsupported("set_badge_label")
  }

  fn set_overlay_icon(&self, _icon: Option<Icon>) -> Result<()> {
    unsupported("set_overlay_icon")
  }

  fn set_progress_bar(&self, _progress_state: ProgressBarState) -> Result<()> {
    unsupported("set_progress_bar")
  }

  fn set_title_bar_style(&self, _style: tauri_utils::TitleBarStyle) -> Result<()> {
    unsupported("set_title_bar_style")
  }

  fn set_traffic_light_position(&self, _position: Position) -> Result<()> {
    unsupported("set_traffic_light_position")
  }
}
