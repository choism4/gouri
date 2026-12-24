// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//! The scenario "states": what an application does with its windows first. The steps are those of states.go,
//! line for line.

use super::*;
use std::{cell::RefCell, sync::atomic::{AtomicIsize, Ordering}};
use tauri_runtime::{dpi::{LogicalUnit, Size}, window::WindowSizeConstraints};
use tauri_utils::Theme;

type Calls<'a> = Vec<(&'static str, Box<dyn Fn() -> Result<()> + 'a>)>;

/// The window of the script on Windows, set before the loop runs.
pub(super) static MAIN: AtomicIsize = AtomicIsize::new(0);

pub(super) fn script(rec: Recorder, handle: WryHandle<String>, main: Window) {
  let loaded = |name: &str, label: &str, file: &str| {
    ("ipc", json!({"label": label, "body": format!("loaded {name}"), "uri": address(file)}))
  };
  let ok = |name: &str, r: Result<()>| rec.fact(name, r.map(|()| "ok"));
  let size = |w: f64, h: f64| -> Size { LogicalSize::new(w, h).into() };
  let main_hwnd = MAIN.load(Ordering::SeqCst);
  let facts = |w: &Window, _hwnd: isize| {
    window_facts(&rec, w);
    rec.fact(&format!("{}.focused", w.label), w.dispatcher.is_focused());
    webview_facts(&rec, &format!("{} page", w.label), &w.webview.as_ref().unwrap().webview);
    #[cfg(windows)]
    rec.fact(&format!("{}.native", w.label), Ok(win32::native(_hwnd)));
  };
  rec.settle(Some(loaded("first", "main", "first.html")));
  facts(&main, main_hwnd);
  rec.cut("two windows");

  let builder = WindowBuilderWrapper::new().title("Other").inner_size(420.0, 300.0).position(300.0, 200.0);
  let mut pending = PendingWindow::new(builder, "other").unwrap();
  pending.set_webview(pending_webview(&rec, "other", "second.html"));
  let (tx, rx) = std::sync::mpsc::channel();
  let other = handle.create_window(pending, Some(move |_raw: RawWindow| {
    #[cfg(windows)]
    tx.send(_raw.hwnd).unwrap();
    #[cfg(not(windows))]
    tx.send(0isize).unwrap();
  })).unwrap();
  let other_hwnd = rx.recv().unwrap();
  listen(&rec, &other);
  rec.settle(Some(loaded("second", "other", "second.html")));
  facts(&main, main_hwnd);
  facts(&other, other_hwnd);

  let (d, o) = (&main.dispatcher, &other.dispatcher);
  let page = &main.webview.as_ref().unwrap().webview.dispatcher;
  let child: RefCell<Option<Webview>> = RefCell::new(None);
  type Page = <Rt as Runtime<String>>::WebviewDispatcher;
  let with_child = |f: &dyn Fn(&Page) -> Result<()>| f(&child.borrow().as_ref().unwrap().dispatcher);
  #[allow(unused_mut)]
  let mut states: Calls = vec![
    ("minimum size", Box::new(|| d.set_min_size(Some(size(400.0, 300.0))))),
    ("below the minimum", Box::new(|| d.set_size(size(200.0, 100.0)))),
    ("maximum size", Box::new(|| d.set_max_size(Some(size(700.0, 500.0))))),
    ("above the maximum", Box::new(|| d.set_size(size(900.0, 600.0)))),
    ("other limits", Box::new(|| d.set_size_constraints(WindowSizeConstraints {
      min_width: Some(LogicalUnit::new(450.0).into()),
      min_height: Some(LogicalUnit::new(350.0).into()),
      max_width: Some(LogicalUnit::new(600.0).into()),
      max_height: Some(LogicalUnit::new(400.0).into()),
    }))),
    ("between the limits", Box::new(|| d.set_size(size(500.0, 380.0)))),
    ("no limits", Box::new(|| d.set_size_constraints(WindowSizeConstraints::default()))),
    ("small size", Box::new(|| d.set_size(size(300.0, 200.0)))),
    ("normal size", Box::new(|| d.set_size(size(640.0, 480.0)))),

    ("minimize", Box::new(|| d.minimize())),
    ("unminimize", Box::new(|| d.unminimize())),
    ("maximize", Box::new(|| d.maximize())),
    ("minimize a maximized window", Box::new(|| d.minimize())),
    ("unminimize a maximized window", Box::new(|| d.unminimize())),
    ("hide a maximized window", Box::new(|| d.hide())),
    ("show a maximized window", Box::new(|| d.show())),
    ("fixed size while maximized", Box::new(|| d.set_resizable(false))),
    ("free size while maximized", Box::new(|| d.set_resizable(true))),
    ("unmaximize", Box::new(|| d.unmaximize())),
    ("maximize for a size", Box::new(|| d.maximize())),
    ("size while maximized", Box::new(|| d.set_size(size(500.0, 400.0)))),
    ("unmaximize after the size", Box::new(|| d.unmaximize())),

    ("fullscreen", Box::new(|| d.set_fullscreen(true))),
    ("leave fullscreen", Box::new(|| d.set_fullscreen(false))),
    ("maximize before fullscreen", Box::new(|| d.maximize())),
    ("fullscreen from maximized", Box::new(|| d.set_fullscreen(true))),
    ("back to maximized", Box::new(|| d.set_fullscreen(false))),
    ("back to normal", Box::new(|| d.unmaximize())),
    ("fullscreen on a monitor", Box::new(|| d.set_fullscreen_on_monitor(PhysicalPosition::new(10.0, 10.0)))),
    ("minimize from fullscreen", Box::new(|| d.minimize())),
    ("unminimize to fullscreen", Box::new(|| d.unminimize())),
    ("leave the monitor", Box::new(|| d.set_fullscreen(false))),
    ("undecorated", Box::new(|| d.set_decorations(false))),
    ("maximize without decorations", Box::new(|| d.maximize())),
    ("unmaximize without decorations", Box::new(|| d.unmaximize())),
    ("decorated", Box::new(|| d.set_decorations(true))),

    ("focus the other window", Box::new(|| o.set_focus())),
    ("focus the main window", Box::new(|| d.set_focus())),
    ("focus the page", Box::new(|| page.set_focus())),
    ("hide the other window", Box::new(|| o.hide())),
    ("show the other window", Box::new(|| o.show())),
    ("not focusable", Box::new(|| o.set_focusable(false))),
    ("focusable", Box::new(|| o.set_focusable(true))),
    ("disabled", Box::new(|| o.set_enabled(false))),
    ("enabled", Box::new(|| o.set_enabled(true))),

    ("dark window", Box::new(|| d.set_theme(Some(Theme::Dark)))),
    ("light window", Box::new(|| d.set_theme(Some(Theme::Light)))),
    ("dark application", Box::new(|| { handle.set_theme(Some(Theme::Dark)); Ok(()) })),
    ("window without a theme", Box::new(|| d.set_theme(None))),
    ("application without a theme", Box::new(|| { handle.set_theme(None); Ok(()) })),

    ("child", Box::new(|| {
      let mut p = pending_webview(&rec, "child", "child.html");
      p.webview_attributes.bounds = Some(Rect { position: LogicalPosition::new(20.0, 10.0).into(), size: size(200.0, 150.0) });
      *child.borrow_mut() = Some(o.clone().create_webview(p)?);
      rec.settle(Some(loaded("child", "child", "child.html")));
      Ok(())
    })),
    ("move the child", Box::new(|| with_child(&|c| c.set_position(LogicalPosition::new(40.0, 60.0).into())))),
    ("size of the child", Box::new(|| with_child(&|c| c.set_size(size(160.0, 120.0))))),
    ("child to the main window", Box::new(|| with_child(&|c| c.reparent(main.id)))),
    ("main window gets larger", Box::new(|| d.set_size(size(660.0, 500.0)))),
    ("bounds of the child", Box::new(|| with_child(&|c| {
      c.set_bounds(Rect { position: LogicalPosition::new(5.0, 6.0).into(), size: size(180.0, 90.0) })
    }))),
    ("child back", Box::new(|| with_child(&|c| c.reparent(other.id)))),
    ("hide the child", Box::new(|| with_child(&|c| c.hide()))),
    ("show the child", Box::new(|| with_child(&|c| c.show()))),
    ("script in the child", Box::new(|| {
      let result = with_child(&|c| c.eval_script("window.ipc.postMessage('still here')"));
      rec.settle(Some(("ipc", json!({"label": "child", "body": "still here", "uri": address("child.html")}))));
      result
    })),
    ("close the child", Box::new(|| child.borrow_mut().take().unwrap().dispatcher.close())),
  ];
  #[cfg(windows)]
  states.extend(win32::states(main_hwnd, other_hwnd));
  for (name, call) in &states {
    rec.cut(name);
    ok("call", call());
    rec.settle(None);
    facts(&main, main_hwnd);
    facts(&other, other_hwnd);
    if let Some(child) = &*child.borrow() {
      webview_facts(&rec, "child", child);
    }
  }
  rec.cut("close is refused");

  // The application refuses the first request, see main.
  let close_other = || {
    #[cfg(windows)]
    return win32::close(other_hwnd);
    #[cfg(not(windows))]
    return o.close();
  };
  ok("close", close_other());
  rec.settle(Some(("listener", json!({"label": "other", "event": "CloseRequested"}))));
  facts(&other, other_hwnd);
  rec.cut("close is accepted");

  ok("close", close_other());
  rec.settle(Some(("listener", json!({"label": "other", "event": "Destroyed"}))));
  rec.fact("other.title after", o.title());
  facts(&main, main_hwnd);
  rec.cut("exit");

  ok("exit", handle.request_exit(7));
}

#[cfg(windows)]
mod win32 {
  use super::*;

  #[link(name = "user32")]
  extern "system" {
    fn SendMessageW(h: isize, msg: u32, w: usize, l: isize) -> isize;
    fn PostMessageW(h: isize, msg: u32, w: usize, l: isize) -> i32;
    fn GetWindowLongW(h: isize, index: i32) -> i32;
    fn GetWindowPlacement(h: isize, p: *mut Placement) -> i32;
    fn GetWindowRect(h: isize, r: *mut [i32; 4]) -> i32;
    fn GetForegroundWindow() -> isize;
  }

  /// WINDOWPLACEMENT.
  #[repr(C)]
  #[derive(Default)]
  struct Placement {
    length: u32,
    flags: u32,
    show: u32,
    minimized: [i32; 2],
    maximized: [i32; 2],
    normal: [i32; 4],
  }

  const WM_CLOSE: u32 = 0x0010;
  const WM_GETMINMAXINFO: u32 = 0x0024;
  const WM_SYSCOMMAND: u32 = 0x0112;
  const WM_DPICHANGED: u32 = 0x02E0;

  pub fn native(h: isize) -> Value {
    let mut p = Placement { length: std::mem::size_of::<Placement>() as u32, ..Default::default() };
    let (mut r, mut limits) = ([0i32; 4], [0i32; 10]);
    unsafe {
      GetWindowPlacement(h, &mut p);
      GetWindowRect(h, &mut r);
      SendMessageW(h, WM_GETMINMAXINFO, 0, limits.as_mut_ptr() as isize);
      json!({
        "style": GetWindowLongW(h, -16) as u32, "extended style": GetWindowLongW(h, -20) as u32,
        "show": p.show, "normal": p.normal, "rect": r, "track": limits[6..],
        "foreground": GetForegroundWindow() == h,
      })
    }
  }

  fn command(h: isize, command: usize) -> Result<()> {
    unsafe { PostMessageW(h, WM_SYSCOMMAND, command, 0) };
    Ok(())
  }

  /// As Windows does it when the window comes to a monitor with another scale.
  fn scale(h: isize, dpi: i32, before: i32) -> Result<()> {
    let mut r = [0i32; 4];
    unsafe {
      GetWindowRect(h, &mut r);
      r[2] = r[0] + (r[2] - r[0]) * dpi / before;
      r[3] = r[1] + (r[3] - r[1]) * dpi / before;
      SendMessageW(h, WM_DPICHANGED, (dpi | dpi << 16) as usize, r.as_mut_ptr() as isize);
    }
    Ok(())
  }

  pub fn states<'a>(main: isize, other: isize) -> Calls<'a> {
    vec![
      ("maximize button", Box::new(move || command(main, 0xF030))),
      ("restore button", Box::new(move || command(main, 0xF120))),
      ("minimize button", Box::new(move || command(main, 0xF020))),
      ("restore from the taskbar", Box::new(move || command(main, 0xF120))),
      ("scale 1.5", Box::new(move || scale(other, 144, 96))),
      ("scale 1", Box::new(move || scale(other, 96, 144))),
    ]
  }

  pub fn close(h: isize) -> Result<()> {
    unsafe { PostMessageW(h, WM_CLOSE, 0, 0) };
    Ok(())
  }
}
