// Harness for the unedited view.rs methods extracted by the keyboard probe.
// Inputs are scripted NSTextInputClient calls. Neither an NSWindow nor a
// selected input method is needed.
use crate::{
    event::{ElementState, Event, KeyEvent},
    keyboard::{Key, KeyCode, ModifiersState},
    platform_impl::platform::event::{
        code_to_key, create_key_event, event_mods, get_scancode, EventWrapper,
    },
};
use objc2::{
    rc::Retained,
    runtime::{AnyObject, Sel},
    AllocAnyThread,
};
use objc2_app_kit::{NSEvent, NSEventModifierFlags};
use objc2_foundation::{NSArray, NSAttributedString, NSMutableAttributedString, NSRange, NSString};
use std::{
    cell::{Cell, RefCell},
    collections::{HashSet, VecDeque},
};

#[derive(Debug, Clone, Copy)]
pub struct WindowId(());
const DEVICE_ID: () = ();
fn get_window_id(_: &()) {}
struct WeakWindow;
impl WeakWindow {
    fn load(&self) -> Option<()> {
        Some(())
    }
}
mod util {
    pub const EMPTY_RANGE: super::NSRange = super::NSRange::new(isize::MAX as usize, 0);
}

#[derive(Debug)]
pub enum WindowEvent {
    ReceivedImeText(String),
    KeyboardInput {
        device_id: (),
        event: KeyEvent,
        is_synthetic: bool,
    },
    ModifiersChanged(ModifiersState),
}
struct AppState;
impl AppState {
    fn queue_event(w: EventWrapper) {
        let EventWrapper::StaticEvent(Event::WindowEvent { event, .. }) = w else {
            panic!()
        };
        match event {
            WindowEvent::ReceivedImeText(s) => print!(" ime={s}"),
            WindowEvent::KeyboardInput { event: k, .. } => print!(
                " {:?}/{}/{}/{}",
                k.state,
                k.repeat,
                matches!(k.logical_key, Key::Dead(_)),
                k.text.unwrap_or("-")
            ),
            WindowEvent::ModifiersChanged(m) => print!(" mods={}", m.bits()),
        }
    }
}
struct ViewState {
    ns_window: WeakWindow,
    marked_text: RefCell<Retained<NSMutableAttributedString>>,
    in_ime_preedit: Cell<bool>,
    key_triggered_ime: Cell<bool>,
    is_key_down: Cell<bool>,
    modifiers: Cell<ModifiersState>,
    phys_modifiers: RefCell<HashSet<KeyCode>>,
}
struct ScriptView(ViewState, Cell<&'static str>);
impl ScriptView {
    fn ivars(&self) -> &ViewState {
        &self.0
    }
    fn inputContext(&self) -> Option<&Self> {
        Some(self)
    }
    fn discardMarkedText(&self) {
        print!(" discard")
    }
    fn unmarkText(&self) {
        self.unmark_text()
    }
    fn interpretKeyEvents(&self, _: &NSArray<NSEvent>) {
        print!(" interpret");
        for action in self.1.get().split(',') {
            let (kind, text) = action.split_once('=').unwrap_or((action, ""));
            let s = NSString::from_str(text);
            match kind {
                "m" => self.set_marked_text(&s, util::EMPTY_RANGE, util::EMPTY_RANGE),
                "i" => self.insert_text(&s, util::EMPTY_RANGE),
                "u" => self.unmark_text(),
                "cmd" => self.do_command_by_selector(objc2::sel!(insertNewline:)),
                "-" => (),
                _ => panic!(),
            }
        }
    }
}
include!(concat!(env!("OUT_DIR"), "/script_view.rs"));

pub fn run() {
    let _mtm = objc2_foundation::MainThreadMarker::new().unwrap();
    objc2::rc::autoreleasepool(|_| {
        let mut view = None;
        for row in include_str!("input.tsv").lines() {
            if row.starts_with('#') {
                view = Some(ScriptView(
                    ViewState {
                        ns_window: WeakWindow,
                        marked_text: RefCell::new(NSMutableAttributedString::new()),
                        in_ime_preedit: Cell::new(false),
                        key_triggered_ime: Cell::new(false),
                        is_key_down: Cell::new(false),
                        modifiers: Cell::new(ModifiersState::empty()),
                        phys_modifiers: RefCell::new(HashSet::new()),
                    },
                    Cell::new(""),
                ));
                println!("{row}");
                continue;
            }
            let v = view.as_ref().unwrap();
            let cols: Vec<_> = row.split('\t').collect();
            v.1.set(cols[3]);
            let flags = if cols[0] == "shift" {
                NSEventModifierFlags::Shift
            } else {
                NSEventModifierFlags::empty()
            };
            let e = crate::make_ns_event(
                cols[1].parse().unwrap(),
                cols[2],
                cols[2],
                flags,
                cols[0] == "repeat",
            );
            print!("{row}\t");
            match cols[0] {
                "up" => v.key_up(&e),
                "shift" | "release" => v.flags_changed(&e),
                "down" | "repeat" => v.key_down(&e),
                _ => panic!(),
            }
            let r = v.marked_range();
            println!(
                " | {} {} {} {}",
                v.has_marked_text(),
                r.location,
                r.length,
                v.0.in_ime_preedit.get()
            );
        }
    });
}
