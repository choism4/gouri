// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Runs a scenario file on the published tray-icon crate and prints what the shell gets, what the crate
// answers and which events come. scenario_test.go does the same with the Go translation; the two
// files have the same functions in the same order.

#[cfg(not(windows))]
fn main() {}

#[cfg(windows)]
fn main() {
    let args: Vec<String> = std::env::args().collect();
    imp::main(&args[1], args.get(2).map(String::as_str) == Some("explorer"))
}

#[cfg(windows)]
mod imp {
    use std::cell::RefCell;
    use std::collections::{BTreeMap, VecDeque};
    use std::mem::{size_of, zeroed};
    use std::path::PathBuf;
    use std::ptr::{null, null_mut};
    use std::time::{Duration, Instant};
    use tray_icon::menu::{ContextMenu, Menu, MenuEvent, MenuItem, Submenu};
    use tray_icon::{BadIcon, Icon, MouseButton, MouseButtonState, Rect, TrayIcon, TrayIconBuilder, TrayIconEvent};
    use windows_sys::Win32::Foundation::*;
    use windows_sys::Win32::Graphics::Gdi::*;
    use windows_sys::Win32::System::DataExchange::COPYDATASTRUCT;
    use windows_sys::Win32::System::LibraryLoader::GetModuleHandleW;
    use windows_sys::Win32::UI::Accessibility::{HCF_HIGHCONTRASTON, HIGHCONTRASTW};
    use windows_sys::Win32::UI::HiDpi::*;
    use windows_sys::Win32::UI::Input::KeyboardAndMouse::*;
    use windows_sys::Win32::UI::Shell::*;
    use windows_sys::Win32::UI::WindowsAndMessaging::*;

    #[derive(Default)]
    struct State {
        dir: PathBuf,
        explorer: bool,
        trays: BTreeMap<String, TrayIcon>,
        menus: BTreeMap<String, Box<dyn ContextMenu>>,
        icons: BTreeMap<String, Icon>,
        // The names of icon handles. They stay after the icon is dropped.
        handles: Vec<(isize, String)>,
        // What to do inside the next event of a kind.
        on: Vec<(String, Vec<String>)>,
        // What to do in the next menu, one per tick of a timer.
        keys: VecDeque<String>,
        event_at: Option<Instant>,
        helper: isize,
        shell: isize,
        shell_rect: (i16, i16, i16, i16),
        refuse: Vec<String>,
        last: Option<Rect>,
    }

    thread_local! {
        static STATE: RefCell<State> = RefCell::default();
    }

    fn with<T>(f: impl FnOnce(&mut State) -> T) -> T {
        STATE.with(|s| f(&mut s.borrow_mut()))
    }

    fn tray(name: &str) -> TrayIcon {
        with(|s| s.trays[name].clone())
    }

    fn wide(s: &str) -> Vec<u16> {
        s.encode_utf16().chain([0]).collect()
    }

    // Splits a line at spaces. "..." is text with \n, \" and \\.
    fn words(line: &str) -> Vec<String> {
        let mut out = Vec::new();
        let mut word = String::new();
        let (mut some, mut quoted) = (false, false);
        let mut chars = line.chars();
        while let Some(c) = chars.next() {
            match c {
                '"' => (some, quoted) = (true, !quoted),
                '\\' if quoted => match chars.next() {
                    Some('n') => word.push('\n'),
                    Some(c) => word.push(c),
                    None => {}
                },
                ' ' if !quoted => {
                    if some {
                        out.push(std::mem::take(&mut word));
                    }
                    some = false;
                }
                c => {
                    some = true;
                    word.push(c);
                }
            }
        }
        if some {
            out.push(word);
        }
        out
    }

    fn quoted(s: &str) -> String {
        format!("\"{}\"", s.replace('\\', "\\\\").replace('"', "\\\"").replace('\n', "\\n"))
    }

    fn result<E: std::fmt::Display>(r: Result<(), E>) {
        match r {
            Ok(()) => println!("  ok"),
            Err(e) => println!("  error: {}", e.to_string().trim_end()),
        }
    }

    // The taskbar. shell32 looks for a window with this class and sends it WM_COPYDATA.
    unsafe extern "system" fn shell_proc(hwnd: HWND, msg: u32, wparam: WPARAM, lparam: LPARAM) -> LRESULT {
        if msg != WM_COPYDATA {
            return DefWindowProcW(hwnd, msg, wparam, lparam);
        }
        let data = &*(lparam as *const COPYDATASTRUCT);
        let bytes = std::slice::from_raw_parts(data.lpData as *const u8, data.cbData as usize);
        let u32_at = |i: usize| u32::from_le_bytes(bytes[i..i + 4].try_into().unwrap());
        let guid = |i: usize| bytes[i..i + 16].iter().map(|b| format!("{b:02x}")).collect::<String>();
        match data.dwData {
            // A signature, the message, and NOTIFYICONDATAW with 32-bit handles.
            1 => {
                let message = match u32_at(4) {
                    NIM_ADD => "add",
                    NIM_MODIFY => "modify",
                    NIM_DELETE => "delete",
                    _ => "other",
                };
                let (window, uid, flags) = (u32_at(12), u32_at(16), u32_at(20));
                let units: Vec<u16> = bytes[32..288].chunks(2).map(|b| u16::from_le_bytes([b[0], b[1]])).collect();
                let tip = String::from_utf16_lossy(units.split(|u| *u == 0).next().unwrap());
                print!("  shell {message} {} uid={uid} flags={flags:x}", class_of(window as isize as HWND));
                if flags & NIF_MESSAGE != 0 {
                    print!(" callback={}", u32_at(24));
                }
                if flags & NIF_ICON != 0 {
                    print!(" icon={}", icon_name(u32_at(28) as i32 as isize));
                }
                if flags & NIF_TIP != 0 {
                    print!(" tip={}", quoted(&tip));
                }
                if flags & NIF_STATE != 0 {
                    print!(" state={:x}/{:x}", u32_at(288), u32_at(292));
                }
                if flags & NIF_GUID != 0 {
                    print!(" guid={}", guid(944));
                }
                let refused = with(|s| s.refuse.iter().any(|r| r == message));
                println!("{}", if refused { " refused" } else { "" });
                !refused as LRESULT
            }
            // A signature, 1 for the place or 2 for the size, padding, and NOTIFYICONIDENTIFIER.
            3 => {
                let what = u32_at(4);
                if what == 1 {
                    println!("  shell rect");
                }
                let (refused, r) = with(|s| (s.refuse.iter().any(|r| r == "rect"), s.shell_rect));
                let pack = |a: i16, b: i16| ((b as u16 as u32) << 16 | a as u16 as u32) as i32 as LRESULT;
                match what {
                    _ if refused => 0,
                    1 => pack(r.0, r.1),
                    _ => pack(r.2 - r.0, r.3 - r.1),
                }
            }
            other => {
                println!("  shell message {other}");
                0
            }
        }
    }

    fn class_of(hwnd: HWND) -> String {
        let mut text = [0u16; 64];
        let n = unsafe { GetClassNameW(hwnd, text.as_mut_ptr(), 64) };
        String::from_utf16_lossy(&text[..n as usize])
    }

    fn icon_name(handle: isize) -> String {
        if handle == 0 {
            return "0".into();
        }
        with(|s| s.handles.iter().rev().find(|(h, _)| *h as i32 == handle as i32).map(|(_, n)| n.clone())).unwrap_or("unknown".into())
    }

    // Runs inside TrackPopupMenu too, whose loop dispatches the timer.
    unsafe extern "system" fn helper_proc(hwnd: HWND, msg: u32, wparam: WPARAM, lparam: LPARAM) -> LRESULT {
        if msg == WM_TIMER {
            press_next(hwnd);
            return 0;
        }
        DefWindowProcW(hwnd, msg, wparam, lparam)
    }

    unsafe fn press_next(hwnd: HWND) {
        let menu = FindWindowW(wide("#32768").as_ptr(), null());
        if menu.is_null() || IsWindowVisible(menu) == 0 {
            return;
        }
        let Some(key) = with(|s| s.keys.pop_front()) else {
            KillTimer(hwnd, 1);
            EndMenu();
            return;
        };
        match key.as_str() {
            "look" => {
                let mut rc: RECT = zeroed();
                GetWindowRect(menu, &mut rc);
                println!("  menu with its lower left corner at {},{}, foreground {}", rc.left, rc.bottom, class_of(GetForegroundWindow()));
            }
            "down" => {
                PostMessageW(menu, WM_KEYDOWN, VK_DOWN as _, 0);
            }
            "enter" => {
                PostMessageW(menu, WM_KEYDOWN, VK_RETURN as _, 0);
            }
            "esc" => {
                PostMessageW(menu, WM_KEYDOWN, VK_ESCAPE as _, 0);
            }
            // The timer comes again.
            "wait" => with(|s| {
                if s.event_at.is_some_and(|at| at.elapsed() < Duration::from_millis(400)) {
                    s.keys.push_front(key);
                }
            }),
            command => run(&words(command)),
        }
    }

    unsafe fn pump(ms: u64) {
        let end = Instant::now() + Duration::from_millis(ms);
        loop {
            let mut msg: MSG = zeroed();
            while PeekMessageW(&mut msg, null_mut(), 0, 0, PM_REMOVE) != 0 {
                if msg.message == WM_NULL && class_of(msg.hwnd) == "tray_icon_app" {
                    println!("  posted WM_NULL");
                }
                TranslateMessage(&msg);
                DispatchMessageW(&msg);
            }
            if Instant::now() >= end {
                return;
            }
            std::thread::sleep(Duration::from_millis(5));
        }
    }

    fn size(s: &str) -> (u32, u32) {
        let (w, h) = s.split_once('x').unwrap();
        (w.parse().unwrap(), h.parse().unwrap())
    }

    // rgba:WxH:seed, short:N (N bytes), path:FILE[:WxH], resource:N[:WxH], name:NAME[:WxH] or handle:WxH.
    fn icon(spec: &str) -> Result<Icon, BadIcon> {
        let parts: Vec<&str> = spec.split(':').collect();
        let wanted = parts.get(2).filter(|_| parts[0] != "rgba").map(|s| size(s));
        match parts[0] {
            "rgba" => {
                let (w, h) = size(parts[1]);
                Icon::from_rgba(pixels(w, h, parts[2].parse().unwrap()), w, h)
            }
            "short" => Icon::from_rgba(vec![0; parts[1].parse().unwrap()], 2, 2),
            "path" => Icon::from_path(with(|s| s.dir.join(parts[1])), wanted),
            "resource" => Icon::from_resource(parts[1].parse().unwrap(), wanted),
            "name" => Icon::from_resource_name(parts[1], wanted),
            "handle" => {
                let (w, h) = size(parts[1]);
                let (and, xor) = (vec![0u8; (w * h) as usize * 2], pixels(w, h, 9));
                let handle = unsafe { CreateIcon(null_mut(), w as _, h as _, 1, 32, and.as_ptr(), xor.as_ptr()) };
                Ok(Icon::from_handle(handle as isize))
            }
            other => panic!("icon {other}"),
        }
    }

    fn pixels(w: u32, h: u32, seed: u32) -> Vec<u8> {
        (0..w * h * 4).map(|i| if i % 4 == 3 && i % 3 != 0 { 255 } else { (i * 7 + seed * 31) as u8 }).collect()
    }

    fn handle_of(icon: &Icon) -> isize {
        let text = format!("{icon:?}");
        let hex = text.strip_prefix("RaiiIcon { handle: 0x").and_then(|t| t.strip_suffix(" }")).expect(&text);
        isize::from_str_radix(hex, 16).unwrap()
    }

    // The size and the bits of an icon, and "destroyed" if the handle leads nowhere.
    unsafe fn look_at(handle: HICON) {
        let mut info: ICONINFO = zeroed();
        if GetIconInfo(handle, &mut info) == 0 {
            println!("  destroyed");
            return;
        }
        let mut bm: BITMAP = zeroed();
        GetObjectW(info.hbmColor as _, size_of::<BITMAP>() as _, &mut bm as *mut _ as _);
        let read = |bitmap: HBITMAP| {
            let mut head: BITMAPINFO = zeroed();
            head.bmiHeader.biSize = size_of::<BITMAPINFOHEADER>() as _;
            (head.bmiHeader.biWidth, head.bmiHeader.biHeight) = (bm.bmWidth, -bm.bmHeight);
            (head.bmiHeader.biPlanes, head.bmiHeader.biBitCount) = (1, 32);
            let mut bits = vec![0u8; (bm.bmWidth * bm.bmHeight * 4) as usize];
            let dc = GetDC(null_mut());
            GetDIBits(dc, bitmap, 0, bm.bmHeight as _, bits.as_mut_ptr() as _, &mut head, DIB_RGB_COLORS);
            ReleaseDC(null_mut(), dc);
            bits
        };
        let hash = read(info.hbmColor).iter().fold(0xcbf29ce484222325u64, |h, b| (h ^ *b as u64).wrapping_mul(0x100000001b3));
        // A pixel of the mask is white or black.
        let mask: String = read(info.hbmMask).chunks(4).map(|p| if p[0] != 0 { '1' } else { '0' }).collect();
        println!("  {}x{}x{} {hash:016x}", bm.bmWidth, bm.bmHeight, bm.bmBitsPixel);
        if mask.len() <= 256 {
            println!("  mask {mask}");
        }
        DeleteObject(info.hbmColor as _);
        DeleteObject(info.hbmMask as _);
    }

    fn rect_text(r: &Rect) -> String {
        format!("{},{} {}x{}", r.position.x, r.position.y, r.size.width, r.size.height)
    }

    fn event(e: TrayIconEvent) {
        with(|s| s.event_at = Some(Instant::now()));
        let button = |b: MouseButton| match b {
            MouseButton::Left => " left",
            MouseButton::Right => " right",
            MouseButton::Middle => " middle",
        };
        let (kind, id, position, rect, rest) = match e {
            TrayIconEvent::Click { id, position, rect, button: b, button_state } => {
                let state = if button_state == MouseButtonState::Up { " up" } else { " down" };
                ("click", id, position, rect, format!("{}{state}", button(b)))
            }
            TrayIconEvent::DoubleClick { id, position, rect, button: b } => ("doubleclick", id, position, rect, button(b).into()),
            TrayIconEvent::Enter { id, position, rect } => ("enter", id, position, rect, String::new()),
            TrayIconEvent::Move { id, position, rect } => ("move", id, position, rect, String::new()),
            TrayIconEvent::Leave { id, position, rect } => ("leave", id, position, rect, String::new()),
            _ => panic!("unknown event"),
        };
        let id = id.0.replace(&format!("{}-", std::process::id()), "PID-");
        if with(|s| s.explorer) {
            // The place on the screen is that of the explorer; what counts is where on the icon it is.
            println!("  {id}: {kind}{rest} at {},{} of the icon", position.x - rect.position.x, position.y - rect.position.y);
        } else {
            println!("  {id}: {kind}{rest} at {},{} of {}", position.x, position.y, rect_text(&rect));
        }
        let command = with(|s| s.on.iter().position(|(k, _)| k == kind).map(|i| s.on.remove(i).1));
        if let Some(command) = command {
            println!("  inside: {}", command.join(" "));
            unsafe { run(&command) };
        }
    }

    fn optional(name: &str) -> Option<&str> {
        Some(name).filter(|n| *n != "none")
    }

    unsafe fn hwnd_of(name: &str) -> HWND {
        tray(name).window_handle()
    }

    fn clone_menu(name: &str) -> Box<dyn ContextMenu> {
        with(|s| {
            let menu = &s.menus[name];
            match menu.as_menu() {
                Some(m) => Box::new(m.clone()) as Box<dyn ContextMenu>,
                None => Box::new(menu.as_submenu().unwrap().clone()),
            }
        })
    }

    unsafe fn run(w: &[String]) {
        let arg = |i: usize| w[i].as_str();
        match arg(0) {
            "shell" => with(|s| match arg(1) {
                "rect" => {
                    let n: Vec<i16> = w[2..].iter().map(|v| v.parse().unwrap()).collect();
                    s.shell_rect = (n[0], n[1], n[2], n[3]);
                }
                "refuse" => s.refuse = w[2..].to_vec(),
                other => panic!("shell {other}"),
            }),
            "taskbar" => match arg(1) {
                "gone" => {
                    let shell = with(|s| std::mem::take(&mut s.shell));
                    DestroyWindow(shell as _);
                }
                "new" => create_shell(),
                name => {
                    let msg = RegisterWindowMessageW(wide("TaskbarCreated").as_ptr());
                    println!("  result {}", SendMessageW(hwnd_of(name), msg, 0, 0));
                }
            },
            "icon" => match icon(arg(2)) {
                Ok(icon) => {
                    println!("  ok");
                    with(|s| {
                        s.handles.push((handle_of(&icon), arg(1).into()));
                        s.icons.insert(arg(1).into(), icon)
                    });
                }
                Err(e) => println!("  error: {}", e.to_string().trim_end()),
            },
            "look" => {
                let handle = with(|s| s.handles.iter().rev().find(|(_, n)| n == arg(1)).unwrap().0);
                look_at(handle as _);
            }
            "menu" | "submenu" => {
                let menu: Box<dyn ContextMenu> = if arg(0) == "menu" {
                    let menu = Menu::new();
                    for id in &w[2..] {
                        menu.append(&MenuItem::with_id(id.as_str(), id, true, None)).unwrap();
                    }
                    Box::new(menu)
                } else {
                    let menu = Submenu::new(arg(1), true);
                    for id in &w[2..] {
                        menu.append(&MenuItem::with_id(id.as_str(), id, true, None)).unwrap();
                    }
                    Box::new(menu)
                };
                with(|s| s.menus.insert(arg(1).into(), menu));
            }
            "tray" => {
                let mut b = TrayIconBuilder::new();
                for option in &w[2..] {
                    let (key, value) = option.split_once('=').unwrap();
                    b = match key {
                        "id" => b.with_id(value),
                        "icon" => b.with_icon(with(|s| s.icons[value].clone())),
                        "tooltip" => b.with_tooltip(value),
                        "title" => b.with_title(value),
                        "menu" => b.with_menu(clone_menu(value)),
                        "left" => b.with_menu_on_left_click(value == "1"),
                        "right" => b.with_menu_on_right_click(value == "1"),
                        "guid" => b.with_guid(u128::from_str_radix(value, 16).unwrap()),
                        _ => panic!("option {key}"),
                    };
                }
                match b.build() {
                    Ok(t) => {
                        println!("  ok");
                        with(|s| s.trays.insert(arg(1).into(), t));
                    }
                    Err(e) => println!("  error: {}", e.to_string().trim_end()),
                }
            }
            "drop" => {
                let dropped = with(|s| (s.trays.remove(arg(1)), s.menus.remove(arg(1)), s.icons.remove(arg(1))));
                drop(dropped);
            }
            "seticon" => result(tray(arg(1)).set_icon(optional(arg(2)).map(|i| with(|s| s.icons[i].clone())))),
            "setmenu" => tray(arg(1)).set_menu(optional(arg(2)).map(clone_menu)),
            "settooltip" => result(tray(arg(1)).set_tooltip(optional(arg(2)))),
            "settitle" => tray(arg(1)).set_title(optional(arg(2))),
            "setvisible" => result(tray(arg(1)).set_visible(arg(2) == "1")),
            "left" => tray(arg(1)).set_show_menu_on_left_click(arg(2) == "1"),
            "right" => tray(arg(1)).set_show_menu_on_right_click(arg(2) == "1"),
            "showmenu" => tray(arg(1)).show_menu(),
            "rect" => match tray(arg(1)).rect() {
                Some(r) => {
                    if with(|s| s.explorer) {
                        println!("  {}x{}", r.size.width, r.size.height);
                    } else {
                        println!("  {}", rect_text(&r));
                    }
                    with(|s| s.last = Some(r));
                }
                None => println!("  none"),
            },
            "window" => {
                let hwnd = hwnd_of(arg(1));
                println!(
                    "  {} style={:x} exstyle={:x} visible={} parent={} owner={} title={}",
                    class_of(hwnd),
                    GetWindowLongPtrW(hwnd, GWL_STYLE),
                    GetWindowLongPtrW(hwnd, GWL_EXSTYLE),
                    IsWindowVisible(hwnd),
                    !GetParent(hwnd).is_null(),
                    !GetWindow(hwnd, GW_OWNER).is_null(),
                    GetWindowTextLengthW(hwnd)
                );
            }
            "mouse" => {
                let msg = match arg(2) {
                    "move" => WM_MOUSEMOVE,
                    "leftdown" => WM_LBUTTONDOWN,
                    "leftup" => WM_LBUTTONUP,
                    "leftdouble" => WM_LBUTTONDBLCLK,
                    "rightdown" => WM_RBUTTONDOWN,
                    "rightup" => WM_RBUTTONUP,
                    "rightdouble" => WM_RBUTTONDBLCLK,
                    "middledown" => WM_MBUTTONDOWN,
                    "middleup" => WM_MBUTTONUP,
                    "middledouble" => WM_MBUTTONDBLCLK,
                    other => other.parse().unwrap(),
                };
                println!("  result {}", SendMessageW(hwnd_of(arg(1)), 6002, 1, msg as _));
            }
            "send" => println!("  result {}", SendMessageW(hwnd_of(arg(1)), arg(2).parse().unwrap(), arg(3).parse().unwrap(), arg(4).parse().unwrap())),
            "destroy" => println!("  destroyed {}", DestroyWindow(hwnd_of(arg(1)))),
            "cursor" => {
                set_cursor(arg(1).parse().unwrap(), arg(2).parse().unwrap());
            }
            // Moves the cursor to the middle of the icon and dx,dy from there. After "rect".
            "hover" => {
                let r = with(|s| s.last.clone()).unwrap();
                let x = r.position.x as i32 + r.size.width as i32 / 2 + arg(1).parse::<i32>().unwrap();
                let y = r.position.y as i32 + r.size.height as i32 / 2 + arg(2).parse::<i32>().unwrap();
                set_cursor(x, y);
            }
            "press" => {
                let (down, up) = match arg(1) {
                    "left" => (MOUSEEVENTF_LEFTDOWN, MOUSEEVENTF_LEFTUP),
                    "right" => (MOUSEEVENTF_RIGHTDOWN, MOUSEEVENTF_RIGHTUP),
                    _ => (MOUSEEVENTF_MIDDLEDOWN, MOUSEEVENTF_MIDDLEUP),
                };
                mouse_event(down, 0, 0, 0, 0);
                mouse_event(up, 0, 0, 0, 0);
            }
            // Ends the explorer and starts it again.
            "restart" => {
                let _ = std::process::Command::new("taskkill").args(["/f", "/im", "explorer.exe"]).output();
                pump(1000);
                let _ = std::process::Command::new("explorer.exe").spawn();
            }
            "contrast" => {
                let mut hc: HIGHCONTRASTW = zeroed();
                hc.cbSize = size_of::<HIGHCONTRASTW>() as _;
                SystemParametersInfoW(SPI_GETHIGHCONTRAST, hc.cbSize, &mut hc as *mut _ as _, 0);
                hc.dwFlags = hc.dwFlags & !HCF_HIGHCONTRASTON | if arg(1) == "1" { HCF_HIGHCONTRASTON } else { 0 };
                let ok = SystemParametersInfoW(SPI_SETHIGHCONTRAST, hc.cbSize, &mut hc as *mut _ as _, SPIF_SENDCHANGE);
                println!("  result {ok}");
            }
            "on" => with(|s| s.on.push((arg(1).into(), w[2..].to_vec()))),
            "keys" => {
                let helper = with(|s| {
                    s.keys = w[1..].iter().cloned().collect();
                    s.helper
                });
                SetTimer(helper as _, 1, 80, None);
            }
            "wait" => pump(arg(1).parse().unwrap()),
            other => panic!("command {other}"),
        }
    }

    /// A runner sometimes loses the first call.
    unsafe fn set_cursor(x: i32, y: i32) {
        for _ in 0..100 {
            let mut now = POINT { x: 0, y: 0 };
            SetCursorPos(x, y);
            if GetCursorPos(&mut now) != 0 && (now.x, now.y) == (x, y) {
                return;
            }
            std::thread::sleep(Duration::from_millis(10));
        }
        panic!("the cursor does not go to {x},{y}");
    }

    unsafe fn register(class: &str, proc: WNDPROC) {
        let class = wide(class);
        let mut wc: WNDCLASSW = zeroed();
        wc.lpfnWndProc = proc;
        wc.hInstance = GetModuleHandleW(null());
        wc.lpszClassName = class.as_ptr();
        assert!(RegisterClassW(&wc) != 0);
    }

    unsafe fn create_window(class: &str, ex_style: u32) -> isize {
        let hwnd = CreateWindowExW(ex_style, wide(class).as_ptr(), null(), WS_POPUP, 0, 0, 1, 1, null_mut(), null_mut(), GetModuleHandleW(null()), null());
        assert!(!hwnd.is_null());
        hwnd as isize
    }

    unsafe fn create_shell() {
        let shell = create_window("Shell_TrayWnd", WS_EX_TOPMOST | WS_EX_TOOLWINDOW);
        with(|s| s.shell = shell);
    }

    // The trays first, by name.
    unsafe fn reset() {
        while let Some((_, t)) = with(|s| s.trays.pop_first()) {
            drop(t);
        }
        let old = with(|s| (std::mem::take(&mut s.menus), std::mem::take(&mut s.icons)));
        drop(old);
        with(|s| {
            s.on.clear();
            s.keys.clear();
            s.handles.clear();
            s.refuse.clear();
            s.shell_rect = (100, 200, 124, 240);
        });
        let missing = with(|s| s.shell == 0 && !s.explorer);
        if missing {
            create_shell();
        }
        set_cursor(10, 10);
        pump(30);
    }

    pub fn main(path: &str, explorer: bool) {
        unsafe {
            SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2);
            register("Shell_TrayWnd", Some(shell_proc));
            register("tray reference", Some(helper_proc));
            let path = PathBuf::from(path);
            let text = std::fs::read_to_string(&path).unwrap();
            let helper = create_window("tray reference", 0);
            with(|s| {
                s.dir = path.parent().unwrap().into();
                s.explorer = explorer;
                s.helper = helper;
            });
            TrayIconEvent::set_event_handler(Some(event));
            MenuEvent::set_event_handler(Some(|e: MenuEvent| println!("  menu event {}", e.id().0)));
            for line in text.lines() {
                if line.is_empty() || line.starts_with('#') {
                    continue;
                }
                println!("{line}");
                if line.starts_with("scenario ") {
                    reset();
                } else {
                    run(&words(line));
                }
            }
            println!("end");
            reset();
        }
    }
}
