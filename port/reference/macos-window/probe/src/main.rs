//! Runs ../scenarios.txt against Tauri on macOS and prints the window state
//! after every step. See ../README.md.
#[cfg(not(target_os = "macos"))]
fn main() {
    eprintln!("macOS only");
}

#[cfg(target_os = "macos")]
fn main() {
    probe::main()
}

#[cfg(target_os = "macos")]
mod probe {
    use objc2::{class, msg_send, rc::Retained, runtime::AnyObject};
    use objc2_foundation::NSRect;
    use std::{sync::mpsc::channel, thread::sleep, time::Duration};
    use tauri::{
        test::{mock_context, noop_assets},
        AppHandle, LogicalPosition, LogicalSize, Manager, RunEvent, Theme, TitleBarStyle,
        WebviewUrl, WebviewWindow, WebviewWindowBuilder, Wry,
    };

    const SETTLE: Duration = Duration::from_millis(700);
    /// A change of native fullscreen is animated.
    const SETTLE_FULLSCREEN: Duration = Duration::from_millis(2500);

    pub fn main() {
        let file = std::env::args().nth(1).expect("path of scenarios.txt");
        if file == "focus" {
            return focus();
        }
        let text = std::fs::read_to_string(&file).unwrap();
        tauri::Builder::default()
            .setup(move |app| {
                let app = app.handle().clone();
                std::thread::spawn(move || {
                    // Keeps the application alive between two scenarios.
                    sleep(Duration::from_millis(1500));
                    for line in text.lines().filter(|l| !l.is_empty() && !l.starts_with('#')) {
                        scenario(&app, line);
                    }
                    std::process::exit(0);
                });
                Ok(())
            })
            .build(mock_context::<Wry, _>(noop_assets()))
            .unwrap()
            .run(|_, event| {
                if let RunEvent::ExitRequested { api, .. } = event {
                    api.prevent_exit();
                }
            });
    }

    /// Prints where the keyboard focus is, and the buttons of the title bar, after each change.
    fn focus() {
        tauri::Builder::default()
            .setup(move |app| {
                let app = app.handle().clone();
                std::thread::spawn(move || {
                    sleep(Duration::from_millis(1500));
                    focus_steps(&app);
                    std::process::exit(0);
                });
                Ok(())
            })
            .build(mock_context::<Wry, _>(noop_assets()))
            .unwrap()
            .run(|_, event| {
                if let RunEvent::ExitRequested { api, .. } = event {
                    api.prevent_exit();
                }
            });
    }

    fn focus_steps(app: &AppHandle) {
        type Step = (&'static str, fn(&WebviewWindow) -> tauri::Result<()>);
        let steps: &[Step] = &[
            ("title", |w| w.set_title("other")),
            ("resizable off", |w| w.set_resizable(false)),
            ("resizable on", |w| w.set_resizable(true)),
            ("minimizable off", |w| w.set_minimizable(false)),
            ("closable off", |w| w.set_closable(false)),
            ("maximizable off", |w| w.set_maximizable(false)),
            ("decorations off", |w| w.set_decorations(false)),
            ("decorations on", |w| w.set_decorations(true)),
            ("size", |w| w.set_size(LogicalSize::new(500.0, 380.0))),
            ("maximize", |w| w.maximize()),
            ("unmaximize", |w| w.unmaximize()),
            ("fullscreen on", |w| w.set_fullscreen(true)),
            ("fullscreen off", |w| w.set_fullscreen(false)),
            ("simple-fullscreen on", |w| w.set_simple_fullscreen(true)),
            ("simple-fullscreen off", |w| w.set_simple_fullscreen(false)),
            ("hide", |w| w.hide()),
            ("show", |w| w.show()),
        ];
        for inset in [false, true] {
            let url = WebviewUrl::External("about:blank".parse().unwrap());
            let mut b = WebviewWindowBuilder::new(app, format!("focus-{inset}"), url).inner_size(480.0, 360.0);
            if inset {
                b = b
                    .title_bar_style(TitleBarStyle::Overlay)
                    .traffic_light_position(LogicalPosition::new(20.0, 30.0));
            }
            let w = b.build().unwrap();
            sleep(SETTLE_FULLSCREEN);
            println!("inset={inset} | created | {}", responder(app, &w));
            for (name, step) in steps {
                // The web view has the focus before each change, as after a click in the page.
                let v: &tauri::Webview = w.as_ref();
                v.set_focus().unwrap();
                sleep(SETTLE);
                let before = responder(app, &w);
                step(&w).unwrap();
                sleep(SETTLE_FULLSCREEN);
                println!("inset={inset} | {name} | {before} -> {}", responder(app, &w));
            }
            w.destroy().unwrap();
            sleep(SETTLE_FULLSCREEN);
        }
    }

    fn responder(app: &AppHandle, w: &WebviewWindow) -> String {
        let w = w.clone();
        on_main(app, move || unsafe {
            let ns = &*(w.ns_window().unwrap() as *mut AnyObject);
            let first: *mut AnyObject = msg_send![ns, firstResponder];
            let content: *mut AnyObject = msg_send![ns, contentView];
            let name = if first.is_null() { "none".to_owned() } else { (*first).class().name().to_string_lossy().into_owned() };
            let button: *mut AnyObject = msg_send![ns, standardWindowButton: 0usize];
            let at = if button.is_null() {
                "no button".to_owned()
            } else {
                let r: NSRect = msg_send![button, frame];
                let bar: *mut AnyObject = msg_send![button, superview];
                let container: *mut AnyObject = msg_send![bar, superview];
                let c: NSRect = msg_send![container, frame];
                format!("button={},{} bar={}", r.origin.x, r.origin.y, c.size.height)
            };
            let key: bool = msg_send![ns, isKeyWindow];
            format!("{name}{} key={key} {at}", if first == content { " (content view)" } else { "" })
        })
    }

    /// Runs f on the main thread, in one turn of its loop.
    fn on_main<T: Send + 'static>(app: &AppHandle, f: impl FnOnce() -> T + Send + 'static) -> T {
        let (tx, rx) = channel();
        app.run_on_main_thread(move || tx.send(f()).unwrap()).unwrap();
        rx.recv().unwrap()
    }

    fn window(app: &AppHandle, label: &str, options: &str) -> WebviewWindow {
        let has = |o: &str| options.split_whitespace().any(|x| x == o);
        let url = WebviewUrl::External("about:blank".parse().unwrap());
        let mut b = WebviewWindowBuilder::new(app, label, url)
            .title(label)
            .inner_size(480.0, 360.0)
            .decorations(!has("undecorated"))
            .visible(!has("hidden"))
            .maximized(has("maximized"))
            .fullscreen(has("fullscreen"))
            .resizable(!has("unresizable"))
            .maximizable(!has("unmaximizable"))
            .minimizable(!has("unminimizable"))
            .closable(!has("unclosable"))
            .content_protected(has("protected"))
            .visible_on_all_workspaces(has("all-workspaces"))
            .focused(!has("unfocused"))
            .hidden_title(has("hidden-title"));
        // Each of the two takes the other back, even with false.
        if has("top") {
            b = b.always_on_top(true);
        }
        if has("bottom") {
            b = b.always_on_bottom(true);
        }
        if has("overlay") {
            b = b.title_bar_style(TitleBarStyle::Overlay);
        }
        if has("transparent-title-bar") {
            b = b.title_bar_style(TitleBarStyle::Transparent);
        }
        if has("position") {
            b = b.position(50.0, 80.0);
        }
        if has("min") {
            b = b.min_inner_size(600.0, 400.0);
        }
        if has("max") {
            b = b.max_inner_size(300.0, 200.0);
        }
        b.build().unwrap()
    }

    fn scenario(app: &AppHandle, line: &str) {
        let (head, steps) = line.split_once(": ").unwrap();
        let (name, options) = head
            .split_once(" [")
            .map(|(n, o)| (n, o.trim_end_matches(']')))
            .unwrap_or((head, ""));
        let w = window(app, &format!("probe-{name}"), options);
        sleep(if options.contains("fullscreen") { SETTLE_FULLSCREEN } else { SETTLE * 2 });
        // The native window outlives the scenario, so that it can be looked at after close.
        let ns = {
            let w = w.clone();
            on_main(app, move || {
                let ns = w.ns_window().unwrap() as *mut AnyObject;
                Retained::into_raw(unsafe { Retained::retain(ns).unwrap() }) as usize
            })
        };
        // The first frame outside fullscreen is what others are compared with.
        let mut first = None;
        println!("{name} | created | {}", state(app, &w, ns, &mut first));
        for step in steps.split(" | ") {
            let (verb, arg) = step.split_once(' ').unwrap_or((step, ""));
            let on = arg == "on";
            match verb {
                "look" => {}
                "show" => w.show().unwrap(),
                "hide" => w.hide().unwrap(),
                "focus" => w.set_focus().unwrap(),
                "minimize" => w.minimize().unwrap(),
                "unminimize" => w.unminimize().unwrap(),
                "maximize" => w.maximize().unwrap(),
                "unmaximize" => w.unmaximize().unwrap(),
                "fullscreen" => w.set_fullscreen(on).unwrap(),
                "simple-fullscreen" => w.set_simple_fullscreen(on).unwrap(),
                "resizable" => w.set_resizable(on).unwrap(),
                "maximizable" => w.set_maximizable(on).unwrap(),
                "minimizable" => w.set_minimizable(on).unwrap(),
                "closable" => w.set_closable(on).unwrap(),
                "decorations" => w.set_decorations(on).unwrap(),
                "top" => w.set_always_on_top(on).unwrap(),
                "bottom" => w.set_always_on_bottom(on).unwrap(),
                "all-workspaces" => w.set_visible_on_all_workspaces(on).unwrap(),
                "protected" => w.set_content_protected(on).unwrap(),
                "shadow" => w.set_shadow(on).unwrap(),
                "focusable" => w.set_focusable(on).unwrap(),
                "theme" => w
                    .set_theme(match arg {
                        "dark" => Some(Theme::Dark),
                        "light" => Some(Theme::Light),
                        _ => None,
                    })
                    .unwrap(),
                "title" => w.set_title(arg).unwrap(),
                "size" => w.set_size(size(arg)).unwrap(),
                "min-size" => w.set_min_size(Some(size(arg))).unwrap(),
                "max-size" => w.set_max_size(Some(size(arg))).unwrap(),
                "position" => w.set_position(LogicalPosition::new(70.0, 90.0)).unwrap(),
                // Several calls in one turn of the loop: what the first queues has not run yet.
                "at-once" => {
                    let (w, app2, arg) = (w.clone(), app.clone(), arg.to_owned());
                    let label = w.label().to_owned();
                    on_main(app, move || {
                        for call in arg.split(',') {
                            match call {
                                "fullscreen-on" => w.set_fullscreen(true).unwrap(),
                                "fullscreen-off" => w.set_fullscreen(false).unwrap(),
                                "maximize" => w.maximize().unwrap(),
                                "unmaximize" => w.unmaximize().unwrap(),
                                "close" => app2.get_webview_window(&label).unwrap().destroy().unwrap(),
                                _ => panic!("unknown call {call}"),
                            }
                        }
                    })
                }
                "close" => w.destroy().unwrap(),
                _ => panic!("unknown step {step}"),
            }
            // The Dock animation of a slow machine takes longer than SETTLE.
            let slow = verb == "fullscreen" || arg.contains("fullscreen") || name.starts_with("minimize");
            sleep(if slow { SETTLE_FULLSCREEN } else { SETTLE });
            println!("{name} | {step} | {}", state(app, &w, ns, &mut first));
        }
        let _ = w.destroy();
        sleep(SETTLE);
        // What a scenario leaves behind must not change the next one.
        on_main(app, move || unsafe {
            let ns = Retained::from_raw(ns as *mut AnyObject).unwrap();
            let _: () = msg_send![&ns, orderOut: None::<&AnyObject>];
            let nsapp: *mut AnyObject = msg_send![class!(NSApplication), sharedApplication];
            let _: () = msg_send![nsapp, setPresentationOptions: 0usize];
        });
        let _ = app.set_theme(None);
        sleep(SETTLE_FULLSCREEN - SETTLE);
    }

    fn size(arg: &str) -> LogicalSize<f64> {
        let (w, h) = arg.split_once('x').unwrap();
        LogicalSize::new(w.parse().unwrap(), h.parse().unwrap())
    }

    fn state(app: &AppHandle, w: &WebviewWindow, ns: usize, first: &mut Option<String>) -> String {
        let (native, frame, class) = on_main(app, move || unsafe { native(ns) });
        let place = match class {
            Some(class) => class.to_owned(),
            None => {
                let first = first.get_or_insert_with(|| frame.clone());
                if *first == frame { "first".into() } else { frame }
            }
        };
        let api = if app.get_webview_window(w.label()).is_none() {
            "closed".to_owned()
        } else {
            let yes = |name, on: tauri::Result<bool>| if on.unwrap() { name } else { "" };
            [
                yes("visible", w.is_visible()),
                yes("maximized", w.is_maximized()),
                yes("fullscreen", w.is_fullscreen()),
                yes("minimized", w.is_minimized()),
                yes("resizable", w.is_resizable()),
                yes("maximizable", w.is_maximizable()),
                yes("minimizable", w.is_minimizable()),
                yes("closable", w.is_closable()),
                yes("decorated", w.is_decorated()),
                yes("focused", w.is_focused()),
                yes("top", w.is_always_on_top()),
                match w.theme().unwrap() {
                    Theme::Dark => "dark",
                    _ => "light",
                },
            ]
            .into_iter()
            .filter(|s| !s.is_empty())
            .collect::<Vec<_>>()
            .join(" ")
        };
        format!("{native} rect={place} api: {api}")
    }

    /// What AppKit says about the window. The last value is a name for a frame that belongs to
    /// the screen.
    unsafe fn native(ns: usize) -> (String, String, Option<&'static str>) {
        let ns = &*(ns as *mut AnyObject);
        let nsapp: *mut AnyObject = msg_send![class!(NSApplication), sharedApplication];
        let mut words = Vec::new();
        let flag = |name: &'static str, on: bool, words: &mut Vec<String>| {
            if on {
                words.push(name.to_owned())
            }
        };
        flag("visible", msg_send![ns, isVisible], &mut words);
        flag("key", msg_send![ns, isKeyWindow], &mut words);
        flag("zoomed", msg_send![ns, isZoomed], &mut words);
        flag("miniaturized", msg_send![ns, isMiniaturized], &mut words);
        flag("movable", msg_send![ns, isMovable], &mut words);
        flag("shadow", msg_send![ns, hasShadow], &mut words);
        flag("transparent-title-bar", msg_send![ns, titlebarAppearsTransparent], &mut words);
        let button: *mut AnyObject = msg_send![ns, standardWindowButton: 2usize];
        flag("zoom-button", !button.is_null() && msg_send![button, isEnabled], &mut words);
        let style: usize = msg_send![ns, styleMask];
        let level: isize = msg_send![ns, level];
        let sharing: usize = msg_send![ns, sharingType];
        let behavior: usize = msg_send![ns, collectionBehavior];
        let title: isize = msg_send![ns, titleVisibility];
        let options: usize = msg_send![nsapp, presentationOptions];
        words.push(format!(
            "style={style:#x} level={level} sharing={sharing} behavior={behavior:#x} title={title} options={options:#x}"
        ));

        let frame: NSRect = msg_send![ns, frame];
        let text = |r: NSRect| {
            format!("{},{},{}x{}", r.origin.x, r.origin.y, r.size.width, r.size.height)
        };
        let screens: *mut AnyObject = msg_send![class!(NSScreen), screens];
        let screen: *mut AnyObject = msg_send![screens, objectAtIndex: 0usize];
        let full: NSRect = msg_send![screen, frame];
        let visible: NSRect = msg_send![screen, visibleFrame];
        let class = if text(frame) == text(full) {
            Some("screen")
        } else if text(frame) == text(visible) {
            Some("visible-frame")
        } else {
            None
        };
        (words.join(" "), text(frame), class)
    }
}
