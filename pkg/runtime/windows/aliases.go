package windows

import (
	syswv2 "github.com/choism4/gouri/internal/port/sys/webview2"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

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

// Re-exported WebView2 and DirectComposition types moved to internal/port/sys/webview2.
type (
	EventRegistrationToken                             = syswv2.EventRegistrationToken
	COREWEBVIEW2_COLOR                                 = syswv2.COREWEBVIEW2_COLOR
	COMHandlerVtbl                                     = syswv2.COMHandlerVtbl
	ICoreWebView2EnvironmentVtbl                       = syswv2.ICoreWebView2EnvironmentVtbl
	ICoreWebView2Environment3Vtbl                      = syswv2.ICoreWebView2Environment3Vtbl
	ICoreWebView2EnvironmentOptionsVtbl                = syswv2.ICoreWebView2EnvironmentOptionsVtbl
	ICoreWebView2EnvironmentOptions4Vtbl               = syswv2.ICoreWebView2EnvironmentOptions4Vtbl
	ICoreWebView2CustomSchemeRegistrationVtbl          = syswv2.ICoreWebView2CustomSchemeRegistrationVtbl
	ICoreWebView2ControllerVtbl                        = syswv2.ICoreWebView2ControllerVtbl
	ICoreWebView2Controller2Vtbl                       = syswv2.ICoreWebView2Controller2Vtbl
	ICoreWebView2CompositionControllerVtbl             = syswv2.ICoreWebView2CompositionControllerVtbl
	IDCompositionDeviceVtbl                            = syswv2.IDCompositionDeviceVtbl
	IDCompositionTargetVtbl                            = syswv2.IDCompositionTargetVtbl
	IDCompositionVisualVtbl                            = syswv2.IDCompositionVisualVtbl
	ICoreWebView2Vtbl                                 = syswv2.ICoreWebView2Vtbl
	ICoreWebView2_4Vtbl                               = syswv2.ICoreWebView2_4Vtbl
	ICoreWebView2SettingsVtbl                         = syswv2.ICoreWebView2SettingsVtbl
	ICoreWebView2Settings2Vtbl                        = syswv2.ICoreWebView2Settings2Vtbl
	ICoreWebView2WebMessageReceivedEventArgsVtbl      = syswv2.ICoreWebView2WebMessageReceivedEventArgsVtbl
	ICoreWebView2WebResourceRequestedEventArgsVtbl    = syswv2.ICoreWebView2WebResourceRequestedEventArgsVtbl
	ICoreWebView2WebResourceRequestVtbl                = syswv2.ICoreWebView2WebResourceRequestVtbl
	ICoreWebView2WebResourceResponseVtbl               = syswv2.ICoreWebView2WebResourceResponseVtbl
	ICoreWebView2HttpRequestHeadersVtbl                = syswv2.ICoreWebView2HttpRequestHeadersVtbl
	ICoreWebView2HttpHeadersCollectionIteratorVtbl    = syswv2.ICoreWebView2HttpHeadersCollectionIteratorVtbl
	ICoreWebView2NavigationStartingEventArgsVtbl      = syswv2.ICoreWebView2NavigationStartingEventArgsVtbl
	ICoreWebView2ContentLoadingEventArgsVtbl          = syswv2.ICoreWebView2ContentLoadingEventArgsVtbl
	ICoreWebView2NavigationCompletedEventArgsVtbl     = syswv2.ICoreWebView2NavigationCompletedEventArgsVtbl
	ICoreWebView2NewWindowRequestedEventArgsVtbl       = syswv2.ICoreWebView2NewWindowRequestedEventArgsVtbl
	ICoreWebView2DownloadStartingEventArgsVtbl        = syswv2.ICoreWebView2DownloadStartingEventArgsVtbl
	ICoreWebView2DownloadOperationVtbl                = syswv2.ICoreWebView2DownloadOperationVtbl
	ICoreWebView2DeferralVtbl                         = syswv2.ICoreWebView2DeferralVtbl
	ICoreWebView2Environment                           = syswv2.ICoreWebView2Environment
	ICoreWebView2Environment3                          = syswv2.ICoreWebView2Environment3
	ICoreWebView2Controller                            = syswv2.ICoreWebView2Controller
	ICoreWebView2Controller2                           = syswv2.ICoreWebView2Controller2
	ICoreWebView2CompositionController                 = syswv2.ICoreWebView2CompositionController
	IDCompositionDevice                                = syswv2.IDCompositionDevice
	IDCompositionTarget                                = syswv2.IDCompositionTarget
	IDCompositionVisual                                = syswv2.IDCompositionVisual
	ICoreWebView2                                     = syswv2.ICoreWebView2
	ICoreWebView2_4                                   = syswv2.ICoreWebView2_4
	ICoreWebView2Settings                             = syswv2.ICoreWebView2Settings
	ICoreWebView2Settings2                            = syswv2.ICoreWebView2Settings2
	ICoreWebView2WebMessageReceivedEventArgs          = syswv2.ICoreWebView2WebMessageReceivedEventArgs
	ICoreWebView2WebResourceRequestedEventArgs        = syswv2.ICoreWebView2WebResourceRequestedEventArgs
	ICoreWebView2WebResourceRequest                    = syswv2.ICoreWebView2WebResourceRequest
	ICoreWebView2WebResourceResponse                   = syswv2.ICoreWebView2WebResourceResponse
	ICoreWebView2HttpRequestHeaders                    = syswv2.ICoreWebView2HttpRequestHeaders
	ICoreWebView2HttpHeadersCollectionIterator        = syswv2.ICoreWebView2HttpHeadersCollectionIterator
	ICoreWebView2NavigationStartingEventArgs          = syswv2.ICoreWebView2NavigationStartingEventArgs
	ICoreWebView2ContentLoadingEventArgs              = syswv2.ICoreWebView2ContentLoadingEventArgs
	ICoreWebView2NavigationCompletedEventArgs         = syswv2.ICoreWebView2NavigationCompletedEventArgs
	ICoreWebView2NewWindowRequestedEventArgs           = syswv2.ICoreWebView2NewWindowRequestedEventArgs
	ICoreWebView2DownloadStartingEventArgs            = syswv2.ICoreWebView2DownloadStartingEventArgs
	ICoreWebView2DownloadOperation                    = syswv2.ICoreWebView2DownloadOperation
	ICoreWebView2Deferral                             = syswv2.ICoreWebView2Deferral
	MouseInputEvent                                    = syswv2.MouseInputEvent
)

// Re-exported WebView2 and DirectComposition IID variables moved to internal/port/sys/webview2.
var (
	IIDCoreWebView2Environment                                             = syswv2.IIDCoreWebView2Environment
	IIDCoreWebView2Environment3                                            = syswv2.IIDCoreWebView2Environment3
	IIDCoreWebView2EnvironmentOptions                                      = syswv2.IIDCoreWebView2EnvironmentOptions
	IIDCoreWebView2EnvironmentOptions4                                     = syswv2.IIDCoreWebView2EnvironmentOptions4
	IIDCoreWebView2CustomSchemeRegistration                                = syswv2.IIDCoreWebView2CustomSchemeRegistration
	IIDCoreWebView2Controller                                              = syswv2.IIDCoreWebView2Controller
	IIDCoreWebView2Controller2                                             = syswv2.IIDCoreWebView2Controller2
	IIDCoreWebView2CompositionController                                   = syswv2.IIDCoreWebView2CompositionController
	IIDCoreWebView2CreateCoreWebView2CompositionControllerCompletedHandler = syswv2.IIDCoreWebView2CreateCoreWebView2CompositionControllerCompletedHandler
	IIDCoreWebView2CursorChangedEventHandler                               = syswv2.IIDCoreWebView2CursorChangedEventHandler
	IIDDCompositionDevice                                                  = syswv2.IIDDCompositionDevice
	IIDDCompositionTarget                                                  = syswv2.IIDDCompositionTarget
	IIDDCompositionVisual                                                  = syswv2.IIDDCompositionVisual
	IIDCoreWebView2                                                        = syswv2.IIDCoreWebView2
	IIDCoreWebView2_4                                                      = syswv2.IIDCoreWebView2_4
	IIDCoreWebView2Settings2                                               = syswv2.IIDCoreWebView2Settings2
	IIDCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler           = syswv2.IIDCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler
	IIDCoreWebView2CreateCoreWebView2ControllerCompletedHandler            = syswv2.IIDCoreWebView2CreateCoreWebView2ControllerCompletedHandler
	IIDCoreWebView2AddScriptToExecuteOnDocumentCreatedCompletedHandler     = syswv2.IIDCoreWebView2AddScriptToExecuteOnDocumentCreatedCompletedHandler
	IIDCoreWebView2WebMessageReceivedEventHandler                          = syswv2.IIDCoreWebView2WebMessageReceivedEventHandler
	IIDCoreWebView2WebResourceRequestedEventHandler                        = syswv2.IIDCoreWebView2WebResourceRequestedEventHandler
	IIDCoreWebView2NavigationStartingEventHandler                          = syswv2.IIDCoreWebView2NavigationStartingEventHandler
	IIDCoreWebView2ContentLoadingEventHandler                              = syswv2.IIDCoreWebView2ContentLoadingEventHandler
	IIDCoreWebView2NavigationCompletedEventHandler                         = syswv2.IIDCoreWebView2NavigationCompletedEventHandler
	IIDCoreWebView2WindowCloseRequestedEventHandler                        = syswv2.IIDCoreWebView2WindowCloseRequestedEventHandler
	IIDCoreWebView2ContainsFullScreenElementChangedEventHandler            = syswv2.IIDCoreWebView2ContainsFullScreenElementChangedEventHandler
	IIDCoreWebView2ProcessFailedEventHandler                               = syswv2.IIDCoreWebView2ProcessFailedEventHandler
	IIDCoreWebView2NewWindowRequestedEventHandler                          = syswv2.IIDCoreWebView2NewWindowRequestedEventHandler
	IIDCoreWebView2DownloadStartingEventHandler                            = syswv2.IIDCoreWebView2DownloadStartingEventHandler
	IIDCoreWebView2StateChangedEventHandler                                = syswv2.IIDCoreWebView2StateChangedEventHandler
)

// Re-exported WebView2 constants moved to internal/port/sys/webview2.
const (
	COREWEBVIEW2_RESOURCE_ALL    = syswv2.COREWEBVIEW2_RESOURCE_ALL
	COREWEBVIEW2_MOVE_FOCUS_PROG = syswv2.COREWEBVIEW2_MOVE_FOCUS_PROG

	COREWEBVIEW2_DOWNLOAD_STATE_IN_PROGRESS = syswv2.COREWEBVIEW2_DOWNLOAD_STATE_IN_PROGRESS
	COREWEBVIEW2_DOWNLOAD_STATE_INTERRUPTED = syswv2.COREWEBVIEW2_DOWNLOAD_STATE_INTERRUPTED
	COREWEBVIEW2_DOWNLOAD_STATE_COMPLETED   = syswv2.COREWEBVIEW2_DOWNLOAD_STATE_COMPLETED

	COREWEBVIEW2_MOUSE_EVENT_KIND_MOVE                       = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_MOVE
	COREWEBVIEW2_MOUSE_EVENT_KIND_LEFT_BUTTON_DOWN           = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_LEFT_BUTTON_DOWN
	COREWEBVIEW2_MOUSE_EVENT_KIND_LEFT_BUTTON_UP             = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_LEFT_BUTTON_UP
	COREWEBVIEW2_MOUSE_EVENT_KIND_LEFT_BUTTON_DOUBLE_CLICK   = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_LEFT_BUTTON_DOUBLE_CLICK
	COREWEBVIEW2_MOUSE_EVENT_KIND_RIGHT_BUTTON_DOWN          = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_RIGHT_BUTTON_DOWN
	COREWEBVIEW2_MOUSE_EVENT_KIND_RIGHT_BUTTON_UP            = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_RIGHT_BUTTON_UP
	COREWEBVIEW2_MOUSE_EVENT_KIND_RIGHT_BUTTON_DOUBLE_CLICK  = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_RIGHT_BUTTON_DOUBLE_CLICK
	COREWEBVIEW2_MOUSE_EVENT_KIND_MIDDLE_BUTTON_DOWN         = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_MIDDLE_BUTTON_DOWN
	COREWEBVIEW2_MOUSE_EVENT_KIND_MIDDLE_BUTTON_UP           = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_MIDDLE_BUTTON_UP
	COREWEBVIEW2_MOUSE_EVENT_KIND_MIDDLE_BUTTON_DOUBLE_CLICK = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_MIDDLE_BUTTON_DOUBLE_CLICK
	COREWEBVIEW2_MOUSE_EVENT_KIND_WHEEL                      = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_WHEEL
	COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_DOWN              = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_DOWN
	COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_UP                = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_UP
	COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_DOUBLE_CLICK      = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_DOUBLE_CLICK
	COREWEBVIEW2_MOUSE_EVENT_KIND_HORIZONTAL_WHEEL           = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_HORIZONTAL_WHEEL
	COREWEBVIEW2_MOUSE_EVENT_KIND_LEAVE                      = syswv2.COREWEBVIEW2_MOUSE_EVENT_KIND_LEAVE

	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_NONE          = syswv2.COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_NONE
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_LEFT_BUTTON   = syswv2.COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_LEFT_BUTTON
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_RIGHT_BUTTON  = syswv2.COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_RIGHT_BUTTON
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_SHIFT         = syswv2.COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_SHIFT
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_CONTROL       = syswv2.COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_CONTROL
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_MIDDLE_BUTTON = syswv2.COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_MIDDLE_BUTTON
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_X_BUTTON1     = syswv2.COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_X_BUTTON1
	COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_X_BUTTON2     = syswv2.COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_X_BUTTON2

	COREWEBVIEW2_POINTER_EVENT_KIND_UPDATE   = syswv2.COREWEBVIEW2_POINTER_EVENT_KIND_UPDATE
	COREWEBVIEW2_POINTER_EVENT_KIND_DOWN     = syswv2.COREWEBVIEW2_POINTER_EVENT_KIND_DOWN
	COREWEBVIEW2_POINTER_EVENT_KIND_UP       = syswv2.COREWEBVIEW2_POINTER_EVENT_KIND_UP
	COREWEBVIEW2_POINTER_EVENT_KIND_ENTER    = syswv2.COREWEBVIEW2_POINTER_EVENT_KIND_ENTER
	COREWEBVIEW2_POINTER_EVENT_KIND_LEAVE    = syswv2.COREWEBVIEW2_POINTER_EVENT_KIND_LEAVE
	COREWEBVIEW2_POINTER_EVENT_KIND_ACTIVATE = syswv2.COREWEBVIEW2_POINTER_EVENT_KIND_ACTIVATE

	COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC = syswv2.COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC

	DefaultWebView2BrowserArguments       = syswv2.DefaultWebView2BrowserArguments
	DefaultTargetCompatibleBrowserVersion = syswv2.DefaultTargetCompatibleBrowserVersion
	WebView2InternalCheckRunningInstance  = syswv2.WebView2InternalCheckRunningInstance
	WebView2RuntimeTypeInstalled         = syswv2.WebView2RuntimeTypeInstalled
	WebView2RuntimeTypeEmbedded          = syswv2.WebView2RuntimeTypeEmbedded
)

// Re-exported WebView2 helpers moved to internal/port/sys/webview2.
func PackCreateEnvironmentArgs(isInternal bool, browserExecutableFolderPtr, userDataFolderPtr, envOptionsPtr, completedHandlerPtr uintptr) []uintptr {
	return syswv2.PackCreateEnvironmentArgs(isInternal, browserExecutableFolderPtr, userDataFolderPtr, envOptionsPtr, completedHandlerPtr)
}
func ExtractWebView2RuntimeVersion(dllPath string) string {
	return syswv2.ExtractWebView2RuntimeVersion(dllPath)
}
func DefaultAllowedOriginsForScheme(scheme string, extraSchemes ...string) []string {
	return syswv2.DefaultAllowedOriginsForScheme(scheme, extraSchemes...)
}
func BuildWebView2LoaderCandidates(envLoader, exePath, cwd string, envLookup func(string) string) []string {
	return syswv2.BuildWebView2LoaderCandidates(envLoader, exePath, cwd, envLookup)
}
func BuildEmbeddedWebViewRoots(envLookup func(string) string) []string {
	return syswv2.BuildEmbeddedWebViewRoots(envLookup)
}
func TranslateWin32MouseMessage(msg, wParam, lParam uintptr) (MouseInputEvent, bool) {
	return syswv2.TranslateWin32MouseMessage(msg, wParam, lParam)
}
func IsHarmlessControllerAbort(hr uintptr, windowClosed bool) bool {
	return syswv2.IsHarmlessControllerAbort(hr, windowClosed)
}
