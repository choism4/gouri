// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//! Prints what the unmodified tauri-runtime-wry makes of window builders and converted values. It makes
//! no event loop and no window. One line per case: name, argument and result, with tabs between them.

use tauri_runtime::{
  dpi::{LogicalPosition, LogicalSize, PhysicalSize, PixelUnit, LogicalUnit, PhysicalUnit},
  window::{CursorIcon, WindowBuilder, WindowSizeConstraints},
  DeviceEventFilter, Icon, ProgressBarState, ProgressBarStatus, UserAttentionType,
};
use tauri_runtime_wry::*;
use tauri_utils::{config::{Color, WindowConfig}, Theme};

type B = WindowBuilderWrapper;

fn print(name: &str, argument: &str, result: impl std::fmt::Debug) {
  println!("{name}\t{argument}\t{result:?}");
}

// The state of tao has no Debug.
fn print_progress(argument: &str, state: ProgressBarState) {
  use tao::window::ProgressState::*;
  let state = ProgressBarStateWrapper::from(state).0;
  let name = state.state.map(|s| match s {
    None => "None",
    Normal => "Normal",
    Indeterminate => "Indeterminate",
    Paused => "Paused",
    Error => "Error",
  });
  print("progress", argument, (name, state.progress, state.desktop_filename));
}

fn icon(len: usize, width: u32, height: u32) -> Icon<'static> {
  Icon { rgba: vec![7u8; len].into(), width, height }
}

fn main() {
  print("new", "", B::new());
  let methods: &[(&str, fn(B) -> B)] = &[
    ("center", |b| b.center()),
    ("position", |b| b.position(1.5, -2.0)),
    ("inner_size", |b| b.inner_size(300.0, 200.5)),
    ("min_inner_size", |b| b.min_inner_size(3.0, 4.0)),
    ("max_inner_size", |b| b.max_inner_size(5.0, 6.0)),
    ("min_and_max", |b| b.min_inner_size(3.0, 4.0).max_inner_size(5.0, 6.0)),
    ("constraints", |b| b.inner_size_constraints(WindowSizeConstraints {
      min_width: Some(PixelUnit::Logical(LogicalUnit::new(1.0))),
      min_height: None,
      max_width: Some(PixelUnit::Physical(PhysicalUnit::new(9))),
      max_height: None,
    })),
    ("prevent_overflow", |b| b.prevent_overflow()),
    ("prevent_overflow_with_margin", |b| b.prevent_overflow_with_margin(PhysicalSize::new(7, 8).into())),
    ("resizable", |b| b.resizable(false)),
    ("maximizable", |b| b.maximizable(false)),
    ("minimizable", |b| b.minimizable(false)),
    ("closable", |b| b.closable(false)),
    ("title", |b| b.title("Another")),
    ("fullscreen", |b| b.fullscreen(true)),
    ("fullscreen_off", |b| b.fullscreen(true).fullscreen(false)),
    ("focused", |b| b.focused(false)),
    ("focusable", |b| b.focusable(false)),
    ("maximized", |b| b.maximized(true)),
    ("visible", |b| b.visible(false)),
    #[cfg(not(target_os = "macos"))]
    ("transparent", |b| b.transparent(true)),
    ("decorations", |b| b.decorations(false)),
    ("always_on_bottom", |b| b.always_on_bottom(true)),
    ("always_on_top", |b| b.always_on_top(true)),
    ("visible_on_all_workspaces", |b| b.visible_on_all_workspaces(true)),
    ("content_protected", |b| b.content_protected(true)),
    ("shadow", |b| b.shadow(false)),
    ("skip_taskbar", |b| b.skip_taskbar(true)),
    ("background_color", |b| b.background_color(Color(1, 2, 3, 4))),
    ("theme_dark", |b| b.theme(Some(Theme::Dark))),
    ("theme_light", |b| b.theme(Some(Theme::Light))),
    ("theme_none", |b| b.theme(Some(Theme::Dark)).theme(None)),
    ("window_classname", |b| b.window_classname("Class")),
    ("no_redirection_bitmap", |b| b.no_redirection_bitmap(true)),
    #[cfg(target_os = "macos")]
    ("title_bar_visible", |b| b.title_bar_style(tauri_utils::TitleBarStyle::Visible)),
    #[cfg(target_os = "macos")]
    ("title_bar_transparent", |b| b.title_bar_style(tauri_utils::TitleBarStyle::Transparent)),
    #[cfg(target_os = "macos")]
    ("title_bar_overlay", |b| b.title_bar_style(tauri_utils::TitleBarStyle::Overlay)),
    #[cfg(target_os = "macos")]
    ("traffic_light_position", |b| b.traffic_light_position(LogicalPosition::new(3.0, 4.0))),
    #[cfg(target_os = "macos")]
    ("hidden_title", |b| b.hidden_title(true)),
    #[cfg(target_os = "macos")]
    ("tabbing_identifier", |b| b.tabbing_identifier("tabs")),
  ];
  for (name, method) in methods {
    print("method", name, method(B::new()));
  }
  let themes = [B::new().get_theme(), B::new().theme(Some(Theme::Dark)).get_theme(), B::new().theme(Some(Theme::Light)).get_theme()];
  print("get_theme", "", themes);
  let with_icon = B::new().icon(icon(4, 1, 1)).unwrap();
  print("has_icon", "", (B::new().has_icon(), with_icon.has_icon()));

  // Each line is read as the window of a configuration.
  for config in include_str!("../configs.txt").lines() {
    let parsed: WindowConfig = serde_json::from_str(config).unwrap();
    print("config", config, B::with_config(&parsed));
  }

  for (len, width, height) in [(4, 1, 1), (3, 1, 1), (8, 1, 1), (0, 0, 0), (0, 0, 1), (16, 4, 1)] {
    let result = TaoIcon::try_from(icon(len, width, height)).map(|_| "icon").map_err(|e| e.to_string());
    print("icon", &format!("{len} {width} {height}"), result);
  }
  use CursorIcon::*;
  let cursors = [
    Default, Crosshair, Hand, Arrow, Move, Text, Wait, Help, Progress, NotAllowed, ContextMenu, Cell, VerticalText,
    Alias, Copy, NoDrop, Grab, Grabbing, AllScroll, ZoomIn, ZoomOut, EResize, NResize, NeResize, NwResize, SResize,
    SeResize, SwResize, WResize, EwResize, NsResize, NeswResize, NwseResize, ColResize, RowResize,
  ];
  for (i, cursor) in cursors.into_iter().enumerate() {
    print("cursor", &i.to_string(), CursorIconWrapper::from(cursor).0);
  }
  for (i, status) in [ProgressBarStatus::None, ProgressBarStatus::Normal, ProgressBarStatus::Indeterminate,
    ProgressBarStatus::Paused, ProgressBarStatus::Error].into_iter().enumerate() {
    print_progress(&i.to_string(), ProgressBarState {
      status: Some(status), progress: Some(40), desktop_filename: Some("x".into()),
    });
  }
  print_progress("", ProgressBarState { status: None, progress: None, desktop_filename: None });
  for (i, kind) in [UserAttentionType::Critical, UserAttentionType::Informational].into_iter().enumerate() {
    print("attention", &i.to_string(), UserAttentionTypeWrapper::from(kind).0);
  }
  for (i, filter) in [DeviceEventFilter::Always, DeviceEventFilter::Unfocused, DeviceEventFilter::Never].into_iter().enumerate() {
    print("device", &i.to_string(), DeviceEventFilterWrapper::from(filter).0);
  }
  print("theme", "", (map_theme(&tao::window::Theme::Light), map_theme(&tao::window::Theme::Dark)));
  let rect = tauri_runtime::dpi::Rect { position: LogicalPosition::new(1.0, 2.0).into(), size: LogicalSize::new(3.0, 4.0).into() };
  print("rect", "", RectWrapper::from(rect).0);
}
