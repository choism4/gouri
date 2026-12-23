//! Public names `tauri` takes from tauri-runtime-wry for its tao escape hatches.
//! There is no tao here, so these types exist but none can be constructed: code
//! that uses them stops compiling instead of silently opening a second event loop.

use std::{convert::Infallible, marker::PhantomData};

use tauri_runtime::{UserEvent, window::WindowId};

/// Stand-in for `tao::window::Window`.
pub struct Window(#[allow(dead_code)] Infallible);
/// Stand-in for `tao::window::WindowBuilder`.
pub struct TaoWindowBuilder(#[allow(dead_code)] Infallible);
/// Stand-in for `tao::window::WindowId`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub struct TaoWindowId(pub(crate) Infallible);
/// Stand-in for tauri-runtime-wry's window message enum.
pub struct WindowMessage(#[allow(dead_code)] Infallible);

#[non_exhaustive]
pub enum Message<T: 'static> {
  Window(WindowId, WindowMessage),
  UserEvent(T),
}

/// Argument of [`PluginBuilder::build`]; never handed out.
pub struct Context<T: UserEvent>(#[allow(dead_code)] Infallible, PhantomData<T>);

/// tauri-runtime-wry plugins observe raw tao events, which do not exist here.
pub trait PluginBuilder<T: UserEvent> {
  type Plugin: Plugin<T>;
  fn build(self, context: Context<T>) -> Self::Plugin;
}

pub trait Plugin<T: UserEvent> {}
