// SPDX-License-Identifier: Apache-2.0 OR MIT
use gtk::glib::object::ObjectType;
use gtk::prelude::*;
use muda::{
    accelerator::{Accelerator, Code, Modifiers},
    CheckMenuItem, ContextMenu, IconMenuItem, Menu, MenuEvent, Submenu,
};

fn inspect(items: Vec<gtk::Widget>) -> String {
    fn label(w: &gtk::Widget) -> String {
        let child = w.downcast_ref::<gtk::MenuItem>().unwrap().child().unwrap();
        let labels = child.downcast_ref::<gtk::Box>().unwrap().children();
        labels
            .last()
            .unwrap()
            .downcast_ref::<gtk::Label>()
            .unwrap()
            .text()
            .to_string()
    }
    let sub = items[1]
        .downcast_ref::<gtk::MenuItem>()
        .unwrap()
        .submenu()
        .unwrap();
    let count = sub.downcast_ref::<gtk::Menu>().unwrap().children().len();
    let keys = unsafe {
        let list = gtk::ffi::gtk_widget_list_accel_closures(items[2].as_ptr());
        let n = gtk::glib::ffi::g_list_length(list);
        gtk::glib::ffi::g_list_free(list);
        n
    };
    format!(
        "{} {} {} {}\n",
        label(&items[1]),
        count,
        label(&items[2]),
        keys
    )
}

use tray_icon::{Icon, TrayIconBuilder};

fn main() {
    gtk::init().unwrap();
    let m = Menu::new();
    let c = CheckMenuItem::new("initial", true, false, None);
    m.append(&c).unwrap();
    let popup = m.gtk_context_menu();
    let w = gtk::Window::new(gtk::WindowType::Toplevel);
    m.init_for_gtk_window(&w, None::<&gtk::Box>).unwrap();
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
    let sub = Submenu::new("Sub", true);
    sub.append(&c).unwrap();
    let key = Accelerator::new(Modifiers::CONTROL, Code::KeyA);
    let image = muda::Icon::from_rgba(vec![10, 20, 30, 255], 1, 1).unwrap();
    let row = IconMenuItem::new("Image", true, Some(image), Some(key));
    m.append(&sub).unwrap();
    m.append(&row).unwrap();
    let other = gtk::Window::new(gtk::WindowType::Toplevel);
    m.init_for_gtk_window(&other, None::<&gtk::Box>).unwrap();
    sub.set_text("ChangedSub");
    row.set_text("ChangedImage");
    trace += &inspect(popup.children());
    for win in [&w, &other] {
        let bar = m.clone().gtk_menubar_for_gtk_window(win).unwrap();
        trace += &inspect(bar.children());
    }
    m.remove_for_gtk_window(&w).unwrap();
    trace += &inspect(
        m.clone()
            .gtk_menubar_for_gtk_window(&other)
            .unwrap()
            .children(),
    );
    m.remove_for_gtk_window(&other).unwrap();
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
