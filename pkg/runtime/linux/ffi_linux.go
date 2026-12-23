//go:build linux && (!android || !gouri_port)

package linux

import (
	"errors"
	"fmt"
	"runtime"
	"structs"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	gtkWindowToplevel = int32(0)
	gtkWinPosCenter   = int32(1)

	gtkOrientationVertical = int32(1)

	gtkFileChooserActionOpen         = int32(0)
	gtkFileChooserActionSave         = int32(1)
	gtkFileChooserActionSelectFolder = int32(2)

	gtkResponseAccept = int32(-3)
	gtkResponseOK     = int32(-5)
	gtkResponseCancel = int32(-6)

	webkitUserContentInjectAllFrames = int32(0)
	webkitUserContentInjectTopFrame  = int32(1)

	webkitUserScriptInjectAtDocumentStart = int32(0)

	webkitHardwareAccelerationPolicyNever = int32(2)

	webkitPolicyDecisionTypeNavigationAction = int32(0)
	webkitPolicyDecisionTypeNewWindowAction  = int32(1)
	webkitPolicyDecisionTypeResponse         = int32(2)

	webkitNavigationTypeLinkClicked     = int32(0)
	webkitNavigationTypeFormSubmitted   = int32(1)
	webkitNavigationTypeBackForward     = int32(2)
	webkitNavigationTypeReload          = int32(3)
	webkitNavigationTypeFormResubmitted = int32(4)
	webkitNavigationTypeOther           = int32(5)

	webkitLoadStarted    = int32(0)
	webkitLoadRedirected = int32(1)
	webkitLoadCommitted  = int32(2)
	webkitLoadFinished   = int32(3)

	soupMessageHeadersResponse = int32(1)
)

type gErrorStruct struct {
	_       structs.HostLayout
	Domain  uint32
	Code    int32
	Message *byte
}

type gdkRGBA struct {
	_     structs.HostLayout
	Red   float64
	Green float64
	Blue  float64
	Alpha float64
}

type gdkRectangle struct {
	_      structs.HostLayout
	X      int32
	Y      int32
	Width  int32
	Height int32
}

// gdkEventConfigure matches GdkEventConfigure on 64-bit Linux.
type gdkEventConfigure struct {
	_         structs.HostLayout
	Type      int32
	_pad0     int32
	Window    uintptr
	SendEvent int8
	_pad1     [3]byte
	X         int32
	Y         int32
	Width     int32
	Height    int32
}

// gdkEventWindowState matches GdkEventWindowState on 64-bit Linux.
type gdkEventWindowState struct {
	_              structs.HostLayout
	Type           int32
	_pad0          int32
	Window         uintptr
	SendEvent      int8
	_pad1          [3]byte
	ChangedMask    uint32
	NewWindowState uint32
}

// gValue matches GLib GValue (gtype + 2x64-bit union slots = 24 bytes on 64-bit).
type gValue struct {
	_     structs.HostLayout
	GType uintptr
	Data  [2]uint64
}

type gSList struct {
	data *byte
	next *gSList
}

type nativeLibs struct {
	resolved *ResolvedLibraries

	// GLib
	gIdleAdd            func(fn uintptr, data uintptr) uint32
	gMalloc             func(size uintptr) unsafe.Pointer
	gFree               func(mem unsafe.Pointer)
	gFreeSym            uintptr
	gSListFree          func(list *gSList)
	gStrfreev           func(strv uintptr)
	gQuarkFromString    func(s string) uint32
	gErrorNewLiteral    func(domain uint32, code int32, msg string) uintptr
	gErrorFree          func(err uintptr)
	gMainContextDefault func() uintptr
	gMainContextIsOwner func(ctx uintptr) int32
	gSetPrgname         func(prgname string)
	gSetApplicationName func(appName string)

	// GObject
	gSignalConnectData       func(instance uintptr, signal string, handler uintptr, data uintptr, destroy uintptr, flags int32) uintptr
	gSignalHandlerDisconnect func(instance uintptr, handlerID uintptr)
	gObjectRef               func(obj uintptr) uintptr
	gObjectUnref             func(obj uintptr)
	gObjectSetProperty       func(obj uintptr, propertyName string, value *gValue)
	gValueInit               func(value *gValue, gtype uintptr) uintptr
	gValueSetBoolean         func(value *gValue, v int32)
	gValueUnset              func(value *gValue)
	gTypeCheckInstanceIsA    func(instance uintptr, ifaceType uintptr) int32

	// GIO
	gMemoryInputStreamNew         func() uintptr
	gMemoryInputStreamNewFromData func(data unsafe.Pointer, length int64, destroy uintptr) uintptr
	gInputStreamRead              func(stream uintptr, buf unsafe.Pointer, count uintptr, cancellable uintptr, gerr uintptr) int64

	// GDK3
	gdkScreenGetRGBAVisual         func(screen uintptr) uintptr
	gdkDisplayGetDefault           func() uintptr
	gdkDisplayGetDefaultSeat       func(display uintptr) uintptr
	gdkSeatGetPointer              func(seat uintptr) uintptr
	gdkDeviceGetPosition           func(device uintptr, screen *uintptr, x *int32, y *int32)
	gdkWindowGetState              func(window uintptr) uint32
	gdkWindowGetOrigin             func(window uintptr, x *int32, y *int32) int32
	gdkWindowGetFrameExtents       func(window uintptr, rect *gdkRectangle)
	gdkDropFinish                  func(ctx uintptr, success int32, ts uint32)
	gdkWindowGetRootOrigin         func(window uintptr, x *int32, y *int32)
	gdkX11WindowGetXid             func(window uintptr) uintptr
	gdkX11WindowGetType            func() uintptr
	gdkDisplayGetNMonitors         func(display uintptr) int32
	gdkDisplayGetMonitor           func(display uintptr, monitorNum int32) uintptr
	gdkDisplayGetPrimaryMonitor    func(display uintptr) uintptr
	gdkDisplayGetMonitorAtWindow   func(display uintptr, window uintptr) uintptr
	gdkDisplayGetMonitorAtPoint    func(display uintptr, x int32, y int32) uintptr
	gdkMonitorGetGeometry          func(monitor uintptr, geometry *gdkRectangle)
	gdkMonitorGetWorkarea          func(monitor uintptr, workarea *gdkRectangle)
	gdkMonitorGetScaleFactor       func(monitor uintptr) int32
	gdkMonitorGetModel             func(monitor uintptr) *byte

	// GTK3
	gtkInitCheck                          func(argc uintptr, argv uintptr) int32
	gtkMain                               func()
	gtkMainQuit                           func()
	gtkMainLevel                          func() uint32
	gtkWindowNew                          func(winType int32) uintptr
	gtkWindowSetTitle                     func(window uintptr, title string)
	gtkWindowSetIcon                      func(window uintptr, icon uintptr)
	gtkWindowSetDefaultIcon               func(icon uintptr)
	gtkWindowSetDefaultSize               func(window uintptr, width int32, height int32)
	gtkWindowResize                       func(window uintptr, width int32, height int32)
	gtkWindowSetResizable                 func(window uintptr, resizable int32)
	gtkWindowSetDecorated                 func(window uintptr, decorated int32)
	gtkWindowSetPosition                  func(window uintptr, pos int32)
	gtkWindowMove                         func(window uintptr, x int32, y int32)
	gtkWindowPresent                      func(window uintptr)
	gtkWindowMaximize                     func(window uintptr)
	gtkWindowUnmaximize                   func(window uintptr)
	gtkWindowIsMaximized                  func(window uintptr) int32
	gtkWindowIconify                      func(window uintptr)
	gtkWindowDeiconify                    func(window uintptr)
	gtkWindowIsActive                     func(window uintptr) int32
	gtkWindowGetSize                      func(window uintptr, width *int32, height *int32)
	gtkWindowGetPosition                  func(window uintptr, rootX *int32, rootY *int32)
	gtkWindowSetKeepAbove                 func(window uintptr, setting int32)
	gtkWindowFullscreen                   func(window uintptr)
	gtkWindowUnfullscreen                 func(window uintptr)
	gtkWindowBeginMoveDrag                func(window uintptr, button int32, rootX int32, rootY int32, ts uint32)
	gtkWindowClose                        func(window uintptr)
	gtkGetCurrentEventTime                func() uint32
	gtkWidgetShowAll                      func(widget uintptr)
	gtkWidgetShow                         func(widget uintptr)
	gtkWidgetHide                         func(widget uintptr)
	gtkWidgetGetVisible                   func(widget uintptr) int32
	gtkWidgetDestroy                      func(widget uintptr)
	gtkWidgetSetSizeRequest               func(widget uintptr, width int32, height int32)
	gtkWidgetGetAllocatedWidth            func(widget uintptr) int32
	gtkWidgetGetAllocatedHeight           func(widget uintptr) int32
	gtkWidgetGetScaleFactor               func(widget uintptr) int32
	gtkWidgetGetWindow                    func(widget uintptr) uintptr
	gtkWidgetRealize                      func(widget uintptr)
	gtkWidgetGrabFocus                    func(widget uintptr)
	gtkWidgetTranslateCoordinates         func(srcWidget uintptr, destWidget uintptr, srcX int32, srcY int32, destX *int32, destY *int32) int32
	gtkWidgetGetScreen                    func(widget uintptr) uintptr
	gtkWidgetSetVisual                    func(widget uintptr, visual uintptr)
	gtkWidgetSetAppPaintable              func(widget uintptr, paintable int32)
	gtkWidgetSetSensitive                 func(widget uintptr, sensitive int32)
	gtkSettingsGetDefault                 func() uintptr
	gtkSettingsResetProperty              func(settings uintptr, name string)
	gtkSelectionDataGetURIs               func(selData uintptr) uintptr
	gtkContainerAdd                       func(container uintptr, widget uintptr)
	gtkBoxNew                             func(orientation int32, spacing int32) uintptr
	gtkBoxPackStart                       func(box uintptr, child uintptr, expand int32, fill int32, padding uint32)
	gtkFileChooserDialogNew               func(title string, parent uintptr, action int32, firstButtonText uintptr) uintptr
	gtkDialogNew                          func() uintptr
	gtkDialogAddButton                    func(dialog uintptr, text string, responseID int32) uintptr
	gtkDialogSetDefaultResponse           func(dialog uintptr, responseID int32)
	gtkDialogGetContentArea               func(dialog uintptr) uintptr
	gtkDialogRun                          func(dialog uintptr) int32
	gtkLabelNew                           func(text string) uintptr
	gtkWidgetSetMarginTop                 func(widget uintptr, margin int32)
	gtkWidgetSetMarginBottom              func(widget uintptr, margin int32)
	gtkWidgetSetMarginStart               func(widget uintptr, margin int32)
	gtkWidgetSetMarginEnd                 func(widget uintptr, margin int32)
	gtkFileChooserSetSelectMultiple       func(chooser uintptr, multiple int32)
	gtkFileChooserSetCreateFolders        func(chooser uintptr, createFolders int32)
	gtkFileChooserSetDoOverwriteConfirm   func(chooser uintptr, confirm int32)
	gtkFileChooserSetCurrentFolder        func(chooser uintptr, folder string) int32
	gtkFileChooserSetCurrentName          func(chooser uintptr, name string)
	gtkFileChooserGetFilename             func(chooser uintptr) *byte
	gtkFileChooserGetFilenames            func(chooser uintptr) *gSList
	gtkFileFilterNew                      func() uintptr
	gtkFileFilterSetName                  func(filter uintptr, name string)
	gtkFileFilterAddPattern               func(filter uintptr, pattern string)
	gtkFileChooserAddFilter               func(chooser uintptr, filter uintptr)
	gtkMenuBarNew                         func() uintptr
	gtkMenuNew                            func() uintptr
	gtkMenuItemNewWithLabel               func(label string) uintptr
	gtkCheckMenuItemNewWithLabel          func(label string) uintptr
	gtkCheckMenuItemSetActive             func(item uintptr, active int32)
	gtkWindowSetSkipTaskbarHint           func(window uintptr, setting int32)
	gtkWindowSetSkipPagerHint             func(window uintptr, setting int32)
	gtkSeparatorMenuItemNew               func() uintptr
	gtkMenuItemSetSubmenu                 func(item uintptr, submenu uintptr)
	gtkMenuShellAppend                    func(shell uintptr, child uintptr)
	gtkAccelGroupNew                      func() uintptr
	gtkWindowAddAccelGroup                func(window uintptr, group uintptr)
	gtkAcceleratorParse                   func(accel string, key *uint32, mods *uint32)
	gtkWidgetAddAccelerator               func(widget uintptr, signal string, group uintptr, key uint32, mods uint32, flags int32)
	gtkBinGetChild                        func(bin uintptr) uintptr
	gtkAccelLabelSetAccel                 func(label uintptr, key uint32, mods uint32)

	// WebKit2GTK
	webkitWebContextGetDefault                          func() uintptr
	webkitWebContextRegisterURIScheme                   func(ctx uintptr, scheme string, cb uintptr, userData uintptr, destroy uintptr)
	webkitWebContextGetSecurityManager                  func(ctx uintptr) uintptr
	webkitSecurityManagerRegisterURISchemeAsSecure      func(mgr uintptr, scheme string)
	webkitSecurityManagerRegisterURISchemeAsCORSEnabled func(mgr uintptr, scheme string)
	webkitUserContentManagerNew                         func() uintptr
	webkitUserContentManagerAddScript                   func(mgr uintptr, script uintptr)
	webkitUserContentManagerRegisterScriptMessage       func(mgr uintptr, name string) int32
	webkitUserContentManagerUnregisterScriptMessage     func(mgr uintptr, name string)
	webkitUserScriptNew                                 func(source string, frames int32, injectTime int32, allowList uintptr, blockList uintptr) uintptr
	webkitUserScriptUnref                               func(script uintptr)
	webkitWebViewNewWithUserContentManager              func(mgr uintptr) uintptr
	webkitWebViewLoadURI                                func(wv uintptr, uri string)
	webkitWebViewLoadHTML                               func(wv uintptr, html string, baseURI *byte)
	webkitWebViewEvaluateJavaScript                     func(wv uintptr, script string, length int64, worldName uintptr, sourceURI uintptr, cancellable uintptr, cb uintptr, userData uintptr)
	webkitWebViewRunJavaScript                          func(wv uintptr, script string, cancellable uintptr, cb uintptr, userData uintptr)
	webkitWebViewGetSettings                            func(wv uintptr) uintptr
	webkitWebViewGetURI                                 func(wv uintptr) string
	webkitWebViewReload                                 func(wv uintptr)
	webkitWebViewExecuteEditingCommand                  func(wv uintptr, command string)
	webkitWebViewSetBackgroundColor                     func(wv uintptr, rgba *gdkRGBA)
	webkitSettingsSetEnableJavaScript                   func(settings uintptr, enabled int32)
	webkitSettingsSetEnableDeveloperExtras              func(settings uintptr, enabled int32)
	webkitSettingsSetMediaPlaybackRequiresUserGesture   func(settings uintptr, enabled int32)
	webkitSettingsSetHardwareAccelerationPolicy         func(settings uintptr, policy int32)
	webkitSettingsSetUserAgent                          func(settings uintptr, ua string)
	webkitNavigationPolicyDecisionGetNavigationAction   func(decision uintptr) uintptr
	webkitNavigationActionGetRequest                    func(action uintptr) uintptr
	webkitNavigationActionGetNavigationType             func(action uintptr) int32
	webkitResponsePolicyDecisionIsMimeTypeSupported     func(decision uintptr) int32
	webkitURIRequestGetURI                              func(req uintptr) string
	webkitPolicyDecisionUse                             func(decision uintptr)
	webkitPolicyDecisionIgnore                          func(decision uintptr)
	webkitPolicyDecisionDownload                        func(decision uintptr)
	webkitDownloadGetWebView                            func(dl uintptr) uintptr
	webkitDownloadGetRequest                            func(dl uintptr) uintptr
	webkitDownloadGetResponse                           func(dl uintptr) uintptr
	webkitDownloadGetDestination                        func(dl uintptr) string
	webkitDownloadSetDestination                        func(dl uintptr, uri string)
	webkitDownloadSetAllowOverwrite                     func(dl uintptr, allow int32)
	webkitDownloadCancel                                func(dl uintptr)
	webkitURIResponseGetSuggestedFilename               func(resp uintptr) string
	webkitJavascriptResultGetJSValue                    func(jsRes uintptr) uintptr
	webkitURISchemeRequestGetURI                        func(req uintptr) string
	webkitURISchemeRequestGetWebView                    func(req uintptr) uintptr
	webkitURISchemeRequestGetHTTPMethod                 func(req uintptr) string
	webkitURISchemeRequestGetHTTPHeaders                func(req uintptr) uintptr
	webkitURISchemeRequestGetHTTPBody                   func(req uintptr) uintptr
	webkitURISchemeResponseNew                          func(stream uintptr, streamLen int64) uintptr
	webkitURISchemeResponseSetStatus                    func(resp uintptr, code uint32, reason string)
	webkitURISchemeResponseSetContentType               func(resp uintptr, contentType string)
	webkitURISchemeResponseSetHTTPHeaders               func(resp uintptr, hdrs uintptr)
	webkitURISchemeRequestFinishWithResponse            func(req uintptr, resp uintptr)
	webkitURISchemeRequestFinish                        func(req uintptr, stream uintptr, streamLen int64, contentType string)
	webkitURISchemeRequestFinishError                   func(req uintptr, gerr uintptr)

	// JavaScriptCore
	jscValueIsString func(val uintptr) int32
	jscValueToString func(val uintptr) *byte
	jscValueIsObject func(val uintptr) int32
	jscValueIsArray  func(val uintptr) int32
	jscValueToJSON   func(val uintptr, indent uint32) *byte

	// GdkPixbuf
	gdkPixbufLoaderNew       func() uintptr
	gdkPixbufLoaderWrite     func(loader uintptr, buf unsafe.Pointer, count uintptr, gerr *uintptr) int32
	gdkPixbufLoaderClose     func(loader uintptr, gerr *uintptr) int32
	gdkPixbufLoaderGetPixbuf func(loader uintptr) uintptr

	// libsoup
	soupMessageHeadersNew     func(hdrType int32) uintptr
	soupMessageHeadersAppend  func(hdrs uintptr, name string, value string)
	soupMessageHeadersReplace func(hdrs uintptr, name string, value string)
	soupMessageHeadersForeach func(hdrs uintptr, fn uintptr, userData uintptr)
}

var (
	libsOnce sync.Once
	libsInst *nativeLibs
	libsErr  error
)

// LoadLibraries idempotently loads the Linux GTK3, GDK3, GLib, GObject, GIO,
// WebKit2GTK (4.1 with 4.0 fallback), JavaScriptCore, and libsoup libraries
// via purego.Dlopen and binds all required symbols.
func LoadLibraries() (*ResolvedLibraries, error) {
	l, err := loadNativeLibs()
	if err != nil {
		return nil, err
	}
	return l.resolved, nil
}

func loadNativeLibs() (*nativeLibs, error) {
	libsOnce.Do(func() {
		resolved, err := resolveLibraries(func(name string) (uintptr, error) {
			return purego.Dlopen(name, purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		})
		if err != nil {
			libsErr = err
			return
		}

		l := &nativeLibs{resolved: resolved}
		if err := l.bindSymbols(); err != nil {
			libsErr = err
			return
		}
		libsInst = l
	})
	return libsInst, libsErr
}

func bindRequired(fptr any, handle uintptr, name string) error {
	if _, err := purego.Dlsym(handle, name); err != nil {
		return fmt.Errorf("linux: missing required symbol %s: %w", name, err)
	}
	purego.RegisterLibFunc(fptr, handle, name)
	return nil
}

func bindOptional(fptr any, handle uintptr, name string) bool {
	if handle == 0 {
		return false
	}
	if _, err := purego.Dlsym(handle, name); err != nil {
		return false
	}
	purego.RegisterLibFunc(fptr, handle, name)
	return true
}

func (l *nativeLibs) bindSymbols() error {
	r := l.resolved

	// GLib
	if err := bindRequired(&l.gIdleAdd, r.GLib, "g_idle_add"); err != nil {
		return err
	}
	if err := bindRequired(&l.gMalloc, r.GLib, "g_malloc"); err != nil {
		return err
	}
	if err := bindRequired(&l.gFree, r.GLib, "g_free"); err != nil {
		return err
	}
	var err error
	l.gFreeSym, err = purego.Dlsym(r.GLib, "g_free")
	if err != nil {
		return fmt.Errorf("linux: dlsym g_free: %w", err)
	}
	if err := bindRequired(&l.gSListFree, r.GLib, "g_slist_free"); err != nil {
		return err
	}
	if err := bindRequired(&l.gStrfreev, r.GLib, "g_strfreev"); err != nil {
		return err
	}
	if err := bindRequired(&l.gQuarkFromString, r.GLib, "g_quark_from_string"); err != nil {
		return err
	}
	if err := bindRequired(&l.gErrorNewLiteral, r.GLib, "g_error_new_literal"); err != nil {
		return err
	}
	if err := bindRequired(&l.gErrorFree, r.GLib, "g_error_free"); err != nil {
		return err
	}
	bindOptional(&l.gMainContextDefault, r.GLib, "g_main_context_default")
	bindOptional(&l.gMainContextIsOwner, r.GLib, "g_main_context_is_owner")
	bindOptional(&l.gSetPrgname, r.GLib, "g_set_prgname")
	bindOptional(&l.gSetApplicationName, r.GLib, "g_set_application_name")

	// GObject
	if err := bindRequired(&l.gSignalConnectData, r.GObject, "g_signal_connect_data"); err != nil {
		return err
	}
	if err := bindRequired(&l.gSignalHandlerDisconnect, r.GObject, "g_signal_handler_disconnect"); err != nil {
		return err
	}
	if err := bindRequired(&l.gObjectRef, r.GObject, "g_object_ref"); err != nil {
		return err
	}
	if err := bindRequired(&l.gObjectUnref, r.GObject, "g_object_unref"); err != nil {
		return err
	}
	bindOptional(&l.gObjectSetProperty, r.GObject, "g_object_set_property")
	bindOptional(&l.gValueInit, r.GObject, "g_value_init")
	bindOptional(&l.gValueSetBoolean, r.GObject, "g_value_set_boolean")
	bindOptional(&l.gValueUnset, r.GObject, "g_value_unset")
	bindOptional(&l.gTypeCheckInstanceIsA, r.GObject, "g_type_check_instance_is_a")

	// GIO
	if err := bindRequired(&l.gMemoryInputStreamNew, r.GIO, "g_memory_input_stream_new"); err != nil {
		return err
	}
	if err := bindRequired(&l.gMemoryInputStreamNewFromData, r.GIO, "g_memory_input_stream_new_from_data"); err != nil {
		return err
	}
	bindOptional(&l.gInputStreamRead, r.GIO, "g_input_stream_read")

	// GDK3 (optional visual / pointer helpers)
	bindOptional(&l.gdkScreenGetRGBAVisual, r.GDK, "gdk_screen_get_rgba_visual")
	bindOptional(&l.gdkDisplayGetDefault, r.GDK, "gdk_display_get_default")
	bindOptional(&l.gdkDisplayGetDefaultSeat, r.GDK, "gdk_display_get_default_seat")
	bindOptional(&l.gdkSeatGetPointer, r.GDK, "gdk_seat_get_pointer")
	bindOptional(&l.gdkDeviceGetPosition, r.GDK, "gdk_device_get_position")
	bindOptional(&l.gdkWindowGetState, r.GDK, "gdk_window_get_state")
	bindOptional(&l.gdkWindowGetOrigin, r.GDK, "gdk_window_get_origin")
	bindOptional(&l.gdkWindowGetFrameExtents, r.GDK, "gdk_window_get_frame_extents")
	bindOptional(&l.gdkDropFinish, r.GDK, "gdk_drop_finish")
	bindOptional(&l.gdkWindowGetRootOrigin, r.GDK, "gdk_window_get_root_origin")
	bindOptional(&l.gdkX11WindowGetXid, r.GDK, "gdk_x11_window_get_xid")
	bindOptional(&l.gdkX11WindowGetType, r.GDK, "gdk_x11_window_get_type")
	bindOptional(&l.gdkDisplayGetNMonitors, r.GDK, "gdk_display_get_n_monitors")
	bindOptional(&l.gdkDisplayGetMonitor, r.GDK, "gdk_display_get_monitor")
	bindOptional(&l.gdkDisplayGetPrimaryMonitor, r.GDK, "gdk_display_get_primary_monitor")
	bindOptional(&l.gdkDisplayGetMonitorAtWindow, r.GDK, "gdk_display_get_monitor_at_window")
	bindOptional(&l.gdkDisplayGetMonitorAtPoint, r.GDK, "gdk_display_get_monitor_at_point")
	bindOptional(&l.gdkMonitorGetGeometry, r.GDK, "gdk_monitor_get_geometry")
	bindOptional(&l.gdkMonitorGetWorkarea, r.GDK, "gdk_monitor_get_workarea")
	bindOptional(&l.gdkMonitorGetScaleFactor, r.GDK, "gdk_monitor_get_scale_factor")
	bindOptional(&l.gdkMonitorGetModel, r.GDK, "gdk_monitor_get_model")

	// GTK3 required lifecycle & widgets
	for _, req := range []struct {
		ptr  any
		name string
	}{
		{&l.gtkInitCheck, "gtk_init_check"},
		{&l.gtkMain, "gtk_main"},
		{&l.gtkMainQuit, "gtk_main_quit"},
		{&l.gtkMainLevel, "gtk_main_level"},
		{&l.gtkWindowNew, "gtk_window_new"},
		{&l.gtkWindowSetTitle, "gtk_window_set_title"},
		{&l.gtkWindowSetDefaultSize, "gtk_window_set_default_size"},
		{&l.gtkWindowResize, "gtk_window_resize"},
		{&l.gtkWindowSetResizable, "gtk_window_set_resizable"},
		{&l.gtkWindowSetDecorated, "gtk_window_set_decorated"},
		{&l.gtkWindowSetPosition, "gtk_window_set_position"},
		{&l.gtkWindowMove, "gtk_window_move"},
		{&l.gtkWindowPresent, "gtk_window_present"},
		{&l.gtkWindowMaximize, "gtk_window_maximize"},
		{&l.gtkWindowUnmaximize, "gtk_window_unmaximize"},
		{&l.gtkWindowClose, "gtk_window_close"},
		{&l.gtkWidgetShowAll, "gtk_widget_show_all"},
		{&l.gtkWidgetShow, "gtk_widget_show"},
		{&l.gtkWidgetHide, "gtk_widget_hide"},
		{&l.gtkWidgetGetVisible, "gtk_widget_get_visible"},
		{&l.gtkWidgetDestroy, "gtk_widget_destroy"},
		{&l.gtkWidgetSetSizeRequest, "gtk_widget_set_size_request"},
		{&l.gtkContainerAdd, "gtk_container_add"},
		{&l.gtkBoxNew, "gtk_box_new"},
		{&l.gtkBoxPackStart, "gtk_box_pack_start"},
		{&l.gtkFileChooserDialogNew, "gtk_file_chooser_dialog_new"},
		{&l.gtkDialogNew, "gtk_dialog_new"},
		{&l.gtkDialogAddButton, "gtk_dialog_add_button"},
		{&l.gtkDialogSetDefaultResponse, "gtk_dialog_set_default_response"},
		{&l.gtkDialogGetContentArea, "gtk_dialog_get_content_area"},
		{&l.gtkDialogRun, "gtk_dialog_run"},
		{&l.gtkLabelNew, "gtk_label_new"},
		{&l.gtkFileChooserSetSelectMultiple, "gtk_file_chooser_set_select_multiple"},
		{&l.gtkFileChooserSetCreateFolders, "gtk_file_chooser_set_create_folders"},
		{&l.gtkFileChooserSetDoOverwriteConfirm, "gtk_file_chooser_set_do_overwrite_confirmation"},
		{&l.gtkFileChooserSetCurrentFolder, "gtk_file_chooser_set_current_folder"},
		{&l.gtkFileChooserSetCurrentName, "gtk_file_chooser_set_current_name"},
		{&l.gtkFileChooserGetFilename, "gtk_file_chooser_get_filename"},
		{&l.gtkFileChooserGetFilenames, "gtk_file_chooser_get_filenames"},
		{&l.gtkFileFilterNew, "gtk_file_filter_new"},
		{&l.gtkFileFilterSetName, "gtk_file_filter_set_name"},
		{&l.gtkFileFilterAddPattern, "gtk_file_filter_add_pattern"},
		{&l.gtkFileChooserAddFilter, "gtk_file_chooser_add_filter"},
	} {
		if err := bindRequired(req.ptr, r.GTK, req.name); err != nil {
			return err
		}
	}

	// GTK3 optional helpers & menus
	bindOptional(&l.gtkWindowIsMaximized, r.GTK, "gtk_window_is_maximized")
	bindOptional(&l.gtkWindowSetIcon, r.GTK, "gtk_window_set_icon")
	bindOptional(&l.gtkWindowSetDefaultIcon, r.GTK, "gtk_window_set_default_icon")
	bindOptional(&l.gtkWindowIconify, r.GTK, "gtk_window_iconify")
	bindOptional(&l.gtkWindowDeiconify, r.GTK, "gtk_window_deiconify")
	bindOptional(&l.gtkWindowIsActive, r.GTK, "gtk_window_is_active")
	bindOptional(&l.gtkWindowGetSize, r.GTK, "gtk_window_get_size")
	bindOptional(&l.gtkWindowGetPosition, r.GTK, "gtk_window_get_position")
	bindOptional(&l.gtkWindowSetKeepAbove, r.GTK, "gtk_window_set_keep_above")
	bindOptional(&l.gtkWindowFullscreen, r.GTK, "gtk_window_fullscreen")
	bindOptional(&l.gtkWindowUnfullscreen, r.GTK, "gtk_window_unfullscreen")
	bindOptional(&l.gtkWindowBeginMoveDrag, r.GTK, "gtk_window_begin_move_drag")
	bindOptional(&l.gtkGetCurrentEventTime, r.GTK, "gtk_get_current_event_time")
	bindOptional(&l.gtkWidgetGetAllocatedWidth, r.GTK, "gtk_widget_get_allocated_width")
	bindOptional(&l.gtkWidgetGetAllocatedHeight, r.GTK, "gtk_widget_get_allocated_height")
	bindOptional(&l.gtkWidgetGetScaleFactor, r.GTK, "gtk_widget_get_scale_factor")
	bindOptional(&l.gtkWidgetGetWindow, r.GTK, "gtk_widget_get_window")
	bindOptional(&l.gtkWidgetRealize, r.GTK, "gtk_widget_realize")
	bindOptional(&l.gtkWidgetGrabFocus, r.GTK, "gtk_widget_grab_focus")
	bindOptional(&l.gtkWidgetTranslateCoordinates, r.GTK, "gtk_widget_translate_coordinates")
	bindOptional(&l.gtkWidgetGetScreen, r.GTK, "gtk_widget_get_screen")
	bindOptional(&l.gtkWidgetSetVisual, r.GTK, "gtk_widget_set_visual")
	bindOptional(&l.gtkWidgetSetAppPaintable, r.GTK, "gtk_widget_set_app_paintable")
	bindOptional(&l.gtkWidgetSetSensitive, r.GTK, "gtk_widget_set_sensitive")
	bindOptional(&l.gtkSettingsGetDefault, r.GTK, "gtk_settings_get_default")
	bindOptional(&l.gtkSettingsResetProperty, r.GTK, "gtk_settings_reset_property")
	bindOptional(&l.gtkSelectionDataGetURIs, r.GTK, "gtk_selection_data_get_uris")
	bindOptional(&l.gtkWidgetSetMarginTop, r.GTK, "gtk_widget_set_margin_top")
	bindOptional(&l.gtkWidgetSetMarginBottom, r.GTK, "gtk_widget_set_margin_bottom")
	bindOptional(&l.gtkWidgetSetMarginStart, r.GTK, "gtk_widget_set_margin_start")
	bindOptional(&l.gtkWidgetSetMarginEnd, r.GTK, "gtk_widget_set_margin_end")
	bindOptional(&l.gtkMenuBarNew, r.GTK, "gtk_menu_bar_new")
	bindOptional(&l.gtkMenuNew, r.GTK, "gtk_menu_new")
	bindOptional(&l.gtkMenuItemNewWithLabel, r.GTK, "gtk_menu_item_new_with_label")
	bindOptional(&l.gtkCheckMenuItemNewWithLabel, r.GTK, "gtk_check_menu_item_new_with_label")
	bindOptional(&l.gtkCheckMenuItemSetActive, r.GTK, "gtk_check_menu_item_set_active")
	bindOptional(&l.gtkWindowSetSkipTaskbarHint, r.GTK, "gtk_window_set_skip_taskbar_hint")
	bindOptional(&l.gtkWindowSetSkipPagerHint, r.GTK, "gtk_window_set_skip_pager_hint")
	bindOptional(&l.gtkSeparatorMenuItemNew, r.GTK, "gtk_separator_menu_item_new")
	bindOptional(&l.gtkMenuItemSetSubmenu, r.GTK, "gtk_menu_item_set_submenu")
	bindOptional(&l.gtkMenuShellAppend, r.GTK, "gtk_menu_shell_append")
	bindOptional(&l.gtkAccelGroupNew, r.GTK, "gtk_accel_group_new")
	bindOptional(&l.gtkWindowAddAccelGroup, r.GTK, "gtk_window_add_accel_group")
	bindOptional(&l.gtkAcceleratorParse, r.GTK, "gtk_accelerator_parse")
	bindOptional(&l.gtkWidgetAddAccelerator, r.GTK, "gtk_widget_add_accelerator")
	bindOptional(&l.gtkBinGetChild, r.GTK, "gtk_bin_get_child")
	bindOptional(&l.gtkAccelLabelSetAccel, r.GTK, "gtk_accel_label_set_accel")

	// WebKit2GTK required symbols
	for _, req := range []struct {
		ptr  any
		name string
	}{
		{&l.webkitWebContextGetDefault, "webkit_web_context_get_default"},
		{&l.webkitWebContextRegisterURIScheme, "webkit_web_context_register_uri_scheme"},
		{&l.webkitUserContentManagerNew, "webkit_user_content_manager_new"},
		{&l.webkitUserContentManagerAddScript, "webkit_user_content_manager_add_script"},
		{&l.webkitUserContentManagerRegisterScriptMessage, "webkit_user_content_manager_register_script_message_handler"},
		{&l.webkitUserContentManagerUnregisterScriptMessage, "webkit_user_content_manager_unregister_script_message_handler"},
		{&l.webkitUserScriptNew, "webkit_user_script_new"},
		{&l.webkitUserScriptUnref, "webkit_user_script_unref"},
		{&l.webkitWebViewNewWithUserContentManager, "webkit_web_view_new_with_user_content_manager"},
		{&l.webkitWebViewLoadURI, "webkit_web_view_load_uri"},
		{&l.webkitWebViewLoadHTML, "webkit_web_view_load_html"},
		{&l.webkitJavascriptResultGetJSValue, "webkit_javascript_result_get_js_value"},
		{&l.webkitURISchemeRequestGetURI, "webkit_uri_scheme_request_get_uri"},
		{&l.webkitURISchemeRequestFinish, "webkit_uri_scheme_request_finish"},
		{&l.webkitURISchemeRequestFinishError, "webkit_uri_scheme_request_finish_error"},
	} {
		if err := bindRequired(req.ptr, r.WebKit, req.name); err != nil {
			return err
		}
	}

	// WebKit2GTK JS evaluation: prefer 4.1 evaluate_javascript, fall back to 4.0 run_javascript.
	hasEval := bindOptional(&l.webkitWebViewEvaluateJavaScript, r.WebKit, "webkit_web_view_evaluate_javascript")
	hasRun := bindOptional(&l.webkitWebViewRunJavaScript, r.WebKit, "webkit_web_view_run_javascript")
	if !hasEval && !hasRun {
		return errors.New("linux: WebKitGTK provides neither webkit_web_view_evaluate_javascript nor webkit_web_view_run_javascript")
	}

	// WebKit2GTK optional capabilities (security manager, settings, 2.36+ HTTP response API).
	bindOptional(&l.webkitWebContextGetSecurityManager, r.WebKit, "webkit_web_context_get_security_manager")
	bindOptional(&l.webkitSecurityManagerRegisterURISchemeAsSecure, r.WebKit, "webkit_security_manager_register_uri_scheme_as_secure")
	bindOptional(&l.webkitSecurityManagerRegisterURISchemeAsCORSEnabled, r.WebKit, "webkit_security_manager_register_uri_scheme_as_cors_enabled")
	bindOptional(&l.webkitWebViewGetSettings, r.WebKit, "webkit_web_view_get_settings")
	bindOptional(&l.webkitWebViewGetURI, r.WebKit, "webkit_web_view_get_uri")
	bindOptional(&l.webkitWebViewReload, r.WebKit, "webkit_web_view_reload")
	bindOptional(&l.webkitWebViewExecuteEditingCommand, r.WebKit, "webkit_web_view_execute_editing_command")
	bindOptional(&l.webkitWebViewSetBackgroundColor, r.WebKit, "webkit_web_view_set_background_color")
	bindOptional(&l.webkitSettingsSetEnableJavaScript, r.WebKit, "webkit_settings_set_enable_javascript")
	bindOptional(&l.webkitSettingsSetEnableDeveloperExtras, r.WebKit, "webkit_settings_set_enable_developer_extras")
	bindOptional(&l.webkitSettingsSetMediaPlaybackRequiresUserGesture, r.WebKit, "webkit_settings_set_media_playback_requires_user_gesture")
	bindOptional(&l.webkitSettingsSetHardwareAccelerationPolicy, r.WebKit, "webkit_settings_set_hardware_acceleration_policy")
	bindOptional(&l.webkitSettingsSetUserAgent, r.WebKit, "webkit_settings_set_user_agent")
	bindOptional(&l.webkitNavigationPolicyDecisionGetNavigationAction, r.WebKit, "webkit_navigation_policy_decision_get_navigation_action")
	bindOptional(&l.webkitNavigationActionGetRequest, r.WebKit, "webkit_navigation_action_get_request")
	bindOptional(&l.webkitNavigationActionGetNavigationType, r.WebKit, "webkit_navigation_action_get_navigation_type")
	bindOptional(&l.webkitResponsePolicyDecisionIsMimeTypeSupported, r.WebKit, "webkit_response_policy_decision_is_mime_type_supported")
	bindOptional(&l.webkitURIRequestGetURI, r.WebKit, "webkit_uri_request_get_uri")
	bindOptional(&l.webkitPolicyDecisionUse, r.WebKit, "webkit_policy_decision_use")
	bindOptional(&l.webkitPolicyDecisionIgnore, r.WebKit, "webkit_policy_decision_ignore")
	bindOptional(&l.webkitPolicyDecisionDownload, r.WebKit, "webkit_policy_decision_download")
	bindOptional(&l.webkitDownloadGetWebView, r.WebKit, "webkit_download_get_web_view")
	bindOptional(&l.webkitDownloadGetRequest, r.WebKit, "webkit_download_get_request")
	bindOptional(&l.webkitDownloadGetResponse, r.WebKit, "webkit_download_get_response")
	bindOptional(&l.webkitDownloadGetDestination, r.WebKit, "webkit_download_get_destination")
	bindOptional(&l.webkitDownloadSetDestination, r.WebKit, "webkit_download_set_destination")
	bindOptional(&l.webkitDownloadSetAllowOverwrite, r.WebKit, "webkit_download_set_allow_overwrite")
	bindOptional(&l.webkitDownloadCancel, r.WebKit, "webkit_download_cancel")
	bindOptional(&l.webkitURIResponseGetSuggestedFilename, r.WebKit, "webkit_uri_response_get_suggested_filename")
	bindOptional(&l.webkitURISchemeRequestGetWebView, r.WebKit, "webkit_uri_scheme_request_get_web_view")
	bindOptional(&l.webkitURISchemeRequestGetHTTPMethod, r.WebKit, "webkit_uri_scheme_request_get_http_method")
	bindOptional(&l.webkitURISchemeRequestGetHTTPHeaders, r.WebKit, "webkit_uri_scheme_request_get_http_headers")
	bindOptional(&l.webkitURISchemeRequestGetHTTPBody, r.WebKit, "webkit_uri_scheme_request_get_http_body")
	bindOptional(&l.webkitURISchemeResponseNew, r.WebKit, "webkit_uri_scheme_response_new")
	bindOptional(&l.webkitURISchemeResponseSetStatus, r.WebKit, "webkit_uri_scheme_response_set_status")
	bindOptional(&l.webkitURISchemeResponseSetContentType, r.WebKit, "webkit_uri_scheme_response_set_content_type")
	bindOptional(&l.webkitURISchemeResponseSetHTTPHeaders, r.WebKit, "webkit_uri_scheme_response_set_http_headers")
	bindOptional(&l.webkitURISchemeRequestFinishWithResponse, r.WebKit, "webkit_uri_scheme_request_finish_with_response")

	// JavaScriptCore
	if err := bindRequired(&l.jscValueIsString, r.JSC, "jsc_value_is_string"); err != nil {
		return err
	}
	if err := bindRequired(&l.jscValueToString, r.JSC, "jsc_value_to_string"); err != nil {
		return err
	}
	bindOptional(&l.jscValueIsObject, r.JSC, "jsc_value_is_object")
	bindOptional(&l.jscValueIsArray, r.JSC, "jsc_value_is_array")
	bindOptional(&l.jscValueToJSON, r.JSC, "jsc_value_to_json")

	// GdkPixbuf (prefer explicit handle, fall back to GDK/GTK handles via RTLD_GLOBAL).
	for _, h := range []uintptr{r.GdkPixbuf, r.GDK, r.GTK} {
		if h == 0 {
			continue
		}
		if l.gdkPixbufLoaderNew == nil {
			bindOptional(&l.gdkPixbufLoaderNew, h, "gdk_pixbuf_loader_new")
		}
		if l.gdkPixbufLoaderWrite == nil {
			bindOptional(&l.gdkPixbufLoaderWrite, h, "gdk_pixbuf_loader_write")
		}
		if l.gdkPixbufLoaderClose == nil {
			bindOptional(&l.gdkPixbufLoaderClose, h, "gdk_pixbuf_loader_close")
		}
		if l.gdkPixbufLoaderGetPixbuf == nil {
			bindOptional(&l.gdkPixbufLoaderGetPixbuf, h, "gdk_pixbuf_loader_get_pixbuf")
		}
	}

	// libsoup (prefer explicit ABI-matched soup handle, fall back to WebKit handle via RTLD_GLOBAL).
	soupHandle := r.Soup
	if soupHandle == 0 {
		soupHandle = r.WebKit
	}
	bindOptional(&l.soupMessageHeadersNew, soupHandle, "soup_message_headers_new")
	bindOptional(&l.soupMessageHeadersAppend, soupHandle, "soup_message_headers_append")
	bindOptional(&l.soupMessageHeadersReplace, soupHandle, "soup_message_headers_replace")
	bindOptional(&l.soupMessageHeadersForeach, soupHandle, "soup_message_headers_foreach")

	return nil
}

func (l *nativeLibs) evalJS(webView uintptr, script string) {
	if webView == 0 || script == "" {
		return
	}
	if l.webkitWebViewEvaluateJavaScript != nil {
		l.webkitWebViewEvaluateJavaScript(webView, script, -1, 0, 0, 0, 0, 0)
		return
	}
	if l.webkitWebViewRunJavaScript != nil {
		l.webkitWebViewRunJavaScript(webView, script, 0, 0, 0)
	}
}

func cStringToGo(p *byte) string {
	if p == nil {
		return ""
	}
	base := unsafe.Pointer(p)
	n := 0
	for *(*byte)(unsafe.Add(base, n)) != 0 {
		n++
	}
	if n == 0 {
		return ""
	}
	return string(unsafe.Slice(p, n))
}

func goStringToCBytes(s string) (*byte, []byte) {
	if s == "" {
		return nil, nil
	}
	buf := make([]byte, len(s)+1)
	copy(buf, s)
	return &buf[0], buf
}

func (l *nativeLibs) pixbufFromBytes(data []byte) (uintptr, error) {
	if len(data) == 0 {
		return 0, errors.New("linux: icon data is empty")
	}
	if l == nil || l.gdkPixbufLoaderNew == nil || l.gdkPixbufLoaderWrite == nil ||
		l.gdkPixbufLoaderClose == nil || l.gdkPixbufLoaderGetPixbuf == nil {
		return 0, errors.New("linux: gdk_pixbuf_loader symbols unavailable")
	}
	loader := l.gdkPixbufLoaderNew()
	if loader == 0 {
		return 0, errors.New("linux: gdk_pixbuf_loader_new returned nil")
	}
	defer l.gObjectUnref(loader)

	var gerr uintptr
	ok := l.gdkPixbufLoaderWrite(loader, unsafe.Pointer(&data[0]), uintptr(len(data)), &gerr)
	runtime.KeepAlive(data)
	if ok == 0 {
		msg := l.consumeGError(gerr)
		var closeErr uintptr
		_ = l.gdkPixbufLoaderClose(loader, &closeErr)
		if closeErr != 0 {
			l.gErrorFree(closeErr)
		}
		if msg != "" {
			return 0, fmt.Errorf("linux: gdk_pixbuf_loader_write failed: %s", msg)
		}
		return 0, errors.New("linux: gdk_pixbuf_loader_write failed")
	}
	if l.gdkPixbufLoaderClose(loader, &gerr) == 0 {
		msg := l.consumeGError(gerr)
		if msg != "" {
			return 0, fmt.Errorf("linux: gdk_pixbuf_loader_close failed: %s", msg)
		}
		return 0, errors.New("linux: gdk_pixbuf_loader_close failed")
	}
	pixbuf := l.gdkPixbufLoaderGetPixbuf(loader)
	if pixbuf == 0 {
		return 0, errors.New("linux: gdk_pixbuf_loader_get_pixbuf returned nil")
	}
	// gdk_pixbuf_loader_get_pixbuf returns a borrowed ref owned by loader; take a ref
	// before defer unrefs loader so the caller holds an owned GdkPixbuf reference.
	l.gObjectRef(pixbuf)
	return pixbuf, nil
}

func (l *nativeLibs) consumeGError(gerr uintptr) string {
	if gerr == 0 {
		return ""
	}
	defer l.gErrorFree(gerr)
	e := (*gErrorStruct)(ptrFromUintptr(gerr))
	if e == nil || e.Message == nil {
		return ""
	}
	return cStringToGo(e.Message)
}

func gbool(v bool) int32 {
	if v {
		return 1
	}
	return 0
}
