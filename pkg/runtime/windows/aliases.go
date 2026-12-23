package windows

import syswin32 "github.com/choism4/gouri/internal/port/sys/win32"

// Re-exported Win32 types moved to internal/port/sys/win32.
type (
	GUID                 = syswin32.GUID
	RECT                 = syswin32.RECT
	POINT                = syswin32.POINT
	ICONINFO             = syswin32.ICONINFO
	BITMAPINFOHEADER     = syswin32.BITMAPINFOHEADER
	BITMAPINFO           = syswin32.BITMAPINFO
	WINDOWPLACEMENT      = syswin32.WINDOWPLACEMENT
	ITaskbarList2Vtbl    = syswin32.ITaskbarList2Vtbl
	ITaskbarList2        = syswin32.ITaskbarList2
	TRACKMOUSEEVENT      = syswin32.TRACKMOUSEEVENT
	MONITORINFO          = syswin32.MONITORINFO
	MONITORINFOEXW       = syswin32.MONITORINFOEXW
	MINMAXINFO           = syswin32.MINMAXINFO
	MARGINS              = syswin32.MARGINS
	NCCALCSIZE_PARAMS    = syswin32.NCCALCSIZE_PARAMS
	APPBARDATA           = syswin32.APPBARDATA
	MSG                  = syswin32.MSG
	WNDCLASSEXW          = syswin32.WNDCLASSEXW
	OPENFILENAMEW        = syswin32.OPENFILENAMEW
	IUnknownVtbl         = syswin32.IUnknownVtbl
	IStreamVtbl          = syswin32.IStreamVtbl
	IStream              = syswin32.IStream
	AutoHideTaskbarEdges = syswin32.AutoHideTaskbarEdges
)

// Re-exported Win32 GUID and error variables moved to internal/port/sys/win32.
var (
	IIDUnknown        = syswin32.IIDUnknown
	CLSIDTaskbarList  = syswin32.CLSIDTaskbarList
	IIDTaskbarList2   = syswin32.IIDTaskbarList2
	ErrStreamTooLarge = syswin32.ErrStreamTooLarge
)

// Re-exported Win32 constants moved to internal/port/sys/win32.
const (
	HRESULT_S_OK               = syswin32.HRESULT_S_OK
	HRESULT_S_FALSE            = syswin32.HRESULT_S_FALSE
	HRESULT_E_NOINTERFACE      = syswin32.HRESULT_E_NOINTERFACE
	HRESULT_E_POINTER          = syswin32.HRESULT_E_POINTER
	HRESULT_E_ABORT            = syswin32.HRESULT_E_ABORT
	HRESULT_E_FAIL             = syswin32.HRESULT_E_FAIL
	HRESULT_E_INVALIDARG       = syswin32.HRESULT_E_INVALIDARG
	HRESULT_CO_E_ALREADYINIT   = syswin32.HRESULT_CO_E_ALREADYINIT
	HRESULT_RPC_E_CHANGED_MODE = syswin32.HRESULT_RPC_E_CHANGED_MODE
	COINIT_APARTMENTTHREADED   = syswin32.COINIT_APARTMENTTHREADED
	CLSCTX_INPROC_SERVER       = syswin32.CLSCTX_INPROC_SERVER

	DefaultMaxRequestBodyBytes = syswin32.DefaultMaxRequestBodyBytes

	CS_HREDRAW = syswin32.CS_HREDRAW
	CS_VREDRAW = syswin32.CS_VREDRAW
	CS_DBLCLKS = syswin32.CS_DBLCLKS

	WS_OVERLAPPED       = syswin32.WS_OVERLAPPED
	WS_POPUP            = syswin32.WS_POPUP
	WS_CHILD            = syswin32.WS_CHILD
	WS_CLIPSIBLINGS     = syswin32.WS_CLIPSIBLINGS
	WS_CLIPCHILDREN     = syswin32.WS_CLIPCHILDREN
	WS_CAPTION          = syswin32.WS_CAPTION
	WS_SYSMENU          = syswin32.WS_SYSMENU
	WS_THICKFRAME       = syswin32.WS_THICKFRAME
	WS_MINIMIZEBOX      = syswin32.WS_MINIMIZEBOX
	WS_MAXIMIZEBOX      = syswin32.WS_MAXIMIZEBOX
	WS_VISIBLE          = syswin32.WS_VISIBLE
	WS_MAXIMIZE         = syswin32.WS_MAXIMIZE
	WS_OVERLAPPEDWINDOW = syswin32.WS_OVERLAPPEDWINDOW

	WS_EX_TOOLWINDOW          = syswin32.WS_EX_TOOLWINDOW
	WS_EX_NOREDIRECTIONBITMAP = syswin32.WS_EX_NOREDIRECTIONBITMAP
	WS_EX_NOACTIVATE          = syswin32.WS_EX_NOACTIVATE

	CW_USEDEFAULT = syswin32.CW_USEDEFAULT

	SW_HIDE           = syswin32.SW_HIDE
	SW_SHOWNORMAL     = syswin32.SW_SHOWNORMAL
	SW_SHOWMAXIMIZED  = syswin32.SW_SHOWMAXIMIZED
	SW_SHOWNOACTIVATE = syswin32.SW_SHOWNOACTIVATE
	SW_SHOW           = syswin32.SW_SHOW
	SW_MINIMIZE       = syswin32.SW_MINIMIZE
	SW_RESTORE        = syswin32.SW_RESTORE

	SWP_NOSIZE       = syswin32.SWP_NOSIZE
	SWP_NOMOVE       = syswin32.SWP_NOMOVE
	SWP_NOZORDER     = syswin32.SWP_NOZORDER
	SWP_NOACTIVATE   = syswin32.SWP_NOACTIVATE
	SWP_FRAMECHANGED = syswin32.SWP_FRAMECHANGED
	SWP_SHOWWINDOW   = syswin32.SWP_SHOWWINDOW

	WM_DESTROY       = syswin32.WM_DESTROY
	WM_MOVE          = syswin32.WM_MOVE
	WM_SIZE          = syswin32.WM_SIZE
	WM_ACTIVATE      = syswin32.WM_ACTIVATE
	WM_SETFOCUS      = syswin32.WM_SETFOCUS
	WM_KILLFOCUS     = syswin32.WM_KILLFOCUS
	WM_CLOSE         = syswin32.WM_CLOSE
	WM_QUIT          = syswin32.WM_QUIT
	WM_ERASEBKGND    = syswin32.WM_ERASEBKGND
	WM_SETTINGCHANGE = syswin32.WM_SETTINGCHANGE
	WM_SETCURSOR     = syswin32.WM_SETCURSOR
	WM_GETMINMAXINFO = syswin32.WM_GETMINMAXINFO
	WM_SETICON       = syswin32.WM_SETICON
	WM_NCCALCSIZE    = syswin32.WM_NCCALCSIZE
	WM_NCHITTEST     = syswin32.WM_NCHITTEST
	WM_NCLBUTTONDOWN = syswin32.WM_NCLBUTTONDOWN
	WM_MOUSEMOVE     = syswin32.WM_MOUSEMOVE
	WM_LBUTTONDOWN   = syswin32.WM_LBUTTONDOWN
	WM_LBUTTONUP     = syswin32.WM_LBUTTONUP
	WM_LBUTTONDBLCLK = syswin32.WM_LBUTTONDBLCLK
	WM_RBUTTONDOWN   = syswin32.WM_RBUTTONDOWN
	WM_RBUTTONUP     = syswin32.WM_RBUTTONUP
	WM_RBUTTONDBLCLK = syswin32.WM_RBUTTONDBLCLK
	WM_MBUTTONDOWN   = syswin32.WM_MBUTTONDOWN
	WM_MBUTTONUP     = syswin32.WM_MBUTTONUP
	WM_MBUTTONDBLCLK = syswin32.WM_MBUTTONDBLCLK
	WM_MOUSEWHEEL    = syswin32.WM_MOUSEWHEEL
	WM_XBUTTONDOWN   = syswin32.WM_XBUTTONDOWN
	WM_XBUTTONUP     = syswin32.WM_XBUTTONUP
	WM_XBUTTONDBLCLK = syswin32.WM_XBUTTONDBLCLK
	WM_MOUSEHWHEEL   = syswin32.WM_MOUSEHWHEEL
	WM_ENTERSIZEMOVE = syswin32.WM_ENTERSIZEMOVE
	WM_EXITSIZEMOVE  = syswin32.WM_EXITSIZEMOVE
	WM_DROPFILES     = syswin32.WM_DROPFILES
	WM_MOUSELEAVE    = syswin32.WM_MOUSELEAVE
	WM_DPICHANGED    = syswin32.WM_DPICHANGED
	WM_APP           = syswin32.WM_APP
	WM_APP_DISPATCH  = syswin32.WM_APP_DISPATCH

	WA_INACTIVE    = syswin32.WA_INACTIVE
	SIZE_MINIMIZED = syswin32.SIZE_MINIMIZED

	ICON_SMALL = syswin32.ICON_SMALL
	ICON_BIG   = syswin32.ICON_BIG

	BI_RGB         = syswin32.BI_RGB
	DIB_RGB_COLORS = syswin32.DIB_RGB_COLORS

	GWL_STYLE = syswin32.GWL_STYLE

	HWND_TOP       = syswin32.HWND_TOP
	HWND_BOTTOM    = syswin32.HWND_BOTTOM
	HWND_TOPMOST   = syswin32.HWND_TOPMOST
	HWND_NOTOPMOST = syswin32.HWND_NOTOPMOST

	MONITOR_DEFAULTTONEAREST = syswin32.MONITOR_DEFAULTTONEAREST
	MONITOR_DEFAULTTONULL    = syswin32.MONITOR_DEFAULTTONULL
	MONITORINFOF_PRIMARY     = syswin32.MONITORINFOF_PRIMARY
	MDT_EFFECTIVE_DPI        = syswin32.MDT_EFFECTIVE_DPI

	DWMWA_USE_IMMERSIVE_DARK_MODE_PRE20H1 = syswin32.DWMWA_USE_IMMERSIVE_DARK_MODE_PRE20H1
	DWMWA_USE_IMMERSIVE_DARK_MODE         = syswin32.DWMWA_USE_IMMERSIVE_DARK_MODE
	DWMWA_WINDOW_CORNER_PREFERENCE        = syswin32.DWMWA_WINDOW_CORNER_PREFERENCE

	DWMWCP_DEFAULT    = syswin32.DWMWCP_DEFAULT
	DWMWCP_DONOTROUND = syswin32.DWMWCP_DONOTROUND
	DWMWCP_ROUND      = syswin32.DWMWCP_ROUND
	DWMWCP_ROUNDSMALL = syswin32.DWMWCP_ROUNDSMALL

	HTCLIENT      = syswin32.HTCLIENT
	HTCAPTION     = syswin32.HTCAPTION
	HTLEFT        = syswin32.HTLEFT
	HTRIGHT       = syswin32.HTRIGHT
	HTTOP         = syswin32.HTTOP
	HTTOPLEFT     = syswin32.HTTOPLEFT
	HTTOPRIGHT    = syswin32.HTTOPRIGHT
	HTBOTTOM      = syswin32.HTBOTTOM
	HTBOTTOMLEFT  = syswin32.HTBOTTOMLEFT
	HTBOTTOMRIGHT = syswin32.HTBOTTOMRIGHT
	TME_LEAVE     = syswin32.TME_LEAVE

	IDC_ARROW         = syswin32.IDC_ARROW
	COLOR_WINDOW      = syswin32.COLOR_WINDOW
	HWND_MESSAGE      = syswin32.HWND_MESSAGE
	SM_CXSCREEN       = syswin32.SM_CXSCREEN
	SM_CYSCREEN       = syswin32.SM_CYSCREEN
	SM_CXFRAME        = syswin32.SM_CXFRAME
	SM_CYFRAME        = syswin32.SM_CYFRAME
	SM_CXPADDEDBORDER = syswin32.SM_CXPADDEDBORDER

	ABM_GETAUTOHIDEBAR = syswin32.ABM_GETAUTOHIDEBAR
	ABE_LEFT           = syswin32.ABE_LEFT
	ABE_TOP            = syswin32.ABE_TOP
	ABE_RIGHT          = syswin32.ABE_RIGHT
	ABE_BOTTOM         = syswin32.ABE_BOTTOM

	RRF_RT_REG_DWORD = syswin32.RRF_RT_REG_DWORD
	MB_OK            = syswin32.MB_OK
	MB_OKCANCEL      = syswin32.MB_OKCANCEL
	MB_ICONERROR     = syswin32.MB_ICONERROR
	MB_ICONWARNING   = syswin32.MB_ICONWARNING
	MB_ICONINFO      = syswin32.MB_ICONINFO
	IDOK             = syswin32.IDOK

	OFN_OVERWRITEPROMPT  = syswin32.OFN_OVERWRITEPROMPT
	OFN_NOCHANGEDIR      = syswin32.OFN_NOCHANGEDIR
	OFN_ALLOWMULTISELECT = syswin32.OFN_ALLOWMULTISELECT
	OFN_PATHMUSTEXIST    = syswin32.OFN_PATHMUSTEXIST
	OFN_FILEMUSTEXIST    = syswin32.OFN_FILEMUSTEXIST
	OFN_EXPLORER         = syswin32.OFN_EXPLORER
)

// Re-exported Win32 helpers moved to internal/port/sys/win32.
func MustParseGUID(s string) GUID { return syswin32.MustParseGUID(s) }
func SucceededHRESULT(hr uintptr) bool { return syswin32.SucceededHRESULT(hr) }
func NormalizeAppUserModelID(identifier string) string { return syswin32.NormalizeAppUserModelID(identifier) }
func ValidateIconRGBA(rgba []byte, width, height int) error { return syswin32.ValidateIconRGBA(rgba, width, height) }
func BuildWin32IconBuffers(rgba []byte, width, height int) (colorBits []byte, andMask []byte, err error) {
	return syswin32.BuildWin32IconBuffers(rgba, width, height)
}
func WMSetIconArgs(hIcon uintptr) [2][2]uintptr { return syswin32.WMSetIconArgs(hIcon) }
