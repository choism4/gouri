// Runs scripts from standard input through the unmodified src/undecorated_resizing.rs of
// tauri-runtime-wry and writes them out again, each step with the calls it made. See the
// README for the steps.

use std::io::{BufRead, Write};
use windows::sim;

include!(concat!(env!("OUT_DIR"), "/mount.rs"));

mod util {
    use windows::Win32::Foundation::HWND;
    use windows::Win32::UI::WindowsAndMessaging::SYSTEM_METRICS_INDEX;

    // src/util.rs is translated and tested on its own.
    pub unsafe fn hwnd_dpi(hwnd: HWND) -> u32 {
        sim::dpi(hwnd.0 as usize)
    }
    pub unsafe fn get_system_metrics_for_dpi(index: SYSTEM_METRICS_INDEX, dpi: u32) -> i32 {
        sim::metrics(index.0, dpi)
    }
    use windows::sim;
}

fn run(op: &str) {
    let mut words = op.split(' ');
    let what = words.next().unwrap();
    let n: Vec<i64> = words.map(|w| w.parse().unwrap()).collect();
    let id = n[0] as usize;
    match what {
        "new" => {
            let w = sim::new_window(
                (n[0] as i32, n[1] as i32),
                (n[2] as i32, n[3] as i32),
                n[4] as isize,
                n[5] as u32,
                (n[6] as i32, n[7] as i32),
            );
            sim::note(format!("window {w}"));
        }
        // A window that is gone is not touched, as its number means nothing.
        _ if !sim::is_open(id) => sim::note("gone".into()),
        "attach" => {
            let r = std::panic::catch_unwind(|| {
                undecorated_resizing::attach_resize_handler(id as isize, n[1] != 0)
            });
            if r.is_err() {
                sim::note("panic".into());
            }
        }
        "detach" => undecorated_resizing::detach_resize_handler(id as isize),
        "update" => undecorated_resizing::update_drag_hwnd_rgn_for_undecorated(id as isize, n[1] != 0),
        "size" => sim::change(id, (n[1] as i32, n[2] as i32), n[3] as u32, n[4] as isize, n[5] as u32),
        "parent" => {
            let r = sim::deliver(id, n[1] as u32, n[2] as usize, n[3] as isize);
            sim::note(format!("result {r}"));
        }
        "child" => {
            let child = sim::child_of(id);
            if child != 0 {
                let l = (n[3] as u16 as usize) | ((n[4] as u16 as usize) << 16);
                let r = sim::deliver(child, n[1] as u32, n[2] as usize, l as isize);
                sim::note(format!("result {r}"));
            }
        }
        "close" => sim::end(id),
        _ => panic!("unknown step {op}"),
    }
}

fn main() {
    std::panic::set_hook(Box::new(|info| {
        // The one panic of upstream is part of the record.
        let text = info.to_string();
        if !text.contains("undecorated_resizing.rs") {
            eprintln!("{text}");
        }
    }));
    let mut out = std::io::BufWriter::new(std::io::stdout().lock());
    for line in std::io::stdin().lock().lines() {
        let line = line.unwrap();
        writeln!(out, "{line}").unwrap();
        if line.is_empty() {
            sim::reset();
            continue;
        }
        if line.starts_with('#') {
            continue;
        }
        let mut parts = line.split(" | ");
        let op = parts.next().unwrap();
        let (mut before, mut fail) = (vec![], vec![]);
        for part in parts {
            if let Some(n) = part.strip_prefix('!') {
                fail.push(n.parse().unwrap());
            } else {
                let (n, op) = part.strip_prefix('@').unwrap().split_once(' ').unwrap();
                before.push((n.parse().unwrap(), op.to_string()));
            }
        }
        sim::start(run, before, fail);
        run(op);
        for l in sim::finish() {
            writeln!(out, "  {l}").unwrap();
        }
    }
}
