// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
use tao::{
    event::Event,
    event_loop::{ControlFlow, EventLoop},
    platform::{
        run_return::EventLoopExtRunReturn,
        unix::{WindowBuilderExtUnix, WindowExtUnix},
    },
    window::{Window, WindowBuilder},
};

fn snapshot(w: &Window) {
    println!(
        "{} {} {} {} {} {} {}",
        w.title(),
        w.is_visible(),
        w.is_decorated(),
        w.is_closable(),
        w.is_minimizable(),
        w.is_maximizable(),
        w.default_vbox().is_some()
    );
}
fn main() {
    assert_eq!(std::env::var("GITHUB_ACTIONS").as_deref(), Ok("true"));
    let mut l = EventLoop::new();
    let w = WindowBuilder::new()
        .with_default_vbox(false)
        .with_title("first")
        .with_visible(false)
        .build(&l)
        .unwrap();
    snapshot(&w);
    w.set_title("next");
    w.set_decorations(false);
    w.set_closable(false);
    w.set_visible(true);
    let mut ready = false;
    let result = l.run_return(|event, _, flow| {
        if let Event::MainEventsCleared = event {
            if w.title() == "next" && w.is_visible() && !w.is_decorated() && !w.is_closable() {
                snapshot(&w);
                ready = true;
                *flow = ControlFlow::ExitWithCode(7);
            }
        }
    });
    assert!(ready);
    println!("exit {result}");
}
