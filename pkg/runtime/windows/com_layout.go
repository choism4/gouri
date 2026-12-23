package windows

import (
	"fmt"
	"strings"

	"github.com/choism4/gouri/pkg/core"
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
	IIDCoreWebView2Environment                                                = MustParseGUID("{B96D755E-0319-4E92-A296-23436F46A1FC}")
	IIDCoreWebView2Environment3                                               = MustParseGUID("{80A22AE3-BE7C-4CE2-AFE1-5A50056CDEEB}")
	IIDCoreWebView2EnvironmentOptions                                         = MustParseGUID("{2FDE08A8-1E9A-4766-8C05-95A9CEB9D1C5}")
	IIDCoreWebView2EnvironmentOptions4                                        = MustParseGUID("{AC52D13F-0D38-475A-9DCA-876580D6793E}")
	IIDCoreWebView2CustomSchemeRegistration                                   = MustParseGUID("{D60AC92C-37A6-4B26-A39E-95CFE59047BB}")
	IIDCoreWebView2Controller                                                 = MustParseGUID("{4D00C0D1-9434-4EB6-8078-8697A560334F}")
	IIDCoreWebView2Controller2                                                = MustParseGUID("{C979903E-D4CA-4228-92EB-47EE3FA96EAB}")
	IIDCoreWebView2CompositionController                                      = MustParseGUID("{3DF9B733-B9AE-4A15-86B4-EB9EE9826469}")
	IIDCoreWebView2CreateCoreWebView2CompositionControllerCompletedHandler    = MustParseGUID("{02FAB84B-1428-4FB7-AD45-1B2E64736184}")
	IIDCoreWebView2CursorChangedEventHandler                                  = MustParseGUID("{9DA43CCC-26E1-4DAD-B56C-D8961C94C571}")
	IIDDCompositionDevice                                                     = MustParseGUID("{C37EA93A-E7AA-450D-B16F-9746CB0407F3}")
	IIDDCompositionTarget                                                     = MustParseGUID("{EACDD04C-117E-4E17-88F4-D1B12B0E3D89}")
	IIDDCompositionVisual                                                     = MustParseGUID("{4D93059D-097B-4651-9A60-F0F25116E2F3}")
	IIDCoreWebView2                                              = MustParseGUID("{76ECEACB-0462-4D94-AC83-423A6793775E}")
	IIDCoreWebView2_4                                            = MustParseGUID("{20D02D59-6DF2-42DC-BD06-F98A694B1302}")
	IIDCoreWebView2Settings2                                     = MustParseGUID("{EE9A0F68-F46C-4E32-AC23-EF8CAC224D2A}")
	IIDCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler = MustParseGUID("{4E8A3389-C9D8-4BD2-B6B5-124FEE6CC14D}")
	IIDCoreWebView2CreateCoreWebView2ControllerCompletedHandler  = MustParseGUID("{6C4819F3-C9B7-4260-8127-C9F5BDE7F68C}")
	IIDCoreWebView2AddScriptToExecuteOnDocumentCreatedCompletedHandler     = MustParseGUID("{B99369F3-9B11-47B5-BC6F-8E7895FCEA17}")
	IIDCoreWebView2WebMessageReceivedEventHandler                = MustParseGUID("{57213F19-00E6-49FA-8E07-898EA01ECBD2}")
	IIDCoreWebView2WebResourceRequestedEventHandler              = MustParseGUID("{AB00B74C-15F1-4646-80E8-E76341D25D71}")
	IIDCoreWebView2NavigationStartingEventHandler                = MustParseGUID("{9ADBE429-F36D-432B-9DDC-F8881FBD76E3}")
	IIDCoreWebView2ContentLoadingEventHandler = MustParseGUID("{364471E7-F2BE-4910-BDBA-D72077D51C4B}")
	IIDCoreWebView2NavigationCompletedEventHandler               = MustParseGUID("{D33A35BF-1C49-4F98-93AB-006E0533FE1C}")
	IIDCoreWebView2WindowCloseRequestedEventHandler              = MustParseGUID("{5C19E9E0-092F-486B-AFFA-CA8231913039}")
	IIDCoreWebView2ContainsFullScreenElementChangedEventHandler  = MustParseGUID("{E45D98B1-AFEF-45BE-8BAF-6C7728867F73}")
	IIDCoreWebView2ProcessFailedEventHandler                     = MustParseGUID("{79E0AEA4-990B-42D9-AA1D-0FCC2E5BC7F1}")
	CLSIDTaskbarList                                             = MustParseGUID("{56FDF344-FD6D-11D0-958A-006097C9A090}")
	IIDTaskbarList2                                              = MustParseGUID("{602D4995-B13A-429B-A66E-1935E44F4317}")
	IIDCoreWebView2NewWindowRequestedEventHandler                = MustParseGUID("{D4C185FE-C81C-4989-97AF-2D3FA7AB5651}")
	IIDCoreWebView2DownloadStartingEventHandler                  = MustParseGUID("{EFEDC989-C396-41CA-83F7-07F845A55724}")
	IIDCoreWebView2StateChangedEventHandler                      = MustParseGUID("{81336594-7EDE-4BA9-BF71-ACF0A95B58DD}")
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
	COREWEBVIEW2_RESOURCE_ALL    uintptr = 0
	COREWEBVIEW2_MOVE_FOCUS_PROG uintptr = 0

	COREWEBVIEW2_DOWNLOAD_STATE_IN_PROGRESS uint32 = 0
	COREWEBVIEW2_DOWNLOAD_STATE_INTERRUPTED uint32 = 1
	COREWEBVIEW2_DOWNLOAD_STATE_COMPLETED   uint32 = 2

	// COREWEBVIEW2_MOUSE_EVENT_KIND values from WebView2.h.
	COREWEBVIEW2_MOUSE_EVENT_KIND_MOVE                       uint32 = 0x0200
	COREWEBVIEW2_MOUSE_EVENT_KIND_LEFT_BUTTON_DOWN           uint32 = 0x0201
	COREWEBVIEW2_MOUSE_EVENT_KIND_LEFT_BUTTON_UP             uint32 = 0x0202
	COREWEBVIEW2_MOUSE_EVENT_KIND_LEFT_BUTTON_DOUBLE_CLICK   uint32 = 0x0203
	COREWEBVIEW2_MOUSE_EVENT_KIND_RIGHT_BUTTON_DOWN          uint32 = 0x0204
	COREWEBVIEW2_MOUSE_EVENT_KIND_RIGHT_BUTTON_UP            uint32 = 0x0205
	COREWEBVIEW2_MOUSE_EVENT_KIND_RIGHT_BUTTON_DOUBLE_CLICK  uint32 = 0x0206
	COREWEBVIEW2_MOUSE_EVENT_KIND_MIDDLE_BUTTON_DOWN         uint32 = 0x0207
	COREWEBVIEW2_MOUSE_EVENT_KIND_MIDDLE_BUTTON_UP           uint32 = 0x0208
	COREWEBVIEW2_MOUSE_EVENT_KIND_MIDDLE_BUTTON_DOUBLE_CLICK uint32 = 0x0209
	COREWEBVIEW2_MOUSE_EVENT_KIND_WHEEL                      uint32 = 0x020A
	COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_DOWN              uint32 = 0x020B
	COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_UP                uint32 = 0x020C
	COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_DOUBLE_CLICK      uint32 = 0x020D
	COREWEBVIEW2_MOUSE_EVENT_KIND_HORIZONTAL_WHEEL           uint32 = 0x020E
	COREWEBVIEW2_MOUSE_EVENT_KIND_LEAVE                      uint32 = 0x02A3

	// COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS bitmask values from WebView2.h (matching Win32 MK_*).
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_NONE          uint32 = 0x0000
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_LEFT_BUTTON   uint32 = 0x0001
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_RIGHT_BUTTON  uint32 = 0x0002
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_SHIFT         uint32 = 0x0004
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_CONTROL       uint32 = 0x0008
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_MIDDLE_BUTTON uint32 = 0x0010
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_X_BUTTON1     uint32 = 0x0020
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_X_BUTTON2     uint32 = 0x0040
	coreWebView2MouseVirtualKeysMask                    uint32 = 0x007F
	coreWebView2MouseButtonsMask                        uint32 = COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_LEFT_BUTTON |
		COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_RIGHT_BUTTON |
		COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_MIDDLE_BUTTON |
		COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_X_BUTTON1 |
		COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_X_BUTTON2

	// COREWEBVIEW2_POINTER_EVENT_KIND values from WebView2.h.
	COREWEBVIEW2_POINTER_EVENT_KIND_UPDATE   uint32 = 0x0245
	COREWEBVIEW2_POINTER_EVENT_KIND_DOWN     uint32 = 0x0246
	COREWEBVIEW2_POINTER_EVENT_KIND_UP       uint32 = 0x0247
	COREWEBVIEW2_POINTER_EVENT_KIND_ENTER    uint32 = 0x0249
	COREWEBVIEW2_POINTER_EVENT_KIND_LEAVE    uint32 = 0x024A
	COREWEBVIEW2_POINTER_EVENT_KIND_ACTIVATE uint32 = 0x024B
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

// EventRegistrationToken matches WebView2's 64-bit EventRegistrationToken.
type EventRegistrationToken struct {
	Value int64
}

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

// COREWEBVIEW2_COLOR matches WebView2.h COREWEBVIEW2_COLOR (4 bytes, A-R-G-B order).
type COREWEBVIEW2_COLOR struct {
	A uint8
	R uint8
	G uint8
	B uint8
}

// Pack encodes c as the 32-bit by-value register representation passed to
// ICoreWebView2Controller2::put_DefaultBackgroundColor on x64 and arm64.
func (c COREWEBVIEW2_COLOR) Pack() uintptr {
	return uintptr(c.A) | uintptr(c.R)<<8 | uintptr(c.G)<<16 | uintptr(c.B)<<24
}

// WebView2ColorFromHex parses a CSS hex color (#RGB/#RGBA/#RRGGBB/#RRGGBBAA)
// into a COREWEBVIEW2_COLOR.
func WebView2ColorFromHex(raw string) (COREWEBVIEW2_COLOR, bool) {
	r, g, b, a, ok := core.ParseHexColor(raw)
	if !ok {
		return COREWEBVIEW2_COLOR{}, false
	}
	return COREWEBVIEW2_COLOR{A: a, R: r, G: g, B: b}, true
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

// IUnknownVtbl defines the base 3 COM vtable slots inherited by every COM interface.
type IUnknownVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
}

// COMHandlerVtbl matches WebView2 completion and event handler interfaces (4 slots).
type COMHandlerVtbl struct {
	IUnknownVtbl
	Invoke uintptr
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

// ICoreWebView2EnvironmentVtbl matches ICoreWebView2Environment in WebView2.h (8 slots).
type ICoreWebView2EnvironmentVtbl struct {
	IUnknownVtbl
	CreateCoreWebView2Controller     uintptr
	CreateWebResourceResponse        uintptr
	GetBrowserVersionInfo            uintptr
	AddNewBrowserVersionAvailable    uintptr
	RemoveNewBrowserVersionAvailable uintptr
}

// ICoreWebView2Environment3Vtbl extends ICoreWebView2Environment through
// ICoreWebView2Environment3 in WebView2.h (11 slots).
type ICoreWebView2Environment3Vtbl struct {
	ICoreWebView2EnvironmentVtbl
	// ICoreWebView2Environment2
	CreateWebResourceRequest uintptr // 8
	// ICoreWebView2Environment3
	CreateCoreWebView2CompositionController uintptr // 9
	CreateCoreWebView2PointerInfo           uintptr // 10
}

// ICoreWebView2EnvironmentOptionsVtbl matches ICoreWebView2EnvironmentOptions in WebView2.h (11 slots).
type ICoreWebView2EnvironmentOptionsVtbl struct {
	IUnknownVtbl
	GetAdditionalBrowserArguments             uintptr
	PutAdditionalBrowserArguments             uintptr
	GetLanguage                               uintptr
	PutLanguage                               uintptr
	GetTargetCompatibleBrowserVersion         uintptr
	PutTargetCompatibleBrowserVersion         uintptr
	GetAllowSingleSignOnUsingOSPrimaryAccount uintptr
	PutAllowSingleSignOnUsingOSPrimaryAccount uintptr
}

// ICoreWebView2EnvironmentOptions4Vtbl matches ICoreWebView2EnvironmentOptions4 in WebView2.h (5 slots).
type ICoreWebView2EnvironmentOptions4Vtbl struct {
	IUnknownVtbl
	GetCustomSchemeRegistrations uintptr
	SetCustomSchemeRegistrations uintptr
}

// ICoreWebView2CustomSchemeRegistrationVtbl matches ICoreWebView2CustomSchemeRegistration in WebView2.h (10 slots).
type ICoreWebView2CustomSchemeRegistrationVtbl struct {
	IUnknownVtbl
	GetSchemeName            uintptr
	GetTreatAsSecure         uintptr
	PutTreatAsSecure         uintptr
	GetAllowedOrigins        uintptr
	SetAllowedOrigins        uintptr
	GetHasAuthorityComponent uintptr
	PutHasAuthorityComponent uintptr
}

// ICoreWebView2ControllerVtbl matches ICoreWebView2Controller in WebView2.h (26 slots).
type ICoreWebView2ControllerVtbl struct {
	IUnknownVtbl
	GetIsVisible                      uintptr
	PutIsVisible                      uintptr
	GetBounds                         uintptr
	PutBounds                         uintptr
	GetZoomFactor                     uintptr
	PutZoomFactor                     uintptr
	AddZoomFactorChanged              uintptr
	RemoveZoomFactorChanged           uintptr
	SetBoundsAndZoomFactor            uintptr
	MoveFocus                         uintptr
	AddMoveFocusRequested             uintptr
	RemoveMoveFocusRequested          uintptr
	AddGotFocus                       uintptr
	RemoveGotFocus                    uintptr
	AddLostFocus                      uintptr
	RemoveLostFocus                   uintptr
	AddAcceleratorKeyPressed          uintptr
	RemoveAcceleratorKeyPressed       uintptr
	GetParentWindow                   uintptr
	PutParentWindow                   uintptr
	NotifyParentWindowPositionChanged uintptr
	Close                             uintptr
	GetCoreWebView2                   uintptr
}

// ICoreWebView2Controller2Vtbl extends ICoreWebView2Controller in WebView2.h (28 slots).
type ICoreWebView2Controller2Vtbl struct {
	ICoreWebView2ControllerVtbl
	GetDefaultBackgroundColor uintptr // 26
	PutDefaultBackgroundColor uintptr // 27
}

// ICoreWebView2CompositionControllerVtbl matches ICoreWebView2CompositionController in WebView2.h (11 slots).
type ICoreWebView2CompositionControllerVtbl struct {
	IUnknownVtbl
	GetRootVisualTarget uintptr // 3
	PutRootVisualTarget uintptr // 4
	SendMouseInput      uintptr // 5
	SendPointerInput    uintptr // 6
	GetCursor           uintptr // 7
	GetSystemCursorId   uintptr // 8
	AddCursorChanged    uintptr // 9
	RemoveCursorChanged uintptr // 10
}

// IDCompositionDeviceVtbl matches IDCompositionDevice in dcomp.h (slots 0..7).
type IDCompositionDeviceVtbl struct {
	IUnknownVtbl
	Commit                  uintptr // 3
	WaitForCommitCompletion uintptr // 4
	GetFrameStatistics      uintptr // 5
	CreateTargetForHwnd     uintptr // 6
	CreateVisual            uintptr // 7
}

// IDCompositionTargetVtbl matches IDCompositionTarget in dcomp.h (4 slots).
type IDCompositionTargetVtbl struct {
	IUnknownVtbl
	SetRoot uintptr // 3
}

// IDCompositionVisualVtbl matches IDCompositionVisual in dcomp.h (slots 0..19).
type IDCompositionVisualVtbl struct {
	IUnknownVtbl
	SetOffsetX1                uintptr // 3
	SetOffsetX2                uintptr // 4
	SetOffsetY1                uintptr // 5
	SetOffsetY2                uintptr // 6
	SetTransform1              uintptr // 7
	SetTransform2              uintptr // 8
	SetTransformParent         uintptr // 9
	SetEffect                  uintptr // 10
	SetBitmapInterpolationMode uintptr // 11
	SetBorderMode              uintptr // 12
	SetClip1                   uintptr // 13
	SetClip2                   uintptr // 14
	SetContent                 uintptr // 15
	AddVisual                  uintptr // 16
	RemoveVisual               uintptr // 17
	RemoveAllVisuals           uintptr // 18
	SetCompositeMode           uintptr // 19
}

// ICoreWebView2Vtbl matches ICoreWebView2 in WebView2.h (61 slots through RemoveWindowCloseRequested).
type ICoreWebView2Vtbl struct {
	IUnknownVtbl
	GetSettings                            uintptr // 3
	GetSource                              uintptr // 4
	Navigate                               uintptr // 5
	NavigateToString                       uintptr // 6
	AddNavigationStarting                  uintptr // 7
	RemoveNavigationStarting               uintptr // 8
	AddContentLoading                      uintptr // 9
	RemoveContentLoading                   uintptr // 10
	AddSourceChanged                       uintptr // 11
	RemoveSourceChanged                    uintptr // 12
	AddHistoryChanged                      uintptr // 13
	RemoveHistoryChanged                   uintptr // 14
	AddNavigationCompleted                 uintptr // 15
	RemoveNavigationCompleted              uintptr // 16
	AddFrameNavigationStarting             uintptr // 17
	RemoveFrameNavigationStarting          uintptr // 18
	AddFrameNavigationCompleted            uintptr // 19
	RemoveFrameNavigationCompleted         uintptr // 20
	AddScriptDialogOpening                 uintptr // 21
	RemoveScriptDialogOpening              uintptr // 22
	AddPermissionRequested                 uintptr // 23
	RemovePermissionRequested              uintptr // 24
	AddProcessFailed                       uintptr // 25
	RemoveProcessFailed                    uintptr // 26
	AddScriptToExecuteOnDocumentCreated    uintptr // 27
	RemoveScriptToExecuteOnDocumentCreated uintptr // 28
	ExecuteScript                          uintptr // 29
	CapturePreview                         uintptr // 30
	Reload                                 uintptr // 31
	PostWebMessageAsJson                   uintptr // 32
	PostWebMessageAsString                 uintptr // 33
	AddWebMessageReceived                  uintptr // 34
	RemoveWebMessageReceived               uintptr // 35
	CallDevToolsProtocolMethod             uintptr // 36
	GetBrowserProcessId                    uintptr // 37
	GetCanGoBack                           uintptr // 38
	GetCanGoForward                        uintptr // 39
	GoBack                                 uintptr // 40
	GoForward                              uintptr // 41
	GetDevToolsProtocolEventReceiver       uintptr // 42
	Stop                                   uintptr // 43
	AddNewWindowRequested                  uintptr // 44
	RemoveNewWindowRequested               uintptr // 45
	AddDocumentTitleChanged                uintptr // 46
	RemoveDocumentTitleChanged             uintptr // 47
	GetDocumentTitle                       uintptr // 48
	AddHostObjectToScript                  uintptr // 49
	RemoveHostObjectFromScript             uintptr // 50
	OpenDevToolsWindow                     uintptr // 51
	AddContainsFullScreenElementChanged    uintptr // 52
	RemoveContainsFullScreenElementChanged uintptr // 53
	GetContainsFullScreenElement           uintptr // 54
	AddWebResourceRequested                uintptr // 55
	RemoveWebResourceRequested             uintptr // 56
	AddWebResourceRequestedFilter          uintptr // 57
	RemoveWebResourceRequestedFilter       uintptr // 58
	AddWindowCloseRequested                uintptr // 59
	RemoveWindowCloseRequested             uintptr // 60
}

// ICoreWebView2_4Vtbl extends ICoreWebView2 through ICoreWebView2_4 in WebView2.h (77 slots).
type ICoreWebView2_4Vtbl struct {
	ICoreWebView2Vtbl
	// ICoreWebView2_2
	AddWebResourceResponseReceived    uintptr // 61
	RemoveWebResourceResponseReceived uintptr // 62
	NavigateWithWebResourceRequest    uintptr // 63
	AddDOMContentLoaded               uintptr // 64
	RemoveDOMContentLoaded            uintptr // 65
	GetCookieManager                  uintptr // 66
	GetEnvironment                    uintptr // 67
	// ICoreWebView2_3
	TrySuspend                           uintptr // 68
	Resume                               uintptr // 69
	GetIsSuspended                       uintptr // 70
	SetVirtualHostNameToFolderMapping    uintptr // 71
	ClearVirtualHostNameToFolderMapping  uintptr // 72
	// ICoreWebView2_4
	AddFrameCreated       uintptr // 73
	RemoveFrameCreated    uintptr // 74
	AddDownloadStarting   uintptr // 75
	RemoveDownloadStarting uintptr // 76
}

// ICoreWebView2SettingsVtbl matches ICoreWebView2Settings in WebView2.h (21 slots).
type ICoreWebView2SettingsVtbl struct {
	IUnknownVtbl
	GetIsScriptEnabled                uintptr // 3
	PutIsScriptEnabled                uintptr // 4
	GetIsWebMessageEnabled            uintptr // 5
	PutIsWebMessageEnabled            uintptr // 6
	GetAreDefaultScriptDialogsEnabled uintptr // 7
	PutAreDefaultScriptDialogsEnabled uintptr // 8
	GetIsStatusBarEnabled             uintptr // 9
	PutIsStatusBarEnabled             uintptr // 10
	GetAreDevToolsEnabled             uintptr // 11
	PutAreDevToolsEnabled             uintptr // 12
	GetAreDefaultContextMenusEnabled  uintptr // 13
	PutAreDefaultContextMenusEnabled  uintptr // 14
	GetAreHostObjectsAllowed          uintptr // 15
	PutAreHostObjectsAllowed          uintptr // 16
	GetIsZoomControlEnabled           uintptr // 17
	PutIsZoomControlEnabled           uintptr // 18
	GetIsBuiltInErrorPageEnabled      uintptr // 19
	PutIsBuiltInErrorPageEnabled      uintptr // 20
}

// ICoreWebView2Settings2Vtbl extends ICoreWebView2Settings through UserAgent in WebView2.h (23 slots).
type ICoreWebView2Settings2Vtbl struct {
	ICoreWebView2SettingsVtbl
	GetUserAgent uintptr // 21
	PutUserAgent uintptr // 22
}

// ICoreWebView2WebMessageReceivedEventArgsVtbl matches ICoreWebView2WebMessageReceivedEventArgs in WebView2.h (6 slots).
type ICoreWebView2WebMessageReceivedEventArgsVtbl struct {
	IUnknownVtbl
	GetSource                uintptr // 3
	GetWebMessageAsJson      uintptr // 4
	TryGetWebMessageAsString uintptr // 5
}

// ICoreWebView2WebResourceRequestedEventArgsVtbl matches ICoreWebView2WebResourceRequestedEventArgs in WebView2.h (8 slots).
type ICoreWebView2WebResourceRequestedEventArgsVtbl struct {
	IUnknownVtbl
	GetRequest         uintptr // 3
	GetResponse        uintptr // 4
	PutResponse        uintptr // 5
	GetDeferral        uintptr // 6
	GetResourceContext uintptr // 7
}

// ICoreWebView2WebResourceRequestVtbl matches ICoreWebView2WebResourceRequest in WebView2.h (10 slots).
type ICoreWebView2WebResourceRequestVtbl struct {
	IUnknownVtbl
	GetUri     uintptr // 3
	PutUri     uintptr // 4
	GetMethod  uintptr // 5
	PutMethod  uintptr // 6
	GetContent uintptr // 7
	PutContent uintptr // 8
	GetHeaders uintptr // 9
}

// ICoreWebView2WebResourceResponseVtbl matches ICoreWebView2WebResourceResponse in WebView2.h (10 slots).
type ICoreWebView2WebResourceResponseVtbl struct {
	IUnknownVtbl
	GetContent      uintptr // 3
	PutContent      uintptr // 4
	GetHeaders      uintptr // 5
	GetStatusCode   uintptr // 6
	PutStatusCode   uintptr // 7
	GetReasonPhrase uintptr // 8
	PutReasonPhrase uintptr // 9
}

// ICoreWebView2HttpRequestHeadersVtbl matches ICoreWebView2HttpRequestHeaders in WebView2.h (9 slots).
type ICoreWebView2HttpRequestHeadersVtbl struct {
	IUnknownVtbl
	GetHeader    uintptr // 3
	GetHeaders   uintptr // 4
	Contains     uintptr // 5
	SetHeader    uintptr // 6
	RemoveHeader uintptr // 7
	GetIterator  uintptr // 8
}

// ICoreWebView2HttpHeadersCollectionIteratorVtbl matches ICoreWebView2HttpHeadersCollectionIterator in WebView2.h (6 slots).
type ICoreWebView2HttpHeadersCollectionIteratorVtbl struct {
	IUnknownVtbl
	GetCurrentHeader    uintptr // 3
	GetHasCurrentHeader uintptr // 4
	MoveNext            uintptr // 5
}

// ICoreWebView2NavigationStartingEventArgsVtbl matches ICoreWebView2NavigationStartingEventArgs in WebView2.h (10 slots).
type ICoreWebView2NavigationStartingEventArgsVtbl struct {
	IUnknownVtbl
	GetUri             uintptr // 3
	GetIsUserInitiated uintptr // 4
	GetIsRedirected    uintptr // 5
	GetRequestHeaders  uintptr // 6
	GetCancel          uintptr // 7
	PutCancel          uintptr // 8
	GetNavigationId    uintptr // 9
}

// ICoreWebView2ContentLoadingEventArgsVtbl matches ICoreWebView2ContentLoadingEventArgs in WebView2.h (5 slots).
type ICoreWebView2ContentLoadingEventArgsVtbl struct {
	IUnknownVtbl
	GetIsErrorPage  uintptr // 3
	GetNavigationId uintptr // 4
}

// ICoreWebView2NavigationCompletedEventArgsVtbl matches ICoreWebView2NavigationCompletedEventArgs in WebView2.h (6 slots).
type ICoreWebView2NavigationCompletedEventArgsVtbl struct {
	IUnknownVtbl
	GetIsSuccess      uintptr // 3
	GetWebErrorStatus uintptr // 4
	GetNavigationId   uintptr // 5
}

// ICoreWebView2NewWindowRequestedEventArgsVtbl matches ICoreWebView2NewWindowRequestedEventArgs in WebView2.h (10 slots).
type ICoreWebView2NewWindowRequestedEventArgsVtbl struct {
	IUnknownVtbl
	GetUri             uintptr // 3
	PutNewWindow       uintptr // 4
	GetNewWindow       uintptr // 5
	PutHandled         uintptr // 6
	GetHandled         uintptr // 7
	GetIsUserInitiated uintptr // 8
	GetDeferral        uintptr // 9
}

// ICoreWebView2DownloadStartingEventArgsVtbl matches ICoreWebView2DownloadStartingEventArgs in WebView2.h (11 slots).
type ICoreWebView2DownloadStartingEventArgsVtbl struct {
	IUnknownVtbl
	GetDownloadOperation uintptr // 3
	GetCancel            uintptr // 4
	PutCancel            uintptr // 5
	GetResultFilePath    uintptr // 6
	PutResultFilePath    uintptr // 7
	GetHandled           uintptr // 8
	PutHandled           uintptr // 9
	GetDeferral          uintptr // 10
}

// ICoreWebView2DownloadOperationVtbl matches ICoreWebView2DownloadOperation in WebView2.h (22 slots).
type ICoreWebView2DownloadOperationVtbl struct {
	IUnknownVtbl
	AddBytesReceivedChanged       uintptr // 3
	RemoveBytesReceivedChanged    uintptr // 4
	AddEstimatedEndTimeChanged    uintptr // 5
	RemoveEstimatedEndTimeChanged uintptr // 6
	AddStateChanged               uintptr // 7
	RemoveStateChanged            uintptr // 8
	GetUri                        uintptr // 9
	GetContentDisposition         uintptr // 10
	GetMimeType                   uintptr // 11
	GetTotalBytesToReceive        uintptr // 12
	GetBytesReceived              uintptr // 13
	GetEstimatedEndTime           uintptr // 14
	GetResultFilePath             uintptr // 15
	GetState                      uintptr // 16
	GetInterruptReason            uintptr // 17
	Cancel                        uintptr // 18
	Pause                         uintptr // 19
	Resume                        uintptr // 20
	GetCanResume                  uintptr // 21
}

// ICoreWebView2DeferralVtbl matches ICoreWebView2Deferral in WebView2.h (4 slots).
type ICoreWebView2DeferralVtbl struct {
	IUnknownVtbl
	Complete uintptr // 3
}

// COM interface handle wrapper structs (each begins with a pointer to its Vtbl).
type (
	ICoreWebView2Environment           struct{ Vtbl *ICoreWebView2EnvironmentVtbl }
	ICoreWebView2Environment3          struct{ Vtbl *ICoreWebView2Environment3Vtbl }
	ICoreWebView2Controller            struct{ Vtbl *ICoreWebView2ControllerVtbl }
	ICoreWebView2Controller2           struct{ Vtbl *ICoreWebView2Controller2Vtbl }
	ICoreWebView2CompositionController struct{ Vtbl *ICoreWebView2CompositionControllerVtbl }
	IDCompositionDevice                struct{ Vtbl *IDCompositionDeviceVtbl }
	IDCompositionTarget                struct{ Vtbl *IDCompositionTargetVtbl }
	IDCompositionVisual                struct{ Vtbl *IDCompositionVisualVtbl }
	ICoreWebView2                      struct{ Vtbl *ICoreWebView2Vtbl }
	ICoreWebView2_4                          struct{ Vtbl *ICoreWebView2_4Vtbl }
	ICoreWebView2Settings                    struct{ Vtbl *ICoreWebView2SettingsVtbl }
	ICoreWebView2Settings2                   struct{ Vtbl *ICoreWebView2Settings2Vtbl }
	ICoreWebView2WebMessageReceivedEventArgs struct {
		Vtbl *ICoreWebView2WebMessageReceivedEventArgsVtbl
	}
	ICoreWebView2WebResourceRequestedEventArgs struct {
		Vtbl *ICoreWebView2WebResourceRequestedEventArgsVtbl
	}
	ICoreWebView2WebResourceRequest struct {
		Vtbl *ICoreWebView2WebResourceRequestVtbl
	}
	ICoreWebView2WebResourceResponse struct {
		Vtbl *ICoreWebView2WebResourceResponseVtbl
	}
	ICoreWebView2HttpRequestHeaders struct {
		Vtbl *ICoreWebView2HttpRequestHeadersVtbl
	}
	ICoreWebView2HttpHeadersCollectionIterator struct {
		Vtbl *ICoreWebView2HttpHeadersCollectionIteratorVtbl
	}
	ICoreWebView2NavigationStartingEventArgs struct {
		Vtbl *ICoreWebView2NavigationStartingEventArgsVtbl
	}
	ICoreWebView2ContentLoadingEventArgs struct {
		Vtbl *ICoreWebView2ContentLoadingEventArgsVtbl
	}
	ICoreWebView2NavigationCompletedEventArgs struct {
		Vtbl *ICoreWebView2NavigationCompletedEventArgsVtbl
	}
	ICoreWebView2NewWindowRequestedEventArgs struct {
		Vtbl *ICoreWebView2NewWindowRequestedEventArgsVtbl
	}
	ICoreWebView2DownloadStartingEventArgs struct {
		Vtbl *ICoreWebView2DownloadStartingEventArgsVtbl
	}
	ICoreWebView2DownloadOperation struct {
		Vtbl *ICoreWebView2DownloadOperationVtbl
	}
	ICoreWebView2Deferral struct{ Vtbl *ICoreWebView2DeferralVtbl }
	IStream               struct{ Vtbl *IStreamVtbl }
)

// ComputeWindowStyle returns the Win32 window style bitmask for opts.
func ComputeWindowStyle(opts struct {
	Resizable   bool
	HiddenTitle bool
}) uint32 {
	style := uint32(WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX)
	if opts.Resizable {
		style |= WS_THICKFRAME | WS_MAXIMIZEBOX
	}
	return style
}

// ComputeCreateWindowParams computes Win32 extended style and initial top-left
// coordinates for CreateWindowExW. Both normal and smoke-test modes use a real
// standard overlapped top-level window (exStyle=0) at valid non-negative screen
// coordinates so WebView2's CreateCoreWebView2Controller never rejects the HWND
// with ERROR_INVALID_WINDOW_HANDLE (0x80070578).
func ComputeCreateWindowParams(_ bool, outerW, outerH, screenW, screenH int) (exStyle uint32, x, y int32) {
	if screenW > 0 && outerW > 0 {
		if cx := (screenW - outerW) / 2; cx > 0 {
			x = int32(cx)
		}
	}
	if screenH > 0 && outerH > 0 {
		if cy := (screenH - outerH) / 2; cy > 0 {
			y = int32(cy)
		}
	}
	return 0, x, y
}

// SucceededHRESULT reports whether an HRESULT represents COM success (>= 0 as int32).
func SucceededHRESULT(hr uintptr) bool {
	return int32(hr) >= 0
}

// DefaultWebView2BrowserArguments are the additional Chromium switches every Gouri
// WebView2 environment is created with. msWebOOUI removes the text-selection "mini
// menu" (wry#535), msPdfOOUI its PDF equivalent, and msSmartScreenProtection stops
// SmartScreen from checking every app navigation over the network (tauri#1345).
const DefaultWebView2BrowserArguments = "--disable-features=msWebOOUI,msPdfOOUI,msSmartScreenProtection --autoplay-policy=no-user-gesture-required"

// WebView2 environment creation constants matching WebView2Loader / EmbeddedBrowserWebView.dll.
const (
	// DefaultTargetCompatibleBrowserVersion is a valid 4-part WebView2 SDK version
	// supporting ICoreWebView2EnvironmentOptions4 custom scheme registrations.
	// Passing an empty string from get_TargetCompatibleBrowserVersion causes
	// EmbeddedBrowserWebView.dll to return HRESULT 0x80070057 (E_INVALIDARG).
	DefaultTargetCompatibleBrowserVersion = "111.0.1661.34"

	// WebView2InternalCheckRunningInstance enables running-instance checks in
	// EmbeddedBrowserWebView.dll!CreateWebViewEnvironmentWithOptionsInternal.
	WebView2InternalCheckRunningInstance uintptr = 1
	// WebView2RuntimeTypeInstalled selects the installed Evergreen WebView2 Runtime.
	WebView2RuntimeTypeInstalled uintptr = 0
	// WebView2RuntimeTypeEmbedded selects a Fixed Version embedded WebView2 Runtime.
	WebView2RuntimeTypeEmbedded uintptr = 1
)

// PackCreateEnvironmentArgs packs the syscall argument slice for either:
//   - WebView2Loader.dll!CreateCoreWebView2EnvironmentWithOptions (4 args):
//     (browserExecutableFolder, userDataFolder, envOptions, completedHandler)
//   - EmbeddedBrowserWebView.dll!CreateWebViewEnvironmentWithOptionsInternal (5 args):
//     (checkRunningInstance=1, runtimeType=0, userDataFolder, envOptions, completedHandler)
func PackCreateEnvironmentArgs(
	isInternal bool,
	browserExecutableFolderPtr uintptr,
	userDataFolderPtr uintptr,
	envOptionsPtr uintptr,
	completedHandlerPtr uintptr,
) []uintptr {
	if isInternal {
		return []uintptr{
			WebView2InternalCheckRunningInstance,
			WebView2RuntimeTypeInstalled,
			userDataFolderPtr,
			envOptionsPtr,
			completedHandlerPtr,
		}
	}
	return []uintptr{
		browserExecutableFolderPtr,
		userDataFolderPtr,
		envOptionsPtr,
		completedHandlerPtr,
	}
}

// ExtractWebView2RuntimeVersion extracts a 4-part browser version (major.minor.build.patch)
// from an EmbeddedBrowserWebView.dll path such as
// `...\EdgeWebView\Application\158.0.4370.61\EBWebView\x64\EmbeddedBrowserWebView.dll`.
// Returns DefaultTargetCompatibleBrowserVersion if no 4-part version segment is present.
func ExtractWebView2RuntimeVersion(dllPath string) string {
	normalized := strings.ReplaceAll(strings.TrimSpace(dllPath), "\\", "/")
	parts := strings.Split(normalized, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if isFourPartVersion(parts[i]) {
			return parts[i]
		}
	}
	return DefaultTargetCompatibleBrowserVersion
}

func isFourPartVersion(s string) bool {
	if s == "" {
		return false
	}
	segs := strings.Split(s, ".")
	if len(segs) != 4 {
		return false
	}
	for _, seg := range segs {
		if seg == "" {
			return false
		}
		for i := 0; i < len(seg); i++ {
			if seg[i] < '0' || seg[i] > '9' {
				return false
			}
		}
	}
	return true
}

// DefaultAllowedOriginsForScheme returns valid WebView2 origin patterns for
// ICoreWebView2CustomSchemeRegistration::GetAllowedOrigins. Bare "*" is avoided
// because WebView2 origin validation expects explicit "scheme://host" patterns.
// It always allows the target scheme, gouri://*, http://*, https://*, and any
// additional registered custom schemes so cross-scheme CORS fetch() calls
// between gouri://localhost and other custom schemes are permitted by WebView2.
func DefaultAllowedOriginsForScheme(scheme string, extraSchemes ...string) []string {
	s := strings.ToLower(strings.TrimSpace(scheme))
	if s == "" {
		s = "gouri"
	}
	seen := make(map[string]struct{}, 4+len(extraSchemes))
	out := make([]string, 0, 4+len(extraSchemes))
	addSchemeOrigin := func(name string) {
		n := strings.ToLower(strings.TrimSpace(name))
		if n == "" || strings.Contains(n, "://") {
			return
		}
		origin := n + "://*"
		if _, dup := seen[origin]; dup {
			return
		}
		seen[origin] = struct{}{}
		out = append(out, origin)
	}
	addSchemeOrigin(s)
	addSchemeOrigin("gouri")
	addSchemeOrigin("http")
	addSchemeOrigin("https")
	for _, extra := range extraSchemes {
		addSchemeOrigin(extra)
	}
	return out
}

// MouseInputEvent describes a translated Win32 mouse message ready for
// ICoreWebView2CompositionController::SendMouseInput.
type MouseInputEvent struct {
	Kind           uint32
	VirtualKeys    uint32
	MouseData      uint32
	Point          POINT
	IsScreenCoords bool
	IsButtonDown   bool
	IsButtonUp     bool
	IsMouseMove    bool
	IsMouseLeave   bool
	RetVal         uintptr
}

// TranslateWin32MouseMessage maps a Win32 mouse window message into a
// MouseInputEvent for DirectComposition WebView2 input forwarding.
func TranslateWin32MouseMessage(msg, wParam, lParam uintptr) (MouseInputEvent, bool) {
	pointFromLParam := func(lp uintptr) POINT {
		return POINT{
			X: int32(int16(uint16(lp & 0xFFFF))),
			Y: int32(int16(uint16((lp >> 16) & 0xFFFF))),
		}
	}
	vkeys := uint32(wParam) & coreWebView2MouseVirtualKeysMask

	switch msg {
	case WM_MOUSEMOVE:
		return MouseInputEvent{
			Kind:        COREWEBVIEW2_MOUSE_EVENT_KIND_MOVE,
			VirtualKeys: vkeys,
			Point:       pointFromLParam(lParam),
			IsMouseMove: true,
		}, true
	case WM_LBUTTONDOWN, WM_RBUTTONDOWN, WM_MBUTTONDOWN:
		return MouseInputEvent{
			Kind:         uint32(msg),
			VirtualKeys:  vkeys,
			Point:        pointFromLParam(lParam),
			IsButtonDown: true,
		}, true
	case WM_LBUTTONUP, WM_RBUTTONUP, WM_MBUTTONUP:
		return MouseInputEvent{
			Kind:        uint32(msg),
			VirtualKeys: vkeys,
			Point:       pointFromLParam(lParam),
			IsButtonUp:  true,
		}, true
	case WM_LBUTTONDBLCLK, WM_RBUTTONDBLCLK, WM_MBUTTONDBLCLK:
		return MouseInputEvent{
			Kind:        uint32(msg),
			VirtualKeys: vkeys,
			Point:       pointFromLParam(lParam),
		}, true
	case WM_XBUTTONDOWN:
		return MouseInputEvent{
			Kind:         COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_DOWN,
			VirtualKeys:  vkeys,
			MouseData:    uint32(uint16((wParam >> 16) & 0xFFFF)),
			Point:        pointFromLParam(lParam),
			IsButtonDown: true,
			RetVal:       1,
		}, true
	case WM_XBUTTONUP:
		return MouseInputEvent{
			Kind:        COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_UP,
			VirtualKeys: vkeys,
			MouseData:   uint32(uint16((wParam >> 16) & 0xFFFF)),
			Point:       pointFromLParam(lParam),
			IsButtonUp:  true,
			RetVal:      1,
		}, true
	case WM_XBUTTONDBLCLK:
		return MouseInputEvent{
			Kind:        COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_DOUBLE_CLICK,
			VirtualKeys: vkeys,
			MouseData:   uint32(uint16((wParam >> 16) & 0xFFFF)),
			Point:       pointFromLParam(lParam),
			RetVal:      1,
		}, true
	case WM_MOUSEWHEEL:
		return MouseInputEvent{
			Kind:           COREWEBVIEW2_MOUSE_EVENT_KIND_WHEEL,
			VirtualKeys:    vkeys,
			MouseData:      uint32(int32(int16(uint16((wParam >> 16) & 0xFFFF)))),
			Point:          pointFromLParam(lParam),
			IsScreenCoords: true,
		}, true
	case WM_MOUSEHWHEEL:
		return MouseInputEvent{
			Kind:           COREWEBVIEW2_MOUSE_EVENT_KIND_HORIZONTAL_WHEEL,
			VirtualKeys:    vkeys,
			MouseData:      uint32(int32(int16(uint16((wParam >> 16) & 0xFFFF)))),
			Point:          pointFromLParam(lParam),
			IsScreenCoords: true,
		}, true
	case WM_MOUSELEAVE:
		return MouseInputEvent{
			Kind:         COREWEBVIEW2_MOUSE_EVENT_KIND_LEAVE,
			IsMouseLeave: true,
		}, true
	default:
		return MouseInputEvent{}, false
	}
}

// IsHarmlessControllerAbort reports whether a failed WebView2 controller creation
// HRESULT represents an expected cancellation (E_ABORT or a window already closed)
// rather than an actionable runtime error.
func IsHarmlessControllerAbort(hr uintptr, windowClosed bool) bool {
	return windowClosed || uint32(hr) == uint32(HRESULT_E_ABORT)
}
