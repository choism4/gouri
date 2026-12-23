// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//! Records what the published, unmodified muda 0.20.0 makes of a menu on macOS, for the Go tests two
//! directories up.
//!
//! ```text
//! cargo run --locked -- keys    < ../keys.json    > ../upstream_keys.json
//! cargo run --locked -- scripts < ../scripts.json > ../upstream_scripts.json
//! ```
//!
//! A script is a list of steps, each an array of a name and arguments. After each step the program
//! reads the native menus back through AppKit. Both commands above use neither `Menu` nor the services
//! item, so there is no NSApplication and nothing is shown. Scripts that do are for a CI runner.

use muda::accelerator::{Accelerator, Code, Key, KeyAccelerator, Modifiers, NamedKey};
use muda::dpi::{LogicalPosition, PhysicalPosition, Position};
use muda::{
    AboutMetadata, CheckMenuItem, ContextMenu, Icon, IconMenuItem, IsMenuItem, Menu, MenuEvent,
    MenuItem, MenuItemKind, NativeIcon, PredefinedMenuItem, Submenu, TextStyle,
};
use objc2::rc::{autoreleasepool, Retained};
use objc2::runtime::{AnyClass, AnyObject, Sel};
use objc2::{class, msg_send, sel, MainThreadMarker, MainThreadOnly};
use objc2_app_kit::{NSApplication, NSBackingStoreType, NSWindow, NSWindowStyleMask};
use objc2_foundation::{NSPoint, NSRange, NSRect, NSSize, NSString};
use serde_json::{json, Value};
use std::collections::BTreeMap;
use std::io::Read;

type Obj = *mut AnyObject;

/// Where read saw an NSMenu first.
type Places = BTreeMap<usize, String>;

unsafe extern "C" {
    static _dispatch_main_q: AnyObject;
    fn dispatch_time(when: u64, delta: i64) -> u64;
    fn dispatch_after_f(when: u64, queue: *const AnyObject, context: *mut std::ffi::c_void, work: extern "C" fn(*mut std::ffi::c_void));
}

#[link(name = "CoreGraphics", kind = "framework")]
unsafe extern "C" {
    fn CGWindowListCopyWindowInfo(option: u32, window: u32) -> Obj;
}

/// The position and size of the menus of this process that are on the screen.
fn menu_windows() -> String {
    const ON_SCREEN_ONLY: u32 = 1;
    const POP_UP_MENU_LEVEL: isize = 101;
    let mut out = String::new();
    unsafe {
        let windows = Retained::from_raw(CGWindowListCopyWindowInfo(ON_SCREEN_ONLY, 0)).unwrap();
        let count: usize = msg_send![&windows, count];
        for i in 0..count {
            let window: Obj = msg_send![&windows, objectAtIndex: i];
            let get = |o: Obj, key: &str| -> Obj { msg_send![o, objectForKey: &*NSString::from_str(key)] };
            let pid: isize = msg_send![get(window, "kCGWindowOwnerPID"), integerValue];
            let level: isize = msg_send![get(window, "kCGWindowLayer"), integerValue];
            if pid != std::process::id() as isize || level != POP_UP_MENU_LEVEL {
                continue;
            }
            let bounds = get(window, "kCGWindowBounds");
            for key in ["X", "Y", "Width", "Height"] {
                let number: f64 = msg_send![get(bounds, key), doubleValue];
                out += &format!(" {number}");
            }
            out += ";";
        }
    }
    out
}

/// Waits until an open menu stays where it is, and cancels it.
struct Watch {
    menu: Obj,
    shown: String,
    asked: usize,
}

impl Watch {
    fn look_later(watch: *mut Watch) {
        unsafe { dispatch_after_f(dispatch_time(0, 200_000_000), &_dispatch_main_q, watch.cast(), Watch::look) };
    }

    extern "C" fn look(context: *mut std::ffi::c_void) {
        let watch = unsafe { &mut *context.cast::<Watch>() };
        let now = autoreleasepool(|_| menu_windows());
        watch.asked += 1;
        if watch.asked == 25 || !now.is_empty() && now == watch.shown {
            let _: () = unsafe { msg_send![watch.menu, cancelTracking] };
        } else {
            Watch::look_later(context.cast());
        }
        watch.shown = now;
    }
}

fn string(o: Obj) -> Value {
    if o.is_null() {
        return Value::Null;
    }
    let s: &NSString = unsafe { &*o.cast() };
    json!(s.to_string())
}

fn sel_name(s: Option<Sel>) -> String {
    s.map_or("-".into(), |s| s.name().to_str().unwrap().to_string())
}

fn icon(size: &Value) -> Icon {
    let (w, h) = (size[0].as_u64().unwrap() as u32, size[1].as_u64().unwrap() as u32);
    Icon::from_rgba((0..w * h * 4).map(|i| i as u8).collect(), w, h).unwrap()
}

macro_rules! native_icons {
    ($name:expr, $($icon:ident)*) => {
        match $name {
            $(stringify!($icon) => NativeIcon::$icon,)*
            raw => NativeIcon::from_name(raw),
        }
    };
}

fn native_icon(name: &Value) -> NativeIcon {
    native_icons!(
        name.as_str().unwrap(),
        Add Advanced Bluetooth Bookmarks Caution ColorPanel ColumnView Computer EnterFullScreen
        Everyone ExitFullScreen FlowView Folder FolderBurnable FolderSmart FollowLinkFreestanding
        FontPanel GoLeft GoRight Home IChatTheater IconView Info InvalidDataFreestanding
        LeftFacingTriangle ListView LockLocked LockUnlocked MenuMixedState MenuOnState MobileMe
        MultipleDocuments Network Path PreferencesGeneral QuickLook RefreshFreestanding Refresh
        Remove RevealFreestanding RightFacingTriangle Share Slideshow SmartBadge StatusAvailable
        StatusNone StatusPartiallyAvailable StatusUnavailable StopProgressFreestanding StopProgress
        TrashEmpty TrashFull User UserAccounts UserGroup UserGuest
    )
}

fn physical(v: &Value) -> Option<Accelerator> {
    let v = v.as_array()?;
    let mods = Modifiers::from_bits_retain(v[0].as_u64().unwrap() as u32);
    Some(Accelerator::new(mods, v[2].as_str().unwrap().parse::<Code>().unwrap()))
}

fn logical(v: &Value) -> KeyAccelerator {
    let mods = Modifiers::from_bits_retain(v[0].as_u64().unwrap() as u32);
    let key = v[2].as_str().unwrap();
    KeyAccelerator::new(mods, match v[1].as_str().unwrap() {
        "named" => Key::Named(key.parse::<NamedKey>().unwrap()),
        _ => Key::Character(key.into()),
    })
}

fn is_logical(v: &Value) -> bool {
    v.is_array() && v[1] != "code"
}

fn menu_item(text: &str, enabled: bool, accelerator: &Value) -> MenuItem {
    if is_logical(accelerator) {
        let item = MenuItem::new(text, enabled, None);
        let _ = item.set_key_accelerator(Some(logical(accelerator)));
        item
    } else {
        MenuItem::new(text, enabled, physical(accelerator))
    }
}

fn result<E: ToString>(r: Result<(), E>) -> Value {
    r.err().map_or(Value::Null, |e| json!(e.to_string()))
}

fn keys(input: Value) -> Value {
    let mut out = Vec::new();
    for a in input.as_array().unwrap() {
        out.push(autoreleasepool(|_| {
            let submenu = Submenu::new("", true);
            let item = menu_item("", true, a);
            if let Err(e) = submenu.append(&item) {
                return json!({ "error": e.to_string() });
            }
            let ns_menu = submenu.ns_menu() as Obj;
            unsafe {
                let ns_item: Obj = msg_send![ns_menu, itemAtIndex: 0isize];
                let key = string(msg_send![ns_item, keyEquivalent]);
                let mask: usize = msg_send![ns_item, keyEquivalentModifierMask];
                json!({ "key": key, "mask": mask })
            }
        }));
    }
    json!(out)
}

struct World {
    items: BTreeMap<String, MenuItemKind>,
    menus: BTreeMap<String, Menu>,
    /// NSMenuItems that the script retains, as AppKit may.
    held: BTreeMap<String, Retained<AnyObject>>,
    /// Every NSMenu and NSMenuItem seen, weakly.
    seen: Retained<AnyObject>,
}

fn about(kind: &Value) -> Option<AboutMetadata> {
    (kind["about"] == json!(true)).then(|| AboutMetadata {
        name: Some("Name".into()),
        version: Some("1.2".into()),
        short_version: Some("3".into()),
        copyright: Some("(c)".into()),
        credits: Some("Thanks".into()),
        icon: Some(icon(&json!([2, 2]))),
        ..Default::default()
    })
}

fn predefined(name: &str, text: Option<&str>, options: &Value) -> PredefinedMenuItem {
    use PredefinedMenuItem as P;
    match name {
        "Separator" => P::separator(),
        "SectionHeader" => P::section_header(text.unwrap_or("Header")),
        "Copy" => P::copy(text),
        "Cut" => P::cut(text),
        "Paste" => P::paste(text),
        "PasteAndMatchStyle" => P::paste_and_match_style(text),
        "Delete" => P::delete(text),
        "SelectAll" => P::select_all(text),
        "Undo" => P::undo(text),
        "Redo" => P::redo(text),
        "Minimize" => P::minimize(text),
        "Maximize" => P::maximize(text),
        "ActualSize" => P::actual_size(text),
        "ZoomIn" => P::zoom_in(text),
        "ZoomOut" => P::zoom_out(text),
        "Fullscreen" => P::fullscreen(text),
        "Hide" => P::hide(text),
        "HideOthers" => P::hide_others(text),
        "ShowAll" => P::show_all(text),
        "CloseWindow" => P::close_window(text),
        "Quit" => P::quit(text),
        "About" => P::about(text, about(options)),
        "Services" => P::services(text),
        "BringAllToFront" => P::bring_all_to_front(text),
        "StartSpeaking" => P::start_speaking(text),
        "StopSpeaking" => P::stop_speaking(text),
        "StartDictation" => P::start_dictation(text),
        "EmojiAndSymbols" => P::emoji_and_symbols(text),
        other => panic!("{other}"),
    }
}

impl World {
    fn new() -> Self {
        let seen = unsafe { msg_send![class!(NSPointerArray), weakObjectsPointerArray] };
        World { items: BTreeMap::new(), menus: BTreeMap::new(), held: BTreeMap::new(), seen }
    }

    fn ns_menu(&self, name: &str) -> Obj {
        match self.menus.get(name) {
            Some(m) => m.ns_menu() as Obj,
            None => self.submenu(name).ns_menu() as Obj,
        }
    }

    fn submenu(&self, name: &str) -> &Submenu {
        self.items[name].as_submenu().unwrap()
    }

    fn item(&self, name: &str) -> &dyn IsMenuItem {
        match &self.items[name] {
            MenuItemKind::MenuItem(i) => i,
            MenuItemKind::Submenu(i) => i,
            MenuItemKind::Predefined(i) => i,
            MenuItemKind::Check(i) => i,
            MenuItemKind::Icon(i) => i,
        }
    }

    /// The NSMenuItem at path, which starts at the menu called root.
    fn native(&self, root: &str, path: &Value) -> Obj {
        let mut menu = self.ns_menu(root);
        let mut item: Obj = std::ptr::null_mut();
        for index in path.as_array().unwrap() {
            unsafe {
                if !item.is_null() {
                    menu = msg_send![item, submenu];
                }
                item = msg_send![menu, itemAtIndex: index.as_i64().unwrap() as isize];
            }
        }
        item
    }

    /// What a click on a MudaMenuItem sends. Other items would act on the application.
    fn click(&self, item: Obj) -> Value {
        unsafe {
            let action: Option<Sel> = msg_send![item, action];
            let class: &AnyClass = msg_send![item, class];
            if class.name().to_str() != Ok("MudaMenuItem") || action.is_none() {
                return json!("not a MudaMenuItem");
            }
            if action == Some(sel!(customAction:)) {
                let _: () = msg_send![item, customAction: item];
            } else if action == Some(sel!(customShowAboutPanel:)) {
                let _: () = msg_send![item, customShowAboutPanel: item];
            } else {
                return json!("not a click for muda");
            }
        }
        Value::Null
    }

    fn step(&mut self, s: &Value) -> Value {
        let text = |i: usize| s[i].as_str().unwrap_or_default();
        let name = text(1);
        let mut out = Value::Null;
        match text(0) {
            "submenu" => {
                self.items.insert(name.into(), MenuItemKind::Submenu(Submenu::with_id(name, text(2), s[3] == true)));
            }
            "menu" => {
                self.menus.insert(name.into(), Menu::with_id(name));
            }
            "item" => {
                let item = if is_logical(&s[4]) {
                    // No native item yet, so an unsupported key is no error here either.
                    let item = MenuItem::with_id(name, text(2), s[3] == true, None);
                    let _ = item.set_key_accelerator(Some(logical(&s[4])));
                    item
                } else {
                    MenuItem::with_id(name, text(2), s[3] == true, physical(&s[4]))
                };
                self.items.insert(name.into(), MenuItemKind::MenuItem(item));
            }
            "check" => {
                let item = CheckMenuItem::with_id(name, text(2), s[3] == true, s[5] == true, physical(&s[4]));
                self.items.insert(name.into(), MenuItemKind::Check(item));
            }
            "icon" => {
                let item = if s[5].is_array() {
                    IconMenuItem::with_id(name, text(2), s[3] == true, Some(icon(&s[5])), physical(&s[4]))
                } else if s[5].is_string() {
                    IconMenuItem::with_id_and_native_icon(name, text(2), s[3] == true, Some(native_icon(&s[5])), physical(&s[4]))
                } else {
                    IconMenuItem::with_id(name, text(2), s[3] == true, None, physical(&s[4]))
                };
                self.items.insert(name.into(), MenuItemKind::Icon(item));
            }
            "predefined" => {
                self.items.insert(name.into(), MenuItemKind::Predefined(predefined(text(2), s[3].as_str(), &s[4])));
            }
            "insert" => {
                let position = s[3].as_u64().map(|p| p as usize);
                let item = self.item(text(2));
                out = result(match (self.menus.get(name), position) {
                    (Some(m), None) => m.append(item),
                    (Some(m), Some(p)) => m.insert(item, p),
                    (None, None) => self.submenu(name).append(item),
                    (None, Some(p)) => self.submenu(name).insert(item, p),
                });
            }
            "remove" => {
                let item = self.item(text(2));
                out = result(match self.menus.get(name) {
                    Some(m) => m.remove(item),
                    None => self.submenu(name).remove(item),
                });
            }
            "remove_at" => {
                let position = s[2].as_u64().unwrap() as usize;
                let removed = match self.menus.get(name) {
                    Some(m) => m.remove_at(position),
                    None => self.submenu(name).remove_at(position),
                };
                out = json!(removed.is_some());
            }
            "text" => match &self.items[name] {
                MenuItemKind::MenuItem(i) => i.set_text(text(2)),
                MenuItemKind::Submenu(i) => i.set_text(text(2)),
                MenuItemKind::Predefined(i) => i.set_text(text(2)),
                MenuItemKind::Check(i) => i.set_text(text(2)),
                MenuItemKind::Icon(i) => i.set_text(text(2)),
            },
            "styled" => {
                let parts: Vec<(String, TextStyle)> = s[2].as_array().unwrap().iter()
                    .map(|p| (p[0].as_str().unwrap().to_string(), if p[1] == 1 { TextStyle::Secondary } else { TextStyle::Default }))
                    .collect();
                let parts: Vec<(&str, TextStyle)> = parts.iter().map(|(t, s)| (t.as_str(), *s)).collect();
                match &self.items[name] {
                    MenuItemKind::MenuItem(i) => i.set_styled_text(parts),
                    MenuItemKind::Submenu(i) => i.set_styled_text(parts),
                    MenuItemKind::Check(i) => i.set_styled_text(parts),
                    MenuItemKind::Icon(i) => i.set_styled_text(parts),
                    MenuItemKind::Predefined(_) => {}
                }
            }
            "enable" => match &self.items[name] {
                MenuItemKind::MenuItem(i) => i.set_enabled(s[2] == true),
                MenuItemKind::Submenu(i) => i.set_enabled(s[2] == true),
                MenuItemKind::Check(i) => i.set_enabled(s[2] == true),
                MenuItemKind::Icon(i) => i.set_enabled(s[2] == true),
                MenuItemKind::Predefined(_) => {}
            },
            "accelerator" => {
                out = result(match &self.items[name] {
                    MenuItemKind::MenuItem(i) if is_logical(&s[2]) => i.set_key_accelerator(Some(logical(&s[2]))),
                    MenuItemKind::MenuItem(i) => i.set_accelerator(physical(&s[2])),
                    MenuItemKind::Check(i) => i.set_accelerator(physical(&s[2])),
                    MenuItemKind::Icon(i) => i.set_accelerator(physical(&s[2])),
                    _ => Ok(()),
                });
            }
            "checked" => self.items[name].as_check_menuitem().unwrap().set_checked(s[2] == true),
            "set_icon" => match &self.items[name] {
                MenuItemKind::Icon(i) if s[2].is_string() => i.set_native_icon(Some(native_icon(&s[2]))),
                MenuItemKind::Icon(i) => i.set_icon(s[2].is_array().then(|| icon(&s[2]))),
                MenuItemKind::Submenu(i) if s[2].is_string() => i.set_native_icon(Some(native_icon(&s[2]))),
                MenuItemKind::Submenu(i) => i.set_icon(s[2].is_array().then(|| icon(&s[2]))),
                _ => {}
            },
            "click" => out = self.click(self.native(name, &s[2])),
            "hold" => {
                let item = unsafe { Retained::retain(self.native(text(2), &s[3])).unwrap() };
                self.held.insert(name.into(), item);
            }
            "click_held" => out = self.click(Retained::as_ptr(&self.held[name]) as Obj),
            "release" => drop(self.held.remove(name)),
            "close" => {
                drop(self.items.remove(name));
                drop(self.menus.remove(name));
            }
            "init_for_nsapp" => self.menus[name].init_for_nsapp(),
            "remove_for_nsapp" => self.menus[name].remove_for_nsapp(),
            "windows_menu" => self.submenu(name).set_as_windows_menu_for_nsapp(),
            "help_menu" => self.submenu(name).set_as_help_menu_for_nsapp(),
            "popup" => out = self.popup(name, &s[2]),
            "about_panel" => out = self.about_panel(),
            other => panic!("{other}"),
        }
        out
    }

    /// Shows a context menu, reads where it is, and cancels it.
    fn popup(&self, name: &str, position: &Value) -> Value {
        let mtm = MainThreadMarker::new().unwrap();
        let rect = NSRect::new(NSPoint::new(200., 200.), NSSize::new(400., 300.));
        let window = unsafe {
            let w = NSWindow::initWithContentRect_styleMask_backing_defer(
                NSWindow::alloc(mtm), rect, NSWindowStyleMask::Titled, NSBackingStoreType::Buffered, false);
            w.setReleasedWhenClosed(false);
            w
        };
        window.orderFrontRegardless();
        let view = window.contentView().unwrap();
        let position = position.as_array().map(|p| {
            let (x, y) = (p[1].as_f64().unwrap(), p[2].as_f64().unwrap());
            if p[0] == "physical" {
                Position::Physical(PhysicalPosition::new(x as i32, y as i32))
            } else {
                Position::Logical(LogicalPosition::new(x, y))
            }
        });
        let watch = Box::into_raw(Box::new(Watch { menu: self.ns_menu(name), shown: String::new(), asked: 0 }));
        Watch::look_later(watch);
        let view: *const _ = &*view;
        let selected = unsafe {
            match self.menus.get(name) {
                Some(m) => m.show_context_menu_for_nsview(view.cast(), position),
                None => self.submenu(name).show_context_menu_for_nsview(view.cast(), position),
            }
        };
        window.close();
        // Not freed, in case the menu closed by itself and the watch still looks.
        json!(format!("selected={selected} at{}", unsafe { &(*watch).shown }))
    }

    /// What the visible windows show, which it closes. The name of the process is left out.
    fn about_panel(&self) -> Value {
        fn walk(view: Obj, out: &mut Vec<String>) {
            unsafe {
                let is = |class: &AnyClass| -> bool { msg_send![view, isKindOfClass: class] };
                let text = |o: Obj| string(o).as_str().unwrap_or_default().to_string();
                if is(class!(NSTextField)) {
                    out.push(format!("field {}", text(msg_send![view, stringValue])));
                } else if is(class!(NSTextView)) {
                    out.push(format!("text {}", text(msg_send![view, string])));
                } else if is(class!(NSImageView)) {
                    let image: Obj = msg_send![view, image];
                    if !image.is_null() {
                        let size: NSSize = msg_send![image, size];
                        out.push(format!("image {} {}", size.width, size.height));
                    }
                }
                let views: Obj = msg_send![view, subviews];
                let count: usize = msg_send![views, count];
                for i in 0..count {
                    walk(msg_send![views, objectAtIndex: i], out);
                }
            }
        }
        let mtm = MainThreadMarker::new().unwrap();
        let mut out = Vec::new();
        for window in NSApplication::sharedApplication(mtm).windows() {
            if window.isVisible() {
                out.push(format!("window {}", class_name(Retained::as_ptr(&window) as Obj)));
                walk(Retained::as_ptr(&window.contentView().unwrap()) as Obj, &mut out);
                window.close();
            }
        }
        let process = objc2_foundation::NSProcessInfo::processInfo().processName().to_string();
        json!(out.iter().map(|s| s.replace(&process, "(process)")).collect::<Vec<_>>())
    }

    /// One line per NSMenuItem, indented. The objects are collected for the reference counts, which are
    /// read when the autorelease pool of the reading is gone.
    fn read(&self, root: &str, menu: Obj, depth: usize, lines: &mut Vec<(String, Obj)>, places: &mut Places) {
        unsafe {
            self.see(menu);
            places.entry(menu as usize).or_insert_with(|| format!("{root}:{}", lines.len()));
            let autoenables: bool = msg_send![menu, autoenablesItems];
            let title = string(msg_send![menu, title]);
            let delegate: Obj = msg_send![menu, delegate];
            let delegate = if delegate.is_null() { "-".into() } else { class_name(delegate) };
            lines.push((format!("{}menu {title} auto={autoenables} delegate={delegate}", " ".repeat(depth)), menu));
            let count: isize = msg_send![menu, numberOfItems];
            for i in 0..count {
                let item: Obj = msg_send![menu, itemAtIndex: i];
                self.see(item);
                let title = string(msg_send![item, title]);
                let key = string(msg_send![item, keyEquivalent]);
                let mask: usize = msg_send![item, keyEquivalentModifierMask];
                let action: Option<Sel> = msg_send![item, action];
                let target: Obj = msg_send![item, target];
                let target = if target.is_null() { "-" } else if target == item { "self" } else { "other" };
                let enabled: bool = msg_send![item, isEnabled];
                let state: isize = msg_send![item, state];
                let separator: bool = msg_send![item, isSeparatorItem];
                let image: Obj = msg_send![item, image];
                let image = if image.is_null() {
                    "-".to_string()
                } else {
                    let size: NSSize = msg_send![image, size];
                    let name = string(msg_send![image, name]);
                    format!("{}x{}:{name}", size.width, size.height)
                };
                lines.push((
                    brief(format!(
                        "{}{} {title} key={key} mask={mask} action={} target={target} enabled={enabled} state={state} separator={separator} image={image} styled={}",
                        " ".repeat(depth + 1), class_name(item), sel_name(action), styled(msg_send![item, attributedTitle]))),
                    item,
                ));
                let submenu: Obj = msg_send![item, submenu];
                if !submenu.is_null() {
                    self.read(root, submenu, depth + 2, lines, places);
                }
            }
        }
    }

    fn see(&self, o: Obj) {
        unsafe {
            let all: Obj = msg_send![&self.seen, allObjects];
            let known: bool = msg_send![all, containsObject: o];
            if !known {
                let _: () = msg_send![&self.seen, addPointer: o.cast::<std::ffi::c_void>()];
            }
        }
    }

    fn alive(&self) -> usize {
        autoreleasepool(|_| unsafe {
            let all: Obj = msg_send![&self.seen, allObjects];
            msg_send![all, count]
        })
    }

    fn slots(&self, places: &Places) -> Value {
        let Some(mtm) = MainThreadMarker::new() else { return Value::Null };
        let app = NSApplication::sharedApplication(mtm);
        let title = |m: Option<Retained<objc2_app_kit::NSMenu>>| m.map_or("-".into(), |m| {
            let place = places.get(&(Retained::as_ptr(&m) as usize)).map_or("nowhere", |p| p.as_str());
            format!("{:?} {} {place}", m.title().to_string(), m.numberOfItems())
        });
        json!([title(app.mainMenu()), title(app.windowsMenu()), title(app.helpMenu()), title(app.servicesMenu())])
    }

    fn state(&self, live: bool) -> Value {
        let mut out = Vec::new();
        let mut places = Places::new();
        let names = self.menus.keys().chain(self.items.iter().filter(|(_, i)| i.as_submenu().is_some()).map(|(n, _)| n));
        for name in names {
            let mut lines = Vec::new();
            autoreleasepool(|_| self.read(name, self.ns_menu(name), 0, &mut lines, &mut places));
            out.push(format!("[{name}]"));
            for (line, o) in lines {
                let count: usize = unsafe { msg_send![o, retainCount] };
                out.push(format!("{line} refs={count}"));
            }
        }
        for (name, item) in &self.items {
            let (text, enabled, checked) = match item {
                MenuItemKind::MenuItem(i) => (i.text(), i.is_enabled(), None),
                MenuItemKind::Submenu(i) => (i.text(), i.is_enabled(), None),
                MenuItemKind::Predefined(i) => (i.text(), true, None),
                MenuItemKind::Check(i) => (i.text(), i.is_enabled(), Some(i.is_checked())),
                MenuItemKind::Icon(i) => (i.text(), i.is_enabled(), None),
            };
            out.push(format!("{name}: {} {enabled} {}", json!(text), json!(checked)));
        }
        if live {
            out.push(format!("app: {}", self.slots(&places)));
        }
        json!(out)
    }
}

/// Leaves out what most items have.
fn brief(mut line: String) -> String {
    for usual in [" key=\"\"", " target=-", " state=0", " separator=false", " image=-", " styled=-"] {
        line = line.replace(usual, "");
    }
    line
}

fn class_name(o: Obj) -> String {
    let class: &AnyClass = unsafe { msg_send![o, class] };
    class.name().to_str().unwrap().to_string()
}

/// The text of an attributed title, and the ranges in the secondary colour.
fn styled(o: Obj) -> String {
    if o.is_null() {
        return "-".into();
    }
    unsafe {
        let text = string(msg_send![o, string]);
        let length: usize = msg_send![o, length];
        let mut out = format!("{text}");
        let mut i = 0;
        while i < length {
            let mut range = NSRange::new(0, 0);
            let color: Obj = msg_send![o, attribute: &*NSString::from_str("NSColor"), atIndex: i, effectiveRange: &mut range];
            let font: Obj = msg_send![o, attribute: &*NSString::from_str("NSFont"), atIndex: i, effectiveRange: std::ptr::null_mut::<NSRange>()];
            if !color.is_null() {
                let secondary: Obj = msg_send![class!(NSColor), secondaryLabelColor];
                let same: bool = msg_send![color, isEqual: secondary];
                out += &format!("/{}+{}:{same}", range.location, range.length);
            }
            if font.is_null() {
                out += "/no font";
            }
            i = range.location + range.length;
        }
        out
    }
}

fn events() -> Vec<String> {
    MenuEvent::receiver().try_iter().map(|e| e.id.0).collect()
}

fn scripts(input: Value, live: bool) -> Value {
    let mut out = Vec::new();
    for script in input.as_array().unwrap() {
        let mut world = World::new();
        let mut steps = Vec::new();
        let mut last = Value::Null;
        for s in script.as_array().unwrap() {
            let result = autoreleasepool(|_| world.step(s));
            let state = autoreleasepool(|_| world.state(live));
            let same = state == last;
            steps.push(json!({
                "result": result,
                "events": events(),
                "alive": world.alive(),
                "state": if same { json!("same") } else { state.clone() },
            }));
            last = state;
        }
        let items = std::mem::take(&mut world.items);
        let menus = std::mem::take(&mut world.menus);
        autoreleasepool(|_| {
            drop(items);
            drop(menus);
            world.held.clear();
        });
        steps.push(json!({ "left": world.alive() }));
        out.push(json!(steps));
    }
    json!(out)
}

fn main() {
    let mut input = String::new();
    std::io::stdin().read_to_string(&mut input).unwrap();
    let input: Value = serde_json::from_str(&input).unwrap();
    let out = match std::env::args().nth(1).as_deref() {
        Some("keys") => keys(input),
        Some("scripts") => scripts(input, false),
        Some("live") => scripts(input, true),
        _ => panic!("usage: keys|scripts|live < input"),
    };
    // One line per key or step.
    let list = |v: &Value| v.as_array().unwrap().iter().map(|v| v.to_string()).collect::<Vec<_>>().join(",\n");
    if std::env::args().nth(1).as_deref() == Some("keys") {
        println!("[{}]", list(&out));
    } else {
        let scripts: Vec<_> = out.as_array().unwrap().iter().map(|s| format!("[{}]", list(s))).collect();
        println!("[{}]", scripts.join(",\n"));
    }
}
