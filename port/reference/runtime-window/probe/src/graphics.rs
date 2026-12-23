// SPDX-License-Identifier: Apache-2.0 OR MIT
use super::*;
use tauri_runtime::{Icon, ProgressBarState, ProgressBarStatus};
use tauri_utils::config::Color;
#[link(name = "user32")]
extern "system" {
    fn SendMessageW(h: isize, msg: u32, w: usize, l: isize) -> isize;
    fn GetDC(h: isize) -> isize;
    fn ReleaseDC(h: isize, dc: isize) -> i32;
}
#[link(name = "gdi32")]
extern "system" {
    fn GetPixel(dc: isize, x: i32, y: i32) -> u32;
}
fn icon(r: u8) -> Icon<'static> {
    Icon {
        rgba: Cow::Owned([r, 10, 32, 255].repeat(256)),
        width: 16,
        height: 16,
    }
}
pub(super) fn step(rec: &Recorder, handle: &WryHandle<String>) {
    rec.cut("Windows graphics");
    let ok = |name: &str, r: Result<()>| rec.fact(name, r.map(|()| "ok"));
    let builder = WindowBuilderWrapper::new()
        .title("Paint")
        .inner_size(220., 160.)
        .transparent(true)
        .background_color(Color(17, 34, 51, 255))
        .icon(icon(1))
        .unwrap();
    let (tx, rx) = std::sync::mpsc::channel();
    let window = handle
        .create_window(
            PendingWindow::new(builder, "paint").unwrap(),
            Some(move |raw: RawWindow| tx.send(raw.hwnd).unwrap()),
        )
        .unwrap();
    let h = rx.recv().unwrap();
    rec.settle(None);
    let get_icon = |kind| unsafe { SendMessageW(h, 0x7f, kind, 0) };
    let first = get_icon(0);
    rec.fact("small", Ok(first != 0));
    rec.fact("big", Ok(get_icon(1) != 0));
    let d = window.dispatcher;
    ok("replace", d.set_icon(icon(2)));
    rec.fact(
        "overlay accepted",
        Ok(d.set_overlay_icon(Some(icon(3))).is_ok()),
    );
    let progress = |status, value| ProgressBarState {
        status: Some(status),
        progress: value,
        desktop_filename: None,
    };
    rec.fact(
        "progress accepted",
        Ok(
            d.set_progress_bar(progress(ProgressBarStatus::Normal, Some(125)))
                .is_ok(),
        ),
    );
    ok("resize", d.set_size(LogicalSize::new(340., 260.).into()));
    rec.settle(None);
    let second = get_icon(0);
    rec.fact("replaced", Ok(second != 0 && second != first));
    let pixel = unsafe {
        let dc = GetDC(h);
        assert_ne!(dc, 0);
        let p = GetPixel(dc, 250, 180);
        ReleaseDC(h, dc);
        p
    };
    rec.fact("pixel", Ok(pixel));
    ok(
        "clear progress",
        d.set_progress_bar(progress(ProgressBarStatus::None, None)),
    );
    ok("clear overlay", d.set_overlay_icon(None));
    ok("destroy paint", d.destroy());
    rec.settle(Some(("ExitRequested", Value::Null)));
}
