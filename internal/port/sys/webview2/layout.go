package webview2

import (
	"path/filepath"
	"strings"

	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

// Standard COM and Microsoft Edge WebView2 interface identifiers (IIDs) from WebView2.h.
var (
	IIDCoreWebView2Environment                                         = syswin32.MustParseGUID("{B96D755E-0319-4E92-A296-23436F46A1FC}")
	IIDCoreWebView2Environment3                                        = syswin32.MustParseGUID("{80A22AE3-BE7C-4CE2-AFE1-5A50056CDEEB}")
	IIDCoreWebView2EnvironmentOptions                                  = syswin32.MustParseGUID("{2FDE08A8-1E9A-4766-8C05-95A9CEB9D1C5}")
	IIDCoreWebView2EnvironmentOptions4                                 = syswin32.MustParseGUID("{AC52D13F-0D38-475A-9DCA-876580D6793E}")
	IIDCoreWebView2CustomSchemeRegistration                            = syswin32.MustParseGUID("{D60AC92C-37A6-4B26-A39E-95CFE59047BB}")
	IIDCoreWebView2Controller                                          = syswin32.MustParseGUID("{4D00C0D1-9434-4EB6-8078-8697A560334F}")
	IIDCoreWebView2Controller2                                         = syswin32.MustParseGUID("{C979903E-D4CA-4228-92EB-47EE3FA96EAB}")
	IIDCoreWebView2CompositionController                               = syswin32.MustParseGUID("{3DF9B733-B9AE-4A15-86B4-EB9EE9826469}")
	IIDCoreWebView2CreateCoreWebView2CompositionControllerCompletedHandler = syswin32.MustParseGUID("{02FAB84B-1428-4FB7-AD45-1B2E64736184}")
	IIDCoreWebView2CursorChangedEventHandler                           = syswin32.MustParseGUID("{9DA43CCC-26E1-4DAD-B56C-D8961C94C571}")
	IIDDCompositionDevice                                              = syswin32.MustParseGUID("{C37EA93A-E7AA-450D-B16F-9746CB0407F3}")
	IIDDCompositionTarget                                              = syswin32.MustParseGUID("{EACDD04C-117E-4E17-88F4-D1B12B0E3D89}")
	IIDDCompositionVisual                                              = syswin32.MustParseGUID("{4D93059D-097B-4651-9A60-F0F25116E2F3}")
	IIDCoreWebView2                                                    = syswin32.MustParseGUID("{76ECEACB-0462-4D94-AC83-423A6793775E}")
	IIDCoreWebView2_4                                                  = syswin32.MustParseGUID("{20D02D59-6DF2-42DC-BD06-F98A694B1302}")
	IIDCoreWebView2Settings2                                           = syswin32.MustParseGUID("{EE9A0F68-F46C-4E32-AC23-EF8CAC224D2A}")
	IIDCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler       = syswin32.MustParseGUID("{4E8A3389-C9D8-4BD2-B6B5-124FEE6CC14D}")
	IIDCoreWebView2CreateCoreWebView2ControllerCompletedHandler        = syswin32.MustParseGUID("{6C4819F3-C9B7-4260-8127-C9F5BDE7F68C}")
	IIDCoreWebView2AddScriptToExecuteOnDocumentCreatedCompletedHandler = syswin32.MustParseGUID("{B99369F3-9B11-47B5-BC6F-8E7895FCEA17}")
	IIDCoreWebView2WebMessageReceivedEventHandler                      = syswin32.MustParseGUID("{57213F19-00E6-49FA-8E07-898EA01ECBD2}")
	IIDCoreWebView2WebResourceRequestedEventHandler                    = syswin32.MustParseGUID("{AB00B74C-15F1-4646-80E8-E76341D25D71}")
	IIDCoreWebView2NavigationStartingEventHandler                      = syswin32.MustParseGUID("{9ADBE429-F36D-432B-9DDC-F8881FBD76E3}")
	IIDCoreWebView2ContentLoadingEventHandler                          = syswin32.MustParseGUID("{364471E7-F2BE-4910-BDBA-D72077D51C4B}")
	IIDCoreWebView2NavigationCompletedEventHandler                     = syswin32.MustParseGUID("{D33A35BF-1C49-4F98-93AB-006E0533FE1C}")
	IIDCoreWebView2WindowCloseRequestedEventHandler                    = syswin32.MustParseGUID("{5C19E9E0-092F-486B-AFFA-CA8231913039}")
	IIDCoreWebView2ContainsFullScreenElementChangedEventHandler        = syswin32.MustParseGUID("{E45D98B1-AFEF-45BE-8BAF-6C7728867F73}")
	IIDCoreWebView2ProcessFailedEventHandler                           = syswin32.MustParseGUID("{79E0AEA4-990B-42D9-AA1D-0FCC2E5BC7F1}")
	IIDCoreWebView2NewWindowRequestedEventHandler                      = syswin32.MustParseGUID("{D4C185FE-C81C-4989-97AF-2D3FA7AB5651}")
	IIDCoreWebView2DownloadStartingEventHandler                        = syswin32.MustParseGUID("{EFEDC989-C396-41CA-83F7-07F845A55724}")
	IIDCoreWebView2StateChangedEventHandler                            = syswin32.MustParseGUID("{81336594-7EDE-4BA9-BF71-ACF0A95B58DD}")
)

// Common COM HRESULT codes.
const (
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
	CoreWebView2MouseVirtualKeysMask                    uint32 = 0x007F
	CoreWebView2MouseButtonsMask                        uint32 = COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_LEFT_BUTTON |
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

// EventRegistrationToken matches WebView2's 64-bit EventRegistrationToken.
type EventRegistrationToken struct {
	Value int64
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


// COMHandlerVtbl matches WebView2 completion and event handler interfaces (4 slots).
type COMHandlerVtbl struct {
	syswin32.IUnknownVtbl
	Invoke uintptr
}

// ICoreWebView2EnvironmentVtbl matches ICoreWebView2Environment in WebView2.h (8 slots).
type ICoreWebView2EnvironmentVtbl struct {
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
	GetCustomSchemeRegistrations uintptr
	SetCustomSchemeRegistrations uintptr
}

// ICoreWebView2CustomSchemeRegistrationVtbl matches ICoreWebView2CustomSchemeRegistration in WebView2.h (10 slots).
type ICoreWebView2CustomSchemeRegistrationVtbl struct {
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
	Commit                  uintptr // 3
	WaitForCommitCompletion uintptr // 4
	GetFrameStatistics      uintptr // 5
	CreateTargetForHwnd     uintptr // 6
	CreateVisual            uintptr // 7
}

// IDCompositionTargetVtbl matches IDCompositionTarget in dcomp.h (4 slots).
type IDCompositionTargetVtbl struct {
	syswin32.IUnknownVtbl
	SetRoot uintptr // 3
}

// IDCompositionVisualVtbl matches IDCompositionVisual in dcomp.h (slots 0..19).
type IDCompositionVisualVtbl struct {
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
	GetSource                uintptr // 3
	GetWebMessageAsJson      uintptr // 4
	TryGetWebMessageAsString uintptr // 5
}

// ICoreWebView2WebResourceRequestedEventArgsVtbl matches ICoreWebView2WebResourceRequestedEventArgs in WebView2.h (8 slots).
type ICoreWebView2WebResourceRequestedEventArgsVtbl struct {
	syswin32.IUnknownVtbl
	GetRequest         uintptr // 3
	GetResponse        uintptr // 4
	PutResponse        uintptr // 5
	GetDeferral        uintptr // 6
	GetResourceContext uintptr // 7
}

// ICoreWebView2WebResourceRequestVtbl matches ICoreWebView2WebResourceRequest in WebView2.h (10 slots).
type ICoreWebView2WebResourceRequestVtbl struct {
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
	GetHeader    uintptr // 3
	GetHeaders   uintptr // 4
	Contains     uintptr // 5
	SetHeader    uintptr // 6
	RemoveHeader uintptr // 7
	GetIterator  uintptr // 8
}

// ICoreWebView2HttpHeadersCollectionIteratorVtbl matches ICoreWebView2HttpHeadersCollectionIterator in WebView2.h (6 slots).
type ICoreWebView2HttpHeadersCollectionIteratorVtbl struct {
	syswin32.IUnknownVtbl
	GetCurrentHeader    uintptr // 3
	GetHasCurrentHeader uintptr // 4
	MoveNext            uintptr // 5
}

// ICoreWebView2NavigationStartingEventArgsVtbl matches ICoreWebView2NavigationStartingEventArgs in WebView2.h (10 slots).
type ICoreWebView2NavigationStartingEventArgsVtbl struct {
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
	GetIsErrorPage  uintptr // 3
	GetNavigationId uintptr // 4
}

// ICoreWebView2NavigationCompletedEventArgsVtbl matches ICoreWebView2NavigationCompletedEventArgs in WebView2.h (6 slots).
type ICoreWebView2NavigationCompletedEventArgsVtbl struct {
	syswin32.IUnknownVtbl
	GetIsSuccess      uintptr // 3
	GetWebErrorStatus uintptr // 4
	GetNavigationId   uintptr // 5
}

// ICoreWebView2NewWindowRequestedEventArgsVtbl matches ICoreWebView2NewWindowRequestedEventArgs in WebView2.h (10 slots).
type ICoreWebView2NewWindowRequestedEventArgsVtbl struct {
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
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
	syswin32.IUnknownVtbl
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
)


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
		if IsFourPartVersion(parts[i]) {
			return parts[i]
		}
	}
	return DefaultTargetCompatibleBrowserVersion
}

func IsFourPartVersion(s string) bool {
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
	Point          syswin32.POINT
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
	pointFromLParam := func(lp uintptr) syswin32.POINT {
		return syswin32.POINT{
			X: int32(int16(uint16(lp & 0xFFFF))),
			Y: int32(int16(uint16((lp >> 16) & 0xFFFF))),
		}
	}
	vkeys := uint32(wParam) & CoreWebView2MouseVirtualKeysMask

	switch msg {
	case syswin32.WM_MOUSEMOVE:
		return MouseInputEvent{
			Kind:        COREWEBVIEW2_MOUSE_EVENT_KIND_MOVE,
			VirtualKeys: vkeys,
			Point:       pointFromLParam(lParam),
			IsMouseMove: true,
		}, true
	case syswin32.WM_LBUTTONDOWN, syswin32.WM_RBUTTONDOWN, syswin32.WM_MBUTTONDOWN:
		return MouseInputEvent{
			Kind:         uint32(msg),
			VirtualKeys:  vkeys,
			Point:        pointFromLParam(lParam),
			IsButtonDown: true,
		}, true
	case syswin32.WM_LBUTTONUP, syswin32.WM_RBUTTONUP, syswin32.WM_MBUTTONUP:
		return MouseInputEvent{
			Kind:        uint32(msg),
			VirtualKeys: vkeys,
			Point:       pointFromLParam(lParam),
			IsButtonUp:  true,
		}, true
	case syswin32.WM_LBUTTONDBLCLK, syswin32.WM_RBUTTONDBLCLK, syswin32.WM_MBUTTONDBLCLK:
		return MouseInputEvent{
			Kind:        uint32(msg),
			VirtualKeys: vkeys,
			Point:       pointFromLParam(lParam),
		}, true
	case syswin32.WM_XBUTTONDOWN:
		return MouseInputEvent{
			Kind:         COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_DOWN,
			VirtualKeys:  vkeys,
			MouseData:    uint32(uint16((wParam >> 16) & 0xFFFF)),
			Point:        pointFromLParam(lParam),
			IsButtonDown: true,
			RetVal:       1,
		}, true
	case syswin32.WM_XBUTTONUP:
		return MouseInputEvent{
			Kind:        COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_UP,
			VirtualKeys: vkeys,
			MouseData:   uint32(uint16((wParam >> 16) & 0xFFFF)),
			Point:       pointFromLParam(lParam),
			IsButtonUp:  true,
			RetVal:      1,
		}, true
	case syswin32.WM_XBUTTONDBLCLK:
		return MouseInputEvent{
			Kind:        COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_DOUBLE_CLICK,
			VirtualKeys: vkeys,
			MouseData:   uint32(uint16((wParam >> 16) & 0xFFFF)),
			Point:       pointFromLParam(lParam),
			RetVal:      1,
		}, true
	case syswin32.WM_MOUSEWHEEL:
		return MouseInputEvent{
			Kind:           COREWEBVIEW2_MOUSE_EVENT_KIND_WHEEL,
			VirtualKeys:    vkeys,
			MouseData:      uint32(int32(int16(uint16((wParam >> 16) & 0xFFFF)))),
			Point:          pointFromLParam(lParam),
			IsScreenCoords: true,
		}, true
	case syswin32.WM_MOUSEHWHEEL:
		return MouseInputEvent{
			Kind:           COREWEBVIEW2_MOUSE_EVENT_KIND_HORIZONTAL_WHEEL,
			VirtualKeys:    vkeys,
			MouseData:      uint32(int32(int16(uint16((wParam >> 16) & 0xFFFF)))),
			Point:          pointFromLParam(lParam),
			IsScreenCoords: true,
		}, true
	case syswin32.WM_MOUSELEAVE:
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
	return windowClosed || uint32(hr) == uint32(syswin32.HRESULT_E_ABORT)
}

// BuildWebView2LoaderCandidates returns the ordered search list of candidate paths
// for WebView2Loader.dll: explicit GOURI_WEBVIEW2_LOADER, next to exe, cwd subdirs,
// and standard system DLL search fallback.
func BuildWebView2LoaderCandidates(envLoader, exePath, cwd string, envLookup func(string) string) []string {
	var out []string
	seen := make(map[string]struct{})
	add := func(p string) {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return
		}
		key := strings.ToLower(trimmed)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}

	if envLoader != "" {
		add(envLoader)
	}
	if exePath != "" {
		exeDir := filepath.Dir(exePath)
		add(filepath.Join(exeDir, "WebView2Loader.dll"))
		add(filepath.Join(exeDir, "lib", "WebView2Loader.dll"))
	}
	if cwd != "" {
		add(filepath.Join(cwd, "WebView2Loader.dll"))
		add(filepath.Join(cwd, "lib", "WebView2Loader.dll"))
		add(filepath.Join(cwd, "bin", "WebView2Loader.dll"))
	}
	if envLookup != nil {
		if sysRoot := strings.TrimSpace(envLookup("SystemRoot")); sysRoot != "" {
			add(filepath.Join(sysRoot, "System32", "WebView2Loader.dll"))
		}
	}
	// Bare filename delegates to Windows' default DLL search path (PATH / KnownDLLs).
	add("WebView2Loader.dll")
	return out
}

// BuildEmbeddedWebViewRoots returns standard Evergreen Microsoft Edge WebView2 Runtime
// application root directories where EmbeddedBrowserWebView.dll can be discovered when
// no standalone WebView2Loader.dll is bundled.
func BuildEmbeddedWebViewRoots(envLookup func(string) string) []string {
	if envLookup == nil {
		return nil
	}
	var roots []string
	seen := make(map[string]struct{})
	addRoot := func(base string) {
		trimmed := strings.TrimSpace(base)
		if trimmed == "" {
			return
		}
		p := filepath.Join(trimmed, "Microsoft", "EdgeWebView", "Application")
		key := strings.ToLower(p)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		roots = append(roots, p)
	}
	addRoot(envLookup("ProgramFiles(x86)"))
	addRoot(envLookup("ProgramFiles"))
	addRoot(envLookup("LOCALAPPDATA"))
	return roots
}

// COREWEBVIEW2_MOVE_FOCUS_REASON values.
const COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC = 0
