// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Adapted from tauri-runtime-wry 2.12.5, src/lib.rs (WindowBuilderWrapper).

use serde_json::{Map, Value, json};
use tauri_runtime::{
  Icon, Result,
  dpi::{PixelUnit, Size},
  window::{WindowBuilder, WindowBuilderBase, WindowSizeConstraints},
};
#[cfg(target_os = "macos")]
use tauri_utils::TitleBarStyle;
use tauri_utils::{
  Theme,
  config::{Color, PreventOverflowConfig, WindowConfig},
};

pub type RawIcon = (Vec<u8>, u32, u32);

/// Window attributes, kept as the JSON the host's `create_window` receives.
#[derive(Debug, Clone, Default)]
pub struct WindowBuilderWrapper {
  /// Fields of Go `core.WindowOptions`.
  options: Map<String, Value>,
  /// Per-window switches the host applies right after creation.
  flags: Map<String, Value>,
  position: Option<(f64, f64)>,
  maximized: bool,
  icon: Option<RawIcon>,
  theme: Option<Theme>,
  /// Requested attributes the host has no equivalent for.
  ignored: Vec<&'static str>,
}

pub fn hex(color: Color) -> String {
  let Color(r, g, b, a) = color;
  format!("#{r:02x}{g:02x}{b:02x}{a:02x}")
}

impl WindowBuilderWrapper {
  fn set(mut self, key: &str, value: impl Into<Value>) -> Self {
    self.options.insert(key.into(), value.into());
    self
  }

  /// Records a switch only when it differs from the native default.
  fn flag(mut self, key: &str, value: bool, default: bool) -> Self {
    self.flags.remove(key);
    if value != default {
      self.flags.insert(key.into(), value.into());
    }
    self
  }

  fn ignore(mut self, requested: bool, name: &'static str) -> Self {
    self.ignored.retain(|n| *n != name);
    if requested {
      self.ignored.push(name);
    }
    self
  }

  pub fn ignored(&self) -> &[&'static str] {
    &self.ignored
  }

  pub fn icon_ref(&self) -> Option<&RawIcon> {
    self.icon.as_ref()
  }

  pub fn into_json(mut self, label: &str) -> Value {
    self.options.insert("label".into(), label.into());
    json!({
      "options": self.options,
      "flags": self.flags,
      "position": self.position.map(|(x, y)| json!({ "x": x, "y": y })),
      "maximized": self.maximized,
    })
  }
}

impl WindowBuilderBase for WindowBuilderWrapper {}

impl WindowBuilder for WindowBuilderWrapper {
  fn new() -> Self {
    // tao's defaults, spelled out because Go's zero values differ.
    Self::default()
      .set("resizable", true)
      .inner_size(800., 600.)
      .title("Tauri App")
  }

  fn with_config(config: &WindowConfig) -> Self {
    let mut window = Self::new();

    #[cfg(target_os = "macos")]
    {
      window = window
        .hidden_title(config.hidden_title)
        .title_bar_style(config.title_bar_style);
      if let Some(identifier) = &config.tabbing_identifier {
        window = window.tabbing_identifier(identifier);
      }
      if let Some(position) = &config.traffic_light_position {
        window = window.traffic_light_position(tauri_runtime::dpi::LogicalPosition::new(
          position.x, position.y,
        ));
      }
    }

    window = window
      .inner_size(config.width, config.height)
      .title(config.title.to_string())
      .focused(config.focus)
      .focusable(config.focusable)
      .visible(config.visible)
      .resizable(config.resizable)
      .fullscreen(config.fullscreen)
      .decorations(config.decorations)
      .maximized(config.maximized)
      .always_on_bottom(config.always_on_bottom)
      .always_on_top(config.always_on_top)
      .visible_on_all_workspaces(config.visible_on_all_workspaces)
      .content_protected(config.content_protected)
      .skip_taskbar(config.skip_taskbar)
      .theme(config.theme)
      .no_redirection_bitmap(config.no_redirection_bitmap)
      .closable(config.closable)
      .maximizable(config.maximizable)
      .minimizable(config.minimizable)
      .shadow(config.shadow)
      .transparent(config.transparent);

    let logical = |v: Option<f64>| v.map(|v| tauri_runtime::dpi::LogicalUnit::new(v).into());
    window = window.inner_size_constraints(WindowSizeConstraints {
      min_width: logical(config.min_width),
      min_height: logical(config.min_height),
      max_width: logical(config.max_width),
      max_height: logical(config.max_height),
    });

    if let Some(color) = config.background_color {
      window = window.background_color(color);
    }
    if let (Some(x), Some(y)) = (config.x, config.y) {
      window = window.position(x, y);
    }
    if config.center {
      window = window.center();
    }
    if let Some(window_classname) = &config.window_classname {
      window = window.window_classname(window_classname);
    }
    match &config.prevent_overflow {
      None | Some(PreventOverflowConfig::Enable(false)) => window,
      Some(_) => window.prevent_overflow(),
    }
  }

  fn center(self) -> Self {
    self.set("center", true)
  }

  fn position(mut self, x: f64, y: f64) -> Self {
    self.position = Some((x, y));
    self
  }

  fn inner_size(self, width: f64, height: f64) -> Self {
    self
      .set("width", width.round() as i64)
      .set("height", height.round() as i64)
  }

  fn min_inner_size(self, min_width: f64, min_height: f64) -> Self {
    self
      .set("minWidth", min_width.round() as i64)
      .set("minHeight", min_height.round() as i64)
  }

  fn max_inner_size(self, _max_width: f64, _max_height: f64) -> Self {
    self.ignore(true, "max_inner_size")
  }

  fn inner_size_constraints(self, constraints: WindowSizeConstraints) -> Self {
    let px = |unit: Option<PixelUnit>| match unit {
      Some(PixelUnit::Logical(v)) => v.0,
      // Physical units would need the target monitor's scale before creation.
      Some(PixelUnit::Physical(v)) => v.0.into(),
      None => 0.,
    };
    let max = constraints.max_width.is_some() || constraints.max_height.is_some();
    self
      .min_inner_size(px(constraints.min_width), px(constraints.min_height))
      .ignore(max, "max_inner_size")
  }

  fn prevent_overflow(self) -> Self {
    self.ignore(true, "prevent_overflow")
  }

  fn prevent_overflow_with_margin(self, _margin: Size) -> Self {
    self.ignore(true, "prevent_overflow")
  }

  fn resizable(self, resizable: bool) -> Self {
    self.set("resizable", resizable)
  }

  fn maximizable(self, maximizable: bool) -> Self {
    self.set("maximizable", maximizable)
  }

  fn minimizable(self, minimizable: bool) -> Self {
    self.set("minimizable", minimizable)
  }

  fn closable(self, closable: bool) -> Self {
    self.flag("closable", closable, true)
  }

  fn title<S: Into<String>>(self, title: S) -> Self {
    self.set("title", title.into())
  }

  fn fullscreen(self, fullscreen: bool) -> Self {
    self.set("fullscreen", fullscreen)
  }

  fn focused(self, focused: bool) -> Self {
    self.ignore(!focused, "focused(false)")
  }

  fn focusable(self, focusable: bool) -> Self {
    self.flag("focusable", focusable, true)
  }

  fn maximized(mut self, maximized: bool) -> Self {
    self.maximized = maximized;
    self
  }

  fn visible(self, visible: bool) -> Self {
    self.set("visible", visible)
  }

  fn transparent(self, transparent: bool) -> Self {
    self.set("transparent", transparent)
  }

  fn decorations(self, decorations: bool) -> Self {
    self.set("decorations", decorations)
  }

  fn always_on_bottom(self, always_on_bottom: bool) -> Self {
    self.flag("alwaysOnBottom", always_on_bottom, false)
  }

  fn always_on_top(self, always_on_top: bool) -> Self {
    self.set("alwaysOnTop", always_on_top)
  }

  fn visible_on_all_workspaces(self, visible_on_all_workspaces: bool) -> Self {
    self.flag("visibleOnAllWorkspaces", visible_on_all_workspaces, false)
  }

  fn content_protected(self, protected: bool) -> Self {
    self.flag("contentProtected", protected, false)
  }

  fn icon(mut self, icon: Icon) -> Result<Self> {
    self.icon = Some((icon.rgba.into_owned(), icon.width, icon.height));
    Ok(self)
  }

  fn skip_taskbar(self, skip: bool) -> Self {
    self.set("skipTaskbar", skip)
  }

  fn background_color(self, color: Color) -> Self {
    self.set("backgroundColor", hex(color))
  }

  fn shadow(self, enable: bool) -> Self {
    self.set("shadow", enable)
  }

  #[cfg(windows)]
  fn owner(self, _owner: windows::Win32::Foundation::HWND) -> Self {
    self.ignore(true, "owner")
  }

  #[cfg(windows)]
  fn parent(self, _parent: windows::Win32::Foundation::HWND) -> Self {
    self.ignore(true, "parent")
  }

  #[cfg(target_os = "macos")]
  fn parent(self, _parent: *mut std::ffi::c_void) -> Self {
    self.ignore(true, "parent")
  }

  #[cfg(windows)]
  fn drag_and_drop(self, enabled: bool) -> Self {
    self.set("dragDropEnabled", enabled)
  }

  #[cfg(target_os = "macos")]
  fn title_bar_style(self, style: TitleBarStyle) -> Self {
    self.set(
      "titleBarStyle",
      match style {
        TitleBarStyle::Transparent => "transparent",
        TitleBarStyle::Overlay => "overlay",
        _ => "",
      },
    )
  }

  #[cfg(target_os = "macos")]
  fn traffic_light_position<P: Into<tauri_runtime::dpi::Position>>(self, position: P) -> Self {
    let position = position.into().to_logical::<f64>(1.);
    self.set(
      "trafficLightPosition",
      json!({ "x": position.x, "y": position.y }),
    )
  }

  #[cfg(target_os = "macos")]
  fn hidden_title(self, hidden: bool) -> Self {
    self.set("hiddenTitle", hidden)
  }

  #[cfg(target_os = "macos")]
  fn tabbing_identifier(self, _identifier: &str) -> Self {
    self.ignore(true, "tabbing_identifier")
  }

  fn theme(mut self, theme: Option<Theme>) -> Self {
    self.theme = theme;
    self.set(
      "theme",
      match theme {
        None => "",
        Some(Theme::Dark) => "dark",
        Some(_) => "light",
      },
    )
  }

  fn has_icon(&self) -> bool {
    self.icon.is_some()
  }

  fn get_theme(&self) -> Option<Theme> {
    self.theme
  }

  fn window_classname<S: Into<String>>(self, _window_classname: S) -> Self {
    self.ignore(cfg!(windows), "window_classname")
  }

  fn no_redirection_bitmap(self, enable: bool) -> Self {
    self.ignore(cfg!(windows) && enable, "no_redirection_bitmap")
  }
}
