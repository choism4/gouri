// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Adapted from tauri-runtime-wry 2.12.5, src/webview.rs (desktop subset).

//! The value `with_webview` hands to the app. `tauri` reads these fields by name.

#[cfg(target_os = "macos")]
pub struct Webview {
  pub webview: *mut std::ffi::c_void,
  pub manager: *mut std::ffi::c_void,
  pub ns_window: *mut std::ffi::c_void,
}

#[cfg(windows)]
pub struct Webview {
  pub controller: webview2_com::Microsoft::Web::WebView2::Win32::ICoreWebView2Controller,
  pub environment: webview2_com::Microsoft::Web::WebView2::Win32::ICoreWebView2Environment,
}
