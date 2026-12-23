use serde_json::json;
use tray_icon::dpi::{PhysicalPosition, PhysicalSize};
use tray_icon::{MouseButton, MouseButtonState, Rect, TrayIconEvent, TrayIconId};

fn main() {
    let events = vec![
        TrayIconEvent::Click {
            id: TrayIconId::new("id"),
            position: PhysicalPosition::new(0.0, 0.0),
            rect: Rect::default(),
            button: MouseButton::Left,
            button_state: MouseButtonState::Down,
        },
        TrayIconEvent::DoubleClick {
            id: TrayIconId::new("dc"),
            position: PhysicalPosition::new(12.25, 34.5),
            rect: Rect {
                size: PhysicalSize::new(18, 20),
                position: PhysicalPosition::new(-5.5, 2.0),
            },
            button: MouseButton::Right,
        },
        TrayIconEvent::Enter {
            id: TrayIconId::new("en"),
            position: PhysicalPosition::new(1.0, 2.0),
            rect: Rect::default(),
        },
        TrayIconEvent::Move {
            id: TrayIconId::new("mv"),
            position: PhysicalPosition::new(3.0, 4.0),
            rect: Rect::default(),
        },
        TrayIconEvent::Leave {
            id: TrayIconId::new("lv"),
            position: PhysicalPosition::new(5.0, 6.0),
            rect: Rect::default(),
        },
    ];

    let bad4 = tray_icon::Icon::from_rgba(vec![1, 2, 3], 1, 1)
        .err()
        .unwrap()
        .to_string();
    let bad_dim = tray_icon::Icon::from_rgba(vec![1, 2, 3, 4], 2, 2)
        .err()
        .unwrap()
        .to_string();

    let reject_inputs = vec![
        r#"{}"#,
        r#"{"type":"Click","id":"x","position":{"x":0,"y":0},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}},"button":"Left"}"#,
        r#"{"type":"Click","id":"x","position":{"x":0,"y":0},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}},"button":"Bad","buttonState":"Up"}"#,
        r#"{"type":"DoubleClick","id":"x","position":{"x":0,"y":0},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}}}"#,
        r#"{"type":"Unknown","id":"x","position":{"x":0,"y":0},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}}}"#,
        r#"{"type":"Enter","id":"x","position":{},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}}}"#,
        r#"{"type":"Enter","id":"x","position":{"X":1,"Y":2},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}}}"#,
        r#"{"type":"Enter","id":"x","position":{"x":1,"y":2},"rect":{"size":{"width":0},"position":{"x":0,"y":0}}}"#,
        r#"{"type":"Enter","id":"x","position":{"x":1,"y":2},"rect":{"size":{"Width":0,"Height":0},"position":{"x":0,"y":0}}}"#,
        r#"{"type":"Enter","id":"x","position":{"x":null,"y":2},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}}}"#,
        r#"{"type":"Enter","id":"x","position":{"x":1,"y":2},"rect":{"size":{"width":0,"height":0}}}"#,
        r#"{"type":"Enter","id":"x","position":{"x":1,"y":2},"rect":{"position":{"x":0,"y":0}}}"#,
        r#"{"type":"Enter","id":"x","position":{"x":1,"y":2},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}},"extra":1}"#,
    ];
    let reject_results: Vec<_> = reject_inputs
        .iter()
        .map(|s| {
            let err = serde_json::from_str::<TrayIconEvent>(s)
                .err()
                .map(|e| e.to_string());
            json!({ "input": s, "error": err })
        })
        .collect();

    let out = json!({
        "events": events,
        "badIconErrors": [bad4, bad_dim],
        "rejectCases": reject_results,
    });
    println!("{}", serde_json::to_string_pretty(&out).unwrap());
}
