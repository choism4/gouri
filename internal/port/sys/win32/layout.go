package win32

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
)

// GUID represents a 128-bit COM interface/class identifier with exact Win32 binary layout (16 bytes).
type GUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// Equal reports whether g and other represent the same 128-bit GUID.
func (g GUID) Equal(other GUID) bool {
	return g == other
}

// String formats g in canonical braced uppercase COM format.
func (g GUID) String() string {
	return fmt.Sprintf("{%08X-%04X-%04X-%02X%02X-%02X%02X%02X%02X%02X%02X}",
		g.Data1, g.Data2, g.Data3,
		g.Data4[0], g.Data4[1],
		g.Data4[2], g.Data4[3], g.Data4[4], g.Data4[5], g.Data4[6], g.Data4[7])
}

// MustParseGUID parses a canonical GUID string (with or without braces) into a GUID.
func MustParseGUID(s string) GUID {
	trimmed := strings.TrimSpace(s)
	trimmed = strings.TrimPrefix(trimmed, "{")
	trimmed = strings.TrimSuffix(trimmed, "}")
	var d1 uint32
	var d2, d3 uint16
	var d4 [8]byte
	_, err := fmt.Sscanf(trimmed, "%08x-%04x-%04x-%02x%02x-%02x%02x%02x%02x%02x%02x",
		&d1, &d2, &d3,
		&d4[0], &d4[1],
		&d4[2], &d4[3], &d4[4], &d4[5], &d4[6], &d4[7],
	)
	if err != nil {
		panic(fmt.Sprintf("invalid GUID %q: %v", s, err))
	}
	return GUID{Data1: d1, Data2: d2, Data3: d3, Data4: d4}
}

// Standard COM and Microsoft Edge WebView2 interface identifiers (IIDs) from WebView2.h.
var (
	IIDUnknown                                                   = MustParseGUID("{00000000-0000-0000-C000-000000000046}")
	CLSIDTaskbarList                                             = MustParseGUID("{56FDF344-FD6D-11D0-958A-006097C9A090}")
	IIDTaskbarList2                                              = MustParseGUID("{602D4995-B13A-429B-A66E-1935E44F4317}")
)


// Common COM HRESULT codes.
const (
	HRESULT_S_OK                 uintptr = 0x00000000
	HRESULT_S_FALSE              uintptr = 0x00000001
	HRESULT_E_NOINTERFACE        uintptr = 0x80004002
	HRESULT_E_POINTER            uintptr = 0x80004003
	HRESULT_E_ABORT              uintptr = 0x80004004
	HRESULT_E_FAIL               uintptr = 0x80004005
	HRESULT_E_INVALIDARG         uintptr = 0x80070057
	HRESULT_CO_E_ALREADYINIT     uintptr = 0x800401F0
	HRESULT_RPC_E_CHANGED_MODE   uintptr = 0x80010106
	COINIT_APARTMENTTHREADED     uintptr = 0x2
	CLSCTX_INPROC_SERVER         uintptr = 0x1
)

// Win32 windowing, message loop, and dialog constants.
const (
	CS_HREDRAW = 0x0002
	CS_VREDRAW = 0x0001
	CS_DBLCLKS = 0x0008

	WS_OVERLAPPED       = 0x00000000
	WS_POPUP            = 0x80000000
	WS_CHILD            = 0x40000000
	WS_CLIPSIBLINGS     = 0x04000000
	WS_CLIPCHILDREN     = 0x02000000
	WS_CAPTION          = 0x00C00000
	WS_SYSMENU          = 0x00080000
	WS_THICKFRAME       = 0x00040000
	WS_MINIMIZEBOX      = 0x00020000
	WS_MAXIMIZEBOX      = 0x00010000
	WS_VISIBLE          = 0x10000000
	WS_MAXIMIZE         = 0x01000000
	WS_OVERLAPPEDWINDOW = WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_THICKFRAME | WS_MINIMIZEBOX | WS_MAXIMIZEBOX

	WS_EX_TOOLWINDOW          = 0x00000080
	WS_EX_NOREDIRECTIONBITMAP = 0x00200000
	WS_EX_NOACTIVATE          = 0x08000000

	CW_USEDEFAULT = ^uintptr(0x7fffffff) // int32(-2147483648)

	SW_HIDE           = 0
	SW_SHOWNORMAL     = 1
	SW_SHOWMAXIMIZED  = 3
	SW_SHOWNOACTIVATE = 4
	SW_SHOW           = 5
	SW_MINIMIZE       = 6
	SW_RESTORE        = 9

	SWP_NOSIZE       = 0x0001
	SWP_NOMOVE       = 0x0002
	SWP_NOZORDER     = 0x0004
	SWP_NOACTIVATE   = 0x0010
	SWP_FRAMECHANGED = 0x0020
	SWP_SHOWWINDOW   = 0x0040

	WM_DESTROY       = 0x0002
	WM_MOVE          = 0x0003
	WM_SIZE          = 0x0005
	WM_ACTIVATE      = 0x0006
	WM_SETFOCUS      = 0x0007
	WM_KILLFOCUS     = 0x0008
	WM_CLOSE         = 0x0010
	WM_QUIT          = 0x0012
	WM_ERASEBKGND    = 0x0014
	WM_SETTINGCHANGE = 0x001A
	WM_SETCURSOR     = 0x0020
	WM_GETMINMAXINFO = 0x0024
	WM_SETICON       = 0x0080
	WM_NCCALCSIZE    = 0x0083
	WM_NCHITTEST     = 0x0084
	WM_NCLBUTTONDOWN = 0x00A1
	WM_MOUSEMOVE     = 0x0200
	WM_LBUTTONDOWN   = 0x0201
	WM_LBUTTONUP     = 0x0202
	WM_LBUTTONDBLCLK = 0x0203
	WM_RBUTTONDOWN   = 0x0204
	WM_RBUTTONUP     = 0x0205
	WM_RBUTTONDBLCLK = 0x0206
	WM_MBUTTONDOWN   = 0x0207
	WM_MBUTTONUP     = 0x0208
	WM_MBUTTONDBLCLK = 0x0209
	WM_MOUSEWHEEL    = 0x020A
	WM_XBUTTONDOWN   = 0x020B
	WM_XBUTTONUP     = 0x020C
	WM_XBUTTONDBLCLK = 0x020D
	WM_MOUSEHWHEEL   = 0x020E
	WM_ENTERSIZEMOVE = 0x0231
	WM_EXITSIZEMOVE  = 0x0232
	WM_DROPFILES     = 0x0233
	WM_MOUSELEAVE    = 0x02A3
	WM_DPICHANGED    = 0x02E0
	WM_APP           = 0x8000
	WM_APP_DISPATCH  = WM_APP + 1

	WA_INACTIVE    = 0
	SIZE_MINIMIZED = 1

	ICON_SMALL = 0
	ICON_BIG   = 1

	BI_RGB         = 0
	DIB_RGB_COLORS = 0

	GWL_STYLE = ^uintptr(15) // int32(-16)

	HWND_TOP       = uintptr(0)
	HWND_BOTTOM    = uintptr(1)
	HWND_TOPMOST   = ^uintptr(0) // (HWND)-1
	HWND_NOTOPMOST = ^uintptr(1) // (HWND)-2

	MONITOR_DEFAULTTONEAREST = 2
	MONITOR_DEFAULTTONULL    = 0
	MONITORINFOF_PRIMARY     = 1
	MDT_EFFECTIVE_DPI        = 0

	DWMWA_USE_IMMERSIVE_DARK_MODE_PRE20H1 = 19
	DWMWA_USE_IMMERSIVE_DARK_MODE         = 20
	DWMWA_WINDOW_CORNER_PREFERENCE        = 33

	DWMWCP_DEFAULT    = 0
	DWMWCP_DONOTROUND = 1
	DWMWCP_ROUND      = 2
	DWMWCP_ROUNDSMALL = 3

	HTCLIENT      = 1
	HTCAPTION     = 2
	HTLEFT        = 10
	HTRIGHT       = 11
	HTTOP         = 12
	HTTOPLEFT     = 13
	HTTOPRIGHT    = 14
	HTBOTTOM      = 15
	HTBOTTOMLEFT  = 16
	HTBOTTOMRIGHT = 17
	TME_LEAVE     = 0x00000002

	IDC_ARROW         = 32512
	COLOR_WINDOW      = 5
	HWND_MESSAGE      = ^uintptr(2) // (HWND)-3
	SM_CXSCREEN       = 0
	SM_CYSCREEN       = 1
	SM_CXFRAME        = 32
	SM_CYFRAME        = 33
	SM_CXPADDEDBORDER = 92

	ABM_GETAUTOHIDEBAR = 0x00000007
	ABE_LEFT           = 0
	ABE_TOP            = 1
	ABE_RIGHT          = 2
	ABE_BOTTOM         = 3

	RRF_RT_REG_DWORD = 0x00000010
	MB_OK          = 0x00000000
	MB_OKCANCEL    = 0x00000001
	MB_ICONERROR   = 0x00000010
	MB_ICONWARNING = 0x00000030
	MB_ICONINFO    = 0x00000040
	IDOK           = 1

	OFN_OVERWRITEPROMPT  = 0x00000002
	OFN_NOCHANGEDIR      = 0x00000008
	OFN_ALLOWMULTISELECT = 0x00000200
	OFN_PATHMUSTEXIST    = 0x00000800
	OFN_FILEMUSTEXIST    = 0x00001000
	OFN_EXPLORER         = 0x00080000
)

// RECT matches Win32 RECT (16 bytes).
type RECT struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

// POINT matches Win32 POINT (8 bytes).
type POINT struct {
	X int32
	Y int32
}

// ICONINFO matches Win32 ICONINFO for CreateIconIndirect.
type ICONINFO struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

// BITMAPINFOHEADER matches Win32 BITMAPINFOHEADER (40 bytes).
type BITMAPINFOHEADER struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

// BITMAPINFO matches Win32 BITMAPINFO with a single trailing RGBQUAD slot.
type BITMAPINFO struct {
	BmiHeader BITMAPINFOHEADER
	BmiColors [1]uint32
}

// WINDOWPLACEMENT matches Win32 WINDOWPLACEMENT (44 bytes).
type WINDOWPLACEMENT struct {
	Length           uint32
	Flags            uint32
	ShowCmd          uint32
	PtMinPosition    POINT
	PtMaxPosition    POINT
	RcNormalPosition RECT
}

// ITaskbarList2Vtbl matches ShObjIdl_core.h ITaskbarList2 (9 vtable slots).
type ITaskbarList2Vtbl struct {
	IUnknownVtbl
	HrInit               uintptr // 3
	AddTab               uintptr // 4
	DeleteTab            uintptr // 5
	ActivateTab          uintptr // 6
	SetActiveAlt         uintptr // 7
	MarkFullscreenWindow uintptr // 8
}

// ITaskbarList2 is a COM wrapper pointer for Windows Shell ITaskbarList2.
type ITaskbarList2 struct {
	Vtbl *ITaskbarList2Vtbl
}

// Pack64 encodes p as the 64-bit by-value register representation passed to
// COM methods taking POINT by value (such as SendMouseInput) on x64 and arm64.
func (p POINT) Pack64() uint64 {
	return uint64(uint32(p.X)) | (uint64(uint32(p.Y)) << 32)
}

// TRACKMOUSEEVENT matches Win32 TRACKMOUSEEVENT (24 bytes on 64-bit Windows).
type TRACKMOUSEEVENT struct {
	CbSize      uint32
	DwFlags     uint32
	HwndTrack   uintptr
	DwHoverTime uint32
}

// MONITORINFO matches Win32 MONITORINFO (40 bytes).
type MONITORINFO struct {
	CbSize    uint32
	RcMonitor RECT
	RcWork    RECT
	DwFlags   uint32
}

// MONITORINFOEXW matches Win32 MONITORINFOEXW (104 bytes).
type MONITORINFOEXW struct {
	MONITORINFO
	SzDevice [32]uint16
}

// MINMAXINFO matches Win32 MINMAXINFO (40 bytes).
type MINMAXINFO struct {
	Reserved     POINT
	MaxSize      POINT
	MaxPosition  POINT
	MinTrackSize POINT
	MaxTrackSize POINT
}

// MARGINS matches Win32 DWM MARGINS (16 bytes).
type MARGINS struct {
	CxLeftWidth    int32
	CxRightWidth   int32
	CyTopHeight    int32
	CyBottomHeight int32
}

// NCCALCSIZE_PARAMS matches Win32 NCCALCSIZE_PARAMS (56 bytes on 64-bit Windows).
type NCCALCSIZE_PARAMS struct {
	Rgrc  [3]RECT
	Lppos uintptr
}

// APPBARDATA matches Win32 Shell APPBARDATA (48 bytes on 64-bit Windows).
type APPBARDATA struct {
	CbSize           uint32
	HWnd             uintptr
	UCallbackMessage uint32
	UEdge            uint32
	Rc               RECT
	LParam           uintptr
}

// MSG matches Win32 MSG (48 bytes on 64-bit Windows).
type MSG struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
}

// WNDCLASSEXW matches Win32 WNDCLASSEXW (80 bytes on 64-bit Windows).
type WNDCLASSEXW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

// OPENFILENAMEW matches Win32 OPENFILENAMEW (152 bytes on 64-bit Windows).
type OPENFILENAMEW struct {
	LStructSize       uint32
	HwndOwner         uintptr
	HInstance         uintptr
	LpstrFilter       *uint16
	LpstrCustomFilter *uint16
	NMaxCustFilter    uint32
	NFilterIndex      uint32
	LpstrFile         *uint16
	NMaxFile          uint32
	LpstrFileTitle    *uint16
	NMaxFileTitle     uint32
	LpstrInitialDir   *uint16
	LpstrTitle        *uint16
	Flags             uint32
	NFileOffset       uint16
	NFileExtension    uint16
	LpstrDefExt       *uint16
	LCustData         uintptr
	LpfnHook          uintptr
	LpTemplateName    *uint16
	PvReserved        uintptr
	DwReserved        uint32
	FlagsEx           uint32
}

// UnmanagedCOMStub is a C-layout COM object header allocated via CoTaskMemAlloc
// containing a vtable pointer and an opaque numeric handle ID.
type UnmanagedCOMStub struct {
	Vtbl uintptr
	ID   uintptr
}

// IUnknownVtbl defines the base 3 COM vtable slots inherited by every COM interface.
type IUnknownVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
}

// IStreamVtbl matches COM ISequentialStream + IStream (14 slots).
type IStreamVtbl struct {
	IUnknownVtbl
	Read         uintptr
	Write        uintptr
	Seek         uintptr
	SetSize      uintptr
	CopyTo       uintptr
	Commit       uintptr
	Revert       uintptr
	LockRegion   uintptr
	UnlockRegion uintptr
	Stat         uintptr
	Clone        uintptr
}

type (
	IStream               struct{ Vtbl *IStreamVtbl }
)

// SucceededHRESULT reports whether an HRESULT represents COM success (>= 0 as int32).
func SucceededHRESULT(hr uintptr) bool {
	return int32(hr) >= 0
}

// ErrStreamTooLarge is returned by IStream.ReadAll when the stream holds more than maxBytes.
var ErrStreamTooLarge = errors.New("stream exceeds the maximum readable size")

// DefaultMaxRequestBodyBytes caps custom-scheme request bodies read into memory.
const DefaultMaxRequestBodyBytes = 64 * 1024 * 1024

// AutoHideTaskbarEdges reports which monitor edges currently host an auto-hide taskbar.
type AutoHideTaskbarEdges struct {
	Left   bool
	Top    bool
	Right  bool
	Bottom bool
}

// NormalizeAppUserModelID trims whitespace from an application identifier before
// passing it to SetCurrentProcessExplicitAppUserModelID. Returns "" when unset.
func NormalizeAppUserModelID(identifier string) string {
	return strings.TrimSpace(identifier)
}

// ValidateIconRGBA checks that (rgba, width, height) describes a valid tightly-packed
// 32-bit RGBA bitmap buffer (4 bytes per pixel).
func ValidateIconRGBA(rgba []byte, width, height int) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("windows: icon dimensions must be positive (got %dx%d)", width, height)
	}
	pixelCount := int64(width) * int64(height)
	if pixelCount <= 0 || pixelCount > (1<<24) {
		return fmt.Errorf("windows: icon dimensions out of range (%dx%d)", width, height)
	}
	wantBytes := pixelCount * 4
	if int64(len(rgba)) != wantBytes {
		return fmt.Errorf("windows: icon RGBA buffer length %d does not match %dx%d*4 (%d)", len(rgba), width, height, wantBytes)
	}
	return nil
}

// BuildWin32IconBuffers converts tightly-packed top-down RGBA bytes into Win32
// 32-bpp top-down color bytes (B, G, R, A byte order) and a 1-bpp WORD-aligned
// AND mask marking fully transparent pixels (alpha == 0).
func BuildWin32IconBuffers(rgba []byte, width, height int) (colorBits []byte, andMask []byte, err error) {
	if err := ValidateIconRGBA(rgba, width, height); err != nil {
		return nil, nil, err
	}
	colorBits = make([]byte, len(rgba))
	stride := ((width + 15) / 16) * 2
	andMask = make([]byte, stride*height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			off := (y*width + x) * 4
			r, g, b, a := rgba[off], rgba[off+1], rgba[off+2], rgba[off+3]
			colorBits[off] = b
			colorBits[off+1] = g
			colorBits[off+2] = r
			colorBits[off+3] = a
			if a == 0 {
				andMask[y*stride+x/8] |= 0x80 >> uint(x%8)
			}
		}
	}
	return colorBits, andMask, nil
}

// WMSetIconArgs returns the (wParam, lParam) pairs sent to WM_SETICON for a
// window icon handle (hIcon == 0 clears the per-window override so Win32 falls
// back to the registered window class icon).
func WMSetIconArgs(hIcon uintptr) [2][2]uintptr {
	return [2][2]uintptr{
		{ICON_BIG, hIcon},
		{ICON_SMALL, hIcon},
	}
}

func UTF16SliceToString(buf []uint16) string {
	for i, v := range buf {
		if v == 0 {
			return string(utf16.Decode(buf[:i]))
		}
	}
	return string(utf16.Decode(buf))
}

const (
	HkeyCurrentUser  uintptr = 0x80000001
	HkeyLocalMachine uintptr = 0x80000002
	KeyRead          uintptr = 0x20019
	RegSZ            uint32  = 1
)

// DPI awareness contexts and PROCESS_DPI_AWARENESS values (windef.h / shellscalingapi.h).
const (
	dpiAwarenessContextPerMonitorAware   = ^uintptr(2) // (DPI_AWARENESS_CONTEXT)-3
	dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3) // (DPI_AWARENESS_CONTEXT)-4
	processPerMonitorDPIAware            = 2
	dpiAwarenessPerMonitorAware          = 2 // DPI_AWARENESS_PER_MONITOR_AWARE
)


const (
	appIconResourceID = 32512 // IDI_APPLICATION slot; the bundler embeds the app icon here
	imageIcon         = 1
	lrShared          = 0x00008000
	smCxIcon          = 11
	smCyIcon          = 12
	smCxSmIcon        = 49
	smCySmIcon        = 50
)
