// Win32 types, constants and calls used by the window procedure, the cursor, the input
// method and the drop target, under their Windows SDK names. Upstream gets these from the
// windows crate; this file is not a translation.

package windows

// NCCALCSIZE_PARAMS is the Win32 NCCALCSIZE_PARAMS.
type NCCALCSIZE_PARAMS struct {
	Rgrc  [3]RECT
	Lppos *WINDOWPOS
}

// TOUCHINPUT is the Win32 TOUCHINPUT.
type TOUCHINPUT struct {
	X, Y        int32
	HSource     uintptr
	DwID        uint32
	DwFlags     uint32
	DwMask      uint32
	DwTime      uint32
	DwExtraInfo uintptr
	CxContact   uint32
	CyContact   uint32
}

// POINTER_INFO is the Win32 POINTER_INFO.
type POINTER_INFO struct {
	PointerType           uint32
	PointerId             uint32
	FrameId               uint32
	PointerFlags          uint32
	SourceDevice          uintptr
	HwndTarget            HWND
	PtPixelLocation       POINT
	PtHimetricLocation    POINT
	PtPixelLocationRaw    POINT
	PtHimetricLocationRaw POINT
	DwTime                uint32
	HistoryCount          uint32
	InputData             int32
	DwKeyStates           uint32
	PerformanceCount      uint64
	ButtonChangeType      int32
}

// POINTER_TOUCH_INFO is the Win32 POINTER_TOUCH_INFO.
type POINTER_TOUCH_INFO struct {
	PointerInfo  POINTER_INFO
	TouchFlags   uint32
	TouchMask    uint32
	RcContact    RECT
	RcContactRaw RECT
	Orientation  uint32
	Pressure     uint32
}

// POINTER_PEN_INFO is the Win32 POINTER_PEN_INFO.
type POINTER_PEN_INFO struct {
	PointerInfo POINTER_INFO
	PenFlags    uint32
	PenMask     uint32
	Pressure    uint32
	Rotation    uint32
	TiltX       int32
	TiltY       int32
}

// COMPOSITIONFORM is the Win32 COMPOSITIONFORM.
type COMPOSITIONFORM struct {
	DwStyle      uint32
	PtCurrentPos POINT
	RcArea       RECT
}

// CANDIDATEFORM is the Win32 CANDIDATEFORM.
type CANDIDATEFORM struct {
	DwIndex      uint32
	DwStyle      uint32
	PtCurrentPos POINT
	RcArea       RECT
}

const (
	WM_CREATE             uint32 = 0x0001
	WM_DESTROY            uint32 = 0x0002
	WM_SIZE               uint32 = 0x0005
	WM_CLOSE              uint32 = 0x0010
	WM_ERASEBKGND         uint32 = 0x0014
	WM_SETTINGCHANGE      uint32 = 0x001A
	WM_SETCURSOR          uint32 = 0x0020
	WM_GETMINMAXINFO      uint32 = 0x0024
	WM_WINDOWPOSCHANGING  uint32 = 0x0046
	WM_WINDOWPOSCHANGED   uint32 = 0x0047
	WM_NCCREATE           uint32 = 0x0081
	WM_NCCALCSIZE         uint32 = 0x0083
	WM_NCHITTEST          uint32 = 0x0084
	WM_NCLBUTTONDOWN      uint32 = 0x00A1
	WM_IME_ENDCOMPOSITION uint32 = 0x010E
	WM_SYSCOMMAND         uint32 = 0x0112
	WM_MOUSEMOVE          uint32 = 0x0200
	WM_LBUTTONDOWN        uint32 = 0x0201
	WM_LBUTTONUP          uint32 = 0x0202
	WM_RBUTTONDOWN        uint32 = 0x0204
	WM_RBUTTONUP          uint32 = 0x0205
	WM_MBUTTONDOWN        uint32 = 0x0207
	WM_MBUTTONUP          uint32 = 0x0208
	WM_MOUSEWHEEL         uint32 = 0x020A
	WM_XBUTTONDOWN        uint32 = 0x020B
	WM_XBUTTONUP          uint32 = 0x020C
	WM_MOUSEHWHEEL        uint32 = 0x020E
	WM_CAPTURECHANGED     uint32 = 0x0215
	WM_ENTERSIZEMOVE      uint32 = 0x0231
	WM_EXITSIZEMOVE       uint32 = 0x0232
	WM_TOUCH              uint32 = 0x0240
	WM_POINTERUPDATE      uint32 = 0x0245
	WM_POINTERDOWN        uint32 = 0x0246
	WM_POINTERUP          uint32 = 0x0247
	WM_MOUSELEAVE         uint32 = 0x02A3
	WM_DPICHANGED         uint32 = 0x02E0

	HTCLIENT      uint32 = 1
	HTCAPTION     uint32 = 2
	HTLEFT        uint32 = 10
	HTRIGHT       uint32 = 11
	HTTOP         uint32 = 12
	HTTOPLEFT     uint32 = 13
	HTTOPRIGHT    uint32 = 14
	HTBOTTOM      uint32 = 15
	HTBOTTOMLEFT  uint32 = 16
	HTBOTTOMRIGHT uint32 = 17

	IDC_ARROW       uint16 = 32512
	IDC_IBEAM       uint16 = 32513
	IDC_WAIT        uint16 = 32514
	IDC_CROSS       uint16 = 32515
	IDC_SIZENWSE    uint16 = 32642
	IDC_SIZENESW    uint16 = 32643
	IDC_SIZEWE      uint16 = 32644
	IDC_SIZENS      uint16 = 32645
	IDC_SIZEALL     uint16 = 32646
	IDC_NO          uint16 = 32648
	IDC_HAND        uint16 = 32649
	IDC_APPSTARTING uint16 = 32650
	IDC_HELP        uint16 = 32651

	SM_CXFRAME    int32 = 32
	SM_CYFRAME    int32 = 33
	SM_IMMENABLED int32 = 82

	SPI_GETDRAGFULLWINDOWS  uint32 = 0x0026
	SPI_GETWHEELSCROLLLINES uint32 = 0x0068
	SPI_GETWHEELSCROLLCHARS uint32 = 0x006C
	WHEEL_PAGESCROLL        uint32 = 0xFFFFFFFF

	ABE_LEFT   uint32 = 0
	ABE_TOP    uint32 = 1
	ABE_RIGHT  uint32 = 2
	ABE_BOTTOM uint32 = 3

	TOUCHEVENTF_MOVE uint32 = 0x0001
	TOUCHEVENTF_DOWN uint32 = 0x0002
	TOUCHEVENTF_UP   uint32 = 0x0004

	PT_TOUCH uint32 = 2
	PT_PEN   uint32 = 3

	POINTER_FLAG_DOWN   uint32 = 0x00010000
	POINTER_FLAG_UPDATE uint32 = 0x00020000
	POINTER_FLAG_UP     uint32 = 0x00040000

	CFS_POINT        uint32 = 0x0002
	CFS_CANDIDATEPOS uint32 = 0x0040

	FLASHW_STOP      uint32 = 0
	FLASHW_TRAY      uint32 = 0x00000002
	FLASHW_ALL       uint32 = 0x00000003
	FLASHW_TIMERNOFG uint32 = 0x0000000C

	DROPEFFECT_NONE uint32 = 0
	DROPEFFECT_COPY uint32 = 1

	DV_E_FORMATETC     uint32 = 0x80040064
	OLE_E_WRONGCOMPOBJ uint32 = 0x8004000E
	RPC_E_CHANGED_MODE uint32 = 0x80010106
)

// STGMEDIUM is the Win32 STGMEDIUM with an HGLOBAL.
type STGMEDIUM struct {
	Tymed          uint32
	HGlobal        uintptr
	PUnkForRelease uintptr
}

// procedureWin32 is the part of win32 for the window procedure, the cursor, the input
// method and the drop target.
type procedureWin32 interface {
	// PublicWindowProc is PublicWindowCallback as a native window procedure.
	PublicWindowProc() uintptr
	// CreateParams is the InitData that lParam of WM_NCCREATE and WM_CREATE leads to,
	// nil if there is none.
	CreateParams(lParam uintptr) *InitData

	// Mouse and cursor.
	SetCapture(hwnd HWND)
	ReleaseCapture()
	// TrackMouseLeave is TrackMouseEvent(TME_LEAVE).
	TrackMouseLeave(hwnd HWND)
	// LoadCursor returns 0 if there is no such cursor.
	LoadCursor(name uint16) uintptr
	SetCursor(cursor uintptr)
	SetCursorPos(x, y int32) error
	// SystemParameter is SystemParametersInfoW for a number of 32 bits.
	SystemParameter(action uint32) (uint32, bool)
	ScreenToClient(hwnd HWND, p POINT) (POINT, bool)
	FlashWindowEx(hwnd HWND, flags, count uint32)

	// Painting and the taskbar.
	CreateSolidBrush(color uint32) uintptr
	FillRect(hdc HDC, rect RECT, brush uintptr)
	// HasAutoHideBar is SHAppBarMessage(ABM_GETAUTOHIDEBAR).
	HasAutoHideBar(edge uint32) bool

	// Touch and pointers. The pointer functions are missing before Windows 8.
	GetTouchInputInfo(handle uintptr, inputs []TOUCHINPUT) bool
	CloseTouchInputHandle(handle uintptr)
	HasPointerFrames() bool
	// GetPointerFrameInfoHistory only counts if infos is nil.
	GetPointerFrameInfoHistory(pointerID uint32, entries, pointers *uint32, infos []POINTER_INFO) bool
	SkipPointerFrameMessages(pointerID uint32)
	GetPointerDeviceRects(device uintptr) (deviceRect, displayRect RECT, ok bool)
	GetPointerTouchInfo(pointerID uint32) (POINTER_TOUCH_INFO, bool)
	GetPointerPenInfo(pointerID uint32) (POINTER_PEN_INFO, bool)

	// Input method and dead keys.
	ImmSetCompositionWindow(himc HIMC, form COMPOSITIONFORM)
	ImmSetCandidateWindow(himc HIMC, form CANDIDATEFORM)
	ToUnicode(vkey, scancode uint32, keyState *[256]byte, buf []uint16, flags uint32) int32

	// Drop target. These return an HRESULT.
	OleInitialize() uint32
	// OleUninitialize undoes one OleInitialize that succeeded, on the same thread.
	OleUninitialize()
	RegisterDragDrop(hwnd HWND, handler *FileDropHandler) uint32
	RevokeDragDrop(hwnd HWND) uint32
	// ReleaseDropTarget drops the reference RegisterDragDrop's caller has.
	ReleaseDropTarget(handler *FileDropHandler)
	// GetHDrop is IDataObject::GetData for CF_HDROP. If it succeeds, the medium belongs to
	// the caller, who releases it with ReleaseStgMedium.
	GetHDrop(dataObj uintptr) (medium STGMEDIUM, hr uint32)
	// ReleaseStgMedium releases PUnkForRelease if there is one, and otherwise frees the
	// memory.
	ReleaseStgMedium(medium *STGMEDIUM)
	// DragQueryFile returns the length of the path of a file if buf is nil, and the
	// number of files for the index 0xFFFFFFFF.
	DragQueryFile(hdrop uintptr, index uint32, buf []uint16) uint32
}
