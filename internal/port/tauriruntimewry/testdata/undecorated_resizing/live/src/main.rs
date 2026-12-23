// Drags the edges of a real window without a frame, whose resizing is the unmodified
// src/undecorated_resizing.rs of tauri-runtime-wry, with real input. One line of JSON for each case. The
// test TestResizingLive does the same with the Go code. It takes the mouse: for CI runners only.

#![allow(dead_code, unused_imports)]

use std::sync::atomic::{AtomicIsize, AtomicU32, Ordering::SeqCst};
use std::time::Duration;
use windows::Win32::Foundation::*;
use windows::Win32::System::LibraryLoader::GetModuleHandleW;
use windows::Win32::UI::Controls::POINTER_FEEDBACK_MODE;
use windows::Win32::UI::HiDpi::*;
use windows::Win32::UI::Input::KeyboardAndMouse::*;
use windows::Win32::UI::Input::Pointer::*;
use windows::Win32::UI::WindowsAndMessaging::*;
use windows::core::*;

include!(concat!(env!("OUT_DIR"), "/mount.rs"));

const AT: (i32, i32, i32, i32) = (200, 150, 320, 240);
const WM_CALL: u32 = WM_APP + 1; // wparam: what to do, lparam: with what

static CONTENT: AtomicIsize = AtomicIsize::new(0);
static LOOPS: AtomicU32 = AtomicU32::new(0);

fn content() -> HWND {
    HWND(CONTENT.load(SeqCst) as _)
}

unsafe extern "system" fn window_proc(hwnd: HWND, msg: u32, w: WPARAM, l: LPARAM) -> LRESULT {
    unsafe {
        match msg {
            // The client area is the whole window, as in tao without decorations.
            WM_NCCALCSIZE if w.0 != 0 => return LRESULT(0),
            WM_SIZE => {
                let (width, height) = (l.0 as u16 as i32, (l.0 >> 16) as u16 as i32);
                let _ = SetWindowPos(content(), None, 0, 0, width, height, SWP_NOZORDER | SWP_NOACTIVATE);
            }
            WM_ENTERSIZEMOVE => {
                LOOPS.fetch_add(1, SeqCst);
            }
            WM_CALL => {
                let id = hwnd.0 as isize;
                match w.0 {
                    0 => undecorated_resizing::attach_resize_handler(id, l.0 != 0),
                    1 => undecorated_resizing::detach_resize_handler(id),
                    2 => undecorated_resizing::update_drag_hwnd_rgn_for_undecorated(id, l.0 != 0),
                    3 => {
                        SetWindowLongPtrW(hwnd, GWL_STYLE, l.0);
                        let _ = SetWindowPos(hwnd, None, 0, 0, 0, 0, SWP_FRAMECHANGED | SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER);
                    }
                    4 => {
                        let _ = ShowWindow(hwnd, SHOW_WINDOW_CMD(l.0 as i32));
                    }
                    5 => {
                        let _ = SetWindowPos(hwnd, Some(HWND_TOPMOST), AT.0, AT.1, AT.2, AT.3, SWP_SHOWWINDOW);
                    }
                    _ => {
                        let _ = DestroyWindow(hwnd);
                    }
                }
                return LRESULT(0);
            }
            WM_DESTROY => PostQuitMessage(0),
            _ => {}
        }
        DefWindowProcW(hwnd, msg, w, l)
    }
}

unsafe extern "system" fn content_proc(hwnd: HWND, msg: u32, w: WPARAM, l: LPARAM) -> LRESULT {
    unsafe { DefWindowProcW(hwnd, msg, w, l) }
}

fn sleep(ms: u64) {
    std::thread::sleep(Duration::from_millis(ms));
}

fn mouse(x: i32, y: i32, flags: MOUSE_EVENT_FLAGS) {
    let (cx, cy) = unsafe { (GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN)) };
    let input = INPUT {
        r#type: INPUT_MOUSE,
        Anonymous: INPUT_0 {
            mi: MOUSEINPUT {
                dx: (x * 65536 + cx - 1) / cx,
                dy: (y * 65536 + cy - 1) / cy,
                dwFlags: MOUSEEVENTF_MOVE | MOUSEEVENTF_ABSOLUTE | flags,
                ..Default::default()
            },
        },
    };
    assert_eq!(unsafe { SendInput(&[input], size_of::<INPUT>() as i32) }, 1, "SendInput");
}

fn touch(x: i32, y: i32, flags: POINTER_FLAGS) -> bool {
    let mut info = POINTER_TOUCH_INFO::default();
    info.pointerInfo.pointerType = PT_TOUCH;
    info.pointerInfo.pointerFlags = flags;
    info.pointerInfo.ptPixelLocation = POINT { x, y };
    unsafe { InjectTouchInput(&[info]) }.is_ok()
}

fn rect(hwnd: HWND) -> [i32; 4] {
    let mut r = RECT::default();
    unsafe { GetWindowRect(hwnd, &mut r).unwrap() };
    [r.left, r.top, r.right, r.bottom]
}

fn class_at(x: i32, y: i32) -> String {
    let mut name = [0; 64];
    let n = unsafe { GetClassNameW(WindowFromPoint(POINT { x, y }), &mut name) };
    String::from_utf16_lossy(&name[..n as usize])
}

struct Driver(isize);

impl Driver {
    fn hwnd(&self) -> HWND {
        HWND(self.0 as _)
    }
    fn call(&self, what: usize, with: isize) {
        unsafe { SendMessageW(self.hwnd(), WM_CALL, Some(WPARAM(what)), Some(LPARAM(with))) };
        sleep(60); // the drag window follows with SWP_ASYNCWINDOWPOS
    }
    /// Drags from a place of the window, and says what was there and what became of the window.
    fn drag(&self, name: &str, at: (i32, i32), by: (i32, i32), finger: bool) {
        LOOPS.store(0, SeqCst);
        let before = rect(self.hwnd());
        let (x, y) = (before[0] + at.0, before[1] + at.1);
        let class = class_at(x, y);
        let mut injected = true;
        if finger {
            let contact = POINTER_FLAG_INRANGE | POINTER_FLAG_INCONTACT;
            injected &= touch(x, y, POINTER_FLAG_DOWN | contact);
            sleep(120);
            for i in 1..=5 {
                injected &= touch(x + by.0 * i / 5, y + by.1 * i / 5, POINTER_FLAG_UPDATE | contact);
                sleep(40);
            }
            injected &= touch(x + by.0, y + by.1, POINTER_FLAG_UP);
        } else {
            mouse(x, y, MOUSE_EVENT_FLAGS(0));
            sleep(50);
            mouse(x, y, MOUSEEVENTF_LEFTDOWN);
            sleep(120);
            for i in 1..=5 {
                mouse(x + by.0 * i / 5, y + by.1 * i / 5, MOUSE_EVENT_FLAGS(0));
                sleep(40);
            }
            mouse(x + by.0, y + by.1, MOUSEEVENTF_LEFTUP);
        }
        sleep(150);
        let after = rect(self.hwnd());
        println!(
            r#"{{"case":"{name}","at":{:?},"by":{:?},"class":"{class}","injected":{injected},"loops":{},"before":{before:?},"after":{after:?}}}"#,
            [at.0, at.1], [by.0, by.1], LOOPS.load(SeqCst),
        );
    }
}

const STYLE: isize = 0x10CF0000; // WS_OVERLAPPEDWINDOW | WS_VISIBLE

fn drive(d: Driver) {
    sleep(500);
    let (w, h) = (AT.2, AT.3);
    // In one run the first drag with a finger only began during the next case. This touch is not a case.
    touch(AT.0 + w / 2, AT.1 + h / 2, POINTER_FLAG_DOWN | POINTER_FLAG_INRANGE | POINTER_FLAG_INCONTACT);
    sleep(120);
    touch(AT.0 + w / 2, AT.1 + h / 2, POINTER_FLAG_UP);
    sleep(2000);
    let places = [
        ("left", (1, h / 2)), ("right", (w - 2, h / 2)), ("top", (w / 2, 1)), ("bottom", (w / 2, h - 2)),
        ("top left", (1, 1)), ("top right", (w - 2, 1)), ("bottom left", (1, h - 2)), ("bottom right", (w - 2, h - 2)),
        ("middle", (w / 2, h / 2)), ("next to the edge", (12, 12)),
    ];
    for shadows in [0, 1] {
        d.call(5, 0);
        d.call(0, shadows);
        for (name, at) in places {
            for by in [(37, 23), (-29, -17), (60, -40)] {
                d.call(5, 0);
                d.drag(&format!("shadows {shadows}, {name}"), at, by, false);
            }
        }
        for (name, at) in places {
            d.call(5, 0);
            d.drag(&format!("shadows {shadows}, {name}, finger"), at, (37, 23), true);
        }
        d.call(5, 0);
        d.call(3, STYLE & !0x40000);
        d.drag(&format!("shadows {shadows}, not resizable"), (1, 1), (37, 23), false);
        d.call(3, STYLE);
        d.call(4, SW_MAXIMIZE.0 as isize);
        d.drag(&format!("shadows {shadows}, maximised"), (300, 1), (0, 0), false);
        d.drag(&format!("shadows {shadows}, maximised, left"), (1, 300), (37, 23), false);
        d.call(4, SW_RESTORE.0 as isize);
        d.drag(&format!("shadows {shadows}, restored"), (1, 1), (37, 23), false);
        d.call(5, 0);
        d.call(2, 1 - shadows);
        d.drag(&format!("shadows {shadows}, updated, left"), (1, h / 2), (37, 23), false);
        d.drag(&format!("shadows {shadows}, updated, top"), (w / 2, 1), (37, 23), false);
        d.drag(&format!("shadows {shadows}, updated, left again"), (1, h / 2), (37, 23), false);
        d.call(5, 0);
        d.call(1, 0);
        d.drag(&format!("shadows {shadows}, detached"), (1, 1), (37, 23), false);
    }
    d.call(0, 0);
    unsafe { SendMessageW(d.hwnd(), WM_CALL, Some(WPARAM(99)), None) };
}

fn main() {
    unsafe {
        let _ = SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2);
        InitializeTouchInjection(1, TOUCH_FEEDBACK_NONE).unwrap();
        let instance = HINSTANCE(GetModuleHandleW(None).unwrap().0);
        for (name, proc) in [(w!("ResizingLive"), window_proc as unsafe extern "system" fn(_, _, _, _) -> _), (w!("ResizingLiveContent"), content_proc)] {
            let class = WNDCLASSEXW {
                cbSize: size_of::<WNDCLASSEXW>() as u32,
                lpfnWndProc: Some(proc),
                hInstance: instance,
                lpszClassName: name,
                ..Default::default()
            };
            assert_ne!(RegisterClassExW(&class), 0);
        }
        let hwnd = CreateWindowExW(
            WS_EX_TOPMOST, w!("ResizingLive"), w!("resizing"), WINDOW_STYLE(STYLE as u32),
            AT.0, AT.1, AT.2, AT.3, None, None, Some(instance), None,
        ).unwrap();
        let inside = CreateWindowExW(
            WINDOW_EX_STYLE(0), w!("ResizingLiveContent"), w!(""), WS_CHILD | WS_VISIBLE | WS_CLIPSIBLINGS,
            0, 0, AT.2, AT.3, Some(hwnd), None, Some(instance), None,
        ).unwrap();
        CONTENT.store(inside.0 as isize, SeqCst);
        let _ = SetWindowPos(hwnd, None, 0, 0, 0, 0, SWP_FRAMECHANGED | SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER);
        let driver = Driver(hwnd.0 as isize);
        let thread = std::thread::spawn(move || drive(driver));
        let mut msg = MSG::default();
        while GetMessageW(&mut msg, None, 0, 0).as_bool() {
            let _ = TranslateMessage(&msg);
            DispatchMessageW(&msg);
        }
        thread.join().unwrap();
    }
}
