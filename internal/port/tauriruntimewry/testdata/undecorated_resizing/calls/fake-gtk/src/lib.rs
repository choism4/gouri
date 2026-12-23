// A stand-in for the crates gtk, webkit2gtk and wry: what src/undecorated_resizing.rs uses of
// them, for one web view in one window. It writes down what upstream does with an event. The
// signatures are those of gtk 0.18, webkit2gtk 2.0 and wry 0.57.

use std::cell::RefCell;

/// What the script says about the window.
#[derive(Clone, Copy, Default)]
pub struct World {
    pub decorated: bool,
    pub resizable: bool,
    pub maximized: bool,
    pub scale: i32,
    pub position: (i32, i32),
    pub size: (i32, i32),
}

type Handler<E> = RefCell<Option<Box<dyn Fn(&WebView, &E) -> glib::Propagation>>>;

thread_local! {
    pub static WORLD: RefCell<World> = RefCell::default();
    pub static LOG: RefCell<Vec<String>> = RefCell::default();
    pub static MOTION: Handler<gdk::EventMotion> = RefCell::default();
    pub static BUTTON: Handler<gdk::EventButton> = RefCell::default();
    pub static TOUCH: Handler<gdk::Event> = RefCell::default();
}

fn world() -> World {
    WORLD.with(|w| *w.borrow())
}

fn log(line: String) {
    LOG.with(|l| l.borrow_mut().push(line));
}

pub mod prelude {}

pub mod glib {
    #[derive(Debug)]
    pub enum Propagation {
        Stop,
        Proceed,
    }
}

pub trait WebViewExtUnix {
    fn webview(&self) -> WebView;
}

pub struct WebView;

impl WebViewExtUnix for WebView {
    fn webview(&self) -> WebView {
        WebView
    }
}

impl WebView {
    pub fn toplevel(&self) -> Option<Widget> {
        Some(Widget)
    }
    pub fn window(&self) -> Option<gdk::Window> {
        Some(gdk::Window("the web view"))
    }
    pub fn add_events(&self, mask: gdk::EventMask) {
        log(format!("events {:#x}", mask.0));
    }
    pub fn connect_motion_notify_event<F: Fn(&WebView, &gdk::EventMotion) -> glib::Propagation + 'static>(&self, f: F) {
        MOTION.with(|h| *h.borrow_mut() = Some(Box::new(f)));
    }
    pub fn connect_button_press_event<F: Fn(&WebView, &gdk::EventButton) -> glib::Propagation + 'static>(&self, f: F) {
        BUTTON.with(|h| *h.borrow_mut() = Some(Box::new(f)));
    }
    pub fn connect_touch_event<F: Fn(&WebView, &gdk::Event) -> glib::Propagation + 'static>(&self, f: F) {
        TOUCH.with(|h| *h.borrow_mut() = Some(Box::new(f)));
    }
}

pub struct Widget;
impl Widget {
    pub fn downcast<T: From<Widget>>(self) -> Result<T, Widget> {
        Ok(self.into())
    }
}

pub struct Window;
impl From<Widget> for Window {
    fn from(_: Widget) -> Self {
        Window
    }
}
impl Window {
    pub fn is_decorated(&self) -> bool {
        world().decorated
    }
    pub fn is_resizable(&self) -> bool {
        world().resizable
    }
    pub fn is_maximized(&self) -> bool {
        world().maximized
    }
    pub fn window(&self) -> Option<gdk::Window> {
        Some(gdk::Window("the window"))
    }
}

pub mod gdk {
    use super::{log, world};

    #[derive(Clone, Copy)]
    pub struct EventMask(pub u32);
    impl EventMask {
        pub const POINTER_MOTION_MASK: Self = Self(1 << 2);
        pub const BUTTON1_MOTION_MASK: Self = Self(1 << 5);
        pub const BUTTON_PRESS_MASK: Self = Self(1 << 8);
        pub const TOUCH_MASK: Self = Self(1 << 22);
    }
    impl std::ops::BitOr for EventMask {
        type Output = Self;
        fn bitor(self, o: Self) -> Self {
            Self(self.0 | o.0)
        }
    }

    #[derive(Debug)]
    pub enum WindowEdge {
        NorthWest,
        North,
        NorthEast,
        West,
        East,
        SouthWest,
        South,
        SouthEast,
        __Unknown(i32),
    }

    #[derive(Debug, Clone, Copy)]
    pub enum CursorType {
        LeftSide,
        RightSide,
        TopSide,
        BottomSide,
        TopLeftCorner,
        TopRightCorner,
        BottomLeftCorner,
        BottomRightCorner,
    }

    pub struct Display;
    pub struct Cursor(CursorType);
    impl Cursor {
        pub fn for_display(_: &Display, t: CursorType) -> Option<Cursor> {
            Some(Cursor(t))
        }
    }

    #[derive(Debug)]
    pub struct Device;

    pub struct Window(pub &'static str);
    impl Window {
        pub fn scale_factor(&self) -> i32 {
            world().scale
        }
        pub fn width(&self) -> i32 {
            world().size.0
        }
        pub fn height(&self) -> i32 {
            world().size.1
        }
        pub fn position(&self) -> (i32, i32) {
            world().position
        }
        pub fn display(&self) -> Display {
            Display
        }
        pub fn set_cursor(&self, c: Option<&Cursor>) {
            log(format!("cursor of {} {:?}", self.0, c.map(|c| c.0)));
        }
        pub fn begin_resize_drag(&self, edge: WindowEdge, button: i32, x: i32, y: i32, time: u32) {
            log(format!("drag {} {edge:?} {button} {x} {y} {time}", self.0));
        }
        pub fn begin_resize_drag_for_device(&self, edge: WindowEdge, _: &Device, button: i32, x: i32, y: i32, time: u32) {
            log(format!("drag of the device {} {edge:?} {button} {x} {y} {time}", self.0));
        }
    }

    pub struct EventMotion(pub (f64, f64));
    impl EventMotion {
        pub fn root(&self) -> (f64, f64) {
            self.0
        }
    }

    pub struct EventButton(pub (f64, f64), pub u32);
    impl EventButton {
        pub fn root(&self) -> (f64, f64) {
            self.0
        }
        pub fn button(&self) -> u32 {
            self.1
        }
        pub fn time(&self) -> u32 {
            77
        }
    }

    #[derive(Debug, PartialEq, Clone, Copy)]
    pub enum EventType {
        TouchBegin,
        TouchUpdate,
    }

    pub struct Event(pub (f64, f64), pub EventType);
    impl Event {
        pub fn event_type(&self) -> EventType {
            self.1
        }
        pub fn root_coords(&self) -> Option<(f64, f64)> {
            Some(self.0)
        }
        pub fn device(&self) -> Option<Device> {
            Some(Device)
        }
        pub fn time(&self) -> u32 {
            77
        }
    }
}
