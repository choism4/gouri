// The simulated window system. A call is one line of the log. Before the call with a given
// number within a step, a script can run another operation (as code of the application does
// when it gets a message during the call) or let the call fail.
//
// A call on a window that does not exist anymore is not logged and not counted, and neither
// is what upstream computes for such a window only: the port leaves these calls out.
// Neither is the subclass of a parent whose drag window is gone.

use crate::Win32::Foundation::{HWND, LPARAM, LRESULT, WPARAM};
use crate::Win32::UI::WindowsAndMessaging::CREATESTRUCTW;
use crate::core::pointer;
use std::cell::RefCell;
use std::collections::BTreeMap;
use std::ffi::c_void;

pub const INSTANCE: usize = 7;
const MUTED: usize = 1 << 20;

type WndProc = unsafe extern "system" fn(HWND, u32, WPARAM, LPARAM) -> LRESULT;
type SubclassProc = unsafe extern "system" fn(HWND, u32, WPARAM, LPARAM, usize, usize) -> LRESULT;

#[derive(Clone)]
struct Window {
    parent: usize,
    style: isize,
    at: (i32, i32),
    size: (i32, i32),
    show: u32,
    dpi: u32,
    frame: (i32, i32),
    user_data: isize,
    region: usize,
    subclass: Option<(SubclassProc, usize, usize, usize)>, // and the drag window it is for
    linked: bool,
}

#[derive(Default)]
struct Sim {
    log: Vec<String>,
    windows: BTreeMap<usize, Window>,
    class: Option<WndProc>,
    last_window: usize,
    last_region: usize,
    muted_region: usize,
    regions: BTreeMap<usize, ()>,
    calls: usize,
    dead: bool,  // upstream works for a window that is gone
    inert: bool, // the subclass runs for a parent without a drag window
    /// The drag window answers a mouse message. None of the calls it makes gives the
    /// application a turn, and upstream would read data that is freed if it did.
    reading: bool,
    before: Vec<(usize, String)>,
    fail: Vec<usize>,
}

thread_local!(static SIM: RefCell<Sim> = RefCell::default());

fn sim<R>(f: impl FnOnce(&mut Sim) -> R) -> R {
    SIM.with(|s| f(&mut s.borrow_mut()))
}

pub type Run = fn(&str);
thread_local!(static RUN: RefCell<Option<Run>> = const { RefCell::new(None) });

/// Starts a step and returns the log of it from `finish`.
pub fn start(run: Run, before: Vec<(usize, String)>, fail: Vec<usize>) {
    RUN.with(|r| *r.borrow_mut() = Some(run));
    sim(|s| {
        s.calls = 0;
        s.before = before;
        s.fail = fail;
        s.log.clear();
    });
}

/// Forgets every window, so that each script counts from 1.
pub fn reset() {
    sim(|s| *s = Sim::default());
}

pub fn finish() -> Vec<String> {
    sim(|s| {
        s.fail.clear();
        s.before.clear();
        let owned: Vec<usize> = s.windows.values().map(|w| w.region).collect();
        let stray = s.regions.keys().filter(|r| !owned.contains(r)).count();
        if stray != 0 {
            s.log.push(format!("{stray} regions left over"));
        }
        std::mem::take(&mut s.log)
    })
}

pub fn note(line: String) {
    sim(|s| s.log.push(line));
}

/// Counts a call, runs what the script wants before it, and says whether it fails.
fn call(quiet: bool) -> Option<bool> {
    let (n, op, fail) = sim(|s| {
        if quiet || s.inert {
            return (0, None, false);
        }
        s.calls += 1;
        let n = s.calls;
        let op = s.before.iter().position(|b| b.0 == n).map(|i| s.before.remove(i).1).filter(|_| !s.reading);
        (n, op, s.fail.contains(&n))
    });
    if n == 0 {
        return None;
    }
    if let Some(op) = op {
        note(format!("  before {n}: {op}"));
        let run = RUN.with(|r| r.borrow().unwrap());
        let (dead, inert) = sim(|s| (std::mem::take(&mut s.dead), std::mem::take(&mut s.inert)));
        run(&op);
        sim(|s| (s.dead, s.inert) = (dead, inert));
        note(format!("  {n} goes on"));
    }
    Some(fail)
}

fn alive(id: usize) -> bool {
    sim(|s| s.windows.contains_key(&id))
}

/// A call with one window. None: it is gone, nothing is logged.
fn on(id: usize) -> Option<bool> {
    let fail = call(!alive(id));
    if alive(id) { fail.or(Some(false)) } else { None }
}

fn log(line: String) {
    sim(|s| {
        if !s.inert {
            s.log.push(line)
        }
    });
}

pub fn module() -> bool {
    let fail = call(false).unwrap_or(false);
    log(format!("module {}", if fail { "fails" } else { "ok" }));
    !fail
}

pub fn register(instance: usize, class: &str, proc: WndProc) -> u16 {
    call(false);
    log(format!("register {class} {instance}"));
    sim(|s| s.class = Some(proc));
    1
}

pub fn find(parent: usize, class: &str, name: &str) -> usize {
    call(false);
    let found = drag_window(parent);
    log(format!("find {parent} {class} {name} = {found}"));
    found
}

fn drag_window(parent: usize) -> usize {
    sim(|s| s.windows.iter().find(|(_, w)| w.parent == parent && w.linked).map_or(0, |(id, _)| *id))
}

fn rect(what: &str, id: usize, get: fn(&Window) -> [i32; 4]) -> Option<[i32; 4]> {
    let fail = on(id)?;
    let r = sim(|s| get(&s.windows[&id]));
    if fail {
        log(format!("{what} {id} fails"));
        return None;
    }
    log(format!("{what} {id} = {r:?}"));
    Some(r)
}

pub fn client_rect(id: usize) -> Option<[i32; 4]> {
    rect("clientrect", id, |w| [0, 0, w.size.0, w.size.1])
}

pub fn window_rect(id: usize) -> Option<[i32; 4]> {
    rect("windowrect", id, |w| [w.at.0, w.at.1, w.at.0 + w.size.0, w.at.1 + w.size.1])
}

#[allow(clippy::too_many_arguments)]
pub fn create(
    class: &str,
    name: &str,
    style: u32,
    size: (i32, i32),
    parent: usize,
    instance: usize,
    param: *const c_void,
) -> usize {
    let fail = call(false).unwrap_or(false);
    let what = format!("create {class} {name} {style:#x} {size:?} {parent} {instance}");
    // Windows refuses a parent whose end has begun.
    if fail || !is_open(parent) {
        log(format!("{what} fails"));
        return 0;
    }
    let (id, proc) = sim(|s| {
        s.last_window += 1;
        let p = s.windows[&parent].clone();
        let child = Window { parent, style: style as isize, size, show: 1, user_data: 0, region: 0,
                             subclass: None, linked: true, ..p };
        s.windows.insert(s.last_window, child);
        (s.last_window, s.class.unwrap())
    });
    log(format!("{what} = {id}"));
    let cs = CREATESTRUCTW { lpCreateParams: param as *mut _ };
    unsafe { proc(HWND(pointer(id)), 1, WPARAM(0), LPARAM(&cs as *const _ as isize)) };
    notify(id, 1);
    id // also when it is gone already
}

/// WM_PARENTNOTIFY, which gives the application a turn.
fn notify(child: usize, event: usize) {
    let parent = sim(|s| s.windows.get(&child).map_or(0, |w| w.parent));
    if parent != 0 {
        send_to_parent(parent, 0x210, event, child as isize);
    }
}

fn send_to_parent(id: usize, msg: u32, w: usize, l: isize) -> isize {
    let Some(subclass) = sim(|s| s.windows.get(&id).map(|w| w.subclass)) else { return 0 };
    let Some((proc, uid, data, child)) = subclass else {
        return default_proc("defsub", id, msg, w, l);
    };
    let gone = sim(|s| !s.windows.get(&child).is_some_and(|w| w.linked));
    let inert = sim(|s| std::mem::replace(&mut s.inert, gone));
    let r = unsafe { proc(HWND(pointer(id)), msg, WPARAM(w), LPARAM(l), uid, data) };
    sim(|s| s.inert = inert);
    r.0
}

pub fn default_proc(what: &str, id: usize, msg: u32, w: usize, l: isize) -> isize {
    // The subclass is done with its own work.
    let inert = sim(|s| std::mem::replace(&mut s.inert, false));
    let reading = sim(|s| std::mem::replace(&mut s.reading, false));
    call(false);
    let l = if msg == 1 { 0 } else { l }; // an address
    log(format!("{what} {id} {msg:#x} {} {l}", w as isize));
    sim(|s| s.inert = inert);
    sim(|s| s.reading = reading);
    0
}

pub fn destroy(id: usize) -> bool {
    let Some(fail) = on(id) else { return false };
    log(format!("destroy {id}{}", if fail { " fails" } else { "" }));
    if fail {
        return false;
    }
    end(id);
    true
}

/// The end of a window, from DestroyWindow or with its parent.
pub fn end(id: usize) {
    notify(id, 2);
    let Some(w) = sim(|s| s.windows.get(&id).cloned()) else { return };
    if !w.linked {
        return;
    }
    // An attach during another one makes a second drag window.
    loop {
        let child = drag_window(id);
        if child == 0 {
            break;
        }
        end(child);
    }
    // Code of the application can have ended this one meanwhile.
    if !is_open(id) {
        return;
    }
    sim(|s| s.windows.get_mut(&id).unwrap().linked = false);
    if w.parent != 0 {
        let proc = sim(|s| s.class.unwrap());
        unsafe { proc(HWND(pointer(id)), 0x82, WPARAM(0), LPARAM(0)) };
    } else {
        send_to_parent(id, 0x82, 0, 0);
    }
    sim(|s| {
        if let Some(w) = s.windows.remove(&id) {
            s.regions.remove(&w.region);
        }
    });
}

pub fn set_pos(id: usize, w: i32, h: i32, flags: u32) -> bool {
    let Some(fail) = on(id) else { return false };
    log(format!("setpos {id} {w} {h} {flags:#x}{}", if fail { " fails" } else { "" }));
    if !fail && flags & 1 == 0 {
        sim(|s| s.windows.get_mut(&id).unwrap().size = (w, h));
    }
    !fail
}

pub fn subclass(id: usize, f: SubclassProc, uid: usize, data: usize) -> bool {
    // The data has the handle of the drag window and a bool, in the order rustc likes. The
    // window with number 1 is never a drag window, so the bool is not taken for one.
    let words = data as *const usize;
    let child = [0, 1].map(|i| unsafe { words.add(i).read_volatile() }).into_iter()
        .find(|v| sim(|s| *v > 1 && *v <= s.last_window));
    let child = child.expect("no drag window in the data");
    if !sim(|s| s.windows.get(&child).is_some_and(|w| w.linked)) {
        // Upstream goes on for a drag window that is gone. That does nothing, or it takes
        // the place of the subclass of a newer one.
        return true;
    }
    let Some(fail) = on(id) else { return false };
    log(format!("subclass {id} {uid}{}", if fail { " fails" } else { "" }));
    if !fail {
        sim(|s| s.windows.get_mut(&id).unwrap().subclass = Some((f, uid, data, child)));
    }
    !fail
}

pub fn set_user_data(id: usize, v: isize) -> isize {
    sim(|s| std::mem::replace(&mut s.windows.get_mut(&id).unwrap().user_data, v))
}

pub fn user_data(id: usize) -> isize {
    sim(|s| s.windows.get(&id).map_or(0, |w| w.user_data))
}

pub fn style(id: usize) -> isize {
    if on(id).is_none() {
        return 0;
    }
    let v = sim(|s| s.windows[&id].style);
    log(format!("style {id} = {v:#x}"));
    v
}

pub fn parent(id: usize) -> usize {
    let Some(fail) = on(id) else { return 0 };
    let p = if fail { 0 } else { sim(|s| s.windows[&id].parent) };
    log(format!("parent {id} = {p}"));
    p
}

pub fn show_cmd(id: usize) -> Option<u32> {
    let fail = on(id)?;
    let v = sim(|s| s.windows[&id].show);
    if fail {
        log(format!("showcmd {id} fails"));
        return None;
    }
    log(format!("showcmd {id} = {v}"));
    Some(v)
}

pub fn post(id: usize, msg: u32, w: usize, at: (i16, i16)) {
    if on(id).is_some() {
        log(format!("post {id} {msg:#x} {} at {at:?}", w as isize));
    }
}

pub fn send(id: usize, msg: u32, w: usize, l: isize) -> isize {
    if on(id).is_none() {
        return 0;
    }
    log(format!("send {id} {msg:#x} {} {l}", w as isize));
    deliver(id, msg, w, l)
}

/// What the system does with a message for a window.
pub fn deliver(id: usize, msg: u32, w: usize, l: isize) -> isize {
    let Some(parent) = sim(|s| s.windows.get(&id).map(|w| w.parent)) else { return 0 };
    if parent == 0 {
        return send_to_parent(id, msg, w, l);
    }
    let proc = sim(|s| s.class.unwrap());
    let reading = sim(|s| std::mem::replace(&mut s.reading, msg == 0x84 || msg == 0xA1));
    let r = unsafe { proc(HWND(pointer(id)), msg, WPARAM(w), LPARAM(l)) }.0;
    sim(|s| s.reading = reading);
    r
}

pub fn rgn(r: [i32; 4]) -> usize {
    if sim(|s| s.dead || s.inert) {
        return sim(|s| {
            s.muted_region += 1;
            MUTED + s.muted_region
        });
    }
    let fail = call(false).unwrap_or(false);
    if fail {
        log(format!("rgn {r:?} fails"));
        return 0;
    }
    let id = sim(|s| {
        s.last_region += 1;
        s.regions.insert(s.last_region, ());
        s.last_region
    });
    log(format!("rgn {r:?} = {id}"));
    id
}

pub fn diff(a: usize, b: usize) -> bool {
    if a < MUTED {
        call(false);
        log(format!("diff {a} {b}"));
    }
    true
}

pub fn set_rgn(id: usize, rgn: usize) -> bool {
    if rgn >= MUTED {
        return false;
    }
    let Some(fail) = on(id) else { return false };
    log(format!("setrgn {id} {rgn}{}", if fail { " fails" } else { "" }));
    if !fail {
        sim(|s| {
            let old = std::mem::replace(&mut s.windows.get_mut(&id).unwrap().region, rgn);
            s.regions.remove(&old);
        });
    }
    !fail
}

pub fn delete(rgn: usize) {
    if rgn >= MUTED {
        return;
    }
    call(false);
    log(format!("delete {rgn}"));
    assert!(sim(|s| s.regions.remove(&rgn)).is_some(), "a region is deleted twice");
}

pub fn dpi(id: usize) -> u32 {
    let gone = !alive(id);
    sim(|s| s.dead = gone);
    if gone {
        return 96;
    }
    if on(id).is_none() {
        return 96;
    }
    let v = sim(|s| s.windows[&id].dpi);
    log(format!("dpi {id} = {v}"));
    v
}

pub fn metrics(index: i32, dpi: u32) -> i32 {
    if sim(|s| s.dead) {
        return 0;
    }
    call(false);
    let frame = sim(|s| s.windows.values().next().map_or((4, 4), |w| w.frame));
    let base = if index == 32 { frame.0 } else { frame.1 };
    let v = base * dpi as i32 / 96;
    log(format!("metrics {index} {dpi} = {v}"));
    v
}

// What scripts do to a window of the application.

pub fn new_window(at: (i32, i32), size: (i32, i32), style: isize, dpi: u32, frame: (i32, i32)) -> usize {
    sim(|s| {
        s.last_window += 1;
        let w = Window { parent: 0, style, at, size, show: 1, dpi, frame, user_data: 0, region: 0,
                         subclass: None, linked: true };
        s.windows.insert(s.last_window, w);
        s.last_window
    })
}

pub fn change(id: usize, size: (i32, i32), show: u32, style: isize, dpi: u32) {
    if !alive(id) {
        return;
    }
    let child = drag_window(id);
    sim(|s| {
        for id in [id, child] {
            if let Some(w) = s.windows.get_mut(&id) {
                w.dpi = dpi;
            }
        }
        let w = s.windows.get_mut(&id).unwrap();
        (w.size, w.show, w.style) = (size, show, style);
    });
    send_to_parent(id, 5, 0, 0);
}

pub fn child_of(id: usize) -> usize {
    drag_window(id)
}

pub fn is_open(id: usize) -> bool {
    sim(|s| s.windows.get(&id).is_some_and(|w| w.linked))
}
