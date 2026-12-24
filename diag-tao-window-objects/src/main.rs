// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

//! Minimal tao 0.37.3 probe that opens and drops windows in the same order as
//! TestE2ENativeWindow and tracks live TaoWindow, TaoView, and TaoWindowDelegate
//! objects with CFGetRetainCount and NSApp.windows membership.

use objc2::{
    msg_send,
    rc::autoreleasepool,
    runtime::{AnyClass, AnyObject, Sel},
    sel, MainThreadMarker,
};
use objc2_app_kit::NSApplication;
use std::{
    cell::RefCell,
    collections::HashMap,
    ffi::c_void,
    sync::{
        atomic::{AtomicBool, AtomicUsize, Ordering},
        mpsc, Mutex, OnceLock,
    },
    thread,
    time::{Duration, Instant},
};
use tao::{
    dpi::{LogicalPosition, LogicalSize},
    event::{Event, StartCause},
    event_loop::{ControlFlow, EventLoopBuilder},
    platform::macos::{ActivationPolicy, EventLoopExtMacOS, WindowExtMacOS},
    window::{CursorIcon, Theme, Window, WindowBuilder},
};

#[link(name = "CoreFoundation", kind = "framework")]
extern "C" {
    fn CFGetRetainCount(cf: *const c_void) -> isize;
}

extern "C" {
    fn object_getClass(obj: *const AnyObject) -> *const AnyClass;
    fn class_getInstanceMethod(cls: *const AnyClass, name: Sel) -> *mut c_void;
    fn method_setImplementation(
        m: *mut c_void,
        imp: extern "C" fn(*mut AnyObject, Sel),
    ) -> extern "C" fn(*mut AnyObject, Sel);
}

#[derive(Clone)]
struct LiveEntry {
    kind: &'static str,
    id: usize,
    label: &'static str,
    window_id: usize,
}

static LIVE: OnceLock<Mutex<HashMap<usize, LiveEntry>>> = OnceLock::new();
static HOOKED: AtomicBool = AtomicBool::new(false);
static ORIG_WIN_DEALLOC: AtomicUsize = AtomicUsize::new(0);
static ORIG_VIEW_DEALLOC: AtomicUsize = AtomicUsize::new(0);
static ORIG_DEL_DEALLOC: AtomicUsize = AtomicUsize::new(0);

fn live_map() -> &'static Mutex<HashMap<usize, LiveEntry>> {
    LIVE.get_or_init(|| Mutex::new(HashMap::new()))
}

fn mark_deallocated(id: usize) {
    live_map().lock().unwrap().remove(&id);
}

extern "C" fn hook_win_dealloc(this: *mut AnyObject, cmd: Sel) {
    mark_deallocated(this as usize);
    let orig = ORIG_WIN_DEALLOC.load(Ordering::SeqCst);
    if orig != 0 {
        let f: extern "C" fn(*mut AnyObject, Sel) = unsafe { std::mem::transmute(orig) };
        f(this, cmd);
    }
}

extern "C" fn hook_view_dealloc(this: *mut AnyObject, cmd: Sel) {
    mark_deallocated(this as usize);
    let orig = ORIG_VIEW_DEALLOC.load(Ordering::SeqCst);
    if orig != 0 {
        let f: extern "C" fn(*mut AnyObject, Sel) = unsafe { std::mem::transmute(orig) };
        f(this, cmd);
    }
}

extern "C" fn hook_del_dealloc(this: *mut AnyObject, cmd: Sel) {
    mark_deallocated(this as usize);
    let orig = ORIG_DEL_DEALLOC.load(Ordering::SeqCst);
    if orig != 0 {
        let f: extern "C" fn(*mut AnyObject, Sel) = unsafe { std::mem::transmute(orig) };
        f(this, cmd);
    }
}

unsafe fn install_one(
    obj: *mut AnyObject,
    hook: extern "C" fn(*mut AnyObject, Sel),
    slot: &AtomicUsize,
    expected: &str,
) {
    let cls = object_getClass(obj);
    let m = class_getInstanceMethod(cls, sel!(dealloc));
    assert!(!m.is_null(), "missing dealloc on {expected}");
    let prev = method_setImplementation(m, hook);
    slot.store(prev as usize, Ordering::SeqCst);
}

unsafe fn install_hooks(win: *mut AnyObject, view: *mut AnyObject, del: *mut AnyObject) {
    if HOOKED.swap(true, Ordering::SeqCst) {
        return;
    }
    install_one(win, hook_win_dealloc, &ORIG_WIN_DEALLOC, "TaoWindow");
    install_one(view, hook_view_dealloc, &ORIG_VIEW_DEALLOC, "TaoView");
    install_one(del, hook_del_dealloc, &ORIG_DEL_DEALLOC, "TaoWindowDelegate");
}

unsafe fn is_in_app_windows(win_id: usize) -> bool {
    if win_id == 0 {
        return false;
    }
    autoreleasepool(|_| {
        let mtm = MainThreadMarker::new().unwrap();
        let app = NSApplication::sharedApplication(mtm);
        let arr: *mut AnyObject = msg_send![&app, windows];
        if arr.is_null() {
            return false;
        }
        let count: usize = msg_send![arr, count];
        for i in 0..count {
            let obj: *mut AnyObject = msg_send![arr, objectAtIndex: i];
            if (obj as usize) == win_id {
                return true;
            }
        }
        false
    })
}

#[derive(Clone)]
struct SnapshotItem {
    kind: &'static str,
    id: usize,
    label: &'static str,
    window_id: usize,
    retain_count: isize,
    in_app_windows: bool,
    view_window: usize,
}

fn take_snapshot() -> Vec<SnapshotItem> {
    let entries: Vec<LiveEntry> = live_map().lock().unwrap().values().cloned().collect();
    let mut out = Vec::with_capacity(entries.len());
    for e in entries {
        let (rc, in_app, view_win) = unsafe {
            let rc = CFGetRetainCount(e.id as *const c_void);
            let in_app = is_in_app_windows(e.window_id);
            let view_win = if e.kind == "view" {
                autoreleasepool(|_| {
                    let obj = e.id as *mut AnyObject;
                    let w: *mut AnyObject = msg_send![obj, window];
                    w as usize
                })
            } else {
                0
            };
            (rc, in_app, view_win)
        };
        out.push(SnapshotItem {
            kind: e.kind,
            id: e.id,
            label: e.label,
            window_id: e.window_id,
            retain_count: rc,
            in_app_windows: in_app,
            view_window: view_win,
        });
    }
    out.sort_by(|a, b| (a.label, a.kind, a.id).cmp(&(b.label, b.kind, b.id)));
    out
}

#[derive(Debug, Clone, Copy)]
enum WinOp {
    Maximize,
    MinInnerSize,
    DecorationsOff,
    SimpleFullscreen,
    Hide,
}

enum Cmd {
    Create {
        label: &'static str,
        title: &'static str,
        inset: bool,
        done: mpsc::Sender<()>,
    },
    InspectInitial {
        done: mpsc::Sender<()>,
    },
    DropCurrent {
        done: mpsc::Sender<()>,
    },
    OpAndDrop {
        op: WinOp,
        done: mpsc::Sender<()>,
    },
    Snapshot {
        done: mpsc::Sender<Vec<SnapshotItem>>,
    },
    Exit(i32),
}

thread_local! {
    static CURRENT: RefCell<Option<Window>> = const { RefCell::new(None) };
}

fn send_and_wait<F>(proxy: &tao::event_loop::EventLoopProxy<Cmd>, make: F)
where
    F: FnOnce(mpsc::Sender<()>) -> Cmd,
{
    let (tx, rx) = mpsc::channel();
    proxy.send_event(make(tx)).ok().unwrap();
    rx.recv().unwrap();
}

fn snapshot_on_main(proxy: &tao::event_loop::EventLoopProxy<Cmd>) -> Vec<SnapshotItem> {
    let (tx, rx) = mpsc::channel();
    proxy.send_event(Cmd::Snapshot { done: tx }).ok().unwrap();
    rx.recv().unwrap()
}

fn wait_for_deallocation(proxy: &tao::event_loop::EventLoopProxy<Cmd>) -> i32 {
    let initial = snapshot_on_main(proxy);
    if initial.is_empty() {
        println!("still live at 0ms (0 objects)");
        return 0;
    }
    println!("still live at 0ms ({} objects):", initial.len());
    let mut tracked: HashMap<usize, (SnapshotItem, bool)> = HashMap::new();
    for item in &initial {
        if item.kind == "view" {
            println!(
                "  kind={} id={:#x} ({}) label={} retainCount={} window={:#x} inNSAppWindows={} viewWindow={:#x}",
                item.kind, item.id, item.id, item.label, item.retain_count, item.window_id, item.in_app_windows, item.view_window
            );
        } else {
            println!(
                "  kind={} id={:#x} ({}) label={} retainCount={} window={:#x} inNSAppWindows={}",
                item.kind, item.id, item.id, item.label, item.retain_count, item.window_id, item.in_app_windows
            );
        }
        tracked.insert(item.id, (item.clone(), false));
    }

    let targets_ms = [50u64, 100, 200, 500, 1000, 2000, 3000, 5000, 10000, 15000, 20000, 30000];
    let start = Instant::now();
    let mut remaining = tracked.len();
    for target_ms in targets_ms {
        if remaining == 0 {
            break;
        }
        let target = Duration::from_millis(target_ms);
        let elapsed = start.elapsed();
        if target > elapsed {
            thread::sleep(target - elapsed);
        }
        let now_ms = start.elapsed().as_millis();
        let snap: HashMap<usize, SnapshotItem> = snapshot_on_main(proxy)
            .into_iter()
            .map(|i| (i.id, i))
            .collect();
        for (id, (prev, gone)) in tracked.iter_mut() {
            if *gone {
                continue;
            }
            match snap.get(id) {
                None => {
                    *gone = true;
                    remaining -= 1;
                    println!(
                        "gone after {}ms: kind={} id={:#x} ({}) label={}",
                        now_ms, prev.kind, prev.id, prev.id, prev.label
                    );
                }
                Some(cur) => {
                    if cur.retain_count != prev.retain_count
                        || cur.in_app_windows != prev.in_app_windows
                        || cur.view_window != prev.view_window
                    {
                        if cur.kind == "view" {
                            println!(
                                "update at {}ms: kind={} id={:#x} ({}) label={} retainCount={} (was {}) inNSAppWindows={} (was {}) viewWindow={:#x} (was {:#x})",
                                now_ms, cur.kind, cur.id, cur.id, cur.label, cur.retain_count, prev.retain_count, cur.in_app_windows, prev.in_app_windows, cur.view_window, prev.view_window
                            );
                        } else {
                            println!(
                                "update at {}ms: kind={} id={:#x} ({}) label={} retainCount={} (was {}) inNSAppWindows={} (was {})",
                                now_ms, cur.kind, cur.id, cur.id, cur.label, cur.retain_count, prev.retain_count, cur.in_app_windows, prev.in_app_windows
                            );
                        }
                        *prev = cur.clone();
                    }
                }
            }
        }
    }
    if remaining == 0 {
        println!(
            "all {} delayed objects deallocated within {}ms",
            tracked.len(),
            start.elapsed().as_millis()
        );
        return 0;
    }
    let final_snap = snapshot_on_main(proxy);
    println!(
        "still live after {}ms ({} objects):",
        start.elapsed().as_millis(),
        final_snap.len()
    );
    for item in &final_snap {
        if item.kind == "view" {
            println!(
                "  kind={} id={:#x} ({}) label={} retainCount={} window={:#x} inNSAppWindows={} viewWindow={:#x}",
                item.kind, item.id, item.id, item.label, item.retain_count, item.window_id, item.in_app_windows, item.view_window
            );
        } else {
            println!(
                "  kind={} id={:#x} ({}) label={} retainCount={} window={:#x} inNSAppWindows={}",
                item.kind, item.id, item.id, item.label, item.retain_count, item.window_id, item.in_app_windows
            );
        }
    }
    1
}

fn main() {
    let mode = std::env::args().nth(1).unwrap_or_else(|| "six".to_string());
    let mut el = EventLoopBuilder::<Cmd>::with_user_event().build();
    el.set_activation_policy(ActivationPolicy::Regular);
    let proxy = el.create_proxy();
    let started = AtomicBool::new(false);

    el.run(move |event, target, control_flow| {
        *control_flow = ControlFlow::Wait;
        match event {
            Event::NewEvents(StartCause::Init) => {
                if started.swap(true, Ordering::SeqCst) {
                    return;
                }
                let p = proxy.clone();
                let mode = mode.clone();
                thread::spawn(move || {
                    thread::sleep(Duration::from_millis(1500));
                    let settle = || thread::sleep(Duration::from_millis(500));
                    match mode.as_str() {
                        "bare" => {
                            send_and_wait(&p, |done| Cmd::Create {
                                label: "bare",
                                title: "bare",
                                inset: false,
                                done,
                            });
                            settle();
                            send_and_wait(&p, |done| Cmd::DropCurrent { done });
                            settle();
                        }
                        "single" => {
                            send_and_wait(&p, |done| Cmd::Create {
                                label: "initial",
                                title: "native",
                                inset: true,
                                done,
                            });
                            settle();
                            send_and_wait(&p, |done| Cmd::InspectInitial { done });
                            settle();
                            send_and_wait(&p, |done| Cmd::DropCurrent { done });
                            settle();
                        }
                        "six" => {
                            send_and_wait(&p, |done| Cmd::Create {
                                label: "initial",
                                title: "native",
                                inset: true,
                                done,
                            });
                            settle();
                            send_and_wait(&p, |done| Cmd::InspectInitial { done });
                            settle();
                            send_and_wait(&p, |done| Cmd::DropCurrent { done });
                            settle();
                            for (label, op) in [
                                ("SetMaximized(true)", WinOp::Maximize),
                                ("SetMinInnerSize", WinOp::MinInnerSize),
                                ("SetDecorations(false)", WinOp::DecorationsOff),
                                ("SetSimpleFullscreen(true)", WinOp::SimpleFullscreen),
                                ("SetVisible(false)", WinOp::Hide),
                            ] {
                                send_and_wait(&p, |done| Cmd::Create {
                                    label,
                                    title: "",
                                    inset: false,
                                    done,
                                });
                                settle();
                                send_and_wait(&p, |done| Cmd::OpAndDrop { op, done });
                                settle();
                            }
                        }
                        other => panic!("unknown mode: {other}"),
                    }
                    thread::sleep(Duration::from_secs(1));
                    let code = wait_for_deallocation(&p);
                    let _ = p.send_event(Cmd::Exit(code));
                });
            }
            Event::UserEvent(cmd) => autoreleasepool(|_| match cmd {
                Cmd::Create {
                    label,
                    title,
                    inset,
                    done,
                } => {
                    let w = WindowBuilder::new()
                        .with_inner_size(LogicalSize::new(480.0, 360.0))
                        .with_title(title)
                        .build(target)
                        .unwrap();
                    if inset {
                        w.set_traffic_light_inset(LogicalPosition::new(20.0, 30.0));
                    }
                    let ns_window = w.ns_window() as *mut AnyObject;
                    let ns_view = w.ns_view() as *mut AnyObject;
                    let del: *mut AnyObject = unsafe { msg_send![ns_window, delegate] };
                    assert!(!ns_window.is_null() && !ns_view.is_null() && !del.is_null());
                    unsafe { install_hooks(ns_window, ns_view, del) };
                    let win_id = ns_window as usize;
                    {
                        let mut m = live_map().lock().unwrap();
                        m.insert(
                            win_id,
                            LiveEntry {
                                kind: "window",
                                id: win_id,
                                label,
                                window_id: win_id,
                            },
                        );
                        m.insert(
                            ns_view as usize,
                            LiveEntry {
                                kind: "view",
                                id: ns_view as usize,
                                label,
                                window_id: win_id,
                            },
                        );
                        m.insert(
                            del as usize,
                            LiveEntry {
                                kind: "delegate",
                                id: del as usize,
                                label,
                                window_id: win_id,
                            },
                        );
                    }
                    CURRENT.with(|c| *c.borrow_mut() = Some(w));
                    let _ = done.send(());
                }
                Cmd::InspectInitial { done } => {
                    CURRENT.with(|c| {
                        let guard = c.borrow();
                        let w = guard.as_ref().unwrap();
                        let _ = w.inner_size().to_logical::<f64>(w.scale_factor());
                        let _ = w.title();
                        let _ = w.is_visible();
                        w.set_outer_position(LogicalPosition::new(60.0, 70.0));
                        let _ = w.outer_position();
                        w.set_cursor_icon(CursorIcon::Hand);
                        w.set_cursor_visible(false);
                        w.set_ime_position(LogicalPosition::new(10.0, 10.0));
                        w.set_theme(Some(Theme::Dark));
                        let _ = w.theme();
                        w.set_theme(None);
                    });
                    let _ = done.send(());
                }
                Cmd::DropCurrent { done } => {
                    CURRENT.with(|c| {
                        drop(c.borrow_mut().take());
                    });
                    let _ = done.send(());
                }
                Cmd::OpAndDrop { op, done } => {
                    CURRENT.with(|c| {
                        let w = c.borrow_mut().take().unwrap();
                        match op {
                            WinOp::Maximize => w.set_maximized(true),
                            WinOp::MinInnerSize => {
                                w.set_min_inner_size(Some(LogicalSize::new(600.0, 500.0)))
                            }
                            WinOp::DecorationsOff => w.set_decorations(false),
                            WinOp::SimpleFullscreen => {
                                w.set_simple_fullscreen(true);
                            }
                            WinOp::Hide => w.set_visible(false),
                        }
                        drop(w);
                        if matches!(op, WinOp::SimpleFullscreen) {
                            unsafe {
                                let mtm = MainThreadMarker::new().unwrap();
                                let app = NSApplication::sharedApplication(mtm);
                                let _: () = msg_send![&app, setPresentationOptions: 0usize];
                            }
                        }
                    });
                    let _ = done.send(());
                }
                Cmd::Snapshot { done } => {
                    let _ = done.send(take_snapshot());
                }
                Cmd::Exit(code) => {
                    std::process::exit(code);
                }
            }),
            _ => {}
        }
    });
}
