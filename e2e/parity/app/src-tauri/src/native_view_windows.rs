//! The child window. Everything here runs on the thread that owns the window.

use std::cell::RefCell;
use std::ffi::c_void;
use std::ptr::{null, null_mut};
use std::sync::OnceLock;

use super::{color, gone, pressed, View};

type Handle = *mut c_void;
type Proc = unsafe extern "system" fn(Handle, u32, usize, isize) -> isize;

#[repr(C)]
struct WindowClass {
    style: u32,
    proc: Option<Proc>,
    class_extra: i32,
    window_extra: i32,
    instance: Handle,
    icon: Handle,
    cursor: Handle,
    background: Handle,
    menu: *const u16,
    name: *const u16,
}

#[repr(C)]
#[derive(Clone, Copy, Default)]
struct Rect {
    left: i32,
    top: i32,
    right: i32,
    bottom: i32,
}

#[link(name = "user32")]
extern "system" {
    fn RegisterClassW(class: *const WindowClass) -> u16;
    fn CreateWindowExW(
        ex: u32,
        class: *const u16,
        name: *const u16,
        style: u32,
        x: i32,
        y: i32,
        w: i32,
        h: i32,
        parent: Handle,
        menu: Handle,
        instance: Handle,
        param: *const c_void,
    ) -> Handle;
    fn DefWindowProcW(hwnd: Handle, msg: u32, w: usize, l: isize) -> isize;
    fn DestroyWindow(hwnd: Handle) -> i32;
    fn FindWindowExW(parent: Handle, after: Handle, class: *const u16, name: *const u16) -> Handle;
    fn GetWindowLongPtrW(hwnd: Handle, index: i32) -> isize;
    fn SetWindowLongPtrW(hwnd: Handle, index: i32, value: isize) -> isize;
    fn SetWindowPos(hwnd: Handle, after: Handle, x: i32, y: i32, w: i32, h: i32, flags: u32)
        -> i32;
    fn GetWindowRect(hwnd: Handle, rect: *mut Rect) -> i32;
    fn GetClientRect(hwnd: Handle, rect: *mut Rect) -> i32;
    fn MapWindowPoints(from: Handle, to: Handle, points: *mut Rect, count: u32) -> i32;
    fn GetDpiForWindow(hwnd: Handle) -> u32;
    fn SetLayeredWindowAttributes(hwnd: Handle, key: u32, alpha: u8, flags: u32) -> i32;
    fn FillRect(dc: Handle, rect: *const Rect, brush: Handle) -> i32;
    fn LoadCursorW(instance: Handle, name: *const u16) -> Handle;
}
#[link(name = "gdi32")]
extern "system" {
    fn CreateSolidBrush(color: u32) -> Handle;
}
#[link(name = "kernel32")]
extern "system" {
    fn GetModuleHandleW(name: *const u16) -> Handle;
}

const WS_CHILD: u32 = 0x4000_0000;
const WS_VISIBLE: u32 = 0x1000_0000;
const WS_CLIPSIBLINGS: u32 = 0x0400_0000;
const WS_EX_LAYERED: u32 = 0x0008_0000;
const WS_EX_TRANSPARENT: u32 = 0x0000_0020;
const WS_EX_NOACTIVATE: u32 = 0x0800_0000;
const WS_EX_NOPARENTNOTIFY: u32 = 0x0000_0004;
const SWP_NOSIZE: u32 = 0x0001;
const SWP_NOMOVE: u32 = 0x0002;
const SWP_NOZORDER: u32 = 0x0004;
const SWP_NOACTIVATE: u32 = 0x0010;
const SWP_FRAMECHANGED: u32 = 0x0020;
const SWP_NOOWNERZORDER: u32 = 0x0200;
const GWL_STYLE: i32 = -16;
const WM_DESTROY: u32 = 0x0002;
const WM_ERASEBKGND: u32 = 0x0014;
const WM_NCHITTEST: u32 = 0x0084;
const WM_LBUTTONDOWN: u32 = 0x0201;
const HTTRANSPARENT: isize = -1;
const LWA_ALPHA: u32 = 2;
const IDC_ARROW: usize = 32512;

#[derive(Clone)]
struct Child {
    hwnd: Handle,
    label: String,
    name: String,
    brush: Handle,
    clicks: &'static str,
    through: bool,
}

thread_local! {
    static CHILDREN: RefCell<Vec<Child>> = const { RefCell::new(Vec::new()) };
}

fn wide(text: &str) -> Vec<u16> {
    text.encode_utf16().chain([0]).collect()
}

unsafe extern "system" fn view_proc(hwnd: Handle, msg: u32, w: usize, l: isize) -> isize {
    // A copy: a message may come while another one is handled.
    let child = CHILDREN.with_borrow(|all| all.iter().find(|c| c.hwnd == hwnd).cloned());
    if let Some(c) = child {
        match msg {
            // Only reached where the window could not be layered.
            WM_NCHITTEST if c.through => return HTTRANSPARENT,
            WM_ERASEBKGND => {
                let mut r = Rect::default();
                GetClientRect(hwnd, &mut r);
                FillRect(w as Handle, &r, c.brush);
                return 1;
            }
            WM_LBUTTONDOWN => pressed(&c.label, &c.name),
            WM_DESTROY => {
                gone(&c.label, &c.name);
                CHILDREN.with_borrow_mut(|all| all.retain(|c| c.hwnd != hwnd));
            }
            _ => {}
        }
    }
    DefWindowProcW(hwnd, msg, w, l)
}

unsafe fn register() -> Result<(), String> {
    static REGISTERED: OnceLock<Result<(), String>> = OnceLock::new();
    REGISTERED
        .get_or_init(|| {
            let name = wide("ParityNativeView");
            let class = WindowClass {
                style: 0,
                proc: Some(view_proc),
                class_extra: 0,
                window_extra: 0,
                instance: GetModuleHandleW(null()),
                icon: null_mut(),
                cursor: LoadCursorW(null_mut(), IDC_ARROW as *const u16),
                background: null_mut(),
                menu: null(),
                name: name.as_ptr(),
            };
            if RegisterClassW(&class) == 0 {
                return Err(format!(
                    "RegisterClassW: {}",
                    std::io::Error::last_os_error()
                ));
            }
            Ok(())
        })
        .clone()
}

/// Puts the view into the window `parent`, or moves it.
pub unsafe fn place(parent: Handle, v: &View) -> Result<&'static str, String> {
    if parent.is_null() {
        return Err("the window has no HWND".into());
    }
    let known = CHILDREN.with_borrow(|all| {
        let found = all.iter().find(|c| c.label == v.label && c.name == v.name);
        found.cloned()
    });
    let c = match known {
        Some(c) => c,
        None => {
            let c = create(parent, v)?;
            // What AttachNativeChildView of Gouri does: HWND_TOP or HWND_BOTTOM.
            let after = if v.mode == "below" { 1usize } else { 0 };
            if SetWindowPos(
                c.hwnd,
                after as Handle,
                0,
                0,
                0,
                0,
                SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE | SWP_FRAMECHANGED,
            ) == 0
            {
                return Err(format!("order: {}", std::io::Error::last_os_error()));
            }
            c
        }
    };
    let r = rect(parent, v);
    if SetWindowPos(
        c.hwnd,
        null_mut(),
        r.left,
        r.top,
        r.right - r.left,
        r.bottom - r.top,
        SWP_NOZORDER | SWP_NOACTIVATE | SWP_NOOWNERZORDER,
    ) == 0
    {
        return Err(format!("SetWindowPos: {}", std::io::Error::last_os_error()));
    }
    Ok(c.clicks)
}

unsafe fn create(parent: Handle, v: &View) -> Result<Child, String> {
    register()?;
    let webview = webview_window(parent);
    if !webview.is_null() {
        // wry creates its window without this style and would paint over the view.
        let style = GetWindowLongPtrW(webview, GWL_STYLE);
        SetWindowLongPtrW(webview, GWL_STYLE, style | WS_CLIPSIBLINGS as isize);
    }
    let (class, name) = (wide("ParityNativeView"), wide(&v.name));
    let window = |ex: u32| {
        let hwnd = CreateWindowExW(
            ex | WS_EX_NOACTIVATE | WS_EX_NOPARENTNOTIFY,
            class.as_ptr(),
            name.as_ptr(),
            WS_CHILD | WS_VISIBLE | WS_CLIPSIBLINGS,
            0,
            0,
            1,
            1,
            parent,
            null_mut(),
            GetModuleHandleW(null()),
            null(),
        );
        if hwnd.is_null() {
            return Err(format!(
                "CreateWindowExW: {}",
                std::io::Error::last_os_error()
            ));
        }
        Ok(hwnd)
    };
    let through = v.mode == "through";
    let mut clicks = "taken";
    let mut layered = None;
    if through {
        // The window that takes the mouse for the page belongs to another process,
        // and only a layered window lets a press through to that. It needs Windows 8
        // in the manifest of the app, see build.rs.
        clicks = "passed by the hit test only";
        if let Ok(hwnd) = window(WS_EX_LAYERED | WS_EX_TRANSPARENT) {
            if SetLayeredWindowAttributes(hwnd, 0, 255, LWA_ALPHA) != 0 {
                clicks = "passed by a layered window";
                layered = Some(hwnd);
            } else {
                DestroyWindow(hwnd);
            }
        }
    }
    let hwnd = match layered {
        Some(hwnd) => hwnd,
        None => window(0)?,
    };
    let [r, g, b] = color(&v.mode).map(u32::from);
    let child = Child {
        hwnd,
        label: v.label.clone(),
        name: v.name.clone(),
        brush: CreateSolidBrush(r | g << 8 | b << 16),
        clicks,
        through,
    };
    CHILDREN.with_borrow_mut(|all| all.push(child.clone()));
    Ok(child)
}

/// The window wry puts around WebView2, or null.
unsafe fn webview_window(parent: Handle) -> Handle {
    FindWindowExW(parent, null_mut(), wide("WRY_WEBVIEW").as_ptr(), null())
}

/// Where the view belongs in the client area, in physical pixels.
unsafe fn rect(parent: Handle, v: &View) -> Rect {
    let scale = f64::from(GetDpiForWindow(parent)) / 96.0;
    let px = |f: f64| (f * scale).round() as i32;
    if v.mode == "beside" {
        let mut client = Rect::default();
        GetClientRect(parent, &mut client);
        return Rect {
            left: client.right - px(v.leave),
            top: 0,
            ..client
        };
    }
    let mut origin = Rect::default();
    let webview = webview_window(parent);
    if !webview.is_null() {
        GetWindowRect(webview, &mut origin);
        MapWindowPoints(null_mut(), parent, &mut origin, 2);
    }
    Rect {
        left: origin.left + px(v.x),
        top: origin.top + px(v.y),
        right: origin.left + px(v.x + v.w),
        bottom: origin.top + px(v.y + v.h),
    }
}
