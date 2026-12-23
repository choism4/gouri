// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
#![allow(dead_code)]
use std::{
    cell::RefCell,
    collections::VecDeque,
    marker::PhantomData,
    rc::Rc,
    sync::atomic::{AtomicBool, Ordering},
    time::Instant,
};
enum WindowEdge {
    NorthWest,
    North,
    NorthEast,
    West,
    East,
    SouthWest,
    South,
    SouthEast,
}
struct MainContext;
impl MainContext {
    fn default() -> Self {
        Self
    }
    fn with_thread_default<F: FnOnce() -> i32>(&self, f: F) -> Result<i32, ()> {
        Ok(f())
    }
}
mod gtk {
    pub fn main_iteration_do(block: bool) {
        assert!(!block);
        print!(" iter");
    }
}
struct App;
impl App {
    fn activate(&self) {}
    fn is_remote(&self) -> bool {
        false
    }
}
struct Target {
    app: App,
}
struct RootELW<T> {
    p: Target,
    marker: PhantomData<T>,
}
struct Queue<T>(RefCell<VecDeque<T>>);
impl<T> Queue<T> {
    fn is_empty(&self) -> bool {
        self.0.borrow().is_empty()
    }
    fn try_recv(&self) -> Result<T, ()> {
        self.0.borrow_mut().pop_front().ok_or(())
    }
}
enum StartCause {
    Init,
    Poll,
    WaitCancelled {
        start: Instant,
        requested_resume: Option<Instant>,
    },
    ResumeTimeReached {
        start: Instant,
        requested_resume: Instant,
    },
}
struct RootWindowId(u32);
enum Event<'a, T> {
    NewEvents(StartCause),
    UserEvent(T),
    MainEventsCleared,
    RedrawRequested(RootWindowId),
    RedrawEventsCleared,
    LoopDestroyed,
    Marker(&'a ()),
}
#[derive(Default)]
enum ControlFlow {
    #[default]
    Poll,
    Wait,
    WaitUntil(Instant),
    ExitWithCode(i32),
}
struct EventLoop<T: 'static> {
    window_target: RootELW<T>,
    events: Queue<Event<'static, T>>,
    draws: Queue<u32>,
    run_device_thread: Option<Rc<AtomicBool>>,
}
fn main() {
    cursors();
    for scale in [1, 2, 3] {
        for x in [-1, 0, 4, 5, 9, 10, 15, 50, 85, 90, 95, 99, 101] {
            for y in [-1, 0, 4, 5, 10, 20, 35, 40, 45, 51] {
                print!("edge {scale} {x} {y} ");
                match hit_test((0, 0, 100, 50), x, y, 5 * scale, 5 * scale) {
                    Some(d) => println!("{} {}", d.to_cursor_str(), d.to_gtk_edge() as i32),
                    None => println!("none -1"),
                }
            }
        }
    }
    // A user event precedes the activation notification. Both draws are pending.
    let mut l = EventLoop {
        window_target: RootELW {
            p: Target { app: App },
            marker: PhantomData,
        },
        events: Queue(RefCell::new(VecDeque::from([
            Event::UserEvent(123),
            Event::NewEvents(StartCause::Init),
        ]))),
        draws: Queue(RefCell::new(VecDeque::from([8, 9]))),
        run_device_thread: None,
    };
    print!("loop");
    let result = l.run_return(|e, _, flow| match e {
        Event::NewEvents(StartCause::Poll) => print!(" poll"),
        Event::NewEvents(StartCause::Init) => print!(" init"),
        Event::UserEvent(v) => print!(" user{v}"),
        Event::MainEventsCleared => print!(" main"),
        Event::RedrawRequested(id) => {
            print!(" draw{}", id.0);
            *flow = ControlFlow::ExitWithCode(42)
        }
        Event::RedrawEventsCleared => print!(" cleared"),
        Event::LoopDestroyed => {
            print!(" end");
            *flow = ControlFlow::ExitWithCode(3)
        }
        _ => panic!(),
    });
    println!(" {result}");
}
