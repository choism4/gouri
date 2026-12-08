// Package windows implements the Zero-Cgo Windows Win32 and WebView2 runtime for Gouri.
package windows

import (
	"fmt"
	"strings"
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
	IIDCoreWebView2Environment                                   = MustParseGUID("{B96D755E-0319-4E92-A296-23436F46A1FC}")
	IIDCoreWebView2EnvironmentOptions                            = MustParseGUID("{2FDE08A8-1E9A-4766-8C05-95A9CEB9D1C5}")
	IIDCoreWebView2EnvironmentOptions4                           = MustParseGUID("{AC52D13F-0D38-475A-9DCA-876580D6793E}")
	IIDCoreWebView2CustomSchemeRegistration                      = MustParseGUID("{D60AC92C-37A6-4B26-A39E-95CFE59047BB}")
	IIDCoreWebView2Controller                                    = MustParseGUID("{4D00C0D1-9434-4EB6-8078-8697A560334F}")
	IIDCoreWebView2                                              = MustParseGUID("{76ECEACB-0462-4D94-AC83-423A6793775E}")
	IIDCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler = MustParseGUID("{4E8A3389-C9D8-4BD2-B6B5-124FEE6CC14D}")
	IIDCoreWebView2CreateCoreWebView2ControllerCompletedHandler  = MustParseGUID("{6C4819F3-C9B7-4260-8127-C9F5BDE7F68C}")
	IIDCoreWebView2WebMessageReceivedEventHandler                = MustParseGUID("{57213F19-00E6-49FA-8E07-898EA01ECBD2}")
	IIDCoreWebView2WebResourceRequestedEventHandler              = MustParseGUID("{AB00B74C-15F1-4646-80E8-E76341D25D71}")
	IIDCoreWebView2NavigationCompletedEventHandler               = MustParseGUID("{D33A35BF-1C49-4F98-93AB-006E0533FE1C}")
)

// Common COM HRESULT codes.
const (
	HRESULT_S_OK                 uintptr = 0x00000000
	HRESULT_S_FALSE              uintptr = 0x00000001
	HRESULT_E_NOINTERFACE        uintptr = 0x80004002
	HRESULT_E_POINTER            uintptr = 0x80004003
	HRESULT_E_FAIL               uintptr = 0x80004005
	HRESULT_E_INVALIDARG         uintptr = 0x80070057
	HRESULT_CO_E_ALREADYINIT     uintptr = 0x800401F0
	HRESULT_RPC_E_CHANGED_MODE   uintptr = 0x80010106
	COINIT_APARTMENTTHREADED     uintptr = 0x2
	COREWEBVIEW2_RESOURCE_ALL    uintptr = 0
	COREWEBVIEW2_MOVE_FOCUS_PROG uintptr = 0
)

// Win32 windowing, message loop, and dialog constants.
const (
	CS_HREDRAW = 0x0002
	CS_VREDRAW = 0x0001

	WS_OVERLAPPED       = 0x00000000
	WS_POPUP            = 0x80000000
	WS_CAPTION          = 0x00C00000
	WS_SYSMENU          = 0x00080000
	WS_THICKFRAME       = 0x00040000
	WS_MINIMIZEBOX      = 0x00020000
	WS_MAXIMIZEBOX      = 0x00010000
	WS_VISIBLE          = 0x10000000
	WS_OVERLAPPEDWINDOW = WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_THICKFRAME | WS_MINIMIZEBOX | WS_MAXIMIZEBOX

	WS_EX_TOOLWINDOW = 0x00000080
	WS_EX_NOACTIVATE = 0x08000000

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
	WM_GETMINMAXINFO = 0x0024
	WM_NCLBUTTONDOWN = 0x00A1
	WM_DROPFILES     = 0x0233
	WM_APP           = 0x8000
	WM_APP_DISPATCH  = WM_APP + 1

	WA_INACTIVE    = 0
	SIZE_MINIMIZED = 1

	GWL_STYLE = ^uintptr(15) // int32(-16)

	HWND_TOP       = uintptr(0)
	HWND_TOPMOST   = ^uintptr(0) // (HWND)-1
	HWND_NOTOPMOST = ^uintptr(1) // (HWND)-2

	MONITOR_DEFAULTTONEAREST = 2

	DWMWA_USE_IMMERSIVE_DARK_MODE_PRE20H1 = 19
	DWMWA_USE_IMMERSIVE_DARK_MODE         = 20

	HTCAPTION = 2

	IDC_ARROW      = 32512
	COLOR_WINDOW   = 5
	HWND_MESSAGE   = ^uintptr(2) // (HWND)-3
	SM_CXSCREEN    = 0
	SM_CYSCREEN    = 1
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

// MONITORINFO matches Win32 MONITORINFO (40 bytes).
type MONITORINFO struct {
	CbSize    uint32
	RcMonitor RECT
	RcWork    RECT
	DwFlags   uint32
}

// MINMAXINFO matches Win32 MINMAXINFO (40 bytes).
type MINMAXINFO struct {
	Reserved     POINT
	MaxSize      POINT
	MaxPosition  POINT
	MinTrackSize POINT
	MaxTrackSize POINT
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

// ICoreWebView2SettingsVtbl matches ICoreWebView2Settings in WebView2.h (13 slots through PutAreDevToolsEnabled).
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

// ICoreWebView2NavigationCompletedEventArgsVtbl matches ICoreWebView2NavigationCompletedEventArgs in WebView2.h (6 slots).
type ICoreWebView2NavigationCompletedEventArgsVtbl struct {
	IUnknownVtbl
	GetIsSuccess      uintptr // 3
	GetWebErrorStatus uintptr // 4
	GetNavigationId   uintptr // 5
}

// ICoreWebView2DeferralVtbl matches ICoreWebView2Deferral in WebView2.h (4 slots).
type ICoreWebView2DeferralVtbl struct {
	IUnknownVtbl
	Complete uintptr // 3
}

// COM interface handle wrapper structs (each begins with a pointer to its Vtbl).
type (
	ICoreWebView2Environment                 struct{ Vtbl *ICoreWebView2EnvironmentVtbl }
	ICoreWebView2Controller                  struct{ Vtbl *ICoreWebView2ControllerVtbl }
	ICoreWebView2                            struct{ Vtbl *ICoreWebView2Vtbl }
	ICoreWebView2Settings                    struct{ Vtbl *ICoreWebView2SettingsVtbl }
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
	ICoreWebView2NavigationCompletedEventArgs struct {
		Vtbl *ICoreWebView2NavigationCompletedEventArgsVtbl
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
func DefaultAllowedOriginsForScheme(scheme string) []string {
	s := strings.ToLower(strings.TrimSpace(scheme))
	if s == "" {
		s = "gouri"
	}
	return []string{
		s + "://*",
		"http://*",
		"https://*",
	}
}
