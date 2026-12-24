// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Takes the place of src/platform_impl/macos/mod.rs of muda 0.20.0. It has the functions of that file, makes
// nothing native and prints each call. What the shared code of muda does is that of the published crate.

use std::ffi::c_void;
use std::sync::atomic::{AtomicU32, Ordering};

use crate::{
    accelerator::MenuAccelerator,
    dpi::Position,
    icon::{BadIcon, RgbaIcon},
    items::*,
    platform_impl::PlatformAttachArgs,
    util::AddOp,
    MenuItemAction, MenuItemKind,
};

/// The number of a native object, in the order in which they are made.
fn next() -> u32 {
    static LAST: AtomicU32 = AtomicU32::new(0);
    LAST.fetch_add(1, Ordering::Relaxed) + 1
}

macro_rules! log {
    ($n:expr, $($arg:tt)*) => { println!("  #{} {}", $n, format!($($arg)*)) };
}

pub(crate) fn app_name() -> Option<String> {
    Some("recorder".into())
}

#[derive(Debug, Clone)]
pub struct PlatformIcon(RgbaIcon);

impl PlatformIcon {
    pub fn from_rgba(rgba: Vec<u8>, width: u32, height: u32) -> Result<Self, BadIcon> {
        Ok(PlatformIcon(RgbaIcon::from_rgba(rgba, width, height)?))
    }
}

fn icon_text(icon: Option<&IconType>) -> String {
    match icon {
        None => "none".into(),
        Some(IconType::Native(icon)) => format!("{icon:?}"),
        Some(IconType::Custom(icon)) => {
            let icon = &icon.inner.0;
            format!("{}x{}:{:?}", icon.width, icon.height, icon.rgba)
        }
    }
}

fn accelerator_text(accelerator: Option<&MenuAccelerator>) -> String {
    match accelerator {
        None => "none".into(),
        Some(MenuAccelerator::Physical(a)) => format!("{}+{}", a.mods.bits(), a.key),
        Some(MenuAccelerator::Logical(a)) => format!("{a:?}"),
    }
}

fn args_text(args: &PlatformAttachArgs) -> String {
    format!(
        "{:?} enabled={} checked={} accelerator={} icon={}",
        args.text,
        args.enabled,
        args.checked,
        accelerator_text(args.accelerator.as_ref()),
        icon_text(args.icon.as_ref())
    )
}

fn about_text(item: &MenuItemKind) -> String {
    let MenuItemKind::Predefined(item) = item else {
        return String::new();
    };
    match &item.state.borrow().predefined_item_type {
        PredefinedMenuItemType::About(None) => " About(None)".into(),
        PredefinedMenuItemType::About(Some(a)) => {
            let texts = [&a.name, &a.version, &a.short_version, &a.comments, &a.copyright, &a.license, &a.website, &a.website_label, &a.credits];
            let texts: Vec<_> = texts.into_iter().map(|t| t.as_deref().unwrap_or("-")).collect();
            let icon = a.icon.clone().map(IconType::Custom);
            format!(" About({} authors={} icon={})", texts.join("|"), a.authors.as_ref().map_or("-".into(), |a| a.join("|")), icon_text(icon.as_ref()))
        }
        kind => format!(" {kind:?}"),
    }
}

fn attach(n: u32, item: &MenuItemKind, op: AddOp) -> crate::Result<()> {
    let place = match op {
        AddOp::Append => "at the end".to_string(),
        AddOp::Insert(position) => format!("at {position}"),
    };
    log!(n, "attach #{} {place}: {}{}", item.platform().borrow().n, args_text(&item.platform_attach_args()), about_text(item));
    Ok(())
}

fn numbers(items: &[MenuItemKind]) -> String {
    items.iter().map(|i| format!(" #{}", i.platform().borrow().n)).collect()
}

fn show(n: u32, position: Option<Position>) -> bool {
    log!(n, "show {position:?}");
    true
}

pub struct PlatformMenu {
    n: u32,
}

impl PlatformMenu {
    pub fn new() -> Self {
        let n = next();
        log!(n, "menu");
        Self { n }
    }

    pub fn attach(&mut self, item: &MenuItemKind, op: AddOp) -> crate::Result<()> {
        attach(self.n, item, op)
    }

    pub fn remove_at(&mut self, position: usize, item: &MenuItemKind) {
        log!(self.n, "remove #{} at {position}", item.platform().borrow().n);
    }

    pub fn destroy(&mut self, children: &[MenuItemKind]) {
        log!(self.n, "destroy with{}", numbers(children));
    }

    pub fn init_for_nsapp(&self) {
        log!(self.n, "init for the application");
    }

    pub fn remove_for_nsapp(&self) {
        log!(self.n, "remove for the application");
    }

    pub unsafe fn show_context_menu_for_nsview(&self, _view: *const c_void, position: Option<Position>) -> bool {
        show(self.n, position)
    }

    /// The number, which the headless tray-icon prints.
    pub fn ns_menu(&self) -> *mut c_void {
        self.n as usize as _
    }
}

pub struct PlatformMenuItem {
    pub(crate) n: u32,
    submenu: bool,
}

impl PlatformMenuItem {
    fn make(what: &str, submenu: bool, click: MenuItemAction) -> Self {
        let n = next();
        let click = match click {
            MenuItemAction::Emit(id) => format!("emit {:?}", id.0),
            MenuItemAction::Toggle(id, _) => format!("toggle {:?}", id.0),
            MenuItemAction::Predefined(_) => "predefined".into(),
        };
        log!(n, "{what} {click}");
        Self { n, submenu }
    }

    pub fn new(click: MenuItemAction) -> Self {
        Self::make("item", false, click)
    }

    pub fn new_submenu(click: MenuItemAction) -> Self {
        Self::make("submenu", true, click)
    }

    pub fn destroy(&mut self, children: &[MenuItemKind]) {
        if self.submenu {
            log!(self.n, "destroy with{}", numbers(children));
        }
    }

    pub fn text(&self) -> Option<String> {
        None
    }

    pub fn set_text(&mut self, text: &str, accelerator: Option<&MenuAccelerator>) {
        log!(self.n, "set_text {text:?} {}", accelerator_text(accelerator));
    }

    pub fn set_styled_text(&mut self, text: &str, _: &[(String, TextStyle)], _: Option<&MenuAccelerator>) {
        log!(self.n, "set_styled_text {text:?}");
    }

    pub fn is_enabled(&self) -> Option<bool> {
        None
    }

    pub fn set_enabled(&mut self, enabled: bool) {
        log!(self.n, "set_enabled {enabled}");
    }

    pub fn set_accelerator(&mut self, text: &str, accelerator: Option<&MenuAccelerator>) -> crate::Result<()> {
        log!(self.n, "set_accelerator {text:?} {}", accelerator_text(accelerator));
        Ok(())
    }

    pub fn is_checked(&self) -> Option<bool> {
        None
    }

    pub fn set_checked(&mut self, checked: bool) {
        log!(self.n, "set_checked {checked}");
    }

    pub fn set_icon(&mut self, icon: Option<&IconType>) {
        log!(self.n, "set_icon {}", icon_text(icon));
    }

    pub fn attach(&mut self, item: &MenuItemKind, op: AddOp) -> crate::Result<()> {
        attach(self.n, item, op)
    }

    pub fn remove_at(&mut self, position: usize, item: &MenuItemKind) {
        log!(self.n, "remove #{} at {position}", item.platform().borrow().n);
    }

    pub unsafe fn show_context_menu_for_nsview(&self, _view: *const c_void, position: Option<Position>) -> bool {
        show(self.n, position)
    }

    pub fn set_as_windows_menu_for_nsapp(&self) {
        log!(self.n, "set as the windows menu");
    }

    pub fn set_as_help_menu_for_nsapp(&self) {
        log!(self.n, "set as the help menu");
    }

    pub fn ns_menu(&self) -> *mut c_void {
        self.n as usize as _
    }
}

impl Drop for PlatformMenuItem {
    fn drop(&mut self) {
        log!(self.n, "drop");
    }
}
