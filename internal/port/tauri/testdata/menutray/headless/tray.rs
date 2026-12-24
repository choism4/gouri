// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Takes the place of src/platform_impl/macos/mod.rs of tray-icon 0.25.1. It has the functions of that file,
// makes nothing native and prints each call.

use objc2::rc::Retained;
use objc2_app_kit::NSStatusItem;

use crate::icon::{BadIcon, Icon, RgbaIcon};
use crate::menu::dpi::{PhysicalPosition, PhysicalSize};
use crate::{menu, Rect, TrayIconAttributes, TrayIconId};

#[derive(Debug, Clone)]
pub struct PlatformIcon(RgbaIcon);

impl PlatformIcon {
    pub fn from_rgba(rgba: Vec<u8>, width: u32, height: u32) -> Result<Self, BadIcon> {
        Ok(PlatformIcon(RgbaIcon::from_rgba(rgba, width, height)?))
    }
}

fn icon_text(icon: Option<&Icon>) -> String {
    icon.map_or("none".into(), |icon| {
        let icon = &icon.inner.0;
        format!("{}x{}:{:?}", icon.width, icon.height, icon.rgba)
    })
}

fn menu_text(menu: Option<&Box<dyn menu::ContextMenu>>) -> String {
    menu.map_or("none".into(), |menu| format!("#{}", menu.ns_menu() as usize))
}

pub struct TrayIcon {
    id: TrayIconId,
    /// Owned as in the native file.
    menu: Option<Box<dyn menu::ContextMenu>>,
}

impl TrayIcon {
    fn log(&self, text: String) {
        println!("  tray {:?} {text}", self.id.0);
    }

    pub fn new(id: TrayIconId, attrs: TrayIconAttributes) -> crate::Result<Self> {
        let a = attrs;
        let tray = Self { id, menu: a.menu };
        tray.log(format!(
            "new menu={} icon={} tooltip={:?} title={:?} template={} left={} right={}",
            menu_text(tray.menu.as_ref()),
            icon_text(a.icon.as_ref()),
            a.tooltip,
            a.title,
            a.icon_is_template,
            a.menu_on_left_click,
            a.menu_on_right_click
        ));
        Ok(tray)
    }

    pub fn set_icon(&mut self, icon: Option<Icon>) -> crate::Result<()> {
        self.log(format!("set_icon {}", icon_text(icon.as_ref())));
        Ok(())
    }

    pub fn set_menu(&mut self, menu: Option<Box<dyn menu::ContextMenu>>) {
        self.log(format!("set_menu {}", menu_text(menu.as_ref())));
        self.menu = menu;
    }

    pub fn set_tooltip<S: AsRef<str>>(&mut self, tooltip: Option<S>) -> crate::Result<()> {
        self.log(format!("set_tooltip {:?}", tooltip.as_ref().map(AsRef::as_ref)));
        Ok(())
    }

    pub fn set_title<S: AsRef<str>>(&mut self, title: Option<S>) {
        self.log(format!("set_title {:?}", title.as_ref().map(AsRef::as_ref)));
    }

    pub fn set_visible(&mut self, visible: bool) -> crate::Result<()> {
        self.log(format!("set_visible {visible}"));
        Ok(())
    }

    pub fn set_icon_as_template(&mut self, is_template: bool) {
        self.log(format!("set_icon_as_template {is_template}"));
    }

    pub fn set_icon_with_as_template(&mut self, icon: Option<Icon>, is_template: bool) -> crate::Result<()> {
        self.log(format!("set_icon_with_as_template {} {is_template}", icon_text(icon.as_ref())));
        Ok(())
    }

    pub fn set_show_menu_on_left_click(&mut self, enable: bool) {
        self.log(format!("set_show_menu_on_left_click {enable}"));
    }

    pub fn set_show_menu_on_right_click(&mut self, enable: bool) {
        self.log(format!("set_show_menu_on_right_click {enable}"));
    }

    pub fn show_menu(&self) {
        self.log("show_menu".into());
    }

    pub fn rect(&self) -> Option<Rect> {
        Some(Rect { position: PhysicalPosition::new(1.5, -2.5), size: PhysicalSize::new(3, 4) })
    }

    pub fn ns_status_item(&self) -> Option<&Retained<NSStatusItem>> {
        None
    }
}

impl Drop for TrayIcon {
    fn drop(&mut self) {
        self.log("drop".into());
    }
}
