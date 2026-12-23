//! Runs ../scenarios.txt against Tauri on Windows and prints the window state
//! after every step. See ../README.md.
#[cfg(not(windows))]
fn main() {
    eprintln!("windows only");
}

#[cfg(windows)]
fn main() {
    probe::main()
}

#[cfg(windows)]
mod probe {
    use std::{process::Command, thread::sleep, time::Duration};
    use tauri::{
        test::{mock_context, noop_assets},
        AppHandle, PhysicalPosition, PhysicalSize, RunEvent, WebviewUrl, WebviewWindow,
        WebviewWindowBuilder, Wry,
    };
    use windows::Win32::{
        Foundation::{HWND, LPARAM, POINT, RECT, WPARAM},
        Graphics::Gdi::{
            ClientToScreen, GetDC, GetMonitorInfoW, GetPixel, MonitorFromWindow, ReleaseDC,
            MONITORINFO, MONITOR_DEFAULTTONEAREST,
        },
        UI::{
            Input::KeyboardAndMouse::IsWindowEnabled,
            WindowsAndMessaging::{
                GetClientRect, GetForegroundWindow, GetWindowLongW, GetWindowPlacement,
                GetWindowRect, IsIconic, IsWindowVisible, IsZoomed, PostMessageW,
                SetWindowPlacement, GWL_EXSTYLE, GWL_STYLE, SC_MINIMIZE, SC_RESTORE,
                WINDOWPLACEMENT, WM_SYSCOMMAND,
            },
        },
    };

    const SETTLE: Duration = Duration::from_millis(500);

    pub fn main() {
        let file = std::env::args().nth(1).expect("path of scenarios.txt");
        let dir = std::path::Path::new(&file).parent().unwrap().to_owned();
        let text = std::fs::read_to_string(&file).unwrap();
        tauri::Builder::default()
            .setup(move |app| {
                let app = app.handle().clone();
                std::thread::spawn(move || {
                    for line in text.lines().filter(|l| !l.is_empty() && !l.starts_with('#')) {
                        scenario(&app, line, &dir);
                    }
                    std::process::exit(0);
                });
                Ok(())
            })
            .build(mock_context::<Wry, _>(noop_assets()))
            .unwrap()
            .run(|_, event| {
                if let RunEvent::ExitRequested { api, .. } = event {
                    api.prevent_exit();
                }
            });
    }

    fn window(app: &AppHandle, label: &str, options: &str) -> WebviewWindow {
        let has = |o: &str| options.split_whitespace().any(|x| x == o);
        let url = WebviewUrl::External("about:blank".parse().unwrap());
        let mut b = WebviewWindowBuilder::new(app, label, url)
            .title(label)
            .inner_size(480.0, 360.0)
            .decorations(!has("undecorated"))
            .visible(!has("hidden"))
            .fullscreen(has("fullscreen"))
            .skip_taskbar(has("skip-taskbar"));
        if has("min") {
            b = b.min_inner_size(300.0, 200.0);
        }
        b.build().unwrap()
    }

    fn scenario(app: &AppHandle, line: &str, dir: &std::path::Path) {
        let (head, steps) = line.split_once(": ").unwrap();
        let (name, options) = head
            .split_once(" [")
            .map(|(n, o)| (n, o.trim_end_matches(']')))
            .unwrap_or((head, ""));
        let label = format!("probe-{name}");
        let other = (!options.contains("alone")).then(|| {
            let o = window(app, &format!("other-{name}"), "");
            o.set_position(PhysicalPosition::new(0, 0)).unwrap();
            o.set_size(PhysicalSize::new(200, 150)).unwrap();
            o
        });
        let w = window(app, &label, options);
        sleep(Duration::from_millis(1500));
        let _ = w.eval("document.documentElement.style.background = 'rgb(10,200,30)'");
        let hwnd = w.hwnd().unwrap();
        // The first rectangle outside fullscreen is what others are compared with.
        let mut first = None;
        println!("{name} | created | {}", state(&w, hwnd, &mut first));
        for step in steps.split(" | ") {
            let mut note = None;
            let (verb, arg) = step.split_once(' ').unwrap_or((step, ""));
            let on = arg == "on";
            match verb {
                "show" => w.show().unwrap(),
                "hide" => w.hide().unwrap(),
                "minimize" => w.minimize().unwrap(),
                "unminimize" => w.unminimize().unwrap(),
                "maximize" => w.maximize().unwrap(),
                "unmaximize" => w.unmaximize().unwrap(),
                "focus" => w.set_focus().unwrap(),
                "other-focus" => other.as_ref().unwrap().set_focus().unwrap(),
                "fullscreen" => w.set_fullscreen(on).unwrap(),
                "resizable" => w.set_resizable(on).unwrap(),
                "maximizable" => w.set_maximizable(on).unwrap(),
                "closable" => w.set_closable(on).unwrap(),
                "decorations" => w.set_decorations(on).unwrap(),
                "top" => w.set_always_on_top(on).unwrap(),
                "bottom" => w.set_always_on_bottom(on).unwrap(),
                "ignore-cursor" => w.set_ignore_cursor_events(on).unwrap(),
                "focusable" => w.set_focusable(on).unwrap(),
                "enabled" => w.set_enabled(on).unwrap(),
                "skip-taskbar" => w.set_skip_taskbar(on).unwrap(),
                "size-small" => w.set_size(PhysicalSize::new(100, 100)).unwrap(),
                "native-minimize" => syscommand(hwnd, SC_MINIMIZE),
                "native-restore" => syscommand(hwnd, SC_RESTORE),
                "restart-explorer" => restart_explorer(),
                "pixel" => note = Some(page(hwnd).into()),
                // The page turns blue once it has been told that it is hidden.
                "watch" => w
                    .eval("document.addEventListener('visibilitychange', () => { if (document.hidden) document.documentElement.style.background = 'rgb(30,10,200)' })")
                    .unwrap(),
                "taskbar" => note = Some(taskbar(dir)),
                "placement-length-0" => note = Some(placement(hwnd)),
                _ => panic!("unknown step {step}"),
            }
            sleep(SETTLE);
            let s = note.unwrap_or_else(|| state(&w, hwnd, &mut first));
            println!("{name} | {step} | {s}");
        }
        w.destroy().unwrap();
        if let Some(o) = other {
            o.destroy().unwrap();
        }
        sleep(Duration::from_millis(300));
    }

    fn syscommand(hwnd: HWND, command: u32) {
        unsafe {
            PostMessageW(Some(hwnd), WM_SYSCOMMAND, WPARAM(command as usize), LPARAM(0)).unwrap()
        }
    }

    fn state(w: &WebviewWindow, hwnd: HWND, first: &mut Option<RECT>) -> String {
        let yes = |b: bool| b as u8;
        unsafe {
            let mut rect = RECT::default();
            GetWindowRect(hwnd, &mut rect).unwrap();
            let mut mi = MONITORINFO {
                cbSize: std::mem::size_of::<MONITORINFO>() as u32,
                ..Default::default()
            };
            let monitor = MonitorFromWindow(hwnd, MONITOR_DEFAULTTONEAREST);
            assert!(GetMonitorInfoW(monitor, &mut mi).as_bool());
            let iconic = IsIconic(hwnd).as_bool();
            let zoomed = IsZoomed(hwnd).as_bool();
            let place = if rect == mi.rcMonitor {
                "monitor".to_string()
            } else if iconic {
                "iconic".to_string()
            } else if zoomed {
                "zoomed".to_string()
            } else {
                let f = *first.get_or_insert(rect);
                if f == rect {
                    "first".to_string()
                } else {
                    let mut c = RECT::default();
                    GetClientRect(hwnd, &mut c).unwrap();
                    format!("client {}x{}", c.right, c.bottom)
                }
            };
            format!(
                "visible={} zoomed={} iconic={} enabled={} foreground={} rect={} style={:08x} ex={:08x} api: visible={} maximized={} minimized={} fullscreen={} resizable={} enabled={}",
                yes(IsWindowVisible(hwnd).as_bool()),
                yes(zoomed),
                yes(iconic),
                yes(IsWindowEnabled(hwnd).as_bool()),
                yes(GetForegroundWindow() == hwnd),
                place,
                GetWindowLongW(hwnd, GWL_STYLE),
                GetWindowLongW(hwnd, GWL_EXSTYLE),
                yes(w.is_visible().unwrap()),
                yes(w.is_maximized().unwrap()),
                yes(w.is_minimized().unwrap()),
                yes(w.is_fullscreen().unwrap()),
                yes(w.is_resizable().unwrap()),
                yes(w.is_enabled().unwrap()),
            )
        }
    }

    /// The colour in the middle of the window, as a statement about the page.
    fn page(hwnd: HWND) -> &'static str {
        unsafe {
            let mut c = RECT::default();
            GetClientRect(hwnd, &mut c).unwrap();
            let mut p = POINT { x: c.right / 2, y: c.bottom / 2 };
            let _ = ClientToScreen(hwnd, &mut p);
            let dc = GetDC(None);
            let color = GetPixel(dc, p.x, p.y).0;
            ReleaseDC(None, dc);
            match (color & 0xff, color >> 8 & 0xff, color >> 16 & 0xff) {
                (10, 200, 30) => "page drawn, never hidden",
                (30, 10, 200) => "page drawn, was hidden",
                _ => "page not drawn",
            }
        }
    }

    /// What GetWindowPlacement and SetWindowPlacement do with the zero length that
    /// tao passes. The window is moved in between, so a restore is visible.
    fn placement(hwnd: HWND) -> String {
        unsafe {
            let mut zero = WINDOWPLACEMENT::default();
            let got = GetWindowPlacement(hwnd, &mut zero).is_ok();
            let mut full = WINDOWPLACEMENT {
                length: std::mem::size_of::<WINDOWPLACEMENT>() as u32,
                ..Default::default()
            };
            GetWindowPlacement(hwnd, &mut full).unwrap();
            let same = zero.showCmd == full.showCmd && zero.rcNormalPosition == full.rcNormalPosition;
            let length = zero.length;
            zero.length = 0;
            let set = SetWindowPlacement(hwnd, &zero).is_ok();
            format!("get(length 0) ok={got} length after={length} same as length 44={same}; set(length 0) ok={set}")
        }
    }

    fn run(program: &str, args: &[&str]) -> String {
        let out = Command::new(program).args(args).output().unwrap();
        String::from_utf8_lossy(&out.stdout).into_owned()
    }

    /// Whether the taskbar has a button for this program, which is what Windows names
    /// the button after.
    fn taskbar(dir: &std::path::Path) -> String {
        let script = dir.join("taskbar.ps1");
        let names = run(
            "powershell",
            &["-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script.to_str().unwrap()],
        );
        eprintln!("taskbar buttons: {:?}", names.lines().collect::<Vec<_>>());
        if names.trim() == "NO TASKBAR" {
            return "no taskbar".into();
        }
        format!("taskbar button={}", names.contains("tauri-window-probe") as u8)
    }

    fn restart_explorer() {
        run("taskkill", &["/f", "/im", "explorer.exe"]);
        sleep(Duration::from_secs(3));
        if !run("tasklist", &["/fi", "imagename eq explorer.exe"]).contains("explorer.exe") {
            Command::new("explorer.exe").spawn().unwrap();
        }
        sleep(Duration::from_secs(8));
    }
}
