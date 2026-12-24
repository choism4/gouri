// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

//! Runs one scenario with tao. go/main.go does the same with the translation.
use dispatch2::DispatchQueue;
use objc2::{
    class, msg_send,
    rc::Retained,
    runtime::{AnyClass, AnyObject, ClassBuilder, Sel},
    sel, MainThreadMarker,
};
use objc2_app_kit::NSApplication;
use objc2_foundation::{NSArray, NSPoint, NSRect, NSSize, NSString, NSURL};
use std::{
    ffi::CStr,
    sync::atomic::{AtomicI32, AtomicUsize, Ordering},
    thread,
    time::{Duration, Instant},
};
use tao::{
    event::{Event, StartCause, WindowEvent},
    event_loop::{ControlFlow, EventLoop, EventLoopBuilder},
    platform::{
        macos::{
            ActivationPolicy, EventLoopExtMacOS, EventLoopWindowTargetExtMacOS, WindowExtMacOS,
        },
        run_return::EventLoopExtRunReturn,
    },
    window::WindowBuilder,
};

fn main() {
    assert_eq!(std::env::var("GITHUB_ACTIONS").as_deref(), Ok("true"));
    thread::spawn(|| {
        thread::sleep(Duration::from_secs(20));
        println!("HANG");
        std::process::exit(99);
    });
    match std::env::args().nth(1).as_deref() {
        Some("basic") => basic(),
        Some("visible") => visible(),
        Some("twice") => twice(),
        Some("delegate") => delegate(),
        Some("policy") => policy(),
        Some("terminate") => terminate(false),
        Some("terminate-panic") => terminate(true),
        Some("command-key") => command_key(),
        other => panic!("scenario {other:?}"),
    }
}

fn new_loop() -> EventLoop<u8> {
    EventLoopBuilder::<u8>::with_user_event().build()
}

fn app() -> Retained<NSApplication> {
    NSApplication::sharedApplication(MainThreadMarker::new().unwrap())
}

fn app_delegate() -> Retained<AnyObject> {
    unsafe { msg_send![&app(), delegate] }
}

/// Runs f on the main thread, outside the handler.
fn later(f: impl FnOnce() + Send + 'static) {
    thread::spawn(move || {
        thread::sleep(Duration::from_millis(200));
        DispatchQueue::main().exec_async(f);
    });
}

fn reopen(visible: bool) {
    let answer: bool = unsafe {
        msg_send![&app_delegate(), applicationShouldHandleReopen: &*app(), hasVisibleWindows: visible]
    };
    println!("reopen answers {answer}");
}

fn url(s: &str) -> Retained<NSURL> {
    NSURL::URLWithString(&NSString::from_str(s)).unwrap()
}

fn open_urls(urls: &[&str]) {
    let urls: Vec<_> = urls.iter().map(|u| url(u)).collect();
    let urls = NSArray::from_retained_slice(&urls);
    let _: () = unsafe { msg_send![&app_delegate(), application: &*app(), openURLs: &*urls] };
}

fn continue_activity(address: &str) {
    unsafe {
        let kind = NSString::from_str("NSUserActivityTypeBrowsingWeb");
        let activity: *mut AnyObject = msg_send![class!(NSUserActivity), alloc];
        let activity: *mut AnyObject = msg_send![activity, initWithActivityType: &*kind];
        let _: () = msg_send![activity, setWebpageURL: &*url(address)];
        let none: Option<&block2::Block<dyn Fn(*mut AnyObject)>> = None;
        let answer: bool = msg_send![&app_delegate(), application: &*app(), continueUserActivity: &*activity, restorationHandler: none];
        println!("activity answers {answer}");
        let _: () = msg_send![activity, release];
    }
}

fn visible() {
    static STAGE: AtomicI32 = AtomicI32::new(0);
    let stage = || STAGE.load(Ordering::SeqCst);
    let set = |v| STAGE.store(v, Ordering::SeqCst);
    let mut el = new_loop();
    let window = WindowBuilder::new().build(&el).unwrap();
    let code = el.run_return(|event, _, flow| match event {
        Event::NewEvents(StartCause::Init) => {
            println!("init");
            *flow = ControlFlow::Wait;
        }
        Event::RedrawRequested(_) if stage() == 0 => {
            println!("drawn");
            set(1);
            later(|| STAGE.store(2, Ordering::SeqCst));
        }
        Event::RedrawRequested(_) if stage() == 3 => {
            println!("drawn again");
            *flow = ControlFlow::ExitWithCode(4);
            set(4);
        }
        Event::RedrawEventsCleared if stage() == 2 => {
            println!("display");
            set(3);
            unsafe {
                let _: () = msg_send![window.ns_view() as *mut AnyObject, setNeedsDisplay: true];
                let _: () = msg_send![window.ns_window() as *mut AnyObject, display];
            }
            println!("displayed");
        }
        Event::LoopDestroyed => println!("loop-destroyed"),
        _ => (),
    });
    println!("return {code}");
}

fn twice() {
    let mut el = new_loop();
    for run in 1..=2 {
        let mut first = true;
        let code = el.run_return(|event, _, flow| {
            if first {
                first = false;
                match event {
                    Event::NewEvents(StartCause::Init) => println!("{run} init"),
                    Event::NewEvents(StartCause::Poll) => println!("{run} poll"),
                    Event::NewEvents(_) => println!("{run} other cause"),
                    _ => println!("{run} other event"),
                }
                *flow = ControlFlow::ExitWithCode(run);
            }
            if let Event::LoopDestroyed = event {
                println!("{run} loop-destroyed");
            }
        });
        println!("{run} return {code}");
    }
}

fn delegate() {
    let mut el = new_loop();
    let mut proxy = Some(el.create_proxy());
    reopen(true); // there is no handler yet
    DispatchQueue::main().exec_async(|| reopen(false));
    let code = el.run_return(|event, _, flow| match event {
        Event::NewEvents(StartCause::Init) => {
            println!("init");
            *flow = ControlFlow::Wait;
            let tx = proxy.take().unwrap();
            later(move || {
                open_urls(&["https://example.org/a%20b", "file:///tmp/x"]);
                reopen(true);
                continue_activity("https://example.org/activity");
                tx.send_event(7).unwrap();
            });
        }
        Event::Reopen {
            has_visible_windows,
            ..
        } => println!("reopen {has_visible_windows}"),
        Event::Opened { urls } => {
            print!("opened");
            for u in urls {
                print!(" {u}");
            }
            println!();
        }
        Event::UserEvent(_) => *flow = ControlFlow::Exit,
        Event::LoopDestroyed => println!("loop-destroyed"),
        _ => (),
    });
    println!("return {code}");
}

fn policy() {
    let mut el = new_loop();
    el.set_activation_policy(ActivationPolicy::Accessory);
    let read = || println!("policy {}", app().activationPolicy().0);
    let code = el.run_return(|event, target, flow| {
        if let Event::NewEvents(StartCause::Init) = event {
            read();
            target.set_activation_policy_at_runtime(ActivationPolicy::Regular);
            read();
            *flow = ControlFlow::Exit;
        }
    });
    println!("return {code}");
}

fn terminate(fail: bool) {
    let mut el = new_loop();
    el.run_return(|event, _, flow| match event {
        Event::NewEvents(StartCause::Init) => {
            println!("init");
            *flow = ControlFlow::Wait;
            later(|| app().terminate(None));
        }
        Event::LoopDestroyed => {
            println!("loop-destroyed");
            if fail {
                panic!("handler failed");
            }
        }
        _ => (),
    });
    println!("returned");
}

fn command_key() {
    static COUNT: AtomicUsize = AtomicUsize::new(0);
    extern "C" fn send_event(this: *mut AnyObject, _cmd: Sel, event: *mut AnyObject) {
        let kind: usize = unsafe { msg_send![event, type] };
        if kind == 11 {
            COUNT.fetch_add(1, Ordering::SeqCst);
            return;
        }
        unsafe {
            let _: () = msg_send![super(&*this, class!(NSWindow)), sendEvent: event];
        }
    }
    let name = CStr::from_bytes_with_nul(b"ProbeKeyWindow\0").unwrap();
    let cls: *const AnyClass = if let Some(existing) = AnyClass::get(name) {
        existing
    } else {
        let mut builder = ClassBuilder::new(name, class!(NSWindow)).unwrap();
        unsafe {
            builder.add_method(
                sel!(sendEvent:),
                send_event as extern "C" fn(*mut AnyObject, Sel, *mut AnyObject),
            );
        }
        builder.register()
    };
    let mut el = new_loop();
    let mut window: *mut AnyObject = std::ptr::null_mut();
    let mut started: Option<Instant> = None;
    let mut last_retry: Option<Instant> = None;
    let mut done = false;
    let code = el.run_return(|event, _, flow| {
        if done {
            return;
        }
        let Event::NewEvents(cause) = event else {
            return;
        };
        if matches!(cause, StartCause::Init) {
            let now = Instant::now();
            started = Some(now);
            last_retry = Some(now);
            let frame = NSRect::new(NSPoint::new(0.0, 0.0), NSSize::new(200.0, 100.0));
            unsafe {
                let obj: *mut AnyObject = msg_send![cls, alloc];
                window = msg_send![obj, initWithContentRect: frame, styleMask: 1usize, backing: 2usize, defer: false];
                let _: () = msg_send![window, setReleasedWhenClosed: false];
                #[allow(deprecated)]
                app().activateIgnoringOtherApps(true);
                let _: () = msg_send![window, makeKeyAndOrderFront: std::ptr::null::<AnyObject>()];
            }
        }
        if window.is_null() {
            return;
        }
        let key_win: *mut AnyObject = unsafe { msg_send![&app(), keyWindow] };
        if key_win != window {
            let start = started.unwrap();
            if start.elapsed() >= Duration::from_secs(5) {
                let active: bool = unsafe { msg_send![&app(), isActive] };
                let policy = app().activationPolicy().0;
                println!(
                    "not run: window did not become key within 5s (active: {active}, policy: {policy}, keyWindow: {:#x}, window: {:#x})",
                    key_win as usize, window as usize
                );
                unsafe {
                    let _: () = msg_send![window, close];
                    let _: () = msg_send![window, release];
                }
                std::process::exit(3);
            }
            if last_retry.unwrap().elapsed() >= Duration::from_millis(250) {
                last_retry = Some(Instant::now());
                unsafe {
                    #[allow(deprecated)]
                    app().activateIgnoringOtherApps(true);
                    let _: () = msg_send![window, makeKeyAndOrderFront: std::ptr::null::<AnyObject>()];
                }
            }
            *flow = ControlFlow::WaitUntil(Instant::now() + Duration::from_millis(50));
            return;
        }
        done = true;
        println!("key window: true");
        for flags in [1usize << 20, 0usize] {
            COUNT.store(0, Ordering::SeqCst);
            let win_num: isize = unsafe { msg_send![window, windowNumber] };
            let ch = NSString::from_str("a");
            let event: *mut AnyObject = unsafe {
                msg_send![
                    class!(NSEvent),
                    keyEventWithType: 11usize,
                    location: NSPoint::new(0.0, 0.0),
                    modifierFlags: flags,
                    timestamp: 0.0f64,
                    windowNumber: win_num,
                    context: std::ptr::null::<AnyObject>(),
                    characters: &*ch,
                    charactersIgnoringModifiers: &*ch,
                    isARepeat: false,
                    keyCode: 0u16
                ]
            };
            unsafe {
                let _: () = msg_send![&app(), sendEvent: event];
            }
            println!(
                "key up, command: {} times: {}",
                flags != 0,
                COUNT.load(Ordering::SeqCst)
            );
        }
        unsafe {
            let _: () = msg_send![window, close];
            let _: () = msg_send![window, release];
        }
        *flow = ControlFlow::Exit;
    });
    println!("return {code}");
}

fn basic() {
    let mut el = EventLoopBuilder::<u8>::with_user_event().build();
    let mut window = Some(WindowBuilder::new().with_visible(false).build(&el).unwrap());
    let mut proxy = Some(el.create_proxy());
    let mut stage = 0;
    let code = el.run_return(|event, _, flow| match event {
        Event::NewEvents(StartCause::Init) => {
            println!("init");
            *flow = ControlFlow::Wait;
        }
        Event::RedrawEventsCleared if stage == 0 => {
            println!("wait");
            stage = 1;
            let tx = proxy.take().unwrap();
            thread::spawn(move || {
                thread::sleep(Duration::from_millis(100));
                tx.send_event(7).unwrap();
            });
        }
        Event::NewEvents(StartCause::WaitCancelled {
            requested_resume: None,
            ..
        }) if stage == 1 => {
            println!("wait-cancelled");
            stage = 2;
        }
        Event::UserEvent(7) => {
            assert_eq!(stage, 2);
            println!("user 7");
            *flow = ControlFlow::WaitUntil(Instant::now() + Duration::from_millis(150));
            stage = 3;
        }
        Event::NewEvents(StartCause::ResumeTimeReached { .. }) if stage == 3 => {
            println!("deadline");
            *flow = ControlFlow::Poll;
            window.as_ref().unwrap().request_redraw();
            stage = 4;
        }
        Event::MainEventsCleared if stage == 4 => {
            println!("main-cleared");
            stage = 5;
        }
        Event::RedrawRequested(_) if stage == 5 => {
            println!("redraw");
            drop(window.take());
            stage = 6;
        }
        Event::RedrawEventsCleared if stage == 6 => {
            println!("redraw-cleared");
            stage = 7;
        }
        Event::WindowEvent {
            event: WindowEvent::Destroyed,
            ..
        } => {
            assert_eq!(stage, 7);
            println!("destroyed");
            *flow = ControlFlow::ExitWithCode(23);
            stage = 8;
        }
        Event::LoopDestroyed => {
            assert_eq!(stage, 8);
            println!("loop-destroyed");
            stage = 9;
        }
        _ => (),
    });
    assert_eq!(stage, 9);
    assert_eq!(code, 23);
    println!("return {code}");
}
