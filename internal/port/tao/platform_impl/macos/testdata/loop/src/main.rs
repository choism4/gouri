// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
use std::{
    thread,
    time::{Duration, Instant},
};
use tao::{
    event::{Event, StartCause, WindowEvent},
    event_loop::{ControlFlow, EventLoopBuilder},
    platform::run_return::EventLoopExtRunReturn,
    window::WindowBuilder,
};

fn main() {
    assert_eq!(std::env::var("GITHUB_ACTIONS").as_deref(), Ok("true"));
    let mut el = EventLoopBuilder::<u8>::with_user_event().build();
    let mut window = Some(WindowBuilder::new().with_visible(false).build(&el).unwrap());
    let mut proxy = Some(el.create_proxy());
    let mut stage = 0;
    let code = el.run_return(|event, _, flow| match event {
        Event::NewEvents(StartCause::Init) => {
            println!("init");
            *flow = ControlFlow::Wait;
        }
        Event::RedrawEventsCleared if stage == 0 => {
            println!("wait");
            stage = 1;
            let tx = proxy.take().unwrap();
            thread::spawn(move || {
                thread::sleep(Duration::from_millis(100));
                tx.send_event(7).unwrap();
            });
        }
        Event::NewEvents(StartCause::WaitCancelled {
            requested_resume: None,
            ..
        }) if stage == 1 => {
            println!("wait-cancelled");
            stage = 2;
        }
        Event::UserEvent(7) => {
            assert_eq!(stage, 2);
            println!("user 7");
            *flow = ControlFlow::WaitUntil(Instant::now() + Duration::from_millis(150));
            stage = 3;
        }
        Event::NewEvents(StartCause::ResumeTimeReached { .. }) if stage == 3 => {
            println!("deadline");
            *flow = ControlFlow::Poll;
            window.as_ref().unwrap().request_redraw();
            stage = 4;
        }
        Event::MainEventsCleared if stage == 4 => {
            println!("main-cleared");
            stage = 5;
        }
        Event::RedrawRequested(_) if stage == 5 => {
            println!("redraw");
            drop(window.take());
            stage = 6;
        }
        Event::RedrawEventsCleared if stage == 6 => {
            println!("redraw-cleared");
            stage = 7;
        }
        Event::WindowEvent {
            event: WindowEvent::Destroyed,
            ..
        } => {
            assert_eq!(stage, 7);
            println!("destroyed");
            *flow = ControlFlow::ExitWithCode(23);
            stage = 8;
        }
        Event::LoopDestroyed => {
            assert_eq!(stage, 8);
            println!("loop-destroyed");
            stage = 9;
        }
        _ => (),
    });
    assert_eq!(stage, 9);
    assert_eq!(code, 23);
    println!("return {code}");
}
