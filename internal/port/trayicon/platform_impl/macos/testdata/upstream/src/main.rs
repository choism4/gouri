// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//! Records what the published, unmodified tray-icon 0.25.1 does with AppKit, for the Go tests two
//! directories up.
//!
//! ```text
//! cargo run --locked -- scripts < ../scripts.json > ../upstream_scripts.json
//! ```
//!
//! A script is a list of steps, each an array of a name and arguments. The result of a step is what the
//! call returned, and every message that the crate sent.
//!
//! In the mode `scripts` nothing is shown and no window server is needed: the status bar, its items,
//! their buttons and windows and the mouse are the classes below. `+[NSStatusBar systemStatusBar]` and
//! `+[NSEvent mouseLocation]` are replaced, and two functions of CoreGraphics. The view of the crate, its
//! images and its menus are real, with methods that also write down who calls them.
//!
//! The mode `live` replaces nothing. It needs a screen, and is for a CI runner. After each step it reads
//! the status item back.

use objc2::rc::{autoreleasepool, Retained};
use objc2::runtime::{AnyObject, Bool, Imp, Sel};
use objc2::{class, define_class, msg_send, sel, AllocAnyThread, ClassType, DefinedClass};
use objc2_app_kit::{NSImage, NSMenu, NSStatusBar, NSStatusItem, NSView};
use objc2_foundation::{NSData, NSObject, NSPoint, NSRect, NSSize, NSString};
use serde_json::{json, Value};
use std::cell::{Cell, RefCell};
use std::collections::BTreeMap;
use std::io::Read;
use std::panic::{catch_unwind, AssertUnwindSafe};
use tray_icon::menu::{ContextMenu, MenuItem, Submenu};
use tray_icon::{Icon, TrayIcon, TrayIconAttributes, TrayIconEvent};

type Obj = *mut AnyObject;

#[derive(Default)]
struct State {
    log: Vec<String>,
    names: BTreeMap<usize, String>,
    numbers: BTreeMap<String, usize>,
    trays: BTreeMap<String, TrayIcon>,
    menus: BTreeMap<String, (Submenu, Vec<MenuItem>)>,
    /// Steps for the next events, and for the next menus that open.
    on_event: Vec<Value>,
    on_open: Vec<Value>,
    // What the replaced classes answer.
    no_window: bool,
    button: [f64; 4],
    window: [f64; 4],
    scale: f64,
    mouse: [f64; 2],
    height: usize,
}

thread_local! {
    static STATE: RefCell<State> = RefCell::default();
    /// Whether the crate runs. What AppKit and the script itself do is not written down.
    static RECORD: Cell<bool> = const { Cell::new(false) };
    static LIVE: Cell<bool> = const { Cell::new(false) };
}

fn state<T>(f: impl FnOnce(&mut State) -> T) -> T {
    STATE.with(|s| f(&mut s.borrow_mut()))
}

fn log(line: String) {
    if RECORD.get() {
        state(|s| s.log.push(line));
    }
}

/// Runs f without writing down what it does.
fn quiet<T>(f: impl FnOnce() -> T) -> T {
    let was = RECORD.replace(false);
    let out = f();
    RECORD.set(was);
    out
}

fn new_name(o: usize, kind: &str) -> String {
    state(|s| {
        let n = s.numbers.entry(kind.into()).or_default();
        *n += 1;
        let name = format!("{kind}{n}");
        s.names.insert(o, name.clone());
        name
    })
}

fn name<T>(o: *const T) -> String {
    if o.is_null() {
        return "nil".into();
    }
    state(|s| s.names.get(&(o as usize)).cloned()).unwrap_or("unknown".into())
}

fn text(o: Option<&NSString>) -> String {
    o.map_or("nil".into(), |o| json!(o.to_string()).to_string())
}

fn numbers(v: &[f64]) -> String {
    let v: Vec<_> = v.iter().map(|v| v.to_string()).collect();
    format!("{{{}}}", v.join(" "))
}

fn rect(r: NSRect) -> String {
    numbers(&[r.origin.x, r.origin.y, r.size.width, r.size.height])
}

fn to_rect(v: [f64; 4]) -> NSRect {
    NSRect::new(NSPoint::new(v[0], v[1]), NSSize::new(v[2], v[3]))
}

// The status bar.

define_class!(
    #[unsafe(super(NSObject))]
    #[name = "RecordingBar"]
    struct Bar;

    impl Bar {
        #[unsafe(method_id(statusItemWithLength:))]
        fn status_item_with_length(&self, length: f64) -> Retained<Item> {
            let button: Retained<Button> = unsafe { msg_send![super(Button::alloc().set_ivars(ButtonIvars::default())), init] };
            let window: Retained<Window> = unsafe { msg_send![Window::alloc(), init] };
            let item: Retained<Item> = unsafe { msg_send![super(Item::alloc().set_ivars(button.clone())), init] };
            let item_name = new_name(Retained::as_ptr(&item) as usize, "item");
            new_name(Retained::as_ptr(&button) as usize, "button");
            new_name(Retained::as_ptr(&window) as usize, "window");
            *button.ivars().window.borrow_mut() = Some(window);
            log(format!("bar statusItemWithLength: {length} -> {item_name}"));
            item
        }

        #[unsafe(method(removeStatusItem:))]
        fn remove_status_item(&self, item: &Item) {
            log(format!("bar removeStatusItem: {}", name(item)));
        }
    }
);

define_class!(
    #[unsafe(super(NSObject))]
    #[name = "RecordingItem"]
    #[ivars = Retained<Button>]
    struct Item;

    impl Item {
        #[unsafe(method_id(button))]
        fn button(&self) -> Retained<Button> {
            log(format!("{} button", name(self)));
            self.ivars().clone()
        }

        #[unsafe(method(setMenu:))]
        fn set_menu(&self, menu: Option<&NSMenu>) {
            log(format!("{} setMenu: {}", name(self), menu.map_or("nil".into(), |m| name(m))));
        }
    }
);

impl Drop for Item {
    fn drop(&mut self) {
        log(format!("{} dealloc", name(self)));
    }
}

#[derive(Default)]
struct ButtonIvars {
    window: RefCell<Option<Retained<Window>>>,
    image: RefCell<Option<Retained<NSImage>>>,
    views: RefCell<Vec<Retained<NSView>>>,
}

define_class!(
    #[unsafe(super(NSObject))]
    #[name = "RecordingButton"]
    #[ivars = ButtonIvars]
    struct Button;

    impl Button {
        #[unsafe(method(frame))]
        fn frame(&self) -> NSRect {
            log(format!("{} frame", name(self)));
            to_rect(state(|s| s.button))
        }

        #[unsafe(method_id(window))]
        fn window(&self) -> Option<Retained<Window>> {
            log(format!("{} window", name(self)));
            if state(|s| s.no_window) { None } else { self.ivars().window.borrow().clone() }
        }

        #[unsafe(method_id(image))]
        fn image(&self) -> Option<Retained<NSImage>> {
            log(format!("{} image", name(self)));
            self.ivars().image.borrow().clone()
        }

        #[unsafe(method(setImage:))]
        fn set_image(&self, image: Option<&NSImage>) {
            log(format!("{} setImage: {}", name(self), image.map_or("nil".into(), |i| name(i))));
            *self.ivars().image.borrow_mut() = image.map(|i| unsafe { Retained::retain((i as *const NSImage).cast_mut()).unwrap() });
        }

        #[unsafe(method(setImagePosition:))]
        fn set_image_position(&self, position: usize) {
            log(format!("{} setImagePosition: {position}", name(self)));
        }

        #[unsafe(method(setToolTip:))]
        fn set_tool_tip(&self, tip: Option<&NSString>) {
            log(format!("{} setToolTip: {}", name(self), text(tip)));
        }

        #[unsafe(method(setTitle:))]
        fn set_title(&self, title: Option<&NSString>) {
            log(format!("{} setTitle: {}", name(self), text(title)));
        }

        #[unsafe(method(addSubview:))]
        fn add_subview(&self, view: &NSView) {
            log(format!("{} addSubview: {}", name(self), name(view)));
            self.ivars().views.borrow_mut().push(unsafe { Retained::retain((view as *const NSView).cast_mut()).unwrap() });
        }

        #[unsafe(method(highlight:))]
        fn highlight(&self, on: bool) {
            log(format!("{} highlight: {on}", name(self)));
        }

        #[unsafe(method(performClick:))]
        fn perform_click(&self, sender: Option<&AnyObject>) {
            log(format!("{} performClick: {}", name(self), sender.map_or("nil".into(), |s| name(s))));
            let steps = state(|s| std::mem::take(&mut s.on_open));
            nested(steps);
        }
    }
);

impl Drop for Button {
    fn drop(&mut self) {
        // removeFromSuperview goes through these.
        state(|s| s.names.remove(&(self as *const Button as usize)));
    }
}

define_class!(
    #[unsafe(super(NSObject))]
    #[name = "RecordingWindow"]
    struct Window;

    impl Window {
        #[unsafe(method(frame))]
        fn frame(&self) -> NSRect {
            log(format!("{} frame", name(self)));
            to_rect(state(|s| s.window))
        }

        #[unsafe(method(backingScaleFactor))]
        fn backing_scale_factor(&self) -> f64 {
            log(format!("{} backingScaleFactor", name(self)));
            state(|s| s.scale)
        }
    }
);

struct EventIvars {
    window: Retained<Window>,
    button: isize,
}

define_class!(
    #[unsafe(super(NSObject))]
    #[name = "RecordingEvent"]
    #[ivars = EventIvars]
    struct Event;

    impl Event {
        #[unsafe(method_id(window))]
        fn window(&self) -> Retained<Window> {
            log("event window".into());
            self.ivars().window.clone()
        }

        #[unsafe(method(buttonNumber))]
        fn button_number(&self) -> isize {
            log("event buttonNumber".into());
            self.ivars().button
        }
    }
);

/// These take the place of the functions of CoreGraphics, for this program only.
#[no_mangle]
extern "C" fn CGMainDisplayID() -> u32 {
    if LIVE.get() {
        return unsafe { std::mem::transmute::<_, extern "C" fn() -> u32>(core_graphics(c"CGMainDisplayID"))() };
    }
    log("CGMainDisplayID".into());
    7
}

#[no_mangle]
extern "C" fn CGDisplayPixelsHigh(display: u32) -> usize {
    if LIVE.get() {
        return unsafe { std::mem::transmute::<_, extern "C" fn(u32) -> usize>(core_graphics(c"CGDisplayPixelsHigh"))(display) };
    }
    log(format!("CGDisplayPixelsHigh {display}"));
    state(|s| s.height)
}

fn core_graphics(symbol: &std::ffi::CStr) -> *mut std::ffi::c_void {
    unsafe extern "C" {
        fn dlopen(path: *const std::ffi::c_char, mode: i32) -> *mut std::ffi::c_void;
        fn dlsym(handle: *mut std::ffi::c_void, symbol: *const std::ffi::c_char) -> *mut std::ffi::c_void;
    }
    let found = unsafe { dlsym(dlopen(c"/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics".as_ptr(), 1), symbol.as_ptr()) };
    assert!(!found.is_null());
    found
}

/// Replaces a method. The function gets a function that calls the old one.
macro_rules! replace {
    ($class:expr, $sel:expr, |$this:ident: $T:ty $(, $arg:ident: $A:ty)*| -> $R:ty, $old:ident, $body:expr) => {{
        thread_local!(static OLD: Cell<Option<Imp>> = const { Cell::new(None) });
        extern "C-unwind" fn new($this: $T, _sel: Sel $(, $arg: $A)*) -> $R {
            let $old = || unsafe {
                let old: extern "C-unwind" fn($T, Sel $(, $A)*) -> $R = std::mem::transmute(OLD.get().unwrap());
                old($this, _sel $(, $arg)*)
            };
            $body
        }
        let method = $class.instance_method($sel).unwrap();
        let new: extern "C-unwind" fn($T, Sel $(, $A)*) -> $R = new;
        unsafe { OLD.set(Some(method.set_implementation(std::mem::transmute::<_, Imp>(new)))) };
    }};
}

fn is_target(view: Obj) -> bool {
    unsafe { &*view }.class().name() == c"TaoTrayTarget"
}

fn replace_methods() {
    thread_local!(static BAR: Retained<Bar> = unsafe { msg_send![Bar::alloc(), init] });
    replace!(NSStatusBar::class().metaclass(), sel!(systemStatusBar), |_this: Obj| -> Obj, _old, {
        log("NSStatusBar systemStatusBar".into());
        BAR.with(|b| Retained::as_ptr(b) as Obj)
    });
    replace!(class!(NSEvent).metaclass(), sel!(mouseLocation), |_this: Obj| -> NSPoint, _old, {
        log("NSEvent mouseLocation".into());
        let m = state(|s| s.mouse);
        NSPoint::new(m[0], m[1])
    });

    let image = NSImage::class();
    replace!(image, sel!(initWithData:), |_this: Obj, data: *const NSData| -> Obj, old, {
        let made = quiet(old);
        if RECORD.get() {
            let made_name = new_name(made as usize, "image");
            log(format!("{made_name} initWithData: {}", pixels(unsafe { &*data })));
        }
        made
    });
    replace!(image, sel!(setSize:), |this: Obj, size: NSSize| -> (), old, {
        log(format!("{} setSize: {}", name(this), numbers(&[size.width, size.height])));
        quiet(old)
    });
    replace!(image, sel!(setTemplate:), |this: Obj, on: Bool| -> (), old, {
        log(format!("{} setTemplate: {}", name(this), on.as_bool()));
        quiet(old)
    });
    replace!(NSMenu::class(), sel!(numberOfItems), |this: Obj| -> isize, old, {
        log(format!("{} numberOfItems", name(this)));
        quiet(old)
    });

    let view = NSView::class();
    replace!(view, sel!(initWithFrame:), |this: Obj, frame: NSRect| -> Obj, old, {
        if is_target(this) && RECORD.get() {
            let view_name = new_name(this as usize, "view");
            log(format!("{view_name} initWithFrame: {}", rect(frame)));
        }
        quiet(old)
    });
    replace!(view, sel!(setFrame:), |this: Obj, frame: NSRect| -> (), old, {
        if is_target(this) { log(format!("{} setFrame: {}", name(this), rect(frame))) }
        quiet(old)
    });
    replace!(view, sel!(setWantsLayer:), |this: Obj, on: Bool| -> (), old, {
        if is_target(this) { log(format!("{} setWantsLayer: {}", name(this), on.as_bool())) }
        quiet(old)
    });
    replace!(view, sel!(removeFromSuperview), |this: Obj| -> (), old, {
        if is_target(this) {
            log(format!("{} removeFromSuperview", name(this)));
            let buttons: Vec<usize> = state(|s| s.names.iter().filter(|(_, n)| n.starts_with("button")).map(|(o, _)| *o).collect());
            for button in buttons {
                let views = unsafe { &*(button as *const Button) }.ivars();
                let found = views.views.borrow().iter().position(|v| Retained::as_ptr(v) as Obj == this);
                let gone = found.map(|i| views.views.borrow_mut().remove(i));
                drop(gone);
            }
        }
        quiet(old)
    });
    replace!(view, sel!(trackingAreas), |this: Obj| -> Obj, old, {
        if is_target(this) { log(format!("{} trackingAreas", name(this))) }
        quiet(old)
    });
    replace!(view, sel!(removeTrackingArea:), |this: Obj, area: Obj| -> (), old, {
        if is_target(this) { log(format!("{} removeTrackingArea: {}", name(this), name(area))) }
        quiet(old)
    });
    replace!(view, sel!(addTrackingArea:), |this: Obj, area: Obj| -> (), old, {
        if is_target(this) { log(format!("{} addTrackingArea: {}", name(this), name(area))) }
        quiet(old)
    });
    replace!(view, sel!(updateTrackingAreas), |this: Obj| -> (), old, {
        if is_target(this) { log(format!("{} super updateTrackingAreas", name(this))) }
        quiet(old)
    });
    replace!(view, sel!(dealloc), |this: Obj| -> (), old, {
        if is_target(this) { log(format!("{} dealloc", name(this))) }
        quiet(old)
    });
    replace!(class!(NSTrackingArea), sel!(initWithRect:options:owner:userInfo:),
        |_this: Obj, r: NSRect, options: usize, owner: Obj, info: Obj| -> Obj, old, {
        let made = quiet(old);
        if RECORD.get() {
            let made_name = new_name(made as usize, "area");
            log(format!("{made_name} initWithRect:options:owner:userInfo: {} {options} {} {}", rect(r), name(owner), name(info)));
        }
        made
    });
}

/// The size of a PNG and a hash (FNV-1a) of its pixels.
fn pixels(data: &NSData) -> String {
    let bytes = data.to_vec();
    let mut reader = png::Decoder::new(std::io::Cursor::new(bytes)).read_info().unwrap();
    let mut out = vec![0; reader.output_buffer_size().unwrap()];
    let info = reader.next_frame(&mut out).unwrap();
    assert_eq!((info.color_type, info.bit_depth), (png::ColorType::Rgba, png::BitDepth::Eight));
    let hash = out[..info.buffer_size()].iter().fold(0xcbf29ce484222325u64, |h, b| (h ^ *b as u64).wrapping_mul(0x100000001b3));
    format!("{}x{} {hash:x}", info.width, info.height)
}

fn icon(v: &Value) -> Option<Icon> {
    let (w, h) = (v.get(0)?.as_u64().unwrap() as u32, v[1].as_u64().unwrap() as u32);
    Some(Icon::from_rgba((0..w * h * 4).map(|i| (i * 37 + i / 7) as u8).collect(), w, h).unwrap())
}

fn menu(v: &Value) -> Option<Box<dyn ContextMenu>> {
    let name = v.as_str()?;
    Some(Box::new(state(|s| s.menus[name].0.clone())))
}

fn floats<const N: usize>(v: &Value) -> [f64; N] {
    std::array::from_fn(|i| v[i].as_f64().unwrap())
}

fn result(r: tray_icon::Result<()>) -> Value {
    match r {
        Ok(()) => Value::Null,
        // The texts of the PNG encoders differ.
        Err(e) => json!(match e { tray_icon::Error::PngEncodingError(_) => "png error".into(), e => e.to_string() }),
    }
}

/// Runs steps inside a callback.
fn nested(steps: Vec<Value>) {
    for step in steps {
        // What is freed late is freed before the next step.
        let out = autoreleasepool(|_| run(&step));
        log(format!("  {} -> {out}", step[0].as_str().unwrap()));
    }
}

fn run(step: &Value) -> Value {
    // A borrow that conflicts with another one is a panic, which does not get out of the crate.
    catch_unwind(AssertUnwindSafe(|| run_step(step))).unwrap_or_else(|panic| {
        let message = panic.downcast_ref::<String>().cloned().or(panic.downcast_ref::<&str>().map(|s| s.to_string())).unwrap_or_default();
        if message.contains("already") && message.contains("borrowed") { json!("busy") } else { json!(format!("panic: {message}")) }
    })
}

fn run_step(s: &Value) -> Value {
    let who = s[1].as_str().unwrap_or_default();
    let flag = |i: usize| s[i].as_bool().unwrap();
    let string = |i: usize| s[i].as_str().map(String::from);
    let tray = || state(|s| s.trays.get(who).cloned());
    macro_rules! tray {
        () => {
            match tray() {
                Some(t) => t,
                None => return json!("closed"),
            }
        };
    }
    match s[0].as_str().unwrap() {
        "world" => state(|st| {
            let w = &s[1];
            if w.get("button").is_some() { st.button = floats(&w["button"]) }
            if w.get("window").is_some() { st.window = floats(&w["window"]) }
            if w.get("scale").is_some() { st.scale = w["scale"].as_f64().unwrap() }
            if w.get("mouse").is_some() { st.mouse = floats(&w["mouse"]) }
            if w.get("height").is_some() { st.height = w["height"].as_u64().unwrap() as usize }
            if w.get("no_window").is_some() { st.no_window = w["no_window"].as_bool().unwrap() }
        }),
        "new_menu" => quiet(|| {
            let m = Submenu::new(who, true);
            state(|s| s.names.insert(m.ns_menu() as usize, who.into()));
            state(|s| s.menus.insert(who.into(), (m, vec![])));
        }),
        "add_item" => quiet(|| {
            let m = state(|s| s.menus[who].0.clone());
            let item = MenuItem::new("x", true, None);
            m.append(&item).unwrap();
            state(|s| s.menus.get_mut(who).unwrap().1.push(item));
        }),
        "remove_item" => quiet(|| {
            let (m, item) = state(|s| { let (m, items) = s.menus.get_mut(who).unwrap(); (m.clone(), items.pop()) });
            if let Some(item) = item { m.remove(&item).unwrap() }
        }),
        "on_event" => state(|st| st.on_event = s[1].as_array().unwrap().clone()),
        "on_open" => state(|st| st.on_open = s[1].as_array().unwrap().clone()),
        "tray" => {
            if state(|s| s.trays.contains_key(who)) { return json!("exists") }
            let a = &s[2];
            let made = TrayIcon::with_id(who, TrayIconAttributes {
                tooltip: a["tooltip"].as_str().map(String::from),
                title: a["title"].as_str().map(String::from),
                menu: menu(&a["menu"]),
                icon: icon(&a["icon"]),
                icon_is_template: a["template"].as_bool().unwrap(),
                menu_on_left_click: a["left"].as_bool().unwrap(),
                menu_on_right_click: a["right"].as_bool().unwrap(),
                ..Default::default()
            });
            match made {
                Ok(t) => { state(|s| s.trays.insert(who.into(), t)); }
                Err(e) => return result(Err(e)),
            }
        }
        "icon" => return result(tray!().set_icon(icon(&s[2]))),
        "icon_as" => return result(tray!().set_icon_with_as_template(icon(&s[2]), flag(3))),
        "template" => tray!().set_icon_as_template(flag(2)),
        "menu" => { let m = menu(&s[2]); tray!().set_menu(m) }
        "tooltip" => return result(tray!().set_tooltip(string(2))),
        "title" => tray!().set_title(string(2)),
        "visible" => return result(tray!().set_visible(flag(2))),
        "left" => tray!().set_show_menu_on_left_click(flag(2)),
        "right" => tray!().set_show_menu_on_right_click(flag(2)),
        "show" => tray!().show_menu(),
        "rect" => return tray!().rect().map_or(Value::Null, |r| json!(r)),
        "item" => return tray!().ns_status_item().map_or(Value::Null, |i| if LIVE.get() { json!(true) } else { json!(name(Retained::as_ptr(&i))) }),
        "close" => {
            // Dropped after it has left the list, because the drop can run anything.
            let gone = state(|s| s.trays.remove(who));
            if gone.is_none() { return json!("closed") }
        }
        "mouse" => {
            let Some(target) = target(&tray!()) else { return json!("hidden") };
            send_mouse(target, &s[2], s[3].as_i64().unwrap_or(0) as isize);
        }
        "send" => {
            let Some(target) = target(&tray!()) else { return json!("hidden") };
            live_send(target, s[2].as_u64().unwrap() as usize);
        }
        "track" => {
            let Some(target) = target(&tray!()) else { return json!("hidden") };
            unsafe { let _: () = msg_send![target, updateTrackingAreas]; }
        }
        other => panic!("no step {other}"),
    }
    Value::Null
}

/// The view that gets the mouse. The clone of the tray icon is gone before that is used, as in an
/// application that does not hold it while AppKit sends an event.
fn target(tray: &TrayIcon) -> Option<Obj> {
    quiet(|| {
        let item = tray.ns_status_item()?;
        if LIVE.get() {
            return live_target(&item);
        }
        let item = unsafe { &*(Retained::as_ptr(&item) as *const Item) };
        let views = item.ivars().ivars().views.borrow();
        Some(Retained::as_ptr(views.last()?) as Obj)
    })
}

fn send_mouse(target: Obj, method: &Value, button: isize) {
    // The type does not matter to the crate, which reads the window and the button.
    const OTHER_MOUSE_DOWN: usize = 25;
    let event: Retained<AnyObject> = if LIVE.get() {
        live_event(target, OTHER_MOUSE_DOWN)
    } else {
        quiet(|| unsafe {
            let window: Retained<Window> = msg_send![Window::alloc(), init];
            new_name(Retained::as_ptr(&window) as usize, "window");
            let event: Retained<Event> = msg_send![super(Event::alloc().set_ivars(EventIvars { window, button })), init];
            Retained::cast_unchecked(event)
        })
    };
    // As in NSWindow, which holds the view while it gets an event.
    let held = unsafe { Retained::retain(target) };
    let method = Sel::register(&std::ffi::CString::new(method.as_str().unwrap()).unwrap());
    unsafe { let _: () = objc2::runtime::MessageReceiver::send_message(&*target, method, (&*event,)); }
    drop(held);
}

fn script(steps: &[Value]) -> Value {
    state(|s| {
        *s = State { button: [0., 0., 30., 22.], window: [900., 1000., 30., 24.], scale: 2., mouse: [910., 1010.], height: 1024, ..State::default() };
    });
    let mut out = vec![];
    let mut step = |s: &Value| {
        RECORD.set(!LIVE.get());
        let mut result = autoreleasepool(|_| run(s));
        RECORD.set(false);
        if LIVE.get() {
            let read = autoreleasepool(|_| live_read());
            result = json!([result, read]);
        }
        out.push(json!([result, state(|s| std::mem::take(&mut s.log))]));
    };
    for s in steps {
        step(s);
    }
    // Nothing is left when all tray icons are closed.
    let left: Vec<String> = state(|s| s.trays.keys().cloned().collect());
    for tray in left {
        step(&json!(["close", tray]));
    }
    let menus = state(|s| std::mem::take(&mut s.menus));
    autoreleasepool(|_| drop(menus));
    json!(out)
}

// Live.

unsafe extern "C" {
    static _dispatch_main_q: AnyObject;
    fn dispatch_time(when: u64, delta: i64) -> u64;
    fn dispatch_after_f(when: u64, queue: *const AnyObject, context: *mut std::ffi::c_void, work: extern "C" fn(*mut std::ffi::c_void));
}

fn live_target(item: &NSStatusItem) -> Option<Obj> {
    unsafe {
        let button: Obj = msg_send![item, button];
        let views: Obj = msg_send![button, subviews];
        let count: usize = msg_send![views, count];
        (0..count).map(|i| msg_send![views, objectAtIndex: i]).find(|v: &Obj| is_target(*v))
    }
}

/// An event in the middle of the window of target.
fn live_event(target: Obj, kind: usize) -> Retained<AnyObject> {
    unsafe {
        let window: Obj = msg_send![target, window];
        let number: isize = msg_send![window, windowNumber];
        let frame: NSRect = msg_send![window, frame];
        let middle = NSPoint::new(frame.size.width / 2., frame.size.height / 2.);
        msg_send![class!(NSEvent), mouseEventWithType: kind, location: middle, modifierFlags: 0usize,
            timestamp: 0f64, windowNumber: number, context: std::ptr::null::<AnyObject>(), eventNumber: 0isize, clickCount: 1isize, pressure: 1f32]
    }
}

/// Gives the window of target an event, so that AppKit finds the view.
fn live_send(target: Obj, kind: usize) {
    let event = live_event(target, kind);
    unsafe {
        let window: Obj = msg_send![target, window];
        let _: () = msg_send![window, sendEvent: &*event];
    }
}

/// Lets AppKit lay out the menu bar.
fn settle() {
    unsafe {
        let run_loop: Obj = msg_send![class!(NSRunLoop), currentRunLoop];
        let soon: Obj = msg_send![class!(NSDate), dateWithTimeIntervalSinceNow: 0.15f64];
        let _: () = msg_send![run_loop, runUntilDate: soon];
    }
}

/// What macOS has of every tray icon.
fn live_read() -> Value {
    settle();
    let trays: Vec<(String, TrayIcon)> = state(|s| s.trays.iter().map(|(n, t)| (n.clone(), t.clone())).collect());
    let mut out = vec![];
    for (name, tray) in trays {
        let Some(item) = tray.ns_status_item() else {
            out.push(json!([name, "hidden"]));
            continue;
        };
        unsafe {
            let button: Obj = msg_send![&*item, button];
            let string = |o: Obj| if o.is_null() { Value::Null } else { json!((*o.cast::<NSString>()).to_string()) };
            let image: Obj = msg_send![button, image];
            let image = if image.is_null() { Value::Null } else {
                let size: NSSize = msg_send![image, size];
                let template: bool = msg_send![image, isTemplate];
                json!([numbers(&[size.width, size.height]), template])
            };
            let position: usize = msg_send![button, imagePosition];
            let length: f64 = msg_send![&*item, length];
            let menu: Obj = msg_send![&*item, menu];
            let highlighted: bool = msg_send![button, isHighlighted];
            let view = live_target(&item).unwrap();
            let layer: bool = msg_send![view, wantsLayer];
            let (view_frame, frame): (NSRect, NSRect) = (msg_send![view, frame], msg_send![button, frame]);
            let areas: Obj = msg_send![view, trackingAreas];
            let count: usize = msg_send![areas, count];
            let options: Vec<usize> = (0..count).map(|i| { let a: Obj = msg_send![areas, objectAtIndex: i]; msg_send![a, options] }).collect();
            let window: Obj = msg_send![button, window];
            let window_frame: NSRect = msg_send![window, frame];
            let content: Obj = msg_send![window, contentView];
            let middle = NSPoint::new(window_frame.size.width / 2., window_frame.size.height / 2.);
            let hit: Obj = msg_send![content, hitTest: middle];
            out.push(json!([name, {
                "title": string(msg_send![button, title]), "tooltip": string(msg_send![button, toolTip]), "image": image,
                "position": position, "length": length, "menu": !menu.is_null(), "highlighted": highlighted, "layer": layer,
                "covers": view_frame.size == frame.size, "width": frame.size.width, "options": options,
                "hit": if hit.is_null() { "nil".into() } else { (*hit).class().name().to_string_lossy().into_owned() },
                "rect": json!(tray.rect()),
            }]));
        }
    }
    json!(out)
}

/// While a menu is open: runs the steps of on_open, and closes it.
extern "C" fn close_menus(_: *mut std::ffi::c_void) {
    autoreleasepool(|_| {
        let menus: Vec<usize> = state(|s| s.menus.values().map(|(m, _)| m.ns_menu() as usize).collect());
        let open = unsafe {
            let run_loop: Obj = msg_send![class!(NSRunLoop), currentRunLoop];
            let mode: Obj = msg_send![run_loop, currentMode];
            !mode.is_null() && (*mode.cast::<NSString>()).to_string() == "NSEventTrackingRunLoopMode"
        };
        if open {
            state(|s| s.log.push("a menu is open".into()));
            nested_live(state(|s| std::mem::take(&mut s.on_open)));
        }
        for menu in menus {
            let _: () = unsafe { msg_send![menu as Obj, cancelTracking] };
        }
        look_later();
    });
}

fn nested_live(steps: Vec<Value>) {
    for step in steps {
        let out = run(&step);
        state(|s| s.log.push(format!("  {} -> {out}", step[0].as_str().unwrap())));
    }
}

fn look_later() {
    unsafe { dispatch_after_f(dispatch_time(0, 400_000_000), &_dispatch_main_q, std::ptr::null_mut(), close_menus) };
}

fn main() {
    let mode = std::env::args().nth(1).unwrap_or_default();
    std::panic::set_hook(Box::new(|_| {}));
    let mut input = String::new();
    std::io::stdin().read_to_string(&mut input).unwrap();
    let scripts: Vec<Vec<Value>> = serde_json::from_str(&input).unwrap();
    TrayIconEvent::set_event_handler(Some(|event: TrayIconEvent| {
        let line = format!("event {}", json!(event));
        if LIVE.get() { state(|s| s.log.push(line)) } else { log(line) }
        let steps = state(|s| std::mem::take(&mut s.on_event));
        if LIVE.get() { nested_live(steps) } else { nested(steps) }
    }));
    match mode.as_str() {
        "scripts" => replace_methods(),
        "live" => {
            LIVE.set(true);
            unsafe {
                let app: Obj = msg_send![class!(NSApplication), sharedApplication];
                const ACCESSORY: isize = 1;
                let _: bool = msg_send![app, setActivationPolicy: ACCESSORY];
                let _: () = msg_send![app, finishLaunching];
            }
            look_later();
        }
        _ => panic!("usage: scripts|live"),
    }
    let lines: Vec<String> = scripts.iter().map(|s| script(s).to_string()).collect();
    println!("[{}]", lines.join(",\n"));
}
