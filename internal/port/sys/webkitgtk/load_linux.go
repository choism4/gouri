//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/gobject"
	"github.com/ebitengine/purego"
)

// API is the loaded libraries. Its methods are single native calls, or one with the strings and boxed values
// it takes. A method called New returns a reference the caller owns. Every other ID that a method returns or a
// callback gets is borrowed: from its owner, or for the call.
type API struct {
	g      *gobject.API
	thread int

	trampolines struct {
		loadChanged, loadFailed, create, decidePolicy, createWebView, bringToFront uintptr
		dragData, dragMotion, dragDrop, dragLeave                                  uintptr
		scheme, disposed, async, dropped                                           uintptr
	}

	functions
	x11 x11Functions
}

// Load binds everything the first time it is called. Call it on the thread of GTK, after gtk_init_check; it
// remembers that thread. The error names the library or the symbol that is missing.
func Load() (*API, error) {
	api, err := load()
	if err == nil && !api.IsMainThread() {
		return nil, errors.New("GTK may only be used from the main thread")
	}
	return api, err
}

var load = sync.OnceValues(func() (*API, error) {
	g, err := gobject.Load()
	if err != nil {
		return nil, fmt.Errorf("the web view needs GObject: %w", err)
	}
	a := &API{g: g, thread: syscall.Gettid()}
	for _, library := range a.functions.libraries() {
		if err := gobject.Bind(library.name, library.symbols); err != nil {
			return nil, fmt.Errorf("the web view needs %s: %w", library.about, err)
		}
	}
	t := &a.trampolines
	t.loadChanged = purego.NewCallback(onLoadChanged)
	t.loadFailed = purego.NewCallback(onLoadFailed)
	t.create = purego.NewCallback(onCreate)
	t.decidePolicy = purego.NewCallback(onDecidePolicy)
	t.createWebView = purego.NewCallback(onCreateWebView)
	t.bringToFront = purego.NewCallback(onBringToFront)
	t.dragData = purego.NewCallback(onDragDataReceived)
	t.dragMotion = purego.NewCallback(onDragMotion)
	t.dragDrop = purego.NewCallback(onDragDrop)
	t.dragLeave = purego.NewCallback(onDragLeave)
	t.scheme = purego.NewCallback(onScheme)
	t.disposed = purego.NewCallback(onDisposed)
	t.async = purego.NewCallback(onAsync)
	t.dropped = purego.NewCallback(onDropped)
	return a, nil
})

type library struct {
	name, about string
	symbols     map[string]any
}

type (
	gList struct {
		data       ID
		next, prev *gList
	}
	gValue struct {
		kind uintptr
		data [2]uint64
	}
	gdkRGBA       struct{ red, green, blue, alpha float64 }
	gtkAllocation struct{ x, y, width, height int32 }
	// soupIter is SoupMessageHeadersIter: three pointers of its own.
	soupIter [3]uintptr
)

// functions are the native ones. A string argument ends at its first NUL, as with gtk-rs in a release build.
type functions struct {
	// GObject
	signalConnect func(obj ID, name string, handler, key, destroy uintptr, flags uint32) uintptr
	weakRef       func(obj ID, notify, key uintptr)
	typeName      func(obj ID) *byte
	isA           func(obj ID, kind uintptr) int32
	newObject     func(kind uintptr, n uint32, names **byte, values *gValue) ID
	valueInit     func(value *gValue, kind uintptr) *gValue
	valueUnset    func(value *gValue)
	valueObject   func(value *gValue, obj ID)
	valueBool     func(value *gValue, on int32)
	valueString   func(value *gValue, s string)
	valueEnum     func(value *gValue, n int32)
	valueGetBool  func(*gValue) int32
	getProperty   func(obj uintptr, name string, value *gValue)
	// GLib
	free          func(p unsafe.Pointer)
	strfreev      func(p **byte)
	errorFree     func(e *gError)
	errorNew      func(domain uint32, code int32, message string) *gError
	uriQuark      func() uint32
	fileQuark     func() uint32
	bytesNew      func(p unsafe.Pointer, n uintptr) ID
	bytesUnref    func(ID)
	listFree      func(*gList)
	dateTimeUTC   func(seconds int64) ID
	dateTimeUnix  func(ID) int64
	dateTimeUnref func(ID)
	// GIO
	memoryStream func(bytes ID) ID
	streamRead   func(stream ID, p unsafe.Pointer, n uintptr, cancellable uintptr, e **gError) int
	// GTK
	mainIteration                              func() int32
	containerType, appWindowType               func() uintptr
	destroy, showAll, hide, grabFocus, realize func(ID)
	scaleFactor                                func(ID) int32
	setSizeRequest                             func(w ID, width, height int32)
	sizeAllocate                               func(w ID, a *gtkAllocation)
	allocatedSize                              func(w ID, a *gtkAllocation, baseline *int32)
	parent, toplevel, parentWindow, gdkWindow  func(ID) ID
	addEvents                                  func(w ID, mask int32)
	setHasWindow                               func(w ID, on int32)
	setWindow                                  func(w, window ID)
	boxNew                                     func(orientation, spacing int32) ID
	packStart                                  func(box, child ID, expand, fill int32, padding uint32)
	fixedPut, fixedMove                        func(fixed, child ID, x, y int32)
	childProperty                              func(fixed, child ID, name string, value *gValue)
	valueInt                                   func(*gValue) int32
	getSizeRequest                             func(w ID, width, height *int32)
	add, remove                                func(container, child ID)
	appWindowNew                               func(app ID) ID
	appWindowID                                func(ID) uint32
	windowApplication                          func(ID) ID
	windowTitle                                func(ID, string)
	windowNew                                  func(kind int32) ID
	windowClose                                func(ID)
	windowMove                                 func(w ID, x, y int32)
	selectionURIs                              func(data ID) **byte
	// GDK
	focusWindow     func(window ID, time uint32)
	resizeWindow    func(window ID, width, height int32)
	dropFinish      func(context ID, success int32, time uint32)
	eventButton     func(event ID, button *uint32) int32
	eventCoords     func(event ID, x, y *float64) int32
	eventState      func(event ID, state *uint32) int32
	eventClickCount func(event ID, count *uint32) int32
	displayDefault  func() ID
	// libsoup
	headersNew     func(kind int32) ID
	headersUnref   func(ID)
	headersAppend  func(headers ID, name, value string)
	iterInit       func(iter *soupIter, headers ID)
	iterNext       func(iter *soupIter, name, value **byte) int32
	cookieNew      func(name, value, domain, path string, maxAge int32) ID
	cookieFree     func(ID)
	cookieName     func(ID) *byte
	cookieValue    func(ID) *byte
	cookieDomain   func(ID) *byte
	cookiePath     func(ID) *byte
	cookieExpires  func(ID) ID
	cookieHTTPOnly func(ID) int32
	cookieSecure   func(ID) int32
	cookieSameSite func(ID) int32
	setExpires     func(cookie, date ID)
	setHTTPOnly    func(cookie ID, on int32)
	setSecure      func(cookie ID, on int32)
	setSameSite    func(cookie ID, policy int32)
	// JavaScriptCore
	jsToString func(value ID) *byte
	jsToJSON   func(value ID, indent uint32) *byte
	// WebKitGTK: the version, the context and its managers
	major, minor, micro func() uint32
	contextType         func() uintptr
	dataManagerType     func() uintptr
	policiesType        func() uintptr
	autoplayType        func() uintptr
	viewType            func() uintptr
	contextEphemeral    func() ID
	contextAutomation   func(ctx ID, on int32)
	contextExtensions   func(ctx ID, path string)
	contextDataManager  func(ctx ID) ID
	contextScrollbars   func(ctx ID, on int32)
	contextSecurity     func(ctx ID) ID
	contextRegister     func(ctx ID, scheme string, callback, key, destroy uintptr)
	securityRegister    func(manager ID, scheme string)
	dataManagerCookies  func(manager ID) ID
	dataManagerProxy    func(manager ID, mode int32, settings ID)
	dataManagerClear    func(manager ID, types uint32, since int64, cancellable, callback, key uintptr)
	proxyNew            func(uri string, ignore **byte) ID
	proxyFree           func(ID)
	cookiesPersistent   func(manager ID, path string, storage int32)
	cookiesGet          func(manager ID, uri string, cancellable, callback, key uintptr)
	cookiesGetFinish    func(manager, result ID, e **gError) *gList
	cookiesAll          func(manager ID, cancellable, callback, key uintptr)
	cookiesAllFinish    func(manager, result ID, e **gError) *gList
	cookiesAdd          func(manager, cookie ID, cancellable, callback, key uintptr)
	cookiesAddFinish    func(manager, result ID, e **gError) int32
	cookiesDelete       func(manager, cookie ID, cancellable, callback, key uintptr)
	cookiesDeleteFinish func(manager, result ID, e **gError) int32
	appInfoNew          func() ID
	appInfoUnref        func(ID)
	appInfoName         func(info ID, name string)
	appInfoVersion      func(info ID, major, minor, micro uint64)
	sessionInfo         func(session, info ID)
	// downloads
	downloadRequest     func(ID) ID
	downloadCancel      func(ID)
	downloadDestination func(ID) *byte
	downloadSetPath     func(download ID, path string)
	uriRequestNew       func(uri string) ID
	uriRequestURI       func(ID) *byte
	uriRequestHeaders   func(ID) ID
	// scheme requests
	schemeURI       func(ID) *byte
	schemeMethod    func(ID) *byte
	schemeHeaders   func(ID) ID
	schemeBody      func(ID) ID
	schemeView      func(ID) ID
	schemeError     func(request ID, e *gError)
	schemeFinish    func(request, response ID)
	responseNew     func(stream ID, length int64) ID
	responseStatus  func(response ID, status uint32, reason uintptr)
	responseType    func(response ID, contentType string)
	responseHeaders func(response, headers ID)
	// the web view
	contentManagerNew                                       func() ID
	registerHandler                                         func(manager ID, name string) int32
	addScript                                               func(manager, script ID)
	scriptNew                                               func(source string, frames, time int32, allow, block **byte) ID
	scriptUnref                                             func(ID)
	resultValue                                             func(ID) ID
	resultUnref                                             func(ID)
	viewInputContext, viewContext, viewSettings             func(ID) ID
	viewContentManager, viewInspector, viewDataManager      func(ID) ID
	inputPreedit                                            func(context ID, on int32)
	settingsUserAgent                                       func(settings ID, agent *byte)
	settingsTextOnly                                        func(settings ID) int32
	settingsWebGL, settingsWebAudio, settingsGestures       func(settings ID, on int32)
	settingsClipboard, settingsPageCache, settingsDeveloper func(settings ID, on int32)
	settingsJavaScript                                      func(settings ID, on int32)
	viewBackground                                          func(view ID, color *gdkRGBA)
	viewURI, viewTitle                                      func(ID) *byte
	viewRun                                                 func(view ID, script string, cancellable, callback, key uintptr)
	viewRunFinish                                           func(view, result ID, e **gError) ID
	viewLoadURI                                             func(view ID, uri string)
	viewLoadHTML                                            func(view ID, html string, base *byte)
	viewLoadRequest                                         func(view, request ID)
	viewReload, viewBack, viewForward                       func(ID)
	viewCanBack, viewCanForward                             func(ID) int32
	viewSetZoom                                             func(view ID, level float64)
	viewZoom                                                func(ID) float64
	inspectorShow, inspectorClose                           func(ID)
	printNew                                                func(view ID) ID
	printRun                                                func(operation, parent ID) int32
	navigationRequest                                       func(action ID) ID
	navigationDecisionType, mediaType, geolocationType      func() uintptr
	notificationType, pointerLockType                       func() uintptr
	decisionAction                                          func(decision ID) ID
	decisionUse, decisionIgnore, decisionDownload           func(decision ID)
	navigationType                                          func(action ID) int32
	responseSupported                                       func(decision ID) int32
	responseDecisionType                                    func() uintptr
	downloadView                                            func(download ID) ID
	mediaAudio, mediaVideo                                  func(request ID) int32
	permissionAllow, permissionDeny                         func(request ID)
}

func (f *functions) libraries() []library {
	return []library{
		{"libgobject-2.0.so.0", "GObject", map[string]any{
			"g_signal_connect_data":        &f.signalConnect,
			"g_object_weak_ref":            &f.weakRef,
			"g_type_name_from_instance":    &f.typeName,
			"g_type_check_instance_is_a":   &f.isA,
			"g_object_new_with_properties": &f.newObject,
			"g_value_init":                 &f.valueInit,
			"g_value_unset":                &f.valueUnset,
			"g_value_set_object":           &f.valueObject,
			"g_value_set_boolean":          &f.valueBool,
			"g_value_set_string":           &f.valueString,
			"g_value_set_enum":             &f.valueEnum,
			"g_value_get_boolean":          &f.valueGetBool,
			"g_value_get_int":              &f.valueInt,
			"g_object_get_property":        &f.getProperty,
		}},
		{"libglib-2.0.so.0", "GLib", map[string]any{
			"g_free":                        &f.free,
			"g_strfreev":                    &f.strfreev,
			"g_error_free":                  &f.errorFree,
			"g_error_new_literal":           &f.errorNew,
			"g_uri_error_quark":             &f.uriQuark,
			"g_file_error_quark":            &f.fileQuark,
			"g_bytes_new":                   &f.bytesNew,
			"g_bytes_unref":                 &f.bytesUnref,
			"g_list_free":                   &f.listFree,
			"g_date_time_new_from_unix_utc": &f.dateTimeUTC,
			"g_date_time_to_unix":           &f.dateTimeUnix,
			"g_date_time_unref":             &f.dateTimeUnref,
		}},
		{"libgio-2.0.so.0", "GIO", map[string]any{
			"g_memory_input_stream_new_from_bytes": &f.memoryStream,
			"g_input_stream_read":                  &f.streamRead,
		}},
		{"libgtk-3.so.0", "GTK 3", map[string]any{
			"gtk_main_iteration":              &f.mainIteration,
			"gtk_container_get_type":          &f.containerType,
			"gtk_application_window_get_type": &f.appWindowType,
			"gtk_widget_destroy":              &f.destroy,
			"gtk_widget_show_all":             &f.showAll,
			"gtk_widget_hide":                 &f.hide,
			"gtk_widget_grab_focus":           &f.grabFocus,
			"gtk_widget_realize":              &f.realize,
			"gtk_widget_get_scale_factor":     &f.scaleFactor,
			"gtk_widget_set_size_request":     &f.setSizeRequest,
			"gtk_widget_size_allocate":        &f.sizeAllocate,
			"gtk_widget_get_allocated_size":   &f.allocatedSize,
			"gtk_widget_get_parent":           &f.parent,
			"gtk_widget_get_toplevel":         &f.toplevel,
			"gtk_widget_get_parent_window":    &f.parentWindow,
			"gtk_widget_get_window":           &f.gdkWindow,
			"gtk_widget_add_events":           &f.addEvents,
			"gtk_widget_set_has_window":       &f.setHasWindow,
			"gtk_widget_set_window":           &f.setWindow,
			"gtk_box_new":                     &f.boxNew,
			"gtk_box_pack_start":              &f.packStart,
			"gtk_fixed_put":                   &f.fixedPut,
			"gtk_container_add":               &f.add,
			"gtk_container_remove":            &f.remove,
			"gtk_application_window_new":      &f.appWindowNew,
			"gtk_application_window_get_id":   &f.appWindowID,
			"gtk_window_get_application":      &f.windowApplication,
			"gtk_window_set_title":            &f.windowTitle,
			"gtk_window_new":                  &f.windowNew,
			"gtk_window_close":                &f.windowClose,
			"gtk_window_move":                 &f.windowMove,
			"gtk_selection_data_get_uris":     &f.selectionURIs,

			"gtk_fixed_move":                   &f.fixedMove,
			"gtk_container_child_get_property": &f.childProperty,
			"gtk_widget_get_size_request":      &f.getSizeRequest,
		}},
		{"libgdk-3.so.0", "GDK 3", map[string]any{
			"gdk_window_focus":          &f.focusWindow,
			"gdk_window_resize":         &f.resizeWindow,
			"gdk_drop_finish":           &f.dropFinish,
			"gdk_event_get_button":      &f.eventButton,
			"gdk_event_get_coords":      &f.eventCoords,
			"gdk_event_get_state":       &f.eventState,
			"gdk_event_get_click_count": &f.eventClickCount,
			"gdk_display_get_default":   &f.displayDefault,
		}},
		{"libsoup-3.0.so.0", "libsoup 3", map[string]any{
			"soup_message_headers_new":         &f.headersNew,
			"soup_message_headers_unref":       &f.headersUnref,
			"soup_message_headers_append":      &f.headersAppend,
			"soup_message_headers_iter_init":   &f.iterInit,
			"soup_message_headers_iter_next":   &f.iterNext,
			"soup_cookie_new":                  &f.cookieNew,
			"soup_cookie_free":                 &f.cookieFree,
			"soup_cookie_get_name":             &f.cookieName,
			"soup_cookie_get_value":            &f.cookieValue,
			"soup_cookie_get_domain":           &f.cookieDomain,
			"soup_cookie_get_path":             &f.cookiePath,
			"soup_cookie_get_expires":          &f.cookieExpires,
			"soup_cookie_get_http_only":        &f.cookieHTTPOnly,
			"soup_cookie_get_secure":           &f.cookieSecure,
			"soup_cookie_get_same_site_policy": &f.cookieSameSite,
			"soup_cookie_set_expires":          &f.setExpires,
			"soup_cookie_set_http_only":        &f.setHTTPOnly,
			"soup_cookie_set_secure":           &f.setSecure,
			"soup_cookie_set_same_site_policy": &f.setSameSite,
		}},
		{"libjavascriptcoregtk-4.1.so.0", "JavaScriptCore of WebKitGTK 4.1", map[string]any{
			"jsc_value_to_string": &f.jsToString,
			"jsc_value_to_json":   &f.jsToJSON,
		}},
		{"libwebkit2gtk-4.1.so.0", "WebKitGTK 4.1, version 2.40 or later", map[string]any{
			"webkit_get_major_version":                                    &f.major,
			"webkit_get_minor_version":                                    &f.minor,
			"webkit_get_micro_version":                                    &f.micro,
			"webkit_web_context_get_type":                                 &f.contextType,
			"webkit_website_data_manager_get_type":                        &f.dataManagerType,
			"webkit_website_policies_get_type":                            &f.policiesType,
			"webkit_autoplay_policy_get_type":                             &f.autoplayType,
			"webkit_web_view_get_type":                                    &f.viewType,
			"webkit_web_context_new_ephemeral":                            &f.contextEphemeral,
			"webkit_web_context_set_automation_allowed":                   &f.contextAutomation,
			"webkit_web_context_set_web_extensions_directory":             &f.contextExtensions,
			"webkit_web_context_get_website_data_manager":                 &f.contextDataManager,
			"webkit_web_context_set_use_system_appearance_for_scrollbars": &f.contextScrollbars,
			"webkit_web_context_get_security_manager":                     &f.contextSecurity,
			"webkit_web_context_register_uri_scheme":                      &f.contextRegister,
			"webkit_security_manager_register_uri_scheme_as_secure":       &f.securityRegister,
			"webkit_website_data_manager_get_cookie_manager":              &f.dataManagerCookies,
			"webkit_website_data_manager_set_network_proxy_settings":      &f.dataManagerProxy,
			"webkit_website_data_manager_clear":                           &f.dataManagerClear,
			"webkit_network_proxy_settings_new":                           &f.proxyNew,
			"webkit_network_proxy_settings_free":                          &f.proxyFree,
			"webkit_cookie_manager_set_persistent_storage":                &f.cookiesPersistent,
			"webkit_cookie_manager_get_cookies":                           &f.cookiesGet,
			"webkit_cookie_manager_get_cookies_finish":                    &f.cookiesGetFinish,
			"webkit_cookie_manager_get_all_cookies":                       &f.cookiesAll,
			"webkit_cookie_manager_get_all_cookies_finish":                &f.cookiesAllFinish,
			"webkit_cookie_manager_add_cookie":                            &f.cookiesAdd,
			"webkit_cookie_manager_add_cookie_finish":                     &f.cookiesAddFinish,
			"webkit_cookie_manager_delete_cookie":                         &f.cookiesDelete,
			"webkit_cookie_manager_delete_cookie_finish":                  &f.cookiesDeleteFinish,
			"webkit_application_info_new":                                 &f.appInfoNew,
			"webkit_application_info_unref":                               &f.appInfoUnref,
			"webkit_application_info_set_name":                            &f.appInfoName,
			"webkit_application_info_set_version":                         &f.appInfoVersion,
			"webkit_automation_session_set_application_info":              &f.sessionInfo,
			"webkit_download_get_request":                                 &f.downloadRequest,
			"webkit_download_get_web_view":                                &f.downloadView,
			"webkit_download_cancel":                                      &f.downloadCancel,
			"webkit_download_get_destination":                             &f.downloadDestination,
			"webkit_download_set_destination":                             &f.downloadSetPath,
			"webkit_uri_request_new":                                      &f.uriRequestNew,
			"webkit_uri_request_get_uri":                                  &f.uriRequestURI,
			"webkit_uri_request_get_http_headers":                         &f.uriRequestHeaders,
			"webkit_uri_scheme_request_get_uri":                           &f.schemeURI,
			"webkit_uri_scheme_request_get_http_method":                   &f.schemeMethod,
			"webkit_uri_scheme_request_get_http_headers":                  &f.schemeHeaders,
			"webkit_uri_scheme_request_get_http_body":                     &f.schemeBody,
			"webkit_uri_scheme_request_get_web_view":                      &f.schemeView,
			"webkit_uri_scheme_request_finish_error":                      &f.schemeError,
			"webkit_uri_scheme_request_finish_with_response":              &f.schemeFinish,
			"webkit_uri_scheme_response_new":                              &f.responseNew,
			"webkit_uri_scheme_response_set_status":                       &f.responseStatus,
			"webkit_uri_scheme_response_set_content_type":                 &f.responseType,
			"webkit_uri_scheme_response_set_http_headers":                 &f.responseHeaders,
			"webkit_user_content_manager_new":                             &f.contentManagerNew,
			"webkit_user_content_manager_register_script_message_handler": &f.registerHandler,
			"webkit_user_content_manager_add_script":                      &f.addScript,
			"webkit_user_script_new":                                      &f.scriptNew,
			"webkit_user_script_unref":                                    &f.scriptUnref,
			"webkit_javascript_result_get_js_value":                       &f.resultValue,
			"webkit_javascript_result_unref":                              &f.resultUnref,
			"webkit_web_view_get_input_method_context":                    &f.viewInputContext,
			"webkit_web_view_get_context":                                 &f.viewContext,
			"webkit_web_view_get_settings":                                &f.viewSettings,
			"webkit_web_view_get_user_content_manager":                    &f.viewContentManager,
			"webkit_web_view_get_inspector":                               &f.viewInspector,
			"webkit_web_view_get_website_data_manager":                    &f.viewDataManager,
			"webkit_input_method_context_set_enable_preedit":              &f.inputPreedit,
			"webkit_settings_set_user_agent":                              &f.settingsUserAgent,
			"webkit_settings_get_zoom_text_only":                          &f.settingsTextOnly,
			"webkit_settings_set_enable_webgl":                            &f.settingsWebGL,
			"webkit_settings_set_enable_webaudio":                         &f.settingsWebAudio,
			"webkit_settings_set_enable_back_forward_navigation_gestures": &f.settingsGestures,
			"webkit_settings_set_javascript_can_access_clipboard":         &f.settingsClipboard,
			"webkit_settings_set_enable_page_cache":                       &f.settingsPageCache,
			"webkit_settings_set_enable_developer_extras":                 &f.settingsDeveloper,
			"webkit_settings_set_enable_javascript":                       &f.settingsJavaScript,
			"webkit_web_view_set_background_color":                        &f.viewBackground,
			"webkit_web_view_get_uri":                                     &f.viewURI,
			"webkit_web_view_get_title":                                   &f.viewTitle,
			"webkit_web_view_run_javascript":                              &f.viewRun,
			"webkit_web_view_run_javascript_finish":                       &f.viewRunFinish,
			"webkit_web_view_load_uri":                                    &f.viewLoadURI,
			"webkit_web_view_load_html":                                   &f.viewLoadHTML,
			"webkit_web_view_load_request":                                &f.viewLoadRequest,
			"webkit_web_view_reload":                                      &f.viewReload,
			"webkit_web_view_go_back":                                     &f.viewBack,
			"webkit_web_view_go_forward":                                  &f.viewForward,
			"webkit_web_view_can_go_back":                                 &f.viewCanBack,
			"webkit_web_view_can_go_forward":                              &f.viewCanForward,
			"webkit_web_view_set_zoom_level":                              &f.viewSetZoom,
			"webkit_web_view_get_zoom_level":                              &f.viewZoom,
			"webkit_web_inspector_show":                                   &f.inspectorShow,
			"webkit_web_inspector_close":                                  &f.inspectorClose,
			"webkit_print_operation_new":                                  &f.printNew,
			"webkit_print_operation_run_dialog":                           &f.printRun,
			"webkit_navigation_action_get_request":                        &f.navigationRequest,
			"webkit_navigation_action_get_navigation_type":                &f.navigationType,
			"webkit_navigation_policy_decision_get_type":                  &f.navigationDecisionType,
			"webkit_response_policy_decision_get_type":                    &f.responseDecisionType,
			"webkit_response_policy_decision_is_mime_type_supported":      &f.responseSupported,
			"webkit_user_media_permission_request_get_type":               &f.mediaType,
			"webkit_geolocation_permission_request_get_type":              &f.geolocationType,
			"webkit_notification_permission_request_get_type":             &f.notificationType,
			"webkit_pointer_lock_permission_request_get_type":             &f.pointerLockType,
			"webkit_navigation_policy_decision_get_navigation_action":     &f.decisionAction,
			"webkit_policy_decision_use":                                  &f.decisionUse,
			"webkit_policy_decision_ignore":                               &f.decisionIgnore,
			"webkit_policy_decision_download":                             &f.decisionDownload,
			"webkit_user_media_permission_is_for_audio_device":            &f.mediaAudio,
			"webkit_user_media_permission_is_for_video_device":            &f.mediaVideo,
			"webkit_permission_request_allow":                             &f.permissionAllow,
			"webkit_permission_request_deny":                              &f.permissionDeny,
		}},
	}
}
