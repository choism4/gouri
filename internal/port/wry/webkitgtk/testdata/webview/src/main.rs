// SPDX-License-Identifier: Apache-2.0 OR MIT

//! Runs one scenario with the published wry and prints what the application sees. go/main.go is the same
//! program with the port. See README.md.

use gtk::{gdk, prelude::*};
use std::{
  cell::RefCell,
  collections::BTreeMap,
  process::Command,
  rc::Rc,
  sync::Mutex,
  time::{Duration, Instant},
};
use wry::{
  dpi::{LogicalPosition, LogicalSize},
  http::{HeaderMap, HeaderValue, Request, Response},
  *,
};

thread_local! {
  /// The web view that a handler closes.
  static CLOSING: RefCell<Option<WebView>> = const { RefCell::new(None) };
}

static LOG: Mutex<BTreeMap<String, Vec<String>>> = Mutex::new(BTreeMap::new());
static KEPT: Mutex<Vec<RequestAsyncResponder>> = Mutex::new(Vec::new());

/// Adds a line to a channel. The channels are printed one after the other, because WebKit promises no order
/// between, say, a title and a request.
fn log(channel: &str, text: impl Into<String>) {
  LOG.lock().unwrap().entry(channel.into()).or_default().push(text.into());
}

fn count(channel: &str) -> usize {
  LOG.lock().unwrap().get(channel).map_or(0, Vec::len)
}

fn flush(step: &str) {
  println!("# {step}");
  for (channel, lines) in std::mem::take(&mut *LOG.lock().unwrap()) {
    for line in lines {
      println!("{channel}: {line}");
    }
  }
}

/// Runs the loop until done says so, at most ten seconds.
fn until(what: &str, done: impl Fn() -> bool) {
  let end = Instant::now() + Duration::from_secs(10);
  while !done() {
    if Instant::now() > end {
      log("timeout", what);
      return;
    }
    step();
  }
}

fn step() {
  if !gtk::main_iteration_do(false) {
    std::thread::sleep(Duration::from_millis(2));
  }
}

fn settle(ms: u64) {
  let end = Instant::now() + Duration::from_millis(ms);
  while Instant::now() < end {
    step();
  }
}

struct Place {
  app: gtk::Application,
  window: gtk::ApplicationWindow,
  area: gtk::Box,
}

thread_local! {
  /// There can be one of each process.
  static APP: gtk::Application = {
    let app = gtk::Application::new(None, gtk::gio::ApplicationFlags::NON_UNIQUE);
    app.register(gtk::gio::Cancellable::NONE).unwrap();
    app
  };
}

fn place() -> Place {
  let app = APP.with(Clone::clone);
  let window = gtk::ApplicationWindow::new(&app);
  window.set_default_size(400, 300);
  let area = gtk::Box::new(gtk::Orientation::Vertical, 0);
  window.add(&area);
  window.show_all();
  Place { app, window, area }
}

const PAGE: &str = "<!DOCTYPE html><html><head><title>NAME</title></head><body>NAME<script>window.say = x => window.ipc && window.ipc.postMessage(x)</script></body></html>";

fn serve(id: WebViewId, request: Request<Vec<u8>>, responder: RequestAsyncResponder) {
  let header = |name: &str| {
    request.headers().get(name).map_or("-".into(), |v| format!("{:?}", v.to_str().unwrap_or("?")))
  };
  let path = request.uri().path().to_string();
  if path.contains("favicon") {
    return;
  }
  // Without an id of its own a web view gets its address as one.
  let id = if id.parse::<u64>().is_ok() { "address" } else { id };
  log(
    "scheme",
    format!(
      "id={id} {} {} origin={} x-test={} type={} body={:?}",
      request.method(),
      request.uri(),
      header("origin"),
      header("x-test"),
      header("content-type"),
      String::from_utf8_lossy(request.body())
    ),
  );
  let response = |status: u16, kind: &str, body: Vec<u8>| {
    Response::builder()
      .status(status)
      .header("Content-Type", kind)
      .header("Access-Control-Allow-Origin", "*")
      .header("Access-Control-Expose-Headers", "*")
      .body(body)
      .unwrap()
  };
  match path.as_str() {
    "/late" => {
      std::thread::spawn(move || {
        std::thread::sleep(Duration::from_millis(100));
        responder.respond(response(200, "text/plain", b"late".to_vec()));
      });
    }
    "/never" => KEPT.lock().unwrap().push(responder),
    "/dropped" => drop(responder),
    "/missing" => responder.respond(response(404, "text/plain", b"none".to_vec())),
    "/empty" => responder.respond(response(204, "text/plain", vec![])),
    "/headers" => {
      let mut r = response(200, "text/plain", b"h".to_vec());
      r.headers_mut().insert("x-one", HeaderValue::from_static("1"));
      r.headers_mut().append("x-two", HeaderValue::from_static("a"));
      r.headers_mut().append("x-two", HeaderValue::from_static("b"));
      r.headers_mut().insert("x-bytes", HeaderValue::from_bytes(b"\xff").unwrap());
      responder.respond(r);
    }
    "/plain" => {
      let mut r = response(200, "text/plain", b"plain".to_vec());
      r.headers_mut().remove("content-type");
      responder.respond(r);
    }
    "/file" => {
      let mut r = response(200, "application/octet-stream", b"file".to_vec());
      r.headers_mut().insert("content-disposition", HeaderValue::from_static("attachment; filename=\"a.tar.gz\""));
      responder.respond(r);
    }
    "/echo" => {
      let body = request.body().clone();
      responder.respond(response(200, "text/plain", body))
    }
    _ => responder.respond(response(200, "text/html", PAGE.replace("NAME", path.trim_start_matches('/')).into_bytes())),
  }
}

/// A builder that logs everything.
fn builder<'a>(context: &'a mut WebContext, id: &'a str) -> WebViewBuilder<'a> {
  let name = id.to_string();
  WebViewBuilder::new_with_web_context(context)
    .with_id(id)
    .with_ipc_handler(move |r| log("ipc", format!("{} {:?}", r.uri(), r.body())))
    .with_document_title_changed_handler({
      let name = name.clone();
      move |t| log("title", format!("{name} {t:?}"))
    })
    .with_on_page_load_handler(move |e, url| {
      log("load", format!("{name} {} {url}", if matches!(e, PageLoadEvent::Started) { "started" } else { "finished" }))
    })
}

fn finished(n: usize) {
  until("page", || {
    LOG.lock().unwrap().get("load").is_some_and(|l| l.iter().filter(|l| l.contains(" finished ")).count() >= n)
  });
  settle(100); // for the title
}

fn eval(view: &WebView, js: &str) -> String {
  let result = std::sync::Arc::new(Mutex::new(None));
  let r = result.clone();
  view.evaluate_script_with_callback(js, move |s| *r.lock().unwrap() = Some(s)).unwrap();
  until(js, || result.lock().unwrap().is_some());
  let r = result.lock().unwrap().clone();
  r.unwrap_or("NO ANSWER".into())
}

/// Runs an asynchronous script. It ends with a message.
fn message(view: &WebView, js: &str) {
  let n = count("ipc");
  view.evaluate_script(js).unwrap();
  until(js, || count("ipc") > n);
}

fn fetch(view: &WebView, path: &str, options: &str) {
  message(
    view,
    &format!(
      "fetch('app://localhost/{path}', {options}).then(async r => say(['{path}', r.status, r.headers.get('content-type'), r.headers.get('x-one'), r.headers.get('x-two'), r.headers.get('x-bytes'), await r.text()].join('|')), e => say('{path} ' + e.name))"
    ),
  );
}

fn eval_scenario() {
  let p = place();
  let mut context = WebContext::new(None);
  let view = builder(&mut context, "main")
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_initialization_script("window.first = 1; if (window !== top) window.framed = 1")
    .with_url("app://localhost/one")
    .build_gtk(&p.area)
    .unwrap();
  view.evaluate_script_with_callback("say('early'); 1", |s| log("eval", format!("early {s:?}"))).unwrap();
  finished(1);
  settle(100);
  flush("before the page");
  for js in [
    "1", "1.5", "'a\"b'", "true", "null", "undefined", "({a:[1,{b:2}]})", "(function(){})", "NaN", "new Date(0)",
    "10n", "Symbol('x')", "let o={}; o.o=o; o", "throw new Error('x')", "}{", "Promise.resolve(1)", "'\u{e9}\u{1f600}'",
    "window.first", "typeof window.ipc.postMessage", "Object.isFrozen(window.ipc)", "'a\\u0000b'",
  ] {
    log("eval", format!("{js:?} = {:?}", eval(&view, js)));
  }
  flush("values");
  message(&view, "say('plain')");
  message(&view, "say(12)");
  message(&view, "say({a:1})");
  message(&view, "say('nul\\u0000after')");
  message(&view, "say('\u{e9}\u{1f600}')");
  flush("messages");
  log("url", view.url().unwrap());
  log("id", view.id());
  view.load_html("<title>html</title><script>window.webkit.messageHandlers.ipc.postMessage('raw')</script>").unwrap();
  finished(1);
  settle(100);
  log("url", view.url().unwrap());
  flush("html");
}

fn scheme_scenario() {
  let p = place();
  let mut context = WebContext::new(None);
  let view = builder(&mut context, "main")
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_asynchronous_custom_protocol("ipc".into(), serve)
    .with_url("app://localhost/one?a=b%20c#frag")
    .build_gtk(&p.area)
    .unwrap();
  finished(1);
  flush("page");
  fetch(&view, "get", "{}");
  fetch(&view, "echo", "{method:'POST', headers:{'x-test':'1'}, body:'hello'}");
  fetch(&view, "echo", "{method:'PUT', body:new Uint8Array(3000).fill(65)}");
  flush("requests");
  message(&view, "fetch('ipc://localhost/echo', {method:'POST', body:'a'}).then(async r => say('other scheme ' + r.status + ' ' + await r.text()), e => say('other scheme ' + e.name))");
  message(&view, "fetch('ipc://localhost/echo', {method:'POST', headers:{'x-test':'1'}, body:'b'}).then(async r => say('with a header ' + r.status + ' ' + await r.text()), e => say('with a header ' + e.name))");
  flush("requests to another origin");
  fetch(&view, "late", "{}");
  fetch(&view, "missing", "{}");
  fetch(&view, "empty", "{}");
  fetch(&view, "headers", "{}");
  fetch(&view, "plain", "{}");
  flush("answers");
  view.evaluate_script("fetch('app://localhost/never').then(() => say('answered'), e => say('failed ' + e.name))").unwrap();
  view.evaluate_script("fetch('app://localhost/dropped').then(() => say('answered'), e => say('failed ' + e.name))").unwrap();
  until("requests", || count("scheme") >= 2);
  settle(300);
  flush("no answer");
  let mut headers = HeaderMap::new();
  headers.insert("x-test", HeaderValue::from_static("yes"));
  view.load_url_with_headers("app://localhost/two", headers).unwrap();
  finished(1);
  flush("with headers");
  drop(view);
  for responder in KEPT.lock().unwrap().drain(..) {
    responder.respond(Response::new(b"too late".to_vec()));
  }
  settle(200);
  flush("answered after the web view has gone");
}

fn shared_scenario() {
  let p = place();
  let mut context = WebContext::new(None);
  let first = builder(&mut context, "first")
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_url("app://localhost/one")
    .build_gtk(&p.area)
    .unwrap();
  finished(1);
  let twice = builder(&mut context, "x").with_asynchronous_custom_protocol("app".into(), serve).build_gtk(&p.area);
  log("error", twice.err().unwrap().to_string());
  let second = builder(&mut context, "second").with_url("app://localhost/two").build_gtk(&p.area).unwrap();
  finished(2);
  flush("two web views");
  drop(first);
  second.load_url("app://localhost/three").unwrap();
  finished(1);
  fetch(&second, "get", "{}");
  flush("the first has gone");
  drop(context);
  fetch(&second, "get", "{}");
  second.load_url("app://localhost/four").unwrap();
  finished(1);
  flush("the context has gone");
}

/// The names below the directory for downloads, which compare.sh sets up.
fn short(path: &std::path::Path) -> String {
  let base = std::env::var("REFERENCE_DOWNLOADS").unwrap();
  path.to_string_lossy().replace(&base, "DOWNLOADS")
}

fn downloads(context: &mut WebContext, id: &'static str, allow: bool, area: &gtk::Box) -> WebView {
  builder(context, id)
    .with_download_started_handler(move |url, path| {
      log("download", format!("{id} started {} {}", &url[..url.len().min(50)], short(path)));
      allow
    })
    .with_download_completed_handler(move |url, path, ok| {
      log("download", format!("{id} completed {} {:?} {ok}", &url[..url.len().min(50)], path.map(|p| short(&p))))
    })
    .with_asynchronous_custom_protocol(format!("app{id}"), serve)
    .with_url(format!("app{id}://localhost/one"))
    .build_gtk(area)
    .unwrap()
}

fn download_scenario() {
  let p = place();
  let mut context = WebContext::new(None);
  let first = downloads(&mut context, "a", true, &p.area);
  finished(1);
  flush("page");
  let click = |view: &WebView, href: &str, name: &str, lines: usize| {
    let n = count("download");
    view
      .evaluate_script(&format!(
        "(() => {{ const a = document.createElement('a'); a.href = '{href}'; a.download = '{name}'; document.body.append(a); a.click() }})()"
      ))
      .unwrap();
    until("download", || count("download") >= n + lines);
    settle(200);
  };
  click(&first, "data:text/plain,hello", "note.txt", 2);
  click(&first, "data:text/plain,hello", "note.txt", 2);
  click(&first, "data:text/plain,hello", "a.tar.gz", 2);
  click(&first, "data:text/plain,hello", "a.tar.gz", 2);
  click(&first, "data:text/plain,hello", "noext", 2);
  click(&first, "data:attachment/text,sometext", "", 2);
  click(&first, "appa://localhost/file", "", 1);
  flush("one web view");
  let second = downloads(&mut context, "b", false, &p.area);
  finished(1);
  flush("second web view");
  click(&second, "data:text/plain,two", "second.txt", 3);
  flush("two web views");
  drop(first);
  click(&second, "data:text/plain,two", "third.txt", 3);
  flush("the first has gone");
  let p2 = place();
  let mut other = WebContext::new(None);
  let refusing = downloads(&mut other, "c", false, &p2.area);
  finished(1);
  click(&refusing, "data:text/plain,no", "no.txt", 2);
  flush("refused");
}

fn navigation_scenario() {
  let p = place();
  let mut context = WebContext::new(None);
  let view = builder(&mut context, "main")
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_navigation_handler(|url| {
      log("navigation", url.clone());
      !url.contains("refused")
    })
    .with_url("app://localhost/one")
    .build_gtk(&p.area)
    .unwrap();
  finished(1);
  flush("first");
  view.load_url("app://localhost/refused").unwrap();
  settle(300);
  log("url", view.url().unwrap());
  flush("refused");
  view.evaluate_script("location.href = 'app://localhost/two'").unwrap();
  finished(1);
  view.evaluate_script("location.hash = 'x'").unwrap();
  settle(200);
  log("history", format!("{} {}", view.can_go_back().unwrap(), view.can_go_forward().unwrap()));
  flush("by the page");
  view.go_back().unwrap();
  settle(200);
  view.go_back().unwrap();
  finished(1);
  settle(200);
  log("url", view.url().unwrap());
  log("history", format!("{} {}", view.can_go_back().unwrap(), view.can_go_forward().unwrap()));
  view.reload().unwrap();
  finished(2);
  view.go_forward().unwrap();
  finished(3);
  log("url", view.url().unwrap());
  flush("history");
}

/// Closes the web view inside of one of its handlers, and lets the loop run on.
fn close_scenario(place_of_close: &str) {
  let p = place();
  let mut context = WebContext::new(None);
  let at = place_of_close.to_string();
  let close = move |here: &str| {
    if at == here {
      let view = CLOSING.with(|v| v.borrow_mut().take());
      log("close", format!("in {here} {}", view.is_some()));
      drop(view);
    }
  };
  let (c1, c2, c3, c4, c5, c6, c7) =
    (close.clone(), close.clone(), close.clone(), close.clone(), close.clone(), close.clone(), close.clone());
  let view = WebViewBuilder::new_with_web_context(&mut context)
    .with_id("main")
    .with_ipc_handler(move |r| {
      log("ipc", format!("{:?}", r.body()));
      c1("ipc");
    })
    .with_document_title_changed_handler(move |t| {
      log("title", format!("{t:?}"));
      c2("title");
    })
    .with_on_page_load_handler(move |e, _| {
      let e = if matches!(e, PageLoadEvent::Started) { "started" } else { "finished" };
      log("load", e);
      c3(e);
    })
    .with_navigation_handler(move |url| {
      log("navigation", url.clone());
      if url.ends_with("one") {
        c4("navigation");
      }
      true
    })
    .with_new_window_req_handler(move |url, _| {
      log("window", url);
      c5("window");
      NewWindowResponse::Deny
    })
    .with_permission_handler(move |kind| {
      log("permission", format!("{kind:?}").to_lowercase());
      c6("permission");
      PermissionResponse::Deny
    })
    .with_asynchronous_custom_protocol("app".into(), move |id, request, responder| {
      let page = request.uri().path().contains("one");
      serve(id, request, responder);
      if page {
        c7("scheme");
      }
    })
    .with_url("app://localhost/one")
    .build_gtk(&p.area)
    .unwrap();
  CLOSING.with(|v| *v.borrow_mut() = Some(view));
  until("page", || CLOSING.with(|c| c.borrow().is_none()) || LOG.lock().unwrap().get("load").is_some_and(|l| l.contains(&"finished".into())));
  settle(500); // for the title
  CLOSING.with(|v| {
    let Some(v) = &*v.borrow() else { return };
    v.evaluate_script("say('hello'); window.open('app://localhost/popup'); navigator.geolocation.getCurrentPosition(() => {}, () => {})").unwrap();
  });
  settle(700);
  log("left", format!("{} children", p.area.children().len()));
  flush(place_of_close);
  // The context and the window still work.
  let again = WebViewBuilder::new_with_web_context(&mut context)
    .with_id("again")
    .with_on_page_load_handler(|e, url| {
      log("load", format!("again {} {url}", if matches!(e, PageLoadEvent::Started) { "started" } else { "finished" }))
    })
    .with_url("app://localhost/two")
    .build_gtk(&p.area)
    .unwrap();
  finished(1);
  log("eval", eval(&again, "document.title"));
  flush("another web view");
}

fn window_scenario() {
  let p = place();
  let mut context = WebContext::new(None);
  let made: Rc<RefCell<Vec<(gtk::Window, WebView)>>> = Rc::default();
  let created = made.clone();
  let view = builder(&mut context, "main")
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_new_window_req_handler(move |url, features| {
      log("window", format!("{url} size={:?} position={:?}", features.size, features.position));
      if url.contains("allow") {
        NewWindowResponse::Allow
      } else if url.contains("create") {
        let window = gtk::Window::new(gtk::WindowType::Toplevel);
        let area = gtk::Box::new(gtk::Orientation::Vertical, 0);
        window.add(&area);
        let popup = WebViewBuilder::new()
          .with_related_view(features.opener.webview.clone())
          .with_id("popup")
          .with_on_page_load_handler(|e, url| {
            log("load", format!("popup {} {url}", if matches!(e, PageLoadEvent::Started) { "started" } else { "finished" }))
          })
          .build_gtk(&area)
          .unwrap();
        window.show_all();
        let webview = popup.webview();
        created.borrow_mut().push((window, popup));
        NewWindowResponse::Create { webview }
      } else {
        NewWindowResponse::Deny
      }
    })
    .with_url("app://localhost/one")
    .build_gtk(&p.area)
    .unwrap();
  finished(1);
  flush("page");
  let windows = |app: &gtk::Application| {
    let mut all: Vec<String> = app
      .windows()
      .iter()
      .map(|w| {
        let area = w.child().unwrap().downcast::<gtk::Container>().unwrap();
        format!("{:?}:{}", w.title().map(|t| t.to_string()).unwrap_or_default(), area.children().len())
      })
      .collect();
    all.sort();
    log("windows", all.join(" "));
  };
  let open = |path: &str| {
    let n = count("window");
    let r = eval(&view, &format!("window.w = window.open('app://localhost/{path}'); window.w ? 'object' : 'null'"));
    log("open", format!("{path} {r}"));
    until("window", || count("window") > n);
    settle(700);
  };
  open("deny");
  windows(&p.app);
  flush("deny");
  open("create");
  log("eval", format!("closed {}", eval(&view, "window.w.closed")));
  flush("create");
  view.evaluate_script("window.w.close()").unwrap();
  settle(300);
  log("eval", format!("closed {}", eval(&view, "window.w.closed")));
  log("popup", format!("{:?}", made.borrow()[0].1.url()));
  made.borrow_mut().clear();
  settle(300);
  flush("closed by the page");
  open("allow1");
  windows(&p.app);
  flush("allow");
  open("allow2");
  windows(&p.app);
  flush("a second one");
  let one = p.app.windows().into_iter().find(|w| w.title().is_some_and(|t| t.contains("allow1"))).unwrap();
  one.close();
  settle(300);
  windows(&p.app);
  flush("the first is closed");
  log("eval", eval(&view, "document.title"));
  flush("the opener");
}

/// How many references there are to an object.
fn references(object: &impl IsA<gtk::glib::Object>) -> String {
  let object = object.as_ref();
  // SAFETY: the caller holds a reference, and this is the thread of GTK.
  unsafe { (*gtk::glib::translate::ToGlibPtr::<*mut gtk::glib::gobject_ffi::GObject>::to_glib_none(object).0).ref_count.to_string() }
}

/// What is left when everything is closed: only the references that the scenario itself has.
fn release_scenario() {
  let p = place();
  let mut context = WebContext::new(None);
  let popup: Rc<RefCell<Option<WebView>>> = Rc::default();
  let created = popup.clone();
  let area = p.area.clone();
  let view = builder(&mut context, "main")
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_navigation_handler(|_| true)
    .with_permission_handler(|_| PermissionResponse::Deny)
    .with_drag_drop_handler(|_| false)
    .with_download_started_handler(|_, _| true)
    .with_new_window_req_handler(move |_, features| {
      let view = WebViewBuilder::new().with_related_view(features.opener.webview.clone()).build_gtk(&area).unwrap();
      let webview = view.webview();
      *created.borrow_mut() = Some(view);
      NewWindowResponse::Create { webview }
    })
    .with_url("app://localhost/one")
    .build_gtk(&p.area)
    .unwrap();
  finished(1);
  fetch(&view, "never", "{signal: AbortSignal.timeout(100)}");
  view.evaluate_script("window.w = window.open('app://localhost/popup')").unwrap();
  settle(500);
  view.evaluate_script("window.w.close()").unwrap();
  settle(300);
  let first = view.webview();
  let web_context = webkit2gtk::WebViewExt::context(&first).unwrap();
  let second = popup.borrow().as_ref().unwrap().webview();
  drop(popup.borrow_mut().take());
  settle(500);
  log("references", format!("popup {}", references(&second)));
  drop(second);
  drop(view);
  settle(500);
  log("references", format!("web view {}", references(&first)));
  drop(first);
  settle(500);
  log("references", format!("context {}", references(&web_context)));
  drop(context);
  KEPT.lock().unwrap().clear();
  settle(500);
  log("references", format!("context at the end {}", references(&web_context)));
  flush("released");
}

fn permission_scenario() {
  for (answer, name) in
    [(PermissionResponse::Allow, "allow"), (PermissionResponse::Deny, "deny"), (PermissionResponse::Default, "default")]
  {
    let p = place();
    let mut context = WebContext::new(None);
    let view = builder(&mut context, "main")
      .with_asynchronous_custom_protocol("app".into(), serve)
      .with_permission_handler(move |kind| {
        log("permission", format!("{kind:?}").to_lowercase());
        answer
      })
      .with_url("app://localhost/one")
      .build_gtk(&p.area)
      .unwrap();
    finished(1);
    message(&view, "typeof Notification === 'undefined' ? say('no Notification') : Notification.requestPermission().then(r => say('notification ' + r), e => say(e.name))");
    view
      .evaluate_script("navigator.geolocation ? navigator.geolocation.getCurrentPosition(() => say('position'), e => say('position ' + e.code)) : say('no geolocation')")
      .unwrap();
    until("position", || count("permission") >= 2 || count("ipc") >= 2);
    settle(200);
    // Whether there is a position depends on the machine.
    LOG.lock().unwrap().entry("ipc".into()).or_default().retain(|l| !l.contains("position 2") && !l.contains("position 3"));
    flush(name);
  }
}

fn button(view: &webkit2gtk::WebView, number: u32, press: bool, x: f64, y: f64, state: gdk::ModifierType) {
  let mut event =
    gdk::Event::new(if press { gdk::EventType::ButtonPress } else { gdk::EventType::ButtonRelease });
  unsafe {
    use gtk::glib::translate::{ToGlibPtr, ToGlibPtrMut};
    let e: *mut gdk::ffi::GdkEvent = event.to_glib_none_mut().0;
    let e = e as *mut gdk::ffi::GdkEventButton;
    (*e).window = view.window().unwrap().to_glib_full();
    (*e).x = x;
    (*e).y = y;
    (*e).button = number;
    (*e).state = state.bits();
  }
  view.event(&event);
}

fn mouse_scenario() {
  let p = place();
  let mut context = WebContext::new(None);
  let view = builder(&mut context, "main")
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_initialization_script(
      "for (const t of ['mousedown', 'mouseup']) window.addEventListener(t, e => { window.ipc.postMessage([t, e.button, e.buttons, e.clientX, e.clientY, e.detail, e.ctrlKey, e.shiftKey, e.altKey, e.metaKey, e.isTrusted].join(' ')); if (window.stay) e.preventDefault() })",
    )
    .with_url("app://localhost/one")
    .build_gtk(&p.area)
    .unwrap();
  finished(1);
  view.load_url("app://localhost/two").unwrap();
  finished(2);
  let raw = view.webview();
  flush("pages");
  eval(&view, "window.stay = true");
  let none = gdk::ModifierType::empty();
  let all = gdk::ModifierType::BUTTON1_MASK
    | gdk::ModifierType::BUTTON2_MASK
    | gdk::ModifierType::BUTTON3_MASK
    | gdk::ModifierType::CONTROL_MASK
    | gdk::ModifierType::SHIFT_MASK
    | gdk::ModifierType::MOD1_MASK
    | gdk::ModifierType::SUPER_MASK;
  button(&raw, 8, true, 10.0, 20.0, none);
  button(&raw, 9, true, 10.5, 20.25, all);
  button(&raw, 8, false, 10.0, 20.0, none);
  button(&raw, 9, false, 10.0, 20.0, none);
  until("buttons", || count("ipc") >= 4);
  view.zoom(2.0).unwrap();
  button(&raw, 8, true, 10.0, 21.0, none);
  button(&raw, 8, false, 1e-7, 21.0, none);
  until("buttons", || count("ipc") >= 6);
  view.zoom(1.0).unwrap();
  flush("prevented");
  eval(&view, "window.stay = false");
  button(&raw, 8, true, 10.0, 20.0, none);
  button(&raw, 8, false, 10.0, 20.0, none);
  finished(1);
  settle(200);
  log("url", view.url().unwrap());
  flush("back");
  button(&raw, 9, true, 10.0, 20.0, none);
  button(&raw, 9, false, 10.0, 20.0, none);
  finished(1);
  settle(200);
  log("url", view.url().unwrap());
  flush("forward");
}

fn xdotool(args: &[&str]) {
  let ok = Command::new("xdotool").args(args).status().is_ok_and(|s| s.success());
  if !ok {
    log("xdotool", format!("failed {args:?}"));
  }
  settle(80);
}

fn drag_scenario() {
  let p = place();
  p.window.move_(300, 100);
  let source = gtk::Window::new(gtk::WindowType::Popup);
  source.set_default_size(100, 100);
  source.move_(10, 100);
  source.add_events(gdk::EventMask::BUTTON_PRESS_MASK | gdk::EventMask::BUTTON1_MOTION_MASK);
  source.drag_source_set(
    gdk::ModifierType::BUTTON1_MASK,
    &[gtk::TargetEntry::new("text/uri-list", gtk::TargetFlags::empty(), 0)],
    gdk::DragAction::COPY,
  );
  source.connect_drag_data_get(|_, _, data, _, _| {
    data.set_uris(&["file:///tmp/a%20b.txt", "file:///tmp/%ff%C3%A9", "https://example.com/x"]);
  });
  source.show_all();
  let mut context = WebContext::new(None);
  let over = RefCell::new(false);
  let view = builder(&mut context, "main")
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_drag_drop_handler(move |e| {
      let mut over = over.borrow_mut();
      match e {
        DragDropEvent::Enter { paths, position } => log("drag", format!("enter {paths:?} {position:?}")),
        // How many there are depends on the time.
        DragDropEvent::Over { position } => {
          if !*over {
            log("drag", format!("over inside={}", position.0 >= 0 && position.1 >= 0));
          }
          *over = true;
          return true;
        }
        DragDropEvent::Drop { paths, position } => log("drag", format!("drop {paths:?} {position:?}")),
        DragDropEvent::Leave => log("drag", "leave"),
        _ => log("drag", "other"),
      }
      *over = false;
      true
    })
    .with_url("app://localhost/one")
    .build_gtk(&p.area)
    .unwrap();
  finished(1);
  settle(500);
  let (_, x, y) = view.webview().window().unwrap().origin();
  let to = |dx: i32, dy: i32| xdotool(&["mousemove", &(x + dx).to_string(), &(y + dy).to_string()]);
  let begin = || {
    xdotool(&["mousemove", "40", "140"]);
    xdotool(&["mousedown", "1"]);
    xdotool(&["mousemove", "60", "150"]);
    xdotool(&["mousemove", "90", "160"]);
  };
  flush("page");
  begin();
  to(50, 60);
  to(70, 80);
  to(100, 90);
  settle(300);
  xdotool(&["mousemove", "150", "400"]);
  settle(300);
  xdotool(&["mouseup", "1"]);
  settle(500);
  flush("in and out");
  begin();
  to(50, 60);
  to(70, 80);
  to(100, 90);
  settle(300);
  xdotool(&["mouseup", "1"]);
  settle(700);
  flush("drop");
}

fn bounds_scenario() {
  let app = gtk::Application::new(None, gtk::gio::ApplicationFlags::NON_UNIQUE);
  app.register(gtk::gio::Cancellable::NONE).unwrap();
  let window = gtk::ApplicationWindow::new(&app);
  window.set_default_size(400, 300);
  let both = gtk::Box::new(gtk::Orientation::Vertical, 0);
  let fixed = gtk::Fixed::new();
  let other = gtk::Fixed::new();
  let area = gtk::Box::new(gtk::Orientation::Vertical, 0);
  both.pack_start(&fixed, true, true, 0);
  both.pack_start(&area, false, false, 0);
  both.pack_start(&other, false, false, 0);
  window.add(&both);
  window.show_all();
  let rect = |x: f64, y: f64, w: f64, h: f64| Rect {
    position: LogicalPosition::new(x, y).into(),
    size: LogicalSize::new(w, h).into(),
  };
  let mut context = WebContext::new(None);
  let view = builder(&mut context, "main")
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_user_agent("reference/1")
    .with_bounds(rect(10.0, 20.0, 120.4, 80.6))
    .with_url("app://localhost/one")
    .build_gtk(&fixed)
    .unwrap();
  finished(1);
  let show = |what: &str| {
    let b = view.bounds().unwrap();
    let a = view.webview().allocation();
    log("bounds", format!(
      "{what} {:?} {:?} at {},{} visible={}",
      b.position.to_logical::<f64>(1.0), b.size.to_logical::<f64>(1.0), a.x(), a.y(), view.webview().get_visible()
    ));
  };
  show("made");
  log("eval", eval(&view, "[innerWidth, innerHeight, navigator.userAgent]"));
  view.set_bounds(rect(30.0, 40.0, 150.0, 90.0)).unwrap();
  show("set");
  view.set_visible(false).unwrap();
  show("hidden");
  view.set_visible(true).unwrap();
  settle(200);
  show("shown");
  view.reparent(&area).unwrap();
  settle(200);
  log("parent", view.webview().parent().unwrap().type_().name());
  view.reparent(&other).unwrap();
  settle(200);
  log("parent", view.webview().parent().unwrap().type_().name());
  view.focus().unwrap();
  view.focus_parent().unwrap();
  log("focus", view.webview().has_focus().to_string());
  flush("bounds");
  view.open_devtools();
  log("devtools", view.is_devtools_open().to_string());
  settle(700);
  log("devtools", view.is_devtools_open().to_string());
  view.close_devtools();
  settle(300);
  log("devtools", view.is_devtools_open().to_string());
  flush("devtools");
}

fn cookie_scenario() {
  use wry::cookie::{Cookie, Expiration, SameSite, time::{Duration as Span, OffsetDateTime}};
  let p = place();
  let mut context = WebContext::new(None);
  let view = builder(&mut context, "main")
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_url("app://localhost/one")
    .build_gtk(&p.area)
    .unwrap();
  finished(1);
  let show = |what: &str, mut all: Vec<Cookie<'static>>| {
    all.sort_by_key(|c| c.name().to_string());
    log("cookies", format!("{what}: {}", all.len()));
    for c in all {
      let expires = match c.expires() {
        Some(Expiration::DateTime(t)) if t.unix_timestamp() == 4102444800 => "2100",
        Some(Expiration::DateTime(_)) => "soon",
        _ => "session",
      };
      log("cookies", format!(
        "{}={} domain={:?} path={:?} secure={:?} http={:?} site={} {expires}",
        c.name(), c.value(), c.domain(), c.path(), c.secure(), c.http_only(),
        c.same_site().map_or("none".into(), |s| s.to_string().to_lowercase())
      ));
    }
  };
  show("empty", view.cookies().unwrap());
  let date = OffsetDateTime::from_unix_timestamp(4102444800).unwrap();
  let a = Cookie::build(("a", "1")).domain("example.com").path("/").expires(date).same_site(SameSite::Lax).build();
  let b = Cookie::build(("b", "2")).domain("example.com").path("/x").secure(true).http_only(true).max_age(Span::hours(1)).same_site(SameSite::Strict).build();
  let c = Cookie::build(("c", "3")).domain("other.example").path("/").build();
  for cookie in [&a, &b, &c] {
    log("set", format!("{:?}", view.set_cookie(cookie).map_err(|e| e.to_string())));
  }
  show("all", view.cookies().unwrap());
  show("http", view.cookies_for_url("http://example.com/").unwrap());
  show("https", view.cookies_for_url("https://example.com/x/y").unwrap());
  show("nowhere", view.cookies_for_url("https://nowhere.example/").unwrap());
  log("delete", format!("{:?}", view.delete_cookie(&a).map_err(|e| e.to_string())));
  show("deleted", view.cookies().unwrap());
  view.clear_all_browsing_data().unwrap();
  settle(500);
  show("cleared", view.cookies().unwrap());
  flush("cookies");
}

/// Is the address of the last PageLoadEvent::Started the one of the document that sends a message?
fn order_scenario() {
  let p = place();
  let mut context = WebContext::new(None);
  let committed = Rc::new(RefCell::new(String::new()));
  let view = WebViewBuilder::new_with_web_context(&mut context)
    .with_ipc_handler({
      let committed = committed.clone();
      move |r| {
        let (what, from) = r.body().split_once(' ').unwrap();
        let same = |a: &str| if a == from { "own" } else { "other" };
        log(what, format!("{from} committed={} view={}", same(&committed.borrow()), same(&r.uri().to_string())));
      }
    })
    .with_on_page_load_handler({
      let committed = committed.clone();
      move |e, url| match e {
        PageLoadEvent::Started => *committed.borrow_mut() = url,
        PageLoadEvent::Finished => log("load", format!("main finished {url}")),
      }
    })
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_initialization_script_for_main_only(ORDER_MAIN, true)
    .with_initialization_script_for_main_only(ORDER_ALL, false)
    .with_url("app://localhost/0")
    .build_gtk(&p.area)
    .unwrap();
  finished(1);
  flush("first");
  for host in ["localhost", "other"] {
    for n in 1..=20 {
      let to = if n % 2 == 0 { "localhost" } else { host };
      let (before, starts) = (count("load"), count("start"));
      view.load_url(&format!("app://{to}/{n}")).unwrap();
      until("page", || count("load") > before && count("start") > starts);
    }
    settle(200);
    flush(host);
  }
  view.evaluate_script("let f = document.createElement('iframe'); f.src = 'app://other/frame'; document.body.append(f)").unwrap();
  until("frame", || count("frame,string,undefined,undefined") > 0 && count("scheme") > 1);
  flush("frame");
}

#[derive(Default)]
struct Flight {
  committed: String,
  /// The value of the document that said it is ready after the last commit.
  value: String,
  /// Messages of the committed page since its commit.
  own: usize,
  /// Messages that came with the address of another document than the committed one.
  strangers: usize,
  /// Those of them that have the value of the committed document.
  taken: usize,
  /// Messages of the committed address that do not have its value.
  refused: usize,
}

/// Leaves pages that send messages without a pause. Is one counted for a page that did not send it?
fn flight_scenario() {
  let p = place();
  let mut context = WebContext::new(None);
  let flight = Rc::new(RefCell::new(Flight::default()));
  let view = WebViewBuilder::new_with_web_context(&mut context)
    .with_ipc_handler({
      let flight = flight.clone();
      move |r| {
        let mut f = flight.borrow_mut();
        let parts: Vec<&str> = r.body().split(' ').collect();
        let (what, from, value) = (parts[0], parts[1], parts[2]);
        let own = from == f.committed;
        if what == "ready" && own {
          f.value = value.into();
        }
        match (own, value == f.value) {
          (true, true) => f.own += 1,
          (true, false) => f.refused += 1,
          (false, same) => {
            f.strangers += 1;
            f.taken += usize::from(same);
          }
        }
      }
    })
    .with_on_page_load_handler({
      let flight = flight.clone();
      move |e, url| {
        if matches!(e, PageLoadEvent::Started) {
          let mut f = flight.borrow_mut();
          (f.committed, f.value, f.own) = (url, String::new(), 0);
        }
      }
    })
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_initialization_script(FLIGHT)
    .with_url("app://localhost/0")
    .build_gtk(&p.area)
    .unwrap();
  let web_context = webkit2gtk::WebViewExt::context(&view.webview()).unwrap();
  log("process swap", webkit2gtk::WebContextExt::is_process_swap_on_cross_site_navigation_enabled(&web_context).to_string());
  let many = |to: &str| {
    until(to, || {
      let f = flight.borrow();
      f.committed == to && f.own >= 100
    })
  };
  many("app://localhost/0");
  for host in ["localhost", "other"] {
    for n in 1..=20 {
      let to = format!("app://{}/{n}", if n % 2 == 0 { "localhost" } else { host });
      view.load_url(&to).unwrap();
      many(&to);
    }
    let f = flight.borrow();
    log("flight", format!("from another page {}, taken for the committed one {}, refused of its own {}", f.strangers, f.taken, f.refused));
    LOG.lock().unwrap().remove("scheme");
    flush(host);
  }
}

const FLIGHT: &str = "(() => { const own = crypto.getRandomValues(new Uint8Array(16)).join('.'); const say = what => webkit.messageHandlers.ipc.postMessage(what + ' ' + location.href + ' ' + own); const many = () => { for (let i = 0; i < 20; i++) say('flight') }; say('ready'); many(); setInterval(many, 4); addEventListener('pagehide', () => { for (let i = 0; i < 10; i++) many() }) })()";

const ORDER_MAIN: &str = "window.key = 1; webkit.messageHandlers.ipc.postMessage('start ' + location.href); addEventListener('pagehide', () => webkit.messageHandlers.ipc.postMessage('leave ' + location.href))";
const ORDER_ALL: &str = "if (window !== top) webkit.messageHandlers.ipc.postMessage(['frame', typeof location.href, typeof window.key, typeof window.ipc] + ' ' + location.href), fetch('app://localhost/echo', {method:'POST', body:'frame'})";

struct Handle(raw_window_handle::RawWindowHandle);
impl raw_window_handle::HasWindowHandle for Handle {
  fn window_handle(&self) -> std::result::Result<raw_window_handle::WindowHandle<'_>, raw_window_handle::HandleError> {
    Ok(unsafe { raw_window_handle::WindowHandle::borrow_raw(self.0) })
  }
}

fn x11_scenario() {
  let p = place();
  settle(200);
  let xid = p.window.window().unwrap().downcast::<gdkx11::X11Window>().unwrap().xid();
  let handle = Handle(raw_window_handle::XlibWindowHandle::new(xid).into());
  let mut context = WebContext::new(None);
  let rect = |x: f64, y: f64, w: f64, h: f64| Rect {
    position: wry::dpi::PhysicalPosition::new(x as i32, y as i32).into(),
    size: wry::dpi::PhysicalSize::new(w as u32, h as u32).into(),
  };
  let view = builder(&mut context, "main")
    .with_asynchronous_custom_protocol("app".into(), serve)
    .with_bounds(rect(10.0, 20.0, 120.0, 80.0))
    .with_url("app://localhost/one")
    .build_as_child(&handle)
    .unwrap();
  finished(1);
  settle(200);
  let show = |what: &str| {
    let b = view.bounds().unwrap();
    log("bounds", format!("{what} {:?} {:?}", b.position.to_logical::<f64>(1.0), b.size.to_logical::<f64>(1.0)));
  };
  show("made");
  log("eval", eval(&view, "[innerWidth, innerHeight]"));
  view.set_bounds(rect(30.0, 40.0, 150.0, 90.0)).unwrap();
  settle(200);
  show("set");
  view.set_visible(false).unwrap();
  settle(100);
  view.set_visible(true).unwrap();
  settle(100);
  show("shown again");
  log("eval", eval(&view, "document.title"));
  flush("child");
  drop(view);
  settle(300);
  log("window", p.window.is_visible().to_string());
  let bad = Handle(raw_window_handle::RawWindowHandle::Xcb(raw_window_handle::XcbWindowHandle::new(1.try_into().unwrap())));
  log("error", WebViewBuilder::new().build(&bad).err().unwrap().to_string());
  flush("closed");
}

fn main() {
  let scenario = std::env::args().nth(1).expect("a scenario");
  gtk::init().unwrap();
  match scenario.split_once('-') {
    Some(("close", place)) => close_scenario(place),
    _ => match scenario.as_str() {
      "eval" => eval_scenario(),
      "scheme" => scheme_scenario(),
      "shared" => shared_scenario(),
      "download" => download_scenario(),
      "navigation" => navigation_scenario(),
      "window" => window_scenario(),
      "permission" => permission_scenario(),
      "release" => release_scenario(),
      "mouse" => mouse_scenario(),
      "drag" => drag_scenario(),
      "bounds" => bounds_scenario(),
      "cookie" => cookie_scenario(),
      "flight" => flight_scenario(),
      "order" => order_scenario(),
      "x11" => x11_scenario(),
      "version" => {
        let v = wry::webview_version().unwrap();
        println!("version: {} parts", v.split('.').count());
      }
      _ => panic!("unknown scenario"),
    },
  }
}
