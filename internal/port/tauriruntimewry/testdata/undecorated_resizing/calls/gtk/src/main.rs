// Sends events through the unmodified src/undecorated_resizing.rs of tauri-runtime-wry and
// writes down what it does. See the README.

extern crate fake_gtk as gtk;
extern crate fake_gtk as webkit2gtk;
extern crate fake_gtk as wry;

use gtk::{BUTTON, LOG, MOTION, TOUCH, WORLD, WebView, World, gdk};

include!(concat!(env!("OUT_DIR"), "/mount.rs"));

fn main() {
    undecorated_resizing::attach_resize_handler(&WebView);
    println!("attach: {}", LOG.take().join("; "));
    let window = World { decorated: false, resizable: true, maximized: false, scale: 1, position: (100, 50), size: (300, 200) };
    let worlds = [
        window,
        World { scale: 2, ..window },
        World { scale: 3, position: (-400, -300), ..window },
        World { size: (8, 8), ..window },
        World { size: (0, 0), ..window },
        World { decorated: true, ..window },
        World { resizable: false, ..window },
        World { maximized: true, ..window },
    ];
    for w in worlds {
        WORLD.set(w);
        let border = 5.0 * w.scale as f64;
        let line = |start: i32, length: i32| {
            let (start, length) = (start as f64, length as f64);
            [-1.0, 0.0, border - 0.25, border, length / 2.0, length - border - 0.25, length - border, length - 1.0, length]
                .map(|v| start + v)
        };
        for x in line(w.position.0, w.size.0) {
            for y in line(w.position.1, w.size.1) {
                let mut results = vec![];
                let mut done = |what: &str, result: gtk::glib::Propagation| {
                    results.push(format!("{what}: {}{result:?}", LOG.take().iter().map(|l| format!("{l}; ")).collect::<String>()));
                };
                let at = (x, y);
                MOTION.with_borrow(|h| done("motion", h.as_ref().unwrap()(&WebView, &gdk::EventMotion(at))));
                for button in [1, 2, 3] {
                    BUTTON.with_borrow(|h| done(&format!("button {button}"), h.as_ref().unwrap()(&WebView, &gdk::EventButton(at, button))));
                }
                for kind in [gdk::EventType::TouchBegin, gdk::EventType::TouchUpdate] {
                    TOUCH.with_borrow(|h| done(&format!("{kind:?}"), h.as_ref().unwrap()(&WebView, &gdk::Event(at, kind))));
                }
                println!(
                    "{} {} {} {} {} {} {} {} {x} {y} | {}",
                    w.decorated as u8, w.resizable as u8, w.maximized as u8, w.scale, w.position.0, w.position.1, w.size.0, w.size.1,
                    results.join(" | ")
                );
            }
        }
    }
}
