// SPDX-License-Identifier: Apache-2.0 OR MIT
// Headless boundary recorder. Compile both unmodified tao files, supplying
// only the imports they normally get from the Windows bindings.
#![allow(dead_code, non_snake_case, non_camel_case_types)]
extern crate self as windows;
extern crate self as windows_core;
#[path = "common.rs"]
mod icon;
mod windows_icon;
mod platform_impl {
    pub type PlatformIcon = crate::windows_icon::WinIcon;
    pub mod platform {
        pub mod util {
            pub fn encode_wide(_: &std::path::Path) -> Vec<u16> {
                unreachable!()
            }
            pub fn get_instance_handle() -> usize {
                unreachable!()
            }
        }
    }
}
mod dpi {
    pub struct PhysicalSize<T>(T, T);
    impl From<PhysicalSize<u32>> for (i32, i32) {
        fn from(_: PhysicalSize<u32>) -> Self {
            unreachable!()
        }
    }
}
pub mod core {
    pub struct PCWSTR;
    impl PCWSTR {
        pub fn from_raw(_: *const u16) -> Self {
            Self
        }
    }
}
#[derive(Debug)]
pub struct Owned<T>(T);
impl<T> Owned<T> {
    unsafe fn new(v: T) -> Self {
        Self(v)
    }
}
impl<T> std::ops::Deref for Owned<T> {
    type Target = T;
    fn deref(&self) -> &T {
        &self.0
    }
}
pub mod Win32 {
    pub mod Foundation {
        pub type HWND = usize;
        pub struct LPARAM(pub isize);
        pub struct WPARAM(pub usize);
    }
    pub mod UI {
        pub mod WindowsAndMessaging {
            use crate::Win32::Foundation::*;
            #[derive(Debug, Copy, Clone)]
            pub struct HICON(pub usize);
            pub const ICON_SMALL: u32 = 0;
            pub const ICON_BIG: u32 = 1;
            pub const IMAGE_ICON: u32 = 1;
            pub const LR_DEFAULTSIZE: u32 = 64;
            pub const LR_LOADFROMFILE: u32 = 16;
            pub const WM_SETICON: u32 = 128;
            pub unsafe fn CreateIcon(
                _: Option<usize>,
                w: i32,
                h: i32,
                planes: u8,
                bits: u8,
                mask: *const u8,
                pixels: *const u8,
            ) -> std::io::Result<HICON> {
                assert_eq!((w, h, planes, bits), (1, 1, 1, 32));
                println!(
                    "{} {} {} {} {}",
                    *mask,
                    *pixels,
                    *pixels.add(1),
                    *pixels.add(2),
                    *pixels.add(3)
                );
                Ok(HICON(1))
            }
            pub unsafe fn LoadImageW(
                _: Option<usize>,
                _: crate::core::PCWSTR,
                _: u32,
                _: i32,
                _: i32,
                _: u32,
            ) -> std::io::Result<HICON> {
                unreachable!()
            }
            pub unsafe fn SendMessageW(_: HWND, _: u32, _: Option<WPARAM>, _: Option<LPARAM>) {
                unreachable!()
            }
        }
    }
}
fn main() {
    for a in 0..=255 {
        icon::Icon::from_rgba(vec![1, 2, 3, a], 1, 1).unwrap();
    }
}
