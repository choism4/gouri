// The original tray-icon crate, for the same clicks: prints where the icon is and every event of it.
use std::time::{Duration, Instant};
use tao::event::{Event, StartCause};
use tao::event_loop::{ControlFlow, EventLoopBuilder};
use tray_icon::menu::{Menu, MenuItem};
use tray_icon::{TrayIconBuilder, TrayIconEvent};

fn main() {
    let event_loop = EventLoopBuilder::<()>::new().build();
    let window = tao::window::WindowBuilder::new()
        .with_inner_size(tao::dpi::LogicalSize::new(900.0, 640.0))
        .build(&event_loop)
        .unwrap();
    let _web = std::env::var("WEB").is_ok().then(|| {
        wry::WebViewBuilder::new().with_html("<input autofocus>").build(&window).unwrap()
    });
    TrayIconEvent::set_event_handler(Some(|e: TrayIconEvent| println!("{:?}", e)));
    let mut tray = None;
    let mut last = String::new();
    event_loop.run(move |event, _, flow| {
        let _ = &window;
        *flow = ControlFlow::WaitUntil(Instant::now() + Duration::from_millis(100));
        if let Event::NewEvents(StartCause::Init) = event {
            let menu = Menu::new();
            for t in ["Open", "Check", "Quit"] {
                menu.append(&MenuItem::new(t, true, None)).unwrap();
            }
            let mut builder = TrayIconBuilder::new();
            if std::env::var("TOOLTIP").is_ok() {
                builder = builder.with_tooltip("Gate 4");
            }
            tray = Some(
                builder
                    .with_menu(Box::new(menu))
                    .with_menu_on_left_click(true)
                    .with_title("G4")
                    .build()
                    .unwrap(),
            );
        }
        if let Some(r) = tray.as_ref().and_then(|t| t.rect()) {
            let s = window.scale_factor();
            let line = format!(
                "RECT {} {} {} {}",
                r.position.x / s,
                r.position.y / s,
                r.size.width as f64 / s,
                r.size.height as f64 / s
            );
            if line != last {
                println!("{line}");
                last = line;
            }
        }
    });
}
