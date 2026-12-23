//! The C ABI between this crate and the Go process that owns the native side.
//!
//! Go fills a [`HostTable`] and passes it to [`gouri_runtime_attach`] on its main
//! thread; this crate fills a [`GuestTable`] in return. Structured arguments
//! travel as JSON. Neither side frees the other's memory: results come back
//! through a sink callback that copies the bytes.

use std::{
  collections::{HashMap, VecDeque},
  ffi::c_void,
  panic::{AssertUnwindSafe, catch_unwind},
  sync::{
    Arc, Mutex, OnceLock,
    atomic::{AtomicBool, Ordering},
    mpsc,
  },
  thread::ThreadId,
};

use serde::Deserialize;
use serde_json::{Value, json};
use tauri_runtime::{Error, Result};

pub const ABI_VERSION: u32 = 1;

type Sink = extern "C" fn(ctx: *mut c_void, ptr: *const u8, len: usize);

#[repr(C)]
#[derive(Clone, Copy)]
pub struct HostTable {
  pub abi_version: usize,
  /// Runs the native event loop on the calling (main) thread until it quits.
  pub run_loop: extern "C" fn() -> isize,
  /// Asks for `GuestTable::drain` on the main thread, never inline. Any thread.
  pub wake: extern "C" fn(),
  /// Performs one JSON operation. Main thread only. Returns 0 on success; the
  /// sink receives the result, or the error text.
  pub call: extern "C" fn(*const u8, usize, Sink, *mut c_void) -> isize,
  /// Answers a custom-protocol request. Any thread.
  pub respond: extern "C" fn(usize, usize, *const u8, usize, *const u8, usize),
}

#[repr(C)]
pub struct GuestTable {
  pub drain: extern "C" fn(),
  pub event: extern "C" fn(*const u8, usize),
  /// Returns 1 when the navigation may proceed.
  pub navigation: extern "C" fn(*const u8, usize) -> isize,
  pub request: extern "C" fn(usize, *const u8, usize, *const u8, usize),
  /// Windows only: returns 1 when the MSG was consumed.
  pub message: extern "C" fn(*const c_void) -> isize,
}

struct Attached {
  table: HostTable,
  main_thread: ThreadId,
}

static HOST: OnceLock<Attached> = OnceLock::new();
static TASKS: Mutex<VecDeque<Task>> = Mutex::new(VecDeque::new());
static CLOSED: AtomicBool = AtomicBool::new(false);
static EVENTS: Mutex<Option<Arc<dyn EventSink>>> = Mutex::new(None);
static WEBVIEWS: Mutex<Option<HashMap<String, Arc<WebviewHooks>>>> = Mutex::new(None);

type Task = Box<dyn FnOnce() + Send>;

fn host() -> Result<&'static Attached> {
  HOST.get().ok_or_else(|| {
    log::error!("no Go host attached: call gouri_runtime_attach before building the app");
    Error::EventLoopClosed
  })
}

pub fn attached() -> bool {
  HOST.get().is_some()
}

pub fn on_main_thread() -> bool {
  HOST
    .get()
    .is_some_and(|h| h.main_thread == std::thread::current().id())
}

/// Queues `task` for the main thread. Never runs it inline.
pub fn post(task: impl FnOnce() + Send + 'static) -> Result<()> {
  let host = host()?;
  {
    let mut tasks = TASKS.lock().unwrap();
    if CLOSED.load(Ordering::SeqCst) {
      return Err(Error::FailedToSendMessage);
    }
    tasks.push_back(Box::new(task));
  }
  (host.table.wake)();
  Ok(())
}

/// tauri-runtime-wry `send_user_message`: inline on the main thread, else queued.
pub fn on_main(task: impl FnOnce() + Send + 'static) -> Result<()> {
  if on_main_thread() {
    task();
    Ok(())
  } else {
    post(task)
  }
}

/// Runs `f` on the main thread and waits for its result.
pub fn on_main_sync<R: Send + 'static>(f: impl FnOnce() -> R + Send + 'static) -> Result<R> {
  if on_main_thread() {
    return Ok(f());
  }
  let (tx, rx) = mpsc::channel();
  post(move || {
    let _ = tx.send(f());
  })?;
  // The queue is dropped when the loop closes, which disconnects the channel.
  rx.recv().map_err(|_| Error::FailedToReceiveMessage)
}

/// Performs a host operation. Main thread only.
pub fn call(op: &Value) -> std::result::Result<Value, String> {
  extern "C" fn sink(ctx: *mut c_void, ptr: *const u8, len: usize) {
    if len > 0 {
      // SAFETY: `ctx` is the Vec below and the host keeps `ptr..len` alive for this call.
      unsafe { (*ctx.cast::<Vec<u8>>()).extend_from_slice(std::slice::from_raw_parts(ptr, len)) };
    }
  }
  assert!(on_main_thread(), "host calls are main-thread only");
  let host = host().map_err(|e| e.to_string())?;
  let request = op.to_string();
  let mut out = Vec::<u8>::new();
  let status = (host.table.call)(
    request.as_ptr(),
    request.len(),
    sink,
    (&raw mut out).cast::<c_void>(),
  );
  if status != 0 {
    return Err(String::from_utf8_lossy(&out).into_owned());
  }
  if out.is_empty() {
    return Ok(Value::Null);
  }
  serde_json::from_slice(&out).map_err(|e| e.to_string())
}

/// Sends an operation whose result the caller does not wait for.
pub fn send(op: Value) -> Result<()> {
  if on_main_thread() {
    return call(&op).map(drop).map_err(|e| {
      log::error!("host op {op} failed: {e}");
      Error::FailedToSendMessage
    });
  }
  post(move || {
    if let Err(e) = call(&op) {
      log::error!("host op {op} failed: {e}");
    }
  })
}

/// Performs an operation from any thread and decodes its result.
pub fn get<R: serde::de::DeserializeOwned>(op: Value) -> Result<R> {
  let value = on_main_sync(move || {
    call(&op).map_err(|e| {
      log::error!("host op {op} failed: {e}");
      Error::FailedToReceiveMessage
    })
  })??;
  Ok(serde_json::from_value(value)?)
}

/// Reports an API the host does not implement instead of pretending it worked.
pub fn unsupported<R>(api: &str) -> Result<R> {
  log::error!("{api} is not forwarded to the Go host");
  Err(Error::FailedToSendMessage)
}

/// Runs the host loop, then rejects and drops everything still queued.
pub fn run_loop() -> i32 {
  let Ok(host) = host() else { return 1 };
  let code = (host.table.run_loop)();
  close();
  code as i32
}

fn close() {
  let pending = {
    let mut tasks = TASKS.lock().unwrap();
    CLOSED.store(true, Ordering::SeqCst);
    std::mem::take(&mut *tasks)
  };
  drop(pending);
}

pub trait EventSink: Send + Sync {
  fn host_event(&self, event: HostEvent);
}

pub fn set_event_sink(sink: Arc<dyn EventSink>) {
  *EVENTS.lock().unwrap() = Some(sink);
}

#[derive(Debug, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum HostEvent {
  Resized {
    label: String,
    width: u32,
    height: u32,
  },
  Focused {
    label: String,
    focused: bool,
  },
  ScaleFactor {
    label: String,
    scale: f64,
    width: u32,
    height: u32,
  },
  CloseRequested {
    label: String,
  },
  Destroyed {
    label: String,
  },
  PageLoad {
    label: String,
    url: String,
    finished: bool,
  },
  Reopen {
    visible: bool,
  },
  Opened {
    urls: Vec<String>,
  },
  /// The OS asked the app to terminate (macOS Quit).
  Terminate,
}

pub type ProtocolHandler = Box<
  dyn Fn(
      &str,
      http::Request<Vec<u8>>,
      Box<dyn FnOnce(http::Response<std::borrow::Cow<'static, [u8]>>) + Send>,
    ) + Send
    + Sync,
>;

/// The app-side callbacks of one webview.
#[derive(Default)]
pub struct WebviewHooks {
  pub protocols: HashMap<String, ProtocolHandler>,
  pub navigation: Option<Box<dyn Fn(&url::Url) -> bool + Send>>,
  pub page_load: Option<Box<dyn Fn(url::Url, tauri_runtime::webview::PageLoadEvent) + Send>>,
}

// SAFETY: the `Send`-only callbacks are invoked on the main thread only.
unsafe impl Sync for WebviewHooks {}

pub fn set_webview(label: &str, hooks: WebviewHooks) {
  WEBVIEWS
    .lock()
    .unwrap()
    .get_or_insert_default()
    .insert(label.into(), Arc::new(hooks));
}

pub fn remove_webview(label: &str) {
  let removed = WEBVIEWS
    .lock()
    .unwrap()
    .as_mut()
    .and_then(|webviews| webviews.remove(label));
  drop(removed);
}

pub fn webview(label: &str) -> Option<Arc<WebviewHooks>> {
  WEBVIEWS.lock().unwrap().as_ref()?.get(label).cloned()
}

/// Converts `{http,https}://{scheme}.localhost/x` back to `{scheme}://localhost/x`,
/// the form wry gives protocol handlers (wry 0.57.4, src/custom_protocol_workaround.rs).
fn original_uri(uri: &str, scheme: &str) -> String {
  for prefix in ["http", "https"] {
    if let Some(rest) = uri.strip_prefix(&format!("{prefix}://{scheme}.")) {
      return format!("{scheme}://{rest}");
    }
  }
  uri.into()
}

#[derive(Deserialize)]
struct RequestMeta {
  label: String,
  scheme: String,
  method: String,
  url: String,
  #[serde(default)]
  headers: HashMap<String, String>,
}

fn respond(id: usize, response: http::Response<std::borrow::Cow<'static, [u8]>>) {
  let headers: Vec<(&str, String)> = response
    .headers()
    .iter()
    .map(|(k, v)| {
      (
        k.as_str(),
        String::from_utf8_lossy(v.as_bytes()).into_owned(),
      )
    })
    .collect();
  let headers = json!(headers).to_string();
  let body = response.body();
  if let Ok(host) = host() {
    (host.table.respond)(
      id,
      response.status().as_u16().into(),
      headers.as_ptr(),
      headers.len(),
      body.as_ptr(),
      body.len(),
    );
  }
}

fn handle_request(id: usize, meta: &[u8], body: &[u8]) -> std::result::Result<(), String> {
  let meta: RequestMeta = serde_json::from_slice(meta).map_err(|e| e.to_string())?;
  let hooks = webview(&meta.label).ok_or("unknown webview")?;
  let handler = hooks
    .protocols
    .get(&meta.scheme)
    .ok_or("unknown protocol")?;
  let mut request = http::Request::builder()
    .method(meta.method.as_str())
    .uri(original_uri(&meta.url, &meta.scheme));
  for (name, value) in &meta.headers {
    request = request.header(name, value);
  }
  let request = request.body(body.to_vec()).map_err(|e| e.to_string())?;
  handler(&meta.label, request, Box::new(move |r| respond(id, r)));
  Ok(())
}

/// Contains panics: unwinding into Go frames would abort the process.
fn guard<R>(fallback: R, f: impl FnOnce() -> R) -> R {
  catch_unwind(AssertUnwindSafe(f)).unwrap_or(fallback)
}

unsafe fn bytes<'a>(ptr: *const u8, len: usize) -> &'a [u8] {
  if len == 0 {
    &[]
  } else {
    // SAFETY: the host passes a live buffer of `len` bytes.
    unsafe { std::slice::from_raw_parts(ptr, len) }
  }
}

extern "C" fn drain() {
  // A task may spin a nested native loop (a modal dialog). tao buffers events
  // until the running handler returns; so do we, and re-arm at the end.
  static DRAINING: AtomicBool = AtomicBool::new(false);
  if DRAINING.swap(true, Ordering::SeqCst) {
    return;
  }
  // Bounded by the length at entry so tasks that queue tasks cannot starve the loop.
  let count = TASKS.lock().unwrap().len();
  for _ in 0..count {
    let Some(task) = TASKS.lock().unwrap().pop_front() else {
      break;
    };
    guard((), task);
  }
  DRAINING.store(false, Ordering::SeqCst);
  let more = !TASKS.lock().unwrap().is_empty();
  if more && let Ok(host) = host() {
    (host.table.wake)();
  }
}

extern "C" fn event(ptr: *const u8, len: usize) {
  guard((), || {
    // SAFETY: see `bytes`.
    let raw = unsafe { bytes(ptr, len) };
    match serde_json::from_slice(raw) {
      Ok(event) => {
        let sink = EVENTS.lock().unwrap().clone();
        if let Some(sink) = sink {
          sink.host_event(event);
        }
      }
      Err(e) => log::error!("bad host event {}: {e}", String::from_utf8_lossy(raw)),
    }
  });
}

extern "C" fn navigation(ptr: *const u8, len: usize) -> isize {
  #[derive(Deserialize)]
  struct Navigation {
    label: String,
    url: String,
  }
  guard(0, || {
    // SAFETY: see `bytes`.
    let raw = unsafe { bytes(ptr, len) };
    let Ok(nav) = serde_json::from_slice::<Navigation>(raw) else {
      return 0;
    };
    let Some(hooks) = webview(&nav.label) else {
      return 0;
    };
    match (&hooks.navigation, nav.url.parse()) {
      (Some(handler), Ok(url)) => handler(&url).into(),
      _ => 1,
    }
  })
}

extern "C" fn request(id: usize, meta: *const u8, meta_len: usize, body: *const u8, len: usize) {
  // SAFETY: see `bytes`.
  let result = guard(Err("protocol handler panicked".into()), || unsafe {
    handle_request(id, bytes(meta, meta_len), bytes(body, len))
  });
  if let Err(e) = result {
    log::error!("custom protocol request failed: {e}");
    let mut response = http::Response::new(e.into_bytes().into());
    *response.status_mut() = http::StatusCode::INTERNAL_SERVER_ERROR;
    respond(id, response);
  }
}

#[cfg(windows)]
type MessageHook = Box<dyn FnMut(*const c_void) -> bool>;

#[cfg(windows)]
thread_local! {
  static MESSAGE_HOOK: std::cell::RefCell<Option<MessageHook>> = const { std::cell::RefCell::new(None) };
}

#[cfg(windows)]
pub fn set_message_hook(hook: MessageHook) {
  MESSAGE_HOOK.with(|slot| *slot.borrow_mut() = Some(hook));
}

extern "C" fn message(_msg: *const c_void) -> isize {
  #[cfg(windows)]
  return guard(0, || {
    MESSAGE_HOOK.with(|slot| match slot.try_borrow_mut() {
      Ok(mut slot) => slot.as_mut().is_some_and(|hook| hook(_msg)).into(),
      Err(_) => 0,
    })
  });
  #[cfg(not(windows))]
  0
}

/// Connects the Go host. Call once, on the thread that will run the event loop,
/// before the app is built. Returns 0 on success.
///
/// # Safety
/// `table` must point to a valid [`HostTable`] whose functions stay callable for
/// the life of the process, and `guest` to writable memory for a [`GuestTable`].
#[unsafe(no_mangle)]
pub unsafe extern "C" fn gouri_runtime_attach(
  table: *const HostTable,
  guest: *mut GuestTable,
) -> isize {
  // SAFETY: guaranteed by the caller.
  let table = unsafe { *table };
  if table.abi_version != ABI_VERSION as usize {
    return 1;
  }
  let attached = Attached {
    table,
    main_thread: std::thread::current().id(),
  };
  if HOST.set(attached).is_err() {
    return 2;
  }
  // SAFETY: guaranteed by the caller.
  unsafe {
    guest.write(GuestTable {
      drain,
      event,
      navigation,
      request,
      message,
    });
  }
  0
}

#[cfg(test)]
mod tests {
  use super::original_uri;

  #[test]
  fn protocol_uris_reach_handlers_in_their_original_form() {
    assert_eq!(
      original_uri("http://ipc.localhost/greet", "ipc"),
      "ipc://localhost/greet"
    );
    assert_eq!(
      original_uri("https://tauri.localhost/", "tauri"),
      "tauri://localhost/"
    );
    assert_eq!(
      original_uri("tauri://localhost/a", "tauri"),
      "tauri://localhost/a"
    );
    assert_eq!(
      original_uri("http://example.com/", "tauri"),
      "http://example.com/"
    );
  }
}
