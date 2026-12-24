// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The unmodified crates window-vibrancy and wry, for the comparison with their Go translation.
// `glass` writes the views down that liquid glass adds and removes. `proxy` writes down what a web view
// sends to its proxy. The Go side is in windowvibrancy/macos_appkit_darwin_test.go and
// wry/wkwebview/proxy_darwin_test.go. Both open native objects: run this on a CI runner only.

use std::{
  io::{BufRead, BufReader, Read, Write},
  net::TcpListener,
  sync::mpsc,
  time::{Duration, Instant},
};

use objc2::{
  msg_send,
  rc::{autoreleasepool, Retained, Weak},
  runtime::AnyClass,
  MainThreadMarker, MainThreadOnly,
};
use objc2_app_kit::{NSApplication, NSBackingStoreType, NSBox, NSColor, NSView, NSWindow, NSWindowStyleMask};
use objc2_foundation::{NSDate, NSPoint, NSRect, NSRunLoop, NSSize};
use raw_window_handle::{AppKitWindowHandle, HandleError, HasWindowHandle, RawWindowHandle, WindowHandle};
use window_vibrancy::{apply_liquid_glass, clear_liquid_glass, LiquidGlassOptions, NSGlassEffectViewStyle};
use wry::{PageLoadEvent, ProxyConfig, ProxyEndpoint, WebViewBuilder};

struct Handle(Retained<NSView>);

impl HasWindowHandle for Handle {
  fn window_handle(&self) -> Result<WindowHandle<'_>, HandleError> {
    let view = std::ptr::NonNull::from(&*self.0).cast();
    Ok(unsafe { WindowHandle::borrow_raw(RawWindowHandle::AppKit(AppKitWindowHandle::new(view))) })
  }
}

fn frame(width: f64, height: f64) -> NSRect {
  NSRect::new(NSPoint::new(0., 0.), NSSize::new(width, height))
}

fn main() {
  let mtm = MainThreadMarker::new().unwrap();
  match std::env::args().nth(1).as_deref() {
    Some("glass") => glass(mtm),
    Some("proxy") => proxy(mtm),
    Some("attachment") => attachment(mtm),
    _ => panic!("glass, proxy, or attachment"),
  }
}

fn tree(step: &str, container: &NSView) {
  println!("{step}");
  let glass = AnyClass::get(c"NSGlassEffectView").expect("macOS 26 is needed");
  for view in container.subviews() {
    let f = view.frame();
    let size = format!("{}x{} mask {}", f.size.width, f.size.height, view.autoresizingMask().0);
    let is_glass: bool = unsafe { msg_send![&view, isKindOfClass: glass] };
    if let Some(b) = view.downcast_ref::<NSBox>() {
      let layer = view.layer().unwrap();
      let color: bool = unsafe { msg_send![&b.fillColor(), isEqual: &*NSColor::windowBackgroundColor()] };
      println!(
        "  box {size} type {} transparent {} border {} window color {color} radius {} masks {}",
        b.boxType().0, b.isTransparent(), b.borderWidth(), layer.cornerRadius(), layer.masksToBounds()
      );
    } else if is_glass {
      let style: isize = unsafe { msg_send![&view, style] };
      let radius: f64 = unsafe { msg_send![&view, cornerRadius] };
      println!("  glass {size} style {style} radius {radius} tag {}", view.tag());
    } else {
      println!("  view {size} tag {}", view.tag());
    }
  }
}

fn glass(mtm: MainThreadMarker) {
  let container = Handle(NSView::initWithFrame(NSView::alloc(mtm), frame(100., 80.)));
  let page = NSView::initWithFrame(NSView::alloc(mtm), frame(100., 80.));
  container.0.addSubview(&page);
  let apply = || {
    let options = LiquidGlassOptions::new(NSGlassEffectViewStyle::Clear).opaque(true).radius(8.);
    autoreleasepool(|_| apply_liquid_glass(&container, options)).unwrap();
  };
  let clear = || autoreleasepool(|_| clear_liquid_glass(&container)).unwrap();
  let boxes = || -> Vec<Weak<NSView>> {
    autoreleasepool(|_| {
      let views = container.0.subviews();
      views.iter().filter(|v| v.downcast_ref::<NSBox>().is_some()).map(|v| Weak::from_retained(&v)).collect()
    })
  };
  let alive = |views: &[Weak<NSView>]| autoreleasepool(|_| views.iter().filter(|v| v.load().is_some()).count());
  let tree = |step: &str| autoreleasepool(|_| tree(step, &container.0));

  tree("start");
  apply();
  tree("apply");
  let first = boxes();
  println!("clear {}", clear());
  tree("cleared");
  println!("boxes alive {}", alive(&first));
  println!("clear {}", clear());
  apply();
  apply();
  tree("applied twice");
  let two = boxes();
  println!("clear {}", clear());
  tree("cleared after two");
  println!("boxes alive {}", alive(&two));
  apply();
  let left = boxes();
  println!("boxes alive {}", alive(&left));
  drop(container);
  println!("container gone, boxes alive {}", alive(&left));
}

// proxy accepts one connection for each kind of proxy and writes its first request down. Nothing is
// sent on, and the host does not exist.
fn proxy(mtm: MainThreadMarker) {
  let _app = NSApplication::sharedApplication(mtm);
  for kind in ["http", "socks"] {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let endpoint = ProxyEndpoint { host: "127.0.0.1".into(), port: listener.local_addr().unwrap().port().to_string() };
    let (sender, receiver) = mpsc::channel();
    std::thread::spawn(move || {
      let (mut stream, _) = listener.accept().unwrap();
      let line = if kind == "http" {
        let mut line = String::new();
        BufReader::new(&stream).read_line(&mut line).unwrap();
        line.trim_end().to_string()
      } else {
        let mut greeting = [0; 2];
        stream.read_exact(&mut greeting).unwrap();
        stream.read_exact(&mut vec![0; greeting[1] as usize]).unwrap();
        stream.write_all(&[5, 0]).unwrap();
        let mut head = [0; 5];
        stream.read_exact(&mut head).unwrap();
        let mut rest = vec![0; head[4] as usize + 2];
        stream.read_exact(&mut rest).unwrap();
        let (host, port) = rest.split_at(head[4] as usize);
        format!("version {} command {} type {} {}:{}", head[0], head[1], head[3], String::from_utf8_lossy(host), u16::from_be_bytes([port[0], port[1]]))
      };
      sender.send(line).unwrap();
    });
    let window = unsafe {
      NSWindow::initWithContentRect_styleMask_backing_defer(
        NSWindow::alloc(mtm), frame(200., 100.), NSWindowStyleMask::Titled, NSBackingStoreType::Buffered, false)
    };
    unsafe { window.setReleasedWhenClosed(false) };
    let config = if kind == "http" { ProxyConfig::Http(endpoint) } else { ProxyConfig::Socks5(endpoint) };
    let webview = WebViewBuilder::new()
      .with_incognito(true)
      .with_proxy_config(config)
      .with_url("https://proxy-test.invalid/")
      .build(&Handle(window.contentView().unwrap()))
      .unwrap();
    let end = Instant::now() + Duration::from_secs(60);
    let line = loop {
      if let Ok(line) = receiver.try_recv() {
        break line;
      }
      assert!(Instant::now() < end, "{kind}: nothing came to the proxy");
      NSRunLoop::currentRunLoop().runUntilDate(&NSDate::dateWithTimeIntervalSinceNow(0.05));
    };
    println!("{kind}: {line}");
    drop(webview);
    window.close();
  }
}

fn attachment(mtm: MainThreadMarker) {
  let _app = NSApplication::sharedApplication(mtm);
  let listener = TcpListener::bind("127.0.0.1:0").unwrap();
  let port = listener.local_addr().unwrap().port();
  std::thread::spawn(move || {
    for stream in listener.incoming().flatten() {
      let mut s = stream;
      let mut buf = [0u8; 4096];
      let _ = s.read(&mut buf);
      let body = b"<title>t</title>/attachment";
      let resp = format!(
        "HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nContent-Disposition: attachment; filename=file.tar.gz\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
        body.len()
      );
      let _ = s.write_all(resp.as_bytes());
      let _ = s.write_all(body);
    }
  });

  let tmp_dir = std::env::temp_dir().join(format!("wry-att-{}", std::process::id()));
  let _ = std::fs::create_dir_all(&tmp_dir);

  let cases = [
    ("custom", "tauri://localhost/attachment".to_string()),
    ("http", format!("http://127.0.0.1:{port}/attachment")),
  ];

  for (name, url) in cases {
    println!("=== case {name}: {url} ===");
    let events = std::rc::Rc::new(std::cell::RefCell::new(Vec::<String>::new()));
    let ev_load = events.clone();
    let ev_dl_start = events.clone();
    let ev_dl_done = events.clone();
    let dl_path = tmp_dir.join(format!("{name}.tar.gz"));
    let dl_path_for_cb = dl_path.clone();

    let window = unsafe {
      NSWindow::initWithContentRect_styleMask_backing_defer(
        NSWindow::alloc(mtm), frame(200., 100.), NSWindowStyleMask::Titled, NSBackingStoreType::Buffered, false)
    };
    unsafe { window.setReleasedWhenClosed(false) };

    let webview = WebViewBuilder::new()
      .with_incognito(true)
      .with_custom_protocol("tauri".into(), move |_id, req| {
        let path = req.uri().path().to_string();
        let body = format!("<title>t</title>{path}").into_bytes();
        let mut b = wry::http::Response::builder()
          .status(200)
          .header("content-type", "text/html");
        if path.starts_with("/attachment") {
          b = b.header("content-disposition", "attachment; filename=file.tar.gz");
        }
        b.body(std::borrow::Cow::Owned(body)).unwrap()
      })
      .with_on_page_load_handler(move |ev, u| {
        let kind = matches!(ev, PageLoadEvent::Finished);
        ev_load.borrow_mut().push(format!("load {kind} {u}"));
      })
      .with_download_started_handler(move |u, path| {
        *path = dl_path_for_cb.clone();
        ev_dl_start.borrow_mut().push(format!("download_started {u} {}", path.display()));
        true
      })
      .with_download_completed_handler(move |u, path, ok| {
        ev_dl_done.borrow_mut().push(format!("download_completed {u} {:?} {ok}", path.map(|p| p.display().to_string())));
      })
      .with_url(&url)
      .build(&Handle(window.contentView().unwrap()))
      .unwrap();

    let end = Instant::now() + Duration::from_secs(15);
    loop {
      let snap = events.borrow();
      let done = snap.iter().any(|e| e.starts_with("download_completed "))
        || snap.iter().any(|e| e.starts_with("load true "));
      drop(snap);
      if done || Instant::now() >= end {
        break;
      }
      NSRunLoop::currentRunLoop().runUntilDate(&NSDate::dateWithTimeIntervalSinceNow(0.05));
    }
    // Wait briefly in case a second event follows.
    let settle = Instant::now() + Duration::from_millis(500);
    while Instant::now() < settle {
      NSRunLoop::currentRunLoop().runUntilDate(&NSDate::dateWithTimeIntervalSinceNow(0.05));
    }
    for e in events.borrow().iter() {
      println!("  {e}");
    }
    println!("  file_exists={}", dl_path.exists());
    drop(webview);
    window.close();
  }
  let _ = std::fs::remove_dir_all(&tmp_dir);
}
