// A stand-in for the windows crate: what src/undecorated_resizing.rs uses of it, on a small
// simulated window system that writes down every call. The signatures, and what becomes a
// Result, are those of windows 0.62.2, which the crate depends on. The simulation is the
// same as fakeResizeSys in undecorated_resizing_test.go.

pub mod sim;

pub mod core {
    use std::ffi::c_void;

    #[derive(Debug)]
    pub struct Error;
    pub type Result<T> = std::result::Result<T, Error>;

    #[derive(Clone, Copy, PartialEq, Eq, Debug)]
    pub struct PCWSTR(pub *const u16);
    impl PCWSTR {
        pub const fn null() -> Self {
            PCWSTR(std::ptr::null())
        }
    }

    // GetModuleHandleW takes a PCWSTR or None, as Param allows in the real crate.
    pub trait Param {
        fn is_null(&self) -> bool;
    }
    impl Param for PCWSTR {
        fn is_null(&self) -> bool {
            self.0.is_null()
        }
    }
    impl Param for Option<&PCWSTR> {
        fn is_null(&self) -> bool {
            self.is_none()
        }
    }

    pub trait Free {
        /// # Safety
        /// As in windows-core.
        unsafe fn free(&mut self);
    }

    pub struct Owned<T: Free>(T);
    impl<T: Free> Owned<T> {
        /// # Safety
        /// As in windows-core.
        pub unsafe fn new(x: T) -> Self {
            Self(x)
        }
    }
    impl<T: Free> Drop for Owned<T> {
        fn drop(&mut self) {
            unsafe { self.0.free() };
        }
    }
    impl<T: Free> std::ops::Deref for Owned<T> {
        type Target = T;
        fn deref(&self) -> &T {
            &self.0
        }
    }

    pub const fn widen<const N: usize>(s: &str) -> [u16; N] {
        let bytes = s.as_bytes();
        let mut out = [0; N];
        let mut i = 0;
        while i < bytes.len() {
            out[i] = bytes[i] as u16;
            i += 1;
        }
        out
    }

    #[macro_export]
    macro_rules! w {
        ($s:literal) => {{
            const WIDE: [u16; $s.len() + 1] = $crate::core::widen($s);
            $crate::core::PCWSTR(WIDE.as_ptr())
        }};
    }
    pub use w;

    pub(crate) fn text(s: PCWSTR) -> String {
        let mut units = vec![];
        let mut p = s.0;
        unsafe {
            while *p != 0 {
                units.push(*p);
                p = p.add(1);
            }
        }
        String::from_utf16(&units).unwrap()
    }

    pub(crate) fn pointer(id: usize) -> *mut c_void {
        id as *mut c_void
    }
}

pub mod Win32 {
    pub mod Foundation {
        macro_rules! handles {
            ($($name:ident)*) => {$(
                #[derive(Clone, Copy, PartialEq, Eq, Debug)]
                #[repr(transparent)]
                pub struct $name(pub *mut std::ffi::c_void);
                impl Default for $name {
                    fn default() -> Self {
                        Self(std::ptr::null_mut())
                    }
                }
            )*};
        }
        pub(crate) use handles;
        handles!(HWND HINSTANCE HMODULE);

        #[derive(Clone, Copy, PartialEq, Eq, Debug, Default)]
        #[repr(transparent)]
        pub struct WPARAM(pub usize);
        #[derive(Clone, Copy, PartialEq, Eq, Debug, Default)]
        #[repr(transparent)]
        pub struct LPARAM(pub isize);
        #[derive(Clone, Copy, PartialEq, Eq, Debug, Default)]
        #[repr(transparent)]
        pub struct LRESULT(pub isize);

        #[repr(C)]
        #[derive(Clone, Copy, PartialEq, Eq, Debug, Default)]
        pub struct RECT {
            pub left: i32,
            pub top: i32,
            pub right: i32,
            pub bottom: i32,
        }
        #[repr(C)]
        #[derive(Clone, Copy, PartialEq, Eq, Debug, Default)]
        pub struct POINTS {
            pub x: i16,
            pub y: i16,
        }
    }

    pub mod System {
        pub mod LibraryLoader {
            use super::super::Foundation::HMODULE;
            use crate::core::*;
            use crate::sim;

            /// # Safety
            /// None needed.
            pub unsafe fn GetModuleHandleW<P: Param>(name: P) -> Result<HMODULE> {
                assert!(name.is_null());
                sim::module().then_some(HMODULE(pointer(sim::INSTANCE))).ok_or(Error)
            }
        }
    }

    pub mod Graphics {
        pub mod Gdi {
            use super::super::Foundation::*;
            use crate::core::*;
            use crate::sim;

            handles!(HRGN HBRUSH);
            impl Free for HRGN {
                unsafe fn free(&mut self) {
                    if !self.0.is_null() {
                        sim::delete(self.0 as usize);
                    }
                }
            }
            #[derive(Clone, Copy, PartialEq, Eq, Debug)]
            pub struct RGN_COMBINE_MODE(pub i32);
            pub const RGN_DIFF: RGN_COMBINE_MODE = RGN_COMBINE_MODE(4);
            #[derive(Clone, Copy, PartialEq, Eq, Debug)]
            pub struct GDI_REGION_TYPE(pub i32);

            /// # Safety
            /// None needed.
            pub unsafe fn CreateRectRgn(x1: i32, y1: i32, x2: i32, y2: i32) -> HRGN {
                HRGN(pointer(sim::rgn([x1, y1, x2, y2])))
            }
            /// # Safety
            /// None needed.
            pub unsafe fn CombineRgn(
                dst: Option<HRGN>,
                a: Option<HRGN>,
                b: Option<HRGN>,
                mode: RGN_COMBINE_MODE,
            ) -> GDI_REGION_TYPE {
                let id = |r: Option<HRGN>| r.unwrap_or_default().0 as usize;
                assert_eq!((id(dst), mode), (id(a), RGN_DIFF));
                GDI_REGION_TYPE(sim::diff(id(a), id(b)) as i32)
            }
            /// # Safety
            /// None needed.
            pub unsafe fn SetWindowRgn(hwnd: HWND, rgn: Option<HRGN>, redraw: bool) -> i32 {
                assert!(redraw);
                sim::set_rgn(hwnd.0 as usize, rgn.unwrap_or_default().0 as usize) as i32
            }
        }
    }

    pub mod UI {
        pub mod Shell {
            use super::super::Foundation::*;
            use crate::sim;

            pub type SUBCLASSPROC =
                Option<unsafe extern "system" fn(HWND, u32, WPARAM, LPARAM, usize, usize) -> LRESULT>;

            /// # Safety
            /// None needed.
            pub unsafe fn SetWindowSubclass(hwnd: HWND, f: SUBCLASSPROC, id: usize, data: usize) -> bool {
                sim::subclass(hwnd.0 as usize, f.unwrap(), id, data)
            }
            /// # Safety
            /// None needed.
            pub unsafe fn DefSubclassProc(hwnd: HWND, msg: u32, w: WPARAM, l: LPARAM) -> LRESULT {
                LRESULT(sim::default_proc("defsub", hwnd.0 as usize, msg, w.0, l.0))
            }
        }

        pub mod WindowsAndMessaging {
            use super::super::{Foundation::*, Graphics::Gdi::HBRUSH};
            use crate::core::*;
            use crate::sim;
            use std::ffi::c_void;

            handles!(HICON HCURSOR HMENU);

            macro_rules! bits {
                ($($name:ident: $int:ty)*) => {$(
                    #[derive(Clone, Copy, PartialEq, Eq, Debug, Default)]
                    pub struct $name(pub $int);
                    impl std::ops::BitOr for $name {
                        type Output = Self;
                        fn bitor(self, o: Self) -> Self {
                            Self(self.0 | o.0)
                        }
                    }
                    impl std::ops::BitAnd for $name {
                        type Output = Self;
                        fn bitand(self, o: Self) -> Self {
                            Self(self.0 & o.0)
                        }
                    }
                )*};
            }
            bits!(WNDCLASS_STYLES: u32 WINDOW_STYLE: u32 WINDOW_EX_STYLE: u32 SET_WINDOW_POS_FLAGS: u32
                  WINDOW_LONG_PTR_INDEX: i32 SYSTEM_METRICS_INDEX: i32 SHOW_WINDOW_CMD: i32);

            pub const HTTRANSPARENT: i32 = -1;
            pub const HTLEFT: u32 = 10;
            pub const HTRIGHT: u32 = 11;
            pub const HTTOP: u32 = 12;
            pub const HTTOPLEFT: u32 = 13;
            pub const HTTOPRIGHT: u32 = 14;
            pub const HTBOTTOM: u32 = 15;
            pub const HTBOTTOMLEFT: u32 = 16;
            pub const HTBOTTOMRIGHT: u32 = 17;
            pub const WM_CREATE: u32 = 0x0001;
            pub const WM_SIZE: u32 = 0x0005;
            pub const WM_NCDESTROY: u32 = 0x0082;
            pub const WM_NCHITTEST: u32 = 0x0084;
            pub const WM_NCLBUTTONDOWN: u32 = 0x00A1;
            pub const WM_USER: u32 = 0x0400;
            pub const WS_CHILD: WINDOW_STYLE = WINDOW_STYLE(0x40000000);
            pub const WS_VISIBLE: WINDOW_STYLE = WINDOW_STYLE(0x10000000);
            pub const WS_CLIPSIBLINGS: WINDOW_STYLE = WINDOW_STYLE(0x04000000);
            pub const WS_SIZEBOX: WINDOW_STYLE = WINDOW_STYLE(0x00040000);
            pub const SWP_NOSIZE: SET_WINDOW_POS_FLAGS = SET_WINDOW_POS_FLAGS(0x0001);
            pub const SWP_NOMOVE: SET_WINDOW_POS_FLAGS = SET_WINDOW_POS_FLAGS(0x0002);
            pub const SWP_NOACTIVATE: SET_WINDOW_POS_FLAGS = SET_WINDOW_POS_FLAGS(0x0010);
            pub const SWP_NOOWNERZORDER: SET_WINDOW_POS_FLAGS = SET_WINDOW_POS_FLAGS(0x0200);
            pub const SWP_ASYNCWINDOWPOS: SET_WINDOW_POS_FLAGS = SET_WINDOW_POS_FLAGS(0x4000);
            pub const HWND_TOP: HWND = HWND(std::ptr::null_mut());
            pub const GWLP_USERDATA: WINDOW_LONG_PTR_INDEX = WINDOW_LONG_PTR_INDEX(-21);
            pub const GWL_STYLE: WINDOW_LONG_PTR_INDEX = WINDOW_LONG_PTR_INDEX(-16);
            pub const SM_CXFRAME: SYSTEM_METRICS_INDEX = SYSTEM_METRICS_INDEX(32);
            pub const SM_CYFRAME: SYSTEM_METRICS_INDEX = SYSTEM_METRICS_INDEX(33);
            pub const SW_MAXIMIZE: SHOW_WINDOW_CMD = SHOW_WINDOW_CMD(3);

            pub type WNDPROC = Option<unsafe extern "system" fn(HWND, u32, WPARAM, LPARAM) -> LRESULT>;

            #[repr(C)]
            pub struct WNDCLASSEXW {
                pub cbSize: u32,
                pub style: WNDCLASS_STYLES,
                pub lpfnWndProc: WNDPROC,
                pub cbClsExtra: i32,
                pub cbWndExtra: i32,
                pub hInstance: HINSTANCE,
                pub hIcon: HICON,
                pub hCursor: HCURSOR,
                pub hbrBackground: HBRUSH,
                pub lpszMenuName: PCWSTR,
                pub lpszClassName: PCWSTR,
                pub hIconSm: HICON,
            }
            #[repr(C)]
            pub struct CREATESTRUCTW {
                pub lpCreateParams: *mut c_void,
            }
            #[repr(C)]
            #[derive(Default)]
            pub struct WINDOWPLACEMENT {
                pub length: u32,
                pub flags: u32,
                pub showCmd: u32,
                pub positions: [i32; 8],
            }

            fn id(hwnd: HWND) -> usize {
                hwnd.0 as usize
            }
            fn hwnd(id: usize) -> Result<HWND> {
                (id != 0).then_some(HWND(pointer(id))).ok_or(Error)
            }

            /// # Safety
            /// None needed.
            pub unsafe fn FindWindowExW(
                parent: Option<HWND>,
                after: Option<HWND>,
                class: PCWSTR,
                name: PCWSTR,
            ) -> Result<HWND> {
                assert!(after.is_none());
                hwnd(sim::find(id(parent.unwrap_or_default()), &text(class), &text(name)))
            }
            /// # Safety
            /// The class is valid.
            pub unsafe fn RegisterClassExW(class: *const WNDCLASSEXW) -> u16 {
                let c = unsafe { &*class };
                assert_eq!(c.cbSize as usize, size_of::<WNDCLASSEXW>());
                assert!(c.style.0 == 0 && c.cbClsExtra == 0 && c.cbWndExtra == 0);
                assert!(c.hIcon.0.is_null() && c.hCursor.0.is_null() && c.hIconSm.0.is_null());
                assert!(c.hbrBackground.0.is_null() && c.lpszMenuName.0.is_null());
                sim::register(c.hInstance.0 as usize, &text(c.lpszClassName), c.lpfnWndProc.unwrap())
            }
            /// # Safety
            /// The pointer is valid.
            pub unsafe fn GetClientRect(h: HWND, rect: *mut RECT) -> Result<()> {
                let [left, top, right, bottom] = sim::client_rect(id(h)).ok_or(Error)?;
                unsafe { *rect = RECT { left, top, right, bottom } };
                Ok(())
            }
            /// # Safety
            /// The pointer is valid.
            pub unsafe fn GetWindowRect(h: HWND, rect: *mut RECT) -> Result<()> {
                let [left, top, right, bottom] = sim::window_rect(id(h)).ok_or(Error)?;
                unsafe { *rect = RECT { left, top, right, bottom } };
                Ok(())
            }
            /// # Safety
            /// None needed.
            #[allow(clippy::too_many_arguments)]
            pub unsafe fn CreateWindowExW(
                ex_style: WINDOW_EX_STYLE,
                class: PCWSTR,
                name: PCWSTR,
                style: WINDOW_STYLE,
                x: i32,
                y: i32,
                width: i32,
                height: i32,
                parent: Option<HWND>,
                menu: Option<HMENU>,
                instance: Option<HINSTANCE>,
                param: Option<*const c_void>,
            ) -> Result<HWND> {
                assert!(ex_style.0 == 0 && menu.is_none() && x == 0 && y == 0);
                hwnd(sim::create(
                    &text(class),
                    &text(name),
                    style.0,
                    (width, height),
                    id(parent.unwrap_or_default()),
                    instance.unwrap_or_default().0 as usize,
                    param.unwrap_or(std::ptr::null()),
                ))
            }
            /// # Safety
            /// None needed.
            pub unsafe fn DestroyWindow(h: HWND) -> Result<()> {
                sim::destroy(id(h)).then_some(()).ok_or(Error)
            }
            /// # Safety
            /// None needed.
            pub unsafe fn SetWindowPos(
                h: HWND,
                after: Option<HWND>,
                x: i32,
                y: i32,
                cx: i32,
                cy: i32,
                flags: SET_WINDOW_POS_FLAGS,
            ) -> Result<()> {
                assert!(after == Some(HWND_TOP) && x == 0 && y == 0);
                sim::set_pos(id(h), cx, cy, flags.0).then_some(()).ok_or(Error)
            }
            /// # Safety
            /// None needed.
            pub unsafe fn DefWindowProcW(h: HWND, msg: u32, w: WPARAM, l: LPARAM) -> LRESULT {
                LRESULT(sim::default_proc("defwin", id(h), msg, w.0, l.0))
            }
            /// # Safety
            /// None needed.
            pub unsafe fn SetWindowLongPtrW(h: HWND, index: WINDOW_LONG_PTR_INDEX, v: isize) -> isize {
                assert_eq!(index, GWLP_USERDATA);
                sim::set_user_data(id(h), v)
            }
            /// # Safety
            /// None needed.
            pub unsafe fn GetWindowLongPtrW(h: HWND, index: WINDOW_LONG_PTR_INDEX) -> isize {
                if index == GWLP_USERDATA {
                    return sim::user_data(id(h));
                }
                assert_eq!(index, GWL_STYLE);
                sim::style(id(h))
            }
            /// # Safety
            /// None needed.
            pub unsafe fn GetParent(h: HWND) -> Result<HWND> {
                hwnd(sim::parent(id(h)))
            }
            /// # Safety
            /// The pointer is valid.
            pub unsafe fn GetWindowPlacement(h: HWND, p: *mut WINDOWPLACEMENT) -> Result<()> {
                let p = unsafe { &mut *p };
                assert_eq!(p.length as usize, size_of::<WINDOWPLACEMENT>());
                p.showCmd = sim::show_cmd(id(h)).ok_or(Error)?;
                Ok(())
            }
            /// # Safety
            /// lparam of WM_NCLBUTTONDOWN is the address of a POINTS that still exists.
            pub unsafe fn PostMessageW(h: Option<HWND>, msg: u32, w: WPARAM, l: LPARAM) -> Result<()> {
                // Read now what the address names. Whoever gets the message cannot anymore.
                assert_eq!(msg, WM_NCLBUTTONDOWN);
                let points = unsafe { *(l.0 as *const POINTS) };
                sim::post(id(h.unwrap_or_default()), msg, w.0, (points.x, points.y));
                Ok(())
            }
            /// # Safety
            /// None needed.
            pub unsafe fn SendMessageW(h: HWND, msg: u32, w: Option<WPARAM>, l: Option<LPARAM>) -> LRESULT {
                LRESULT(sim::send(id(h), msg, w.unwrap_or_default().0, l.unwrap_or_default().0))
            }
        }
    }
}
