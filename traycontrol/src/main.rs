// The original tray-icon crate, for the same clicks. As in an application of Tauri whose command makes the icon:
// another thread asks for it, the event loop makes it as a user event, and then sleeps.
use std::time::Duration;
use tao::event::Event;
use tao::event_loop::{ControlFlow, EventLoopBuilder};
use tray_icon::menu::{Menu, MenuItem};
use tray_icon::{TrayIconBuilder, TrayIconEvent};

#[derive(Debug)]
enum Ask { Focus, Make, Rect }

fn main() {
    let event_loop = EventLoopBuilder::<Ask>::with_user_event().build();
    // An application of Tauri has a menu bar.
    let bar = Menu::new();
    let file = tray_icon::menu::Submenu::new("File", true);
    file.append(&MenuItem::new("Something", true, None)).unwrap();
    bar.append(&file).unwrap();
    bar.init_for_nsapp();
    let window = tao::window::WindowBuilder::new()
        .with_inner_size(tao::dpi::LogicalSize::new(900.0, 640.0))
        .build(&event_loop)
        .unwrap();
    let _web = wry::WebViewBuilder::new().with_html(std::env::var("PAGE").map(|p| std::fs::read_to_string(p).unwrap()).unwrap_or("<input autofocus>".into())).build(&window).unwrap();
    TrayIconEvent::set_event_handler(Some(|e: TrayIconEvent| println!("{:?}", e)));
    let proxy = event_loop.create_proxy();
    std::thread::spawn(move || {
        let ms = std::env::var("AFTER").ok().and_then(|v| v.parse().ok()).unwrap_or(1500);
        std::thread::sleep(Duration::from_millis(ms));
        // As the harness does: the window comes to the front, and then at once the icon.
        let _ = proxy.send_event(Ask::Focus);
        std::thread::sleep(Duration::from_millis(200));
        let _ = proxy.send_event(Ask::Make);
        for _ in 0..(if std::env::var("NORECT").is_ok() { 0 } else { 6 }) {
            std::thread::sleep(Duration::from_millis(100));
            let _ = proxy.send_event(Ask::Rect);
        }
    });
    let mut tray: Option<tray_icon::TrayIcon> = None;
    event_loop.run(move |event, _, flow| {
        *flow = ControlFlow::Wait;
        match event {
            Event::UserEvent(Ask::Focus) => window.set_focus(),
            Event::UserEvent(Ask::Make) => {
                let menu = Menu::new();
                for t in ["Open", "Check", "Quit"] {
                    menu.append(&MenuItem::new(t, true, None)).unwrap();
                }
                tray = Some(
                    TrayIconBuilder::new()
                        .with_tooltip("Gate 4")
                        .with_menu(Box::new(menu))
                        .with_menu_on_left_click(true)
                        .with_title("G4")
                        .build()
                        .unwrap(),
                );
            }
            Event::UserEvent(Ask::Rect) => {
                if let Some(r) = tray.as_ref().and_then(|t| t.rect()) {
                    let s = window.scale_factor();
                    println!(
                        "RECT {} {} {} {}",
                        r.position.x / s, r.position.y / s, r.size.width as f64 / s, r.size.height as f64 / s
                    );
                }
            }
            _ => {}
        }
    });
}
