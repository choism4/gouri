// SPDX-License-Identifier: Apache-2.0 OR MIT
use gtk::prelude::*;
use muda::{CheckMenuItem, ContextMenu, Menu, MenuEvent};
use tray_icon::{Icon, TrayIconBuilder};

fn main() {
    gtk::init().unwrap();
    let m = Menu::new();
    let c = CheckMenuItem::new("initial", true, false, None);
    m.append(&c).unwrap();
    let w = gtk::Window::new(gtk::WindowType::Toplevel);
    m.init_for_gtk_window(&w, None::<&gtk::Box>).unwrap();
    let popup = m.gtk_context_menu();
    c.set_text("&Open_A");
    c.set_checked(true);
    c.set_enabled(false);
    let item = popup.children()[0]
        .clone()
        .downcast::<gtk::CheckMenuItem>()
        .unwrap();
    let mut trace = format!(
        "{} {} {} {} {}\n",
        c.text(),
        item.is_active(),
        c.is_enabled(),
        m.is_visible_on_gtk_window(&w),
        MenuEvent::receiver().try_recv().is_ok()
    );
    c.set_enabled(true);
    item.set_active(false);
    trace += &format!(
        "{} {}\n",
        c.is_checked(),
        MenuEvent::receiver().try_recv().is_ok()
    );
    m.remove_for_gtk_window(&w).unwrap();
    let icon = || Icon::from_rgba(vec![1, 2, 3, 255], 1, 1).unwrap();
    let dir = std::env::current_dir().unwrap().join("work/icons");
    let path = |n| dir.join(format!("tray-icon-record-{n}.png")).exists();
    let tray = TrayIconBuilder::new()
        .with_id("record")
        .with_menu(Box::new(m.clone()))
        .with_temp_dir_path(&dir)
        .with_icon(icon())
        .build()
        .unwrap();
    trace += &format!("{} {}\n", path(0), tray.rect().is_some());
    tray.set_icon(Some(icon())).unwrap();
    trace += &format!("{} {}\n", path(0), path(1));
    drop(tray);
    trace += &format!("{}\n", path(1));
    std::fs::write("work/gtk.txt", trace).unwrap();
}
