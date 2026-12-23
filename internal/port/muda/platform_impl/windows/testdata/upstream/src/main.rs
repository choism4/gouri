// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//! Runs a file of scenarios on the unmodified muda crate and prints what Windows then says about the
//! menus. `compare_windows_test.go` runs the same file on the Go translation and compares the output
//! line by line. Everything printed is read back from Windows or returned by a public function of muda.
//!
//! One operation per line, words separated by spaces, "..." for text with \t, \" and \\. See `run`.

#[cfg(not(windows))]
fn main() {}

#[cfg(windows)]
fn main() {
    let path = std::env::args().nth(1).expect("scenario file");
    imp::main(&path)
}

#[cfg(windows)]
mod imp {
    use muda::accelerator::{Accelerator, KeyAccelerator};
    use muda::*;
    use std::cell::RefCell;
    use std::collections::HashMap;
    use std::mem::{size_of, zeroed};
    use std::path::PathBuf;
    use std::ptr::{null, null_mut};
    use std::time::{Duration, Instant};
    use windows_sys::Win32::Foundation::*;
    use windows_sys::Win32::Graphics::Gdi::*;
    use windows_sys::Win32::System::LibraryLoader::GetModuleHandleW;
    use windows_sys::Win32::UI::Controls::*;
    use windows_sys::Win32::UI::HiDpi::*;
    use windows_sys::Win32::UI::Input::KeyboardAndMouse::*;
    use windows_sys::Win32::UI::Shell::*;
    use windows_sys::Win32::UI::WindowsAndMessaging::*;

    enum Obj {
        Menu(Menu),
        Submenu(Submenu),
        Item(MenuItem),
        Check(CheckMenuItem),
        Icon(IconMenuItem),
        Predefined(PredefinedMenuItem),
    }

    impl Obj {
        fn item(&self) -> &dyn IsMenuItem {
            match self {
                Obj::Menu(_) => panic!("a menu is not an item"),
                Obj::Submenu(o) => o,
                Obj::Item(o) => o,
                Obj::Check(o) => o,
                Obj::Icon(o) => o,
                Obj::Predefined(o) => o,
            }
        }
        fn context(&self) -> &dyn ContextMenu {
            match self {
                Obj::Menu(o) => o,
                Obj::Submenu(o) => o,
                _ => panic!("not a container"),
            }
        }
    }

    thread_local! {
        static NAMES: RefCell<HashMap<isize, String>> = RefCell::default();
        // Keys to press in an open context menu, one per tick of the timer.
        static KEYS: RefCell<Vec<String>> = RefCell::default();
        static HOOKED: RefCell<Vec<String>> = RefCell::default();
    }

    struct Runner {
        dir: PathBuf,
        objects: HashMap<String, Obj>,
        windows: HashMap<String, HWND>,
        bars: HashMap<String, HMENU>,
        hook: HHOOK,
    }

    fn wide(s: &str) -> Vec<u16> {
        s.encode_utf16().chain([0]).collect()
    }

    fn words(line: &str) -> Vec<String> {
        let mut out = Vec::new();
        let mut chars = line.chars().peekable();
        while let Some(&c) = chars.peek() {
            if c == ' ' {
                chars.next();
                continue;
            }
            let mut word = String::new();
            if c == '"' {
                chars.next();
                while let Some(c) = chars.next() {
                    match c {
                        '"' => break,
                        '\\' => match chars.next() {
                            Some('t') => word.push('\t'),
                            Some(c) => word.push(c),
                            None => {}
                        },
                        c => word.push(c),
                    }
                }
            } else {
                while let Some(&c) = chars.peek() {
                    if c == ' ' {
                        break;
                    }
                    word.push(c);
                    chars.next();
                }
            }
            out.push(word);
        }
        out
    }

    fn quoted(s: &str) -> String {
        format!("\"{}\"", s.replace('\\', "\\\\").replace('"', "\\\"").replace('\t', "\\t").replace('\n', "\\n").replace('\r', "\\r"))
    }

    pub fn fnv(bytes: &[u8]) -> u64 {
        bytes.iter().fold(0xcbf29ce484222325, |h, b| (h ^ *b as u64).wrapping_mul(0x100000001b3))
    }

    unsafe extern "system" fn wndproc(hwnd: HWND, msg: u32, wparam: WPARAM, lparam: LPARAM) -> LRESULT {
        let name = NAMES.with(|n| n.borrow().get(&(hwnd as isize)).cloned()).unwrap_or_default();
        match msg {
            WM_CLOSE => println!("  {name}: close"),
            WM_COMMAND => println!("  {name}: command {}", wparam & 0xffff),
            WM_TIMER => {
                press_next(hwnd);
                return 0;
            }
            WM_NCDESTROY => {
                NAMES.with(|n| n.borrow_mut().remove(&(hwnd as isize)));
            }
            _ => {}
        }
        DefWindowProcW(hwnd, msg, wparam, lparam)
    }

    // Runs inside TrackPopupMenu.
    unsafe fn press_next(hwnd: HWND) {
        let menu = FindWindowW(wide("#32768").as_ptr(), null());
        if menu.is_null() || IsWindowVisible(menu) == 0 {
            return;
        }
        let key = KEYS.with(|k| {
            let mut k = k.borrow_mut();
            if k.is_empty() { None } else { Some(k.remove(0)) }
        });
        match key.as_deref() {
            Some("rect") => {
                let mut rc: RECT = zeroed();
                GetWindowRect(menu, &mut rc);
                println!("  popup at {},{}", rc.left, rc.top);
            }
            Some("cancel") => {
                EndMenu();
            }
            Some("destroy") => {
                println!("  destroyed {}", DestroyWindow(hwnd) != 0);
            }
            Some(key) => {
                let vk = match key {
                    "down" => VK_DOWN,
                    "right" => VK_RIGHT,
                    "enter" => VK_RETURN,
                    "esc" => VK_ESCAPE,
                    _ => panic!("key {key}"),
                };
                PostMessageW(menu, WM_KEYDOWN, vk as _, 0);
            }
            None => {
                KillTimer(hwnd, 1);
                EndMenu();
            }
        }
    }

    unsafe extern "system" fn keyboard_hook(code: i32, wparam: WPARAM, lparam: LPARAM) -> LRESULT {
        if code >= 0 {
            let info = &*(lparam as *const KBDLLHOOKSTRUCT);
            let up = info.flags & LLKHF_UP != 0;
            HOOKED.with(|h| h.borrow_mut().push(format!("{}{:02x}", if up { "-" } else { "+" }, info.vkCode)));
            return 1; // nothing else sees the key
        }
        CallNextHookEx(null_mut(), code, wparam, lparam)
    }

    unsafe fn pump(ms: u64) {
        let end = Instant::now() + Duration::from_millis(ms);
        loop {
            let mut msg: MSG = zeroed();
            while PeekMessageW(&mut msg, null_mut(), 0, 0, PM_REMOVE) != 0 {
                if msg.message == WM_QUIT {
                    println!("  quit {}", msg.wParam);
                    continue;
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

    unsafe fn bitmap_hash(bitmap: HBITMAP) -> String {
        let mut bm: BITMAP = zeroed();
        if GetObjectW(bitmap as _, size_of::<BITMAP>() as _, &mut bm as *mut _ as _) == 0 {
            return "dead".into();
        }
        let mut info: BITMAPINFO = zeroed();
        info.bmiHeader.biSize = size_of::<BITMAPINFOHEADER>() as _;
        info.bmiHeader.biWidth = bm.bmWidth;
        info.bmiHeader.biHeight = bm.bmHeight;
        info.bmiHeader.biPlanes = 1;
        info.bmiHeader.biBitCount = 32;
        let mut bits = vec![0u8; (bm.bmWidth * bm.bmHeight * 4) as usize];
        let dc = GetDC(null_mut());
        GetDIBits(dc, bitmap, 0, bm.bmHeight as _, bits.as_mut_ptr() as _, &mut info, DIB_RGB_COLORS);
        ReleaseDC(null_mut(), dc);
        let hash = fnv(&bits);
        STOCK_ICONS.with(|names| match names.get(&hash) {
            Some(id) => format!("stock icon {id}"),
            None => format!("{}x{}x{}:{:016x}", bm.bmWidth, bm.bmHeight, bm.bmBitsPixel, hash),
        })
    }

    thread_local! {
        // Every stock icon, drawn without the crate. The icon cache of the shell gives some of
        // them other pixels once a first process has asked, so the dumps have the number of the icon instead.
        static STOCK_ICONS: HashMap<u64, i32> = unsafe { stock_icons() };
    }

    unsafe fn stock_icons() -> HashMap<u64, i32> {
        const SIZE: i32 = 16;
        let mut names = HashMap::new();
        for id in 0..181 {
            let mut stock: SHSTOCKICONINFO = zeroed();
            stock.cbSize = size_of::<SHSTOCKICONINFO>() as _;
            if SHGetStockIconInfo(id, SHGSI_ICON | SHGSI_SMALLICON, &mut stock) < 0 {
                continue;
            }
            let dc = CreateCompatibleDC(null_mut());
            let mut info: BITMAPINFO = zeroed();
            info.bmiHeader.biSize = size_of::<BITMAPINFOHEADER>() as _;
            info.bmiHeader.biWidth = SIZE;
            info.bmiHeader.biHeight = SIZE;
            info.bmiHeader.biPlanes = 1;
            info.bmiHeader.biBitCount = 32;
            let mut bits = null_mut();
            let bitmap = CreateDIBSection(dc, &info, DIB_RGB_COLORS, &mut bits, null_mut(), 0);
            let old = SelectObject(dc, bitmap as _);
            DrawIconEx(dc, 0, 0, stock.hIcon, SIZE, SIZE, 0, null_mut(), DI_NORMAL);
            GdiFlush();
            let hash = fnv(std::slice::from_raw_parts(bits as *const u8, (SIZE * SIZE * 4) as usize));
            names.entry(hash).or_insert(id);
            SelectObject(dc, old);
            DeleteObject(bitmap as _);
            DeleteDC(dc);
            DestroyIcon(stock.hIcon);
        }
        names
    }

    unsafe fn row(menu: HMENU, position: u32) -> Option<(MENUITEMINFOW, String)> {
        let mut text = vec![0u16; 1024];
        let mut info: MENUITEMINFOW = zeroed();
        info.cbSize = size_of::<MENUITEMINFOW>() as _;
        info.fMask = MIIM_FTYPE | MIIM_STATE | MIIM_ID | MIIM_SUBMENU | MIIM_STRING | MIIM_BITMAP;
        info.dwTypeData = text.as_mut_ptr();
        info.cch = text.len() as _;
        if GetMenuItemInfoW(menu, position, TRUE, &mut info) == 0 {
            return None;
        }
        let text = String::from_utf16_lossy(&text[..info.cch as usize]);
        Some((info, text))
    }

    unsafe fn dump(menu: HMENU, indent: usize) {
        if IsMenu(menu) == 0 {
            println!("{:indent$}  no menu", "");
            return;
        }
        for position in 0..GetMenuItemCount(menu).max(0) as u32 {
            let Some((info, text)) = row(menu, position) else {
                println!("{:indent$}  {position} unreadable", "");
                continue;
            };
            let id = if info.hSubMenu.is_null() && info.wID > 0xffff {
                "dead submenu".into() // its number differs from run to run
            } else if info.hSubMenu.is_null() {
                info.wID.to_string()
            } else if info.wID == info.hSubMenu as usize as u32 {
                "submenu".into()
            } else {
                "wrong".into()
            };
            let bitmap = if info.hbmpItem.is_null() { "-".into() } else { bitmap_hash(info.hbmpItem) };
            println!("{:indent$}  {position} id={id} type={:x} state={:x} bitmap={bitmap} {}", "", info.fType, info.fState, quoted(&text));
            if !info.hSubMenu.is_null() {
                dump(info.hSubMenu, indent + 2);
            }
        }
    }

    unsafe fn at(mut menu: HMENU, path: &str) -> (HMENU, u32) {
        let mut positions = path.split('/').map(|p| p.parse::<u32>().unwrap()).peekable();
        loop {
            let position = positions.next().unwrap();
            if positions.peek().is_none() {
                return (menu, position);
            }
            menu = GetSubMenu(menu, position as _);
        }
    }

    unsafe fn dump_accelerators(table: HACCEL) {
        if table.is_null() {
            println!("  no table");
            return;
        }
        let count = CopyAcceleratorTableW(table, null_mut(), 0);
        let mut accels = vec![zeroed::<ACCEL>(); count.max(0) as usize];
        CopyAcceleratorTableW(table, accels.as_mut_ptr(), count);
        accels.sort_by_key(|a| (a.cmd, a.key, a.fVirt));
        for a in accels {
            println!("  {} flags={:x} key={:x}", a.cmd, a.fVirt, a.key);
        }
    }

    fn result<E: std::fmt::Display>(r: std::result::Result<(), E>) {
        match r {
            Ok(()) => println!("  ok"),
            Err(e) => println!("  error: {e}"),
        }
    }

    fn icon(spec: &str) -> std::result::Result<Icon, BadIcon> {
        // rgba:WxH:seed
        let mut parts = spec.split(':');
        parts.next();
        let size = parts.next().unwrap();
        let seed: usize = parts.next().unwrap().parse().unwrap();
        let (w, h) = size.split_once('x').unwrap();
        let (w, h): (u32, u32) = (w.parse().unwrap(), h.parse().unwrap());
        let rgba = (0..(w * h) as usize).flat_map(|i| [(i * 7 + seed) as u8, (i * 3) as u8, seed as u8, (255 - i * 5 % 256) as u8]).collect();
        Icon::from_rgba(rgba, w, h)
    }

    fn native(name: &str) -> NativeIcon {
        if let Ok(id) = name.parse() {
            return NativeIcon::Raw(id);
        }
        macro_rules! names { ($($n:ident)*) => { match name { $(stringify!($n) => NativeIcon::$n,)* _ => panic!("native icon {name}") } } }
        names!(Add Advanced Bluetooth Bookmarks Caution ColorPanel ColumnView Computer EnterFullScreen Everyone
            ExitFullScreen FlowView Folder FolderBurnable FolderSmart FollowLinkFreestanding FontPanel GoLeft GoRight
            Home IChatTheater IconView Info InvalidDataFreestanding LeftFacingTriangle ListView LockLocked LockUnlocked
            MenuMixedState MenuOnState MobileMe MultipleDocuments Network Path PreferencesGeneral QuickLook
            RefreshFreestanding Refresh Remove RevealFreestanding RightFacingTriangle Share Slideshow SmartBadge
            StatusAvailable StatusNone StatusPartiallyAvailable StatusUnavailable StopProgressFreestanding StopProgress
            TrashEmpty TrashFull User UserAccounts UserGroup UserGuest)
    }

    impl Runner {
        fn window(&self, name: &str) -> HWND {
            self.windows[name]
        }

        fn menu(&self, name: &str) -> &Menu {
            match &self.objects[name] {
                Obj::Menu(m) => m,
                _ => panic!("{name} is not a menu"),
            }
        }

        // What has the native menu NAME: `bar:M` is the menu bar of M, as seen when it was put on a
        // window, `popup:M` its popup menu and `window:W` what W has now.
        unsafe fn native_menu(&self, name: &str) -> HMENU {
            let (kind, name) = name.split_once(':').unwrap();
            match kind {
                "bar" => self.bars[name],
                "popup" => self.objects[name].context().hpopupmenu() as _,
                "window" => GetMenu(self.window(name)),
                _ => panic!("{kind}"),
            }
        }

        fn set_accelerator(&self, name: &str, spec: &str) -> Result<()> {
            macro_rules! set {
                ($item:expr) => {
                    if spec == "-" {
                        $item.set_accelerator(None)
                    } else if let Some(key) = spec.strip_prefix("key:") {
                        $item.set_key_accelerator(Some(key.parse::<KeyAccelerator>()?))
                    } else {
                        $item.set_accelerator(Some(spec.parse::<Accelerator>()?))
                    }
                };
            }
            match &self.objects[name] {
                Obj::Item(i) => set!(i),
                Obj::Check(i) => set!(i),
                Obj::Icon(i) => set!(i),
                _ => panic!("no accelerator"),
            }
        }

        unsafe fn uah(&self, w: HWND, msg: u32, position: u32, state: u32, width: i32, height: i32) {
            #[repr(C)]
            struct UahMenu {
                hmenu: HMENU,
                hdc: HDC,
                flags: u32,
            }
            #[repr(C)]
            struct UahDrawMenuItem {
                dis: DRAWITEMSTRUCT,
                um: UahMenu,
                position: u32,
                metrics: [u32; 12 + 5],
            }
            let dc = CreateCompatibleDC(null_mut());
            let mut info: BITMAPINFO = zeroed();
            info.bmiHeader.biSize = size_of::<BITMAPINFOHEADER>() as _;
            info.bmiHeader.biWidth = width;
            info.bmiHeader.biHeight = -height;
            info.bmiHeader.biPlanes = 1;
            info.bmiHeader.biBitCount = 32;
            let mut bits = null_mut();
            let bitmap = CreateDIBSection(dc, &info, DIB_RGB_COLORS, &mut bits, null_mut(), 0);
            let old = SelectObject(dc, bitmap as _);
            let all = RECT { left: 0, top: 0, right: width, bottom: height };
            FillRect(dc, &all, GetStockObject(WHITE_BRUSH) as _);
            let um = UahMenu { hmenu: GetMenu(w), hdc: dc, flags: 0 };
            let answer = if msg == 0x91 {
                SendMessageW(w, msg, 0, &um as *const _ as _)
            } else {
                let mut item: UahDrawMenuItem = zeroed();
                item.dis.itemState = state;
                item.dis.rcItem = all;
                item.dis.hDC = dc;
                item.um = um;
                item.position = position;
                SendMessageW(w, msg, 0, &mut item as *mut _ as _)
            };
            GdiFlush();
            let bytes = std::slice::from_raw_parts(bits as *const u8, (width * height * 4) as usize);
            let pixel = |x: i32, y: i32| {
                let i = ((y * width + x) * 4) as usize;
                format!("{:02x}{:02x}{:02x}", bytes[i + 2], bytes[i + 1], bytes[i])
            };
            println!("  answer={answer} pixels={:016x} corner={} middle={}", fnv(bytes), pixel(1, 1), pixel(1, height - 2));
            SelectObject(dc, old);
            DeleteObject(bitmap as _);
            DeleteDC(dc);
        }

        unsafe fn run(&mut self, w: &[String]) {
            let arg = |i: usize| w[i].as_str();
            let number = |i: usize| w[i].parse::<i32>().unwrap();
            match arg(0) {
                // Making things.
                "menu" => {
                    self.objects.insert(arg(1).into(), Obj::Menu(Menu::new()));
                }
                "submenu" => {
                    self.objects.insert(arg(1).into(), Obj::Submenu(Submenu::with_id(arg(1), arg(2), arg(3) == "enabled")));
                }
                "item" => {
                    self.objects.insert(arg(1).into(), Obj::Item(MenuItem::with_id(arg(1), arg(2), arg(3) == "enabled", None)));
                }
                "check" => {
                    self.objects.insert(arg(1).into(), Obj::Check(CheckMenuItem::with_id(arg(1), arg(2), arg(3) == "enabled", arg(4) == "checked", None)));
                }
                "icon" => {
                    self.objects.insert(arg(1).into(), Obj::Icon(IconMenuItem::with_id(arg(1), arg(2), arg(3) == "enabled", None, None)));
                }
                "predefined" => {
                    let text = (arg(3) != "-").then(|| arg(3));
                    let item = match arg(2) {
                        "separator" => PredefinedMenuItem::separator(),
                        "copy" => PredefinedMenuItem::copy(text),
                        "cut" => PredefinedMenuItem::cut(text),
                        "paste" => PredefinedMenuItem::paste(text),
                        "selectall" => PredefinedMenuItem::select_all(text),
                        "undo" => PredefinedMenuItem::undo(text),
                        "redo" => PredefinedMenuItem::redo(text),
                        "minimize" => PredefinedMenuItem::minimize(text),
                        "maximize" => PredefinedMenuItem::maximize(text),
                        "hide" => PredefinedMenuItem::hide(text),
                        "closewindow" => PredefinedMenuItem::close_window(text),
                        "quit" => PredefinedMenuItem::quit(text),
                        "fullscreen" => PredefinedMenuItem::fullscreen(text),
                        "services" => PredefinedMenuItem::services(text),
                        "aboutnothing" => PredefinedMenuItem::about(text, None),
                        "about" => PredefinedMenuItem::about(
                            text,
                            Some(AboutMetadata {
                                name: Some("Reference é".into()),
                                version: Some("1.2".into()),
                                short_version: Some("34".into()),
                                authors: Some(vec!["One".into(), "Two".into()]),
                                comments: Some("Comments".into()),
                                copyright: Some("Copyright".into()),
                                license: Some("License".into()),
                                website: Some("https://example.com".into()),
                                website_label: Some("Label".into()),
                                ..Default::default()
                            }),
                        ),
                        kind => panic!("{kind}"),
                    };
                    self.objects.insert(arg(1).into(), Obj::Predefined(item));
                }
                "drop" => {
                    self.objects.remove(arg(1)).unwrap();
                }
                // Containers.
                "append" | "insert" => {
                    let child = self.objects[arg(2)].item();
                    result(match (&self.objects[arg(1)], arg(0)) {
                        (Obj::Menu(m), "append") => m.append(child),
                        (Obj::Menu(m), _) => m.insert(child, number(3) as _),
                        (Obj::Submenu(m), "append") => m.append(child),
                        (Obj::Submenu(m), _) => m.insert(child, number(3) as _),
                        _ => panic!("not a container"),
                    });
                }
                "remove" => {
                    let child = self.objects[arg(2)].item();
                    result(match &self.objects[arg(1)] {
                        Obj::Menu(m) => m.remove(child),
                        Obj::Submenu(m) => m.remove(child),
                        _ => panic!("not a container"),
                    });
                }
                "removeat" => {
                    let removed = match &self.objects[arg(1)] {
                        Obj::Menu(m) => m.remove_at(number(2) as _),
                        Obj::Submenu(m) => m.remove_at(number(2) as _),
                        _ => panic!("not a container"),
                    };
                    println!("  {}", removed.is_some());
                }
                // Items.
                "settext" => match &self.objects[arg(1)] {
                    Obj::Submenu(i) => i.set_text(arg(2)),
                    Obj::Item(i) => i.set_text(arg(2)),
                    Obj::Check(i) => i.set_text(arg(2)),
                    Obj::Icon(i) => i.set_text(arg(2)),
                    Obj::Predefined(i) => i.set_text(arg(2)),
                    Obj::Menu(_) => panic!("menu"),
                },
                "setenabled" => {
                    let enabled = arg(2) == "enabled";
                    match &self.objects[arg(1)] {
                        Obj::Submenu(i) => i.set_enabled(enabled),
                        Obj::Item(i) => i.set_enabled(enabled),
                        Obj::Check(i) => i.set_enabled(enabled),
                        Obj::Icon(i) => i.set_enabled(enabled),
                        _ => panic!("no enabled state"),
                    }
                }
                "setchecked" => match &self.objects[arg(1)] {
                    Obj::Check(i) => i.set_checked(arg(2) == "checked"),
                    _ => panic!("not a check item"),
                },
                "setaccelerator" => result(self.set_accelerator(arg(1), arg(2))),
                "seticon" => {
                    let custom = match arg(2) {
                        "-" => Ok(None),
                        spec if spec.starts_with("native:") => {
                            let icon = Some(native(&spec[7..]));
                            match &self.objects[arg(1)] {
                                Obj::Icon(i) => i.set_native_icon(icon),
                                Obj::Submenu(i) => i.set_native_icon(icon),
                                _ => panic!("no icon"),
                            }
                            return;
                        }
                        spec if spec.starts_with("path:") => Icon::from_path(self.dir.join(&spec[5..]), None).map(Some),
                        spec if spec.starts_with("path32:") => Icon::from_path(self.dir.join(&spec[7..]), Some((32, 32))).map(Some),
                        spec if spec.starts_with("resource:") => Icon::from_resource(spec[9..].parse().unwrap(), None).map(Some),
                        spec => icon(spec).map(Some),
                    };
                    match custom {
                        Err(e) => println!("  error: {e}"),
                        Ok(icon) => match &self.objects[arg(1)] {
                            Obj::Icon(i) => i.set_icon(icon),
                            Obj::Submenu(i) => i.set_icon(icon),
                            _ => panic!("no icon"),
                        },
                    }
                }
                "get" => match &self.objects[arg(1)] {
                    Obj::Submenu(i) => println!("  {} {}", quoted(&i.text()), i.is_enabled()),
                    Obj::Item(i) => println!("  {} {}", quoted(&i.text()), i.is_enabled()),
                    Obj::Check(i) => println!("  {} {} {}", quoted(&i.text()), i.is_enabled(), i.is_checked()),
                    Obj::Icon(i) => println!("  {} {}", quoted(&i.text()), i.is_enabled()),
                    Obj::Predefined(i) => println!("  {}", quoted(&i.text())),
                    Obj::Menu(_) => panic!("menu"),
                },
                // Windows.
                "window" | "hiddenwindow" => {
                    let hwnd = CreateWindowExW(
                        0,
                        wide("muda reference").as_ptr(),
                        wide(arg(1)).as_ptr(),
                        WS_OVERLAPPEDWINDOW,
                        100,
                        100,
                        640,
                        400,
                        null_mut(),
                        null_mut(),
                        GetModuleHandleW(null()),
                        null(),
                    );
                    assert!(!hwnd.is_null());
                    NAMES.with(|n| n.borrow_mut().insert(hwnd as isize, arg(1).into()));
                    self.windows.insert(arg(1).into(), hwnd);
                    if arg(0) == "window" {
                        ShowWindow(hwnd, SW_SHOW);
                        pump(50);
                    }
                }
                "destroywindow" => println!("  {}", DestroyWindow(self.window(arg(1))) != 0),
                "windowstate" => {
                    let w = self.window(arg(1));
                    println!("  exists={} visible={} minimized={} maximized={}", IsWindow(w) != 0, IsWindowVisible(w) != 0, IsIconic(w) != 0, IsZoomed(w) != 0);
                }
                "init" => {
                    let w = self.window(arg(2));
                    let menu = self.menu(arg(1));
                    result(if arg(3) == "default" { menu.init_for_hwnd(w as _) } else { menu.init_for_hwnd_with_theme(w as _, theme(arg(3))) });
                    let bar = GetMenu(w);
                    if !bar.is_null() {
                        self.bars.insert(arg(1).into(), bar);
                    }
                }
                "deinit" => result(self.menu(arg(1)).remove_for_hwnd(self.window(arg(2)) as _)),
                "hide" => result(self.menu(arg(1)).hide_for_hwnd(self.window(arg(2)) as _)),
                "show" => result(self.menu(arg(1)).show_for_hwnd(self.window(arg(2)) as _)),
                "visible" => println!("  {}", self.menu(arg(1)).is_visible_on_hwnd(self.window(arg(2)) as _)),
                "theme" => result(self.menu(arg(1)).set_theme_for_hwnd(self.window(arg(2)) as _, theme(arg(3)))),
                "attach" => self.objects[arg(1)].context().attach_menu_subclass_for_hwnd(self.window(arg(2)) as _),
                "detach" => self.objects[arg(1)].context().detach_menu_subclass_from_hwnd(self.window(arg(2)) as _),
                // What Windows says.
                "dump" => dump(self.native_menu(arg(1)), 0),
                "alive" => println!("  {}", IsMenu(self.native_menu(arg(1))) != 0),
                "accelerators" => dump_accelerators(self.menu(arg(1)).haccel() as _),
                // Input.
                "click" => {
                    let (menu, position) = at(self.native_menu(arg(2)), arg(3));
                    let (info, _) = row(menu, position).unwrap();
                    println!("  answer={}", SendMessageW(self.window(arg(1)), WM_COMMAND, info.wID as _, 0));
                }
                "command" => println!("  answer={}", SendMessageW(self.window(arg(1)), WM_COMMAND, number(2) as _, 0)),
                "key" => {
                    // key MENU WINDOW VK [shift] [ctrl] [alt]
                    let mut state = [0u8; 256];
                    for m in &w[4..] {
                        state[match m.as_str() {
                            "shift" => VK_SHIFT,
                            "ctrl" => VK_CONTROL,
                            _ => VK_MENU,
                        } as usize] = 0x80;
                    }
                    SetKeyboardState(state.as_ptr());
                    let mut msg: MSG = zeroed();
                    msg.hwnd = self.window(arg(2));
                    msg.message = if w[4..].iter().any(|m| m == "alt") { WM_SYSKEYDOWN } else { WM_KEYDOWN };
                    msg.wParam = usize::from_str_radix(arg(3), 16).unwrap();
                    let translated = TranslateAcceleratorW(msg.hwnd, self.menu(arg(1)).haccel() as _, &msg);
                    println!("  translated={}", translated != 0);
                    SetKeyboardState([0u8; 256].as_ptr());
                }
                "popup" => {
                    // popup MENU WINDOW cursor|L:x:y|P:x:y KEY...
                    let hwnd = self.window(arg(2));
                    let mut parts = arg(3).split(':');
                    let kind = parts.next().unwrap();
                    let mut xy = || parts.next().unwrap().parse::<f64>().unwrap();
                    let position = match kind {
                        "cursor" => {
                            SetCursorPos(300, 300);
                            None
                        }
                        "L" => Some(dpi::Position::Logical((xy(), xy()).into())),
                        _ => Some(dpi::Position::Physical((xy() as i32, xy() as i32).into())),
                    };
                    KEYS.with(|k| *k.borrow_mut() = w[4..].to_vec());
                    SetTimer(hwnd, 1, 100, None);
                    println!("  selected={}", self.objects[arg(1)].context().show_context_menu_for_hwnd(hwnd as _, position));
                    KillTimer(hwnd, 1);
                }
                "pump" => pump(100),
                "events" => {
                    while let Ok(e) = MenuEvent::receiver().try_recv() {
                        println!("  {}", e.id().as_ref());
                    }
                }
                "hookkeys" => {
                    self.hook = SetWindowsHookExW(WH_KEYBOARD_LL, Some(keyboard_hook), GetModuleHandleW(null()), 0);
                    println!("  {}", !self.hook.is_null());
                }
                "hookedkeys" => {
                    pump(200);
                    UnhookWindowsHookEx(self.hook);
                    println!("  {}", HOOKED.with(|h| h.borrow_mut().drain(..).collect::<Vec<_>>()).join(" "));
                }
                "dialog" => {
                    let title = wide(arg(1));
                    let end = Instant::now() + Duration::from_secs(10);
                    loop {
                        let dialog = FindWindowW(null(), title.as_ptr());
                        if !dialog.is_null() && IsWindowVisible(dialog) != 0 {
                            let mut text = vec![0u16; 2048];
                            let label = GetDlgItem(dialog, 0xffff);
                            let n = GetWindowTextW(label, text.as_mut_ptr(), 2048);
                            println!("  {} parent={}", quoted(&String::from_utf16_lossy(&text[..n as usize])), GetWindow(dialog, GW_OWNER) == self.window(arg(2)));
                            PostMessageW(dialog, WM_CLOSE, 0, 0);
                            while IsWindow(dialog) != 0 {
                                pump(10);
                            }
                            return;
                        }
                        if Instant::now() > end {
                            println!("  no dialog");
                            return;
                        }
                        pump(20);
                    }
                }
                // Drawing.
                "drawbar" => self.uah(self.window(arg(1)), 0x91, 0, 0, 640, 60),
                "drawitem" => self.uah(self.window(arg(1)), 0x92, number(2) as _, u32::from_str_radix(arg(3), 16).unwrap(), 120, 24),
                "line" => {
                    // The line below the menu bar, and what is under it.
                    let hwnd = self.window(arg(1));
                    println!("  answer={}", SendMessageW(hwnd, WM_NCPAINT, 1, 0));
                    let (mut client, mut window): (RECT, RECT) = zeroed();
                    GetClientRect(hwnd, &mut client);
                    MapWindowPoints(hwnd, null_mut(), &mut client as *mut _ as _, 2);
                    GetWindowRect(hwnd, &mut window);
                    let dc = GetWindowDC(hwnd);
                    for dy in [-1, 0] {
                        println!("  {dy}: {:06x}", GetPixel(dc, client.left - window.left + 5, client.top - window.top + dy));
                    }
                    ReleaseDC(hwnd, dc);
                }
                // Every line of a file as an accelerator.
                "acceleratorfile" => {
                    let text = std::fs::read_to_string(self.dir.join(arg(1))).unwrap();
                    let menu = Menu::new();
                    let item = MenuItem::new("t", true, None);
                    menu.append(&item).unwrap();
                    for line in text.lines() {
                        item.set_accelerator(None).unwrap();
                        let set = match line.strip_prefix("key:") {
                            Some(key) => key.parse::<KeyAccelerator>().map_err(Error::from).and_then(|a| item.set_key_accelerator(Some(a))),
                            None => line.parse::<Accelerator>().map_err(Error::from).and_then(|a| item.set_accelerator(Some(a))),
                        };
                        if let Err(e) = set {
                            println!("  {line}: error: {e}");
                            continue;
                        }
                        let mut a: ACCEL = zeroed();
                        CopyAcceleratorTableW(menu.haccel() as _, &mut a, 1);
                        let (_, text) = row(menu.hpopupmenu() as _, 0).unwrap();
                        println!("  {line}: flags={:x} key={:x} {}", a.fVirt, a.key, quoted(&text));
                    }
                }
                op => panic!("unknown operation {op}"),
            }
        }

        // Every scenario starts without windows and menus, in both programs.
        unsafe fn reset(&mut self) {
            for (_, w) in std::mem::take(&mut self.windows) {
                if NAMES.with(|n| n.borrow().contains_key(&(w as isize))) {
                    DestroyWindow(w);
                }
            }
            self.objects.clear();
            self.bars.clear();
            pump(20);
            while MenuEvent::receiver().try_recv().is_ok() {}
        }
    }

    fn theme(name: &str) -> MenuTheme {
        match name {
            "dark" => MenuTheme::Dark,
            "light" => MenuTheme::Light,
            _ => MenuTheme::Auto,
        }
    }

    pub fn main(path: &str) {
        unsafe {
            SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2);
            let class = wide("muda reference");
            let mut wc: WNDCLASSW = zeroed();
            wc.lpfnWndProc = Some(wndproc);
            wc.hInstance = GetModuleHandleW(null());
            wc.lpszClassName = class.as_ptr();
            wc.hbrBackground = GetStockObject(WHITE_BRUSH) as _;
            assert!(RegisterClassW(&wc) != 0);
            let path = PathBuf::from(path);
            let text = std::fs::read_to_string(&path).unwrap();
            let mut runner = Runner {
                dir: path.parent().unwrap().into(),
                objects: HashMap::new(),
                windows: HashMap::new(),
                bars: HashMap::new(),
                hook: null_mut(),
            };
            STOCK_ICONS.with(|_| ());
            for line in text.lines() {
                if line.is_empty() || line.starts_with('#') {
                    continue;
                }
                println!("{line}");
                if line.starts_with("scenario ") {
                    runner.reset();
                    continue;
                }
                runner.run(&words(line));
            }
            runner.reset();
        }
    }
}
