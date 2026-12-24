//! The NSView. Everything here runs on the main thread. The views are never
//! released: when one leaves its window is to be seen, and not to depend on a
//! last reference here.

use std::cell::RefCell;
use std::ffi::{c_void, CString};
use std::sync::OnceLock;

use objc2::encode::{Encode, Encoding, RefEncode};
use objc2::runtime::{AnyClass, AnyObject, ClassBuilder, Sel};
use objc2::{class, msg_send, sel};

use super::{color, gone, pressed, View};

#[repr(C)]
#[derive(Clone, Copy)]
struct Pair(f64, f64);

#[repr(C)]
#[derive(Clone, Copy)]
struct Rect {
    x: f64,
    y: f64,
    w: f64,
    h: f64,
}

// SAFETY: four doubles in the order of CGRect, two pairs of two.
unsafe impl Encode for Rect {
    const ENCODING: Encoding = Encoding::Struct(
        "CGRect",
        &[
            Encoding::Struct("CGPoint", &[f64::ENCODING, f64::ENCODING]),
            Encoding::Struct("CGSize", &[f64::ENCODING, f64::ENCODING]),
        ],
    );
}

// SAFETY: two doubles, as CGPoint.
unsafe impl Encode for Pair {
    const ENCODING: Encoding = Encoding::Struct("CGPoint", &[f64::ENCODING, f64::ENCODING]);
}

#[repr(C)]
struct CgColor([u8; 0]);

// SAFETY: an opaque struct behind a pointer.
unsafe impl RefEncode for CgColor {
    const ENCODING_REF: Encoding = Encoding::Pointer(&Encoding::Struct("CGColor", &[]));
}

#[link(name = "QuartzCore", kind = "framework")]
extern "C" {}

thread_local! {
    static VIEWS: RefCell<Vec<(*mut AnyObject, String, String)>> = const { RefCell::new(Vec::new()) };
}

fn named(view: *mut AnyObject, tell: fn(&str, &str)) {
    let found = VIEWS.with_borrow(|views| {
        let v = views.iter().find(|v| v.0 == view)?;
        Some((v.1.clone(), v.2.clone()))
    });
    if let Some((label, name)) = found {
        tell(&label, &name);
    }
}

unsafe extern "C" fn will_move(this: *mut AnyObject, _: Sel, window: *mut AnyObject) {
    if window.is_null() {
        named(this, gone);
    }
}

unsafe extern "C" fn mouse_down(this: *mut AnyObject, _: Sel, _: *mut AnyObject) {
    named(this, pressed);
}

unsafe extern "C" fn hit_test(_: *mut AnyObject, _: Sel, _: Pair) -> *mut AnyObject {
    std::ptr::null_mut()
}

/// The two NSView subclasses. One takes a press, the other is no target for the
/// mouse at all. The probe finds them by the start of the name.
fn classes() -> [&'static AnyClass; 2] {
    static CLASSES: OnceLock<[&'static AnyClass; 2]> = OnceLock::new();
    *CLASSES.get_or_init(|| {
        [c"ParityNativeView", c"ParityNativeViewThrough"].map(|name| {
            let mut b = ClassBuilder::new(name, class!(NSView)).expect("the class name is taken");
            // SAFETY: the functions have the signatures of the methods.
            unsafe {
                b.add_method(
                    sel!(viewWillMoveToWindow:),
                    will_move as unsafe extern "C" fn(*mut AnyObject, Sel, *mut AnyObject),
                );
                if name == c"ParityNativeView" {
                    b.add_method(
                        sel!(mouseDown:),
                        mouse_down as unsafe extern "C" fn(*mut AnyObject, Sel, *mut AnyObject),
                    );
                } else {
                    b.add_method(
                        sel!(hitTest:),
                        hit_test
                            as unsafe extern "C" fn(*mut AnyObject, Sel, Pair) -> *mut AnyObject,
                    );
                }
            }
            b.register()
        })
    })
}

/// Puts the view into `content`, the superview of `webview`, or moves it.
pub unsafe fn place(
    content: *mut c_void,
    webview: *mut c_void,
    v: &View,
) -> Result<&'static str, String> {
    let (content, webview) = (content.cast::<AnyObject>(), webview.cast::<AnyObject>());
    if content.is_null() || webview.is_null() {
        return Err("the window has no content view or no webview".into());
    }
    let frame = frame(content, webview, v);
    let through = v.mode == "through";
    let clicks = if through {
        "passed by hitTest"
    } else {
        "taken"
    };
    let known = VIEWS.with_borrow(|views| {
        let found = views.iter().find(|k| k.1 == v.label && k.2 == v.name);
        found.map(|k| k.0)
    });
    if let Some(view) = known {
        let _: () = msg_send![view, setFrame: frame];
        return Ok(clicks);
    }
    let view: *mut AnyObject = msg_send![classes()[usize::from(through)], alloc];
    let view: *mut AnyObject = msg_send![view, initWithFrame: frame];
    if view.is_null() {
        return Err("the view was not created".into());
    }
    VIEWS.with_borrow_mut(|views| views.push((view, v.label.clone(), v.name.clone())));
    let name = CString::new(v.name.as_str()).map_err(|e| e.to_string())?;
    let name: *mut AnyObject = msg_send![class!(NSString), stringWithUTF8String: name.as_ptr()];
    let _: () = msg_send![view, setIdentifier: name];
    // NSViewMinYMargin: stays at the top until the page says more.
    let _: () = msg_send![view, setAutoresizingMask: 8usize];
    // A Metal layer, as the picture of a player has. It shows its background as
    // long as nobody presents a frame.
    let layer: *mut AnyObject = msg_send![class!(CAMetalLayer), layer];
    let [r, g, b] = color(&v.mode).map(|c| f64::from(c) / 255.0);
    let color: *mut AnyObject =
        msg_send![class!(NSColor), colorWithSRGBRed: r, green: g, blue: b, alpha: 1.0f64];
    let color: *mut CgColor = msg_send![color, CGColor];
    let _: () = msg_send![layer, setOpaque: true];
    let _: () = msg_send![layer, setBackgroundColor: color];
    let _: () = msg_send![view, setWantsLayer: true];
    let _: () = msg_send![view, setLayer: layer];
    // What AttachNativeChildView of Gouri does.
    let _: () = msg_send![content, setWantsLayer: true];
    let position: isize = if v.mode == "below" { -1 } else { 1 };
    let _: () = msg_send![content, addSubview: view, positioned: position, relativeTo: webview];
    Ok(clicks)
}

/// Where the view belongs in `content`, whose origin is at the bottom.
unsafe fn frame(content: *mut AnyObject, webview: *mut AnyObject, v: &View) -> Rect {
    if v.mode == "beside" {
        // wry has no way to make the only webview of a window smaller on macOS.
        let all: Rect = msg_send![content, bounds];
        let web = Rect {
            x: 0.0,
            y: 0.0,
            w: all.w - v.leave,
            h: all.h,
        };
        let _: () = msg_send![webview, setFrame: web];
        return Rect {
            x: all.w - v.leave,
            y: 0.0,
            w: v.leave,
            h: all.h,
        };
    }
    let web: Rect = msg_send![webview, frame];
    // The webview may reach under the title bar; its viewport begins below it.
    let inset = (web.h - v.inner).max(0.0);
    Rect {
        x: web.x + v.x,
        y: web.y + web.h - inset - v.y - v.h,
        w: v.w,
        h: v.h,
    }
}
