// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream, where the objc2 crates do this: the real system calls that macOS and iOS
// share. No decision is made here, so that everything else runs in tests.

//go:build darwin

package wkwebview

import (
	"errors"
	"log/slog"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

// cocoa is the real webkit, and appkit or uikit. Nothing is loaded before its first use.
type cocoa struct{}

func nativeWebKit() webkit { return cocoa{} }

type (
	objcID   = pureobjc.ID
	selector = pureobjc.SEL
)

func obj(id ID) objcID { return objcID(id) }

// send sends a message whose result, if it has one, is an object that is not owned.
// Send of the library, unlike its method, makes a new function each time and takes more than twice as long.
func send(to ID, sel string, args ...any) objcID {
	return obj(to).Send(objc.Sel(sel), args...)
}

// try sends a message that WebKit may answer with an exception, and says whether it did not. It is
// objc2::exception::catch.
func try(to ID, sel string, args ...objcID) bool {
	err := objc.Try(obj(to), sel, args...)
	if err != nil {
		slog.Debug("wry: an exception was caught", "selector", sel, "err", err)
	}
	return err == nil
}

func get[T any](to ID, sel string, args ...any) T {
	return pureobjc.Send[T](obj(to), objc.Sel(sel), args...)
}

// retained makes the result of a getter a reference of the caller.
func retained(id objcID) ID { return ID(objc.Retain(id)) }

func class(name string) ID { return ID(objc.Class(name)) }

func responds(to ID, sel string) bool { return get[bool](to, "respondsToSelector:", objc.Sel(sel)) }

// str is false for nil and for a string without a form in UTF-8, such as half a surrogate pair.
// Unlike UTF8String it does not end at a NUL character.
func str(s objcID) (string, bool) {
	if s == 0 {
		return "", false
	}
	const NSUTF8StringEncoding = uint(4)
	data := send(ID(s), "dataUsingEncoding:", NSUTF8StringEncoding)
	if data == 0 {
		return "", false
	}
	return string(objc.GoBytes(data)), true
}

func text(s objcID) string { t, _ := str(s); return t }

func date(since1970 float64) objcID {
	return send(class("NSDate"), "dateWithTimeIntervalSince1970:", since1970)
}

// withBlock lends a block to call. Who keeps it retains it.
func withBlock(fn any, call func(pureobjc.Block)) {
	block := pureobjc.NewBlock(fn)
	defer block.Release()
	call(block)
}

func (cocoa) Retain(id ID) ID          { return retained(obj(id)) }
func (cocoa) Release(id ID)            { objc.Release(obj(id)) }
func (cocoa) Autorelease(id ID) ID     { return ID(send(id, "autorelease")) }
func (cocoa) AutoreleasePool(f func()) { objc.AutoreleasePool(f) }
func (cocoa) IsMainThread() bool       { return objc.IsMainThread() }

func (cocoa) ExecAsync(fn func()) error {
	if err := objc.LoadFrameworks(); err != nil {
		return err
	}
	objc.DispatchMainAsync(fn)
	return nil
}

func (cocoa) RunLoopAcceptInput(seconds float64) {
	loop := ID(send(class("NSRunLoop"), "mainRunLoop"))
	limit := send(class("NSDate"), "dateWithTimeIntervalSinceNow:", seconds)
	send(loop, "acceptInputForMode:beforeDate:", objc.NSString("NSDefaultRunLoopMode"), limit)
}

func (cocoa) OperatingSystemVersion() (major, minor, patch int) {
	info := ID(send(class("NSProcessInfo"), "processInfo"))
	v := get[struct{ Major, Minor, Patch int }](info, "operatingSystemVersion")
	return v.Major, v.Minor, v.Patch
}

func method(name string, fn any) pureobjc.MethodDef {
	return pureobjc.MethodDef{Cmd: objc.Sel(name), Fn: fn}
}

// registerClass adds dealloc, which drops the ivars.
func registerClass(name, super string, protocols []string, methods ...pureobjc.MethodDef) (pureobjc.Class, error) {
	superclass := objc.Class(super)
	methods = append(methods, pureobjc.MethodDef{Cmd: objc.Sel("dealloc"), Fn: func(self objcID, cmd selector) {
		deallocObject(ID(self))
		objc.SendSuperVoid(self, superclass, cmd)
	}})
	var adopted []*pureobjc.Protocol
	for _, p := range protocols {
		if protocol := pureobjc.GetProtocol(p); protocol != nil {
			adopted = append(adopted, protocol)
		}
	}
	return pureobjc.RegisterClass(name, superclass, adopted, nil, methods)
}

// wryVersion is the pinned upstream wry crate version (port/upstream.json).
// objc2's define_class! appends the crate version to each registered class name.
const wryVersion = "0.57.4"

// classes are registered once, with the first object.
var classes = sync.OnceValue(func() (c struct {
	webview, parent, message, title, scheme pureobjc.Class
	navigation, download, ui                pureobjc.Class
	err                                     error
}) {
	if c.err = objc.LoadFrameworks(); c.err != nil {
		return c
	}
	register := func(name, super string, protocols []string, methods ...pureobjc.MethodDef) pureobjc.Class {
		cls, err := registerClass(name, super, protocols, methods...)
		c.err = errors.Join(c.err, err)
		return cls
	}

	c.webview = register("wry::wkwebview::class::wry_web_view::WryWebView"+wryVersion, "WKWebView", nil, append([]pureobjc.MethodDef{
		method("performKeyEquivalent:", func(self objcID, _ selector, event objcID) bool {
			return webviewPerformKeyEquivalent(ID(self), ID(event))
		}),
	}, webviewMethods()...)...)
	c.parent = register("wry::wkwebview::class::wry_web_view_parent::WryWebViewParent"+wryVersion, parentSuperclass, nil, parentMethods()...)
	c.message = register("wry::wkwebview::class::wry_web_view_delegate::WryWebViewDelegate"+wryVersion, "NSObject", []string{"WKScriptMessageHandler"},
		method("userContentController:didReceiveScriptMessage:", func(self objcID, _ selector, _, message objcID) {
			messageDidReceive(ID(self), ID(message))
		}),
	)
	c.title = register("wry::wkwebview::class::document_title_changed_observer::DocumentTitleChangedObserver"+wryVersion, "NSObject", nil,
		method("observeValueForKeyPath:ofObject:change:context:", func(self objcID, _ selector, keyPath, of, _ objcID, _ uintptr) {
			titleObserveValue(ID(self), text(keyPath), ID(of))
		}),
	)
	// url_scheme_handler.rs uses ClassBuilder with "{name}URLSchemeHandler_{unique_id:x}"
	// rather than define_class!.
	c.scheme = register("WryURLSchemeHandler", "NSObject", []string{"WKURLSchemeHandler"},
		method("webView:startURLSchemeTask:", func(self objcID, _ selector, webview, task objcID) {
			startTask(ID(self), ID(webview), ID(task))
		}),
		method("webView:stopURLSchemeTask:", func(self objcID, _ selector, _, task objcID) { stopTask(ID(self), ID(task)) }),
	)
	c.navigation = register("wry::wkwebview::class::wry_navigation_delegate::WryNavigationDelegate"+wryVersion, "NSObject", []string{"WKNavigationDelegate"},
		method("webView:decidePolicyForNavigationAction:decisionHandler:", func(self objcID, _ selector, _, action, handler objcID) {
			navigationDecidePolicy(ID(self), ID(action), ID(handler))
		}),
		method("webView:decidePolicyForNavigationResponse:decisionHandler:", func(self objcID, _ selector, _, response, handler objcID) {
			navigationDecidePolicyResponse(ID(self), ID(response), ID(handler))
		}),
		method("webView:didFinishNavigation:", func(self objcID, _ selector, _, _ objcID) { navigationDidFinish(ID(self)) }),
		method("webView:didCommitNavigation:", func(self objcID, _ selector, webview, navigation objcID) {
			navigationDidCommit(ID(self), ID(webview), ID(navigation))
		}),
		method("webView:didFailProvisionalNavigation:withError:", func(self objcID, _ selector, webview, _, err objcID) {
			navigationDidFail(ID(self), ID(webview), ID(err))
		}),
		method("webView:didFailNavigation:withError:", func(self objcID, _ selector, webview, _, err objcID) {
			navigationDidFail(ID(self), ID(webview), ID(err))
		}),
		method("webView:navigationAction:didBecomeDownload:", func(self objcID, _ selector, _, _, download objcID) {
			navigationActionDidBecomeDownload(ID(self), ID(download))
		}),
		method("webView:navigationResponse:didBecomeDownload:", func(self objcID, _ selector, _, _, download objcID) {
			navigationResponseDidBecomeDownload(ID(self), ID(download))
		}),
		method("webViewWebContentProcessDidTerminate:", func(self objcID, _ selector, _ objcID) { navigationProcessDidTerminate(ID(self)) }),
	)
	c.download = register("wry::wkwebview::class::wry_download_delegate::WryDownloadDelegate"+wryVersion, "NSObject", []string{"WKDownloadDelegate"},
		method("download:decideDestinationUsingResponse:suggestedFilename:completionHandler:",
			func(self objcID, _ selector, download, _, name, handler objcID) {
				downloadDecideDestination(ID(self), ID(download), text(name), ID(handler))
			}),
		method("downloadDidFinish:", func(self objcID, _ selector, download objcID) { downloadFinished(ID(self), ID(download)) }),
		method("download:didFailWithError:resumeData:", func(self objcID, _ selector, download, err, _ objcID) {
			downloadFailed(ID(self), ID(download), text(send(ID(err), "localizedDescription")))
		}),
	)
	c.ui = register("wry::wkwebview::class::wry_web_view_ui_delegate::WryWebViewUIDelegate"+wryVersion, "NSObject", []string{"WKUIDelegate"}, append([]pureobjc.MethodDef{
		method("webView:requestMediaCapturePermissionForOrigin:initiatedByFrame:type:decisionHandler:",
			func(self objcID, _ selector, _, _, _ objcID, captureType int, handler objcID) {
				uiRequestMediaCapturePermission(ID(self), captureType, ID(handler))
			}),
	}, uiMethods()...)...)
	return c
})

func alloc(cls func() pureobjc.Class) ID {
	if classes().err != nil {
		return 0
	}
	return ID(send(ID(cls()), "alloc"))
}

func (cocoa) AllocWryWebView() ID { return alloc(func() pureobjc.Class { return classes().webview }) }
func (cocoa) InitWryWebView(webview ID, frame NSRect, config ID) ID {
	return ID(send(webview, "initWithFrame:configuration:", frame, obj(config)))
}
func (cocoa) AllocWryWebViewParent() ID {
	return alloc(func() pureobjc.Class { return classes().parent })
}
func (cocoa) AllocWryWebViewDelegate() ID {
	return alloc(func() pureobjc.Class { return classes().message })
}
func (cocoa) AllocDocumentTitleChangedObserver() ID {
	return alloc(func() pureobjc.Class { return classes().title })
}
func (cocoa) AllocURLSchemeHandler() ID {
	return alloc(func() pureobjc.Class { return classes().scheme })
}
func (cocoa) AllocWryNavigationDelegate() ID {
	return alloc(func() pureobjc.Class { return classes().navigation })
}
func (cocoa) AllocWryDownloadDelegate() ID {
	return alloc(func() pureobjc.Class { return classes().download })
}
func (cocoa) AllocWryWebViewUIDelegate() ID {
	return alloc(func() pureobjc.Class { return classes().ui })
}
func (cocoa) InitObject(id ID) ID { return ID(send(id, "init")) }

func (cocoa) NewConfiguration() ID { return ID(send(class("WKWebViewConfiguration"), "new")) }
func (cocoa) ConfigurationWebsiteDataStore(config ID) ID {
	return retained(send(config, "websiteDataStore"))
}
func (cocoa) ConfigurationSetWebsiteDataStore(config, store ID) {
	send(config, "setWebsiteDataStore:", obj(store))
}
func (cocoa) ConfigurationURLSchemeHandler(config ID, scheme string) ID {
	return retained(send(config, "urlSchemeHandlerForURLScheme:", objc.NSString(scheme)))
}
func (cocoa) ConfigurationSetURLSchemeHandler(config, handler ID, scheme string) bool {
	return try(config, "setURLSchemeHandler:forURLScheme:", obj(handler), objc.NSString(scheme))
}
func (cocoa) ConfigurationUserContentController(config ID) ID {
	return retained(send(config, "userContentController"))
}
func (cocoa) ConfigurationPreferences(config ID) ID { return retained(send(config, "preferences")) }
func (cocoa) ConfigurationDisallowContentJavaScript(config ID) {
	send(ID(send(config, "defaultWebpagePreferences")), "setAllowsContentJavaScript:", false)
}
func (cocoa) ConfigurationSetMediaTypesRequiringUserActionForPlayback(config ID, types uint) {
	send(config, "setMediaTypesRequiringUserActionForPlayback:", types)
}
func (cocoa) PreferencesSetElementFullscreenEnabled(preferences ID, on bool) {
	send(preferences, "setElementFullscreenEnabled:", on)
}
func (cocoa) SetBoolForKey(object ID, key string, on bool) {
	send(object, "setValue:forKey:", send(class("NSNumber"), "numberWithBool:", on), objc.NSString(key))
}
func (cocoa) SetIntForKey(object ID, key string, value int32) {
	send(object, "setValue:forKey:", send(class("NSNumber"), "numberWithInt:", value), objc.NSString(key))
}

func (cocoa) DefaultDataStore() ID {
	return retained(send(class("WKWebsiteDataStore"), "defaultDataStore"))
}
func (cocoa) NonPersistentDataStore() ID {
	return retained(send(class("WKWebsiteDataStore"), "nonPersistentDataStore"))
}

// newUUID returns an NSUUID the caller owns.
func newUUID(uuid *[16]byte) ID {
	return ID(send(ID(send(class("NSUUID"), "alloc")), "initWithUUIDBytes:", unsafe.Pointer(uuid)))
}

func (cocoa) DataStoreForIdentifier(uuid [16]byte) ID {
	identifier := newUUID(&uuid)
	defer objc.Release(obj(identifier))
	return retained(send(class("WKWebsiteDataStore"), "dataStoreForIdentifier:", obj(identifier)))
}
func (cocoa) DataStoreRemoveAllData(store ID) {
	types := send(class("WKWebsiteDataStore"), "allWebsiteDataTypes")
	withBlock(func(pureobjc.Block) {}, func(done pureobjc.Block) {
		send(store, "removeDataOfTypes:modifiedSince:completionHandler:", types, date(0), done)
	})
}
func (cocoa) DataStoreManagesIdentifiers() bool {
	store := class("WKWebsiteDataStore")
	return responds(store, "fetchAllDataStoreIdentifiers:") && responds(store, "removeDataStoreForIdentifier:completionHandler:")
}
func (cocoa) FetchAllDataStoreIdentifiers(done func([][16]byte)) {
	withBlock(func(_ pureobjc.Block, stores objcID) {
		var ids [][16]byte
		for _, uuid := range elements(stores) {
			var id [16]byte
			send(ID(uuid), "getUUIDBytes:", unsafe.Pointer(&id))
			ids = append(ids, id)
		}
		done(ids)
	}, func(block pureobjc.Block) {
		send(class("WKWebsiteDataStore"), "fetchAllDataStoreIdentifiers:", block)
	})
}
func (cocoa) RemoveDataStoreForIdentifier(uuid [16]byte, done func(failed bool)) {
	identifier := newUUID(&uuid)
	defer objc.Release(obj(identifier))
	withBlock(func(_ pureobjc.Block, err objcID) { done(err != 0) }, func(block pureobjc.Block) {
		send(class("WKWebsiteDataStore"), "removeDataStoreForIdentifier:completionHandler:", obj(identifier), block)
	})
}

func elements(array objcID) []objcID {
	if array == 0 {
		return nil
	}
	all := make([]objcID, get[uint](ID(array), "count"))
	for i := range all {
		all[i] = send(ID(array), "objectAtIndex:", uint(i))
	}
	return all
}

func (cocoa) StoreGetAllCookies(store ID, done func([]nativeCookie)) {
	withBlock(func(_ pureobjc.Block, cookies objcID) {
		var all []nativeCookie
		for _, c := range elements(cookies) {
			all = append(all, readCookie(ID(c)))
		}
		done(all)
	}, func(block pureobjc.Block) { send(ID(send(store, "httpCookieStore")), "getAllCookies:", block) })
}

func readCookie(c ID) nativeCookie {
	cookie := nativeCookie{
		Name: text(send(c, "name")), Value: text(send(c, "value")),
		Domain: text(send(c, "domain")), Path: text(send(c, "path")),
		HTTPOnly: get[bool](c, "isHTTPOnly"), Secure: get[bool](c, "isSecure"),
		SameSite: text(send(c, "sameSitePolicy")),
	}
	if expires := send(c, "expiresDate"); expires != 0 {
		seconds := get[float64](ID(expires), "timeIntervalSince1970")
		cookie.Expires = &seconds
	}
	return cookie
}

func (cocoa) StoreSetCookie(store, cookie ID, done func()) {
	withBlock(func(pureobjc.Block) { done() }, func(block pureobjc.Block) {
		send(ID(send(store, "httpCookieStore")), "setCookie:completionHandler:", obj(cookie), block)
	})
}
func (cocoa) StoreDeleteCookie(store, cookie ID, done func()) {
	withBlock(func(pureobjc.Block) { done() }, func(block pureobjc.Block) {
		send(ID(send(store, "httpCookieStore")), "deleteCookie:completionHandler:", obj(cookie), block)
	})
}
func (cocoa) CookieWithProperties(properties []cookieProperty) ID {
	dictionary := ID(send(class("NSMutableDictionary"), "dictionary"))
	for _, p := range properties {
		key := objc.NSString(p.Key)
		if p.Symbol {
			key = stringConstant(p.Key)
		}
		var value objcID
		switch v := p.Value.(type) {
		case string:
			value = objc.NSString(v)
		case float64:
			value = date(v)
		}
		if key == 0 || value == 0 {
			return 0
		}
		send(dictionary, "setObject:forKey:", value, key)
	}
	return retained(send(class("NSHTTPCookie"), "cookieWithProperties:", obj(dictionary)))
}

// stringConstant reads a global NSString of a framework, or returns 0.
func stringConstant(name string) objcID {
	address, err := purego.Dlsym(purego.RTLD_DEFAULT, name)
	if err != nil {
		return 0
	}
	return **(**objcID)(unsafe.Pointer(&address))
}

func (cocoa) ControllerAddUserScriptAtDocumentStart(controller ID, source string, forMainFrameOnly bool) {
	const WKUserScriptInjectionTimeAtDocumentStart = 0
	script := send(ID(send(class("WKUserScript"), "alloc")), "initWithSource:injectionTime:forMainFrameOnly:",
		objc.NSString(source), WKUserScriptInjectionTimeAtDocumentStart, forMainFrameOnly)
	defer objc.Release(script)
	send(controller, "addUserScript:", script)
}
func (cocoa) ControllerAddScriptMessageHandler(controller, handler ID, name string) bool {
	return try(controller, "addScriptMessageHandler:name:", obj(handler), objc.NSString(name))
}
func (cocoa) ControllerRemoveScriptMessageHandler(controller ID, name string) {
	send(controller, "removeScriptMessageHandlerForName:", objc.NSString(name))
}

func (cocoa) WebViewSetHidden(webview ID, on bool) { send(webview, "setHidden:", on) }
func (cocoa) WebViewRespondsToSetInspectable(webview ID) bool {
	return responds(webview, "setInspectable:")
}
func (cocoa) WebViewSetInspectable(webview ID, on bool) { send(webview, "setInspectable:", on) }
func (cocoa) WebViewSetNavigationDelegate(webview, delegate ID) {
	send(webview, "setNavigationDelegate:", obj(delegate))
}
func (cocoa) WebViewSetUIDelegate(webview, delegate ID) {
	send(webview, "setUIDelegate:", obj(delegate))
}
func (cocoa) WebViewSetAllowsLinkPreview(webview ID, on bool) {
	send(webview, "setAllowsLinkPreview:", on)
}
func (cocoa) WebViewSetCustomUserAgent(webview ID, userAgent string) {
	send(webview, "setCustomUserAgent:", objc.NSString(userAgent))
}
func (cocoa) WebViewSetPageZoom(webview ID, factor float64) { send(webview, "setPageZoom:", factor) }
func (cocoa) WebViewConfiguration(webview ID) ID            { return retained(send(webview, "configuration")) }
func (cocoa) WebViewEvaluateJavaScript(webview ID, js string, done func(value ID)) {
	const sel = "evaluateJavaScript:completionHandler:"
	if done == nil {
		send(webview, sel, objc.NSString(js), objcID(0))
		return
	}
	withBlock(func(_ pureobjc.Block, value, _ objcID) { done(ID(value)) }, func(block pureobjc.Block) {
		send(webview, sel, objc.NSString(js), block)
	})
}
func (cocoa) WebViewLoadRequest(webview, request ID) { send(webview, "loadRequest:", obj(request)) }
func (cocoa) WebViewLoadHTMLString(webview ID, html string) {
	send(webview, "loadHTMLString:baseURL:", objc.NSString(html), objcID(0))
}
func (cocoa) WebViewReload(webview ID)            { send(webview, "reload") }
func (cocoa) WebViewGoBack(webview ID)            { send(webview, "goBack") }
func (cocoa) WebViewGoForward(webview ID)         { send(webview, "goForward") }
func (cocoa) WebViewCanGoBack(webview ID) bool    { return get[bool](webview, "canGoBack") }
func (cocoa) WebViewCanGoForward(webview ID) bool { return get[bool](webview, "canGoForward") }
func (cocoa) WebViewURL(webview ID) ID            { return retained(send(webview, "URL")) }
func (cocoa) WebViewTitle(webview ID) string      { return text(send(webview, "title")) }
func (cocoa) WebViewObserveTitle(webview, observer ID) {
	const NSKeyValueObservingOptionNew = uint(1)
	send(webview, "addObserver:forKeyPath:options:context:", obj(observer), objc.NSString("title"), NSKeyValueObservingOptionNew, uintptr(0))
}
func (cocoa) WebViewRemoveTitleObserver(webview, observer ID) {
	send(webview, "removeObserver:forKeyPath:", obj(observer), objc.NSString("title"))
}

func (cocoa) WebViewSuperPerformKeyEquivalent(webview, event ID) bool {
	return objc.SendSuperBoolWithID(obj(webview), objc.Class("WKWebView"), objc.Sel("performKeyEquivalent:"), obj(event))
}

func (cocoa) ViewAddSubview(view, subview ID) { send(view, "addSubview:", obj(subview)) }
func (cocoa) ViewRemoveFromSuperview(view ID) { send(view, "removeFromSuperview") }
func (cocoa) ViewSuperview(view ID) ID        { return retained(send(view, "superview")) }
func (cocoa) ViewWindow(view ID) ID           { return retained(send(view, "window")) }
func (cocoa) ViewFrame(view ID) NSRect        { return get[NSRect](view, "frame") }
func (cocoa) ViewSetAutoresizingMask(view ID, mask uint) {
	send(view, "setAutoresizingMask:", mask)
}

func (cocoa) URLWithString(s string) ID { return retained(objc.NSURL(s)) }
func (cocoa) URLAbsoluteString(url ID) (string, bool) {
	return str(send(url, "absoluteString"))
}
func (cocoa) RequestWithURL(url ID) ID {
	return retained(send(class("NSMutableURLRequest"), "requestWithURL:", obj(url)))
}
func (cocoa) RequestAddHeader(request ID, name, value string) {
	send(request, "addValue:forHTTPHeaderField:", objc.NSString(value), objc.NSString(name))
}
func (cocoa) RequestURL(request ID) ID                    { return retained(send(request, "URL")) }
func (cocoa) RequestHTTPMethod(request ID) (string, bool) { return str(send(request, "HTTPMethod")) }
func (cocoa) RequestHeaders(request ID) (headers [][2]string) {
	fields := ID(send(request, "allHTTPHeaderFields"))
	if fields == 0 {
		return nil
	}
	for _, name := range elements(send(fields, "allKeys")) {
		headers = append(headers, [2]string{text(name), text(send(fields, "objectForKey:", name))})
	}
	return headers
}
func (cocoa) RequestHTTPBody(request ID) ([]byte, bool) {
	body := send(request, "HTTPBody")
	return objc.GoBytes(body), body != 0
}
func (cocoa) RequestHTTPBodyStream(request ID) ID    { return retained(send(request, "HTTPBodyStream")) }
func (cocoa) StreamOpen(stream ID)                   { send(stream, "open") }
func (cocoa) StreamHasBytesAvailable(stream ID) bool { return get[bool](stream, "hasBytesAvailable") }
func (cocoa) StreamRead(stream ID, buf []byte) int {
	return get[int](stream, "read:maxLength:", unsafe.Pointer(unsafe.SliceData(buf)), uint(len(buf)))
}
func (cocoa) StreamClose(stream ID) { send(stream, "close") }

func (cocoa) TaskRequest(task ID) ID { return retained(send(task, "request")) }
func (cocoa) TaskDidReceiveResponse(task, response ID) bool {
	return try(task, "didReceiveResponse:", obj(response))
}
func (cocoa) TaskDidReceiveData(task ID, data []byte) bool {
	return try(task, "didReceiveData:", objc.NSData(data))
}
func (cocoa) TaskDidFinish(task ID) bool { return try(task, "didFinish") }
func (cocoa) NewHTTPURLResponse(url ID, status int, version string, headers map[string]string) ID {
	var fields objcID
	if headers != nil {
		fields = objc.NSDictionary(headers)
	}
	return ID(send(ID(send(class("NSHTTPURLResponse"), "alloc")), "initWithURL:statusCode:HTTPVersion:headerFields:",
		obj(url), status, objc.NSString(version), fields))
}

// callBlock calls a block that Go did not make, which Block.Invoke cannot. The address of its function is
// in the block, as the Block ABI of Clang has it.
func callBlock(block ID, argument uintptr) {
	if block == 0 {
		return
	}
	literal := *(**struct {
		isa             uintptr
		flags, reserved int32
		invoke          uintptr
	})(unsafe.Pointer(&block))
	purego.SyscallN(literal.invoke, uintptr(block), argument)
}

func (cocoa) CallBlockInt(block ID, value int) { callBlock(block, uintptr(value)) }
func (cocoa) CallBlockID(block, value ID)      { callBlock(block, uintptr(value)) }

func (cocoa) ActionRequest(action ID) ID         { return retained(send(action, "request")) }
func (cocoa) ActionNavigationType(action ID) int { return get[int](action, "navigationType") }
func (cocoa) ActionTarget(action ID) (mainFrame, ok bool) {
	frame := ID(send(action, "targetFrame"))
	return frame != 0 && get[bool](frame, "isMainFrame"), frame != 0
}
func (cocoa) ErrorDetails(err ID) (domain string, code int, message, url string) {
	if err == 0 {
		return "", 0, "", ""
	}
	info := ID(send(err, "userInfo"))
	if failing := ID(send(info, "objectForKey:", objc.NSString("NSErrorFailingURLKey"))); failing != 0 {
		url = text(send(failing, "absoluteString"))
	}
	return text(send(err, "domain")), get[int](err, "code"), text(send(err, "localizedDescription")), url
}
func (cocoa) ActionRespondsToShouldPerformDownload(action ID) bool {
	return responds(action, "shouldPerformDownload")
}
func (cocoa) ActionShouldPerformDownload(action ID) bool {
	return get[bool](action, "shouldPerformDownload")
}
func (cocoa) NavigationResponseCanShowMIMEType(response ID) bool {
	return get[bool](response, "canShowMIMEType")
}
func (cocoa) NavigationResponseHeader(response ID, name string) (string, bool) {
	r := ID(send(response, "response"))
	if !get[bool](r, "isKindOfClass:", obj(class("NSHTTPURLResponse"))) {
		return "", false
	}
	return str(send(ID(send(r, "allHeaderFields")), "valueForKey:", objc.NSString(name)))
}

func (cocoa) DownloadSetDelegate(download, delegate ID) {
	send(download, "setDelegate:", obj(delegate))
}
func (cocoa) DownloadOriginalRequest(download ID) ID {
	return retained(send(download, "originalRequest"))
}
func (cocoa) FileURLWithPath(path string) ID {
	return retained(send(class("NSURL"), "fileURLWithPath:isDirectory:", objc.NSString(path), false))
}

func (cocoa) MessageBody(message ID) (string, bool) {
	body := send(message, "body")
	if body == 0 || !get[bool](ID(body), "isKindOfClass:", obj(class("NSString"))) {
		return "", false
	}
	return str(body)
}
func (cocoa) MessageFrame(message ID) ID { return retained(send(message, "frameInfo")) }
func (cocoa) FrameURL(frame ID) (string, bool) {
	return str(send(ID(send(ID(send(frame, "request")), "URL")), "absoluteString"))
}
func (cocoa) FrameIsMain(frame ID) bool { return get[bool](frame, "isMainFrame") }
func (cocoa) FrameWebView(frame ID) ID  { return retained(send(frame, "webView")) }
func (cocoa) JSON(value ID) (string, bool) {
	const NSJSONWritingFragmentsAllowed = uint(1 << 2)
	serialization := class("NSJSONSerialization")
	array := send(class("NSArray"), "arrayWithObject:", obj(value))
	if !get[bool](serialization, "isValidJSONObject:", array) {
		return "", false
	}
	data := send(serialization, "dataWithJSONObject:options:error:", obj(value), NSJSONWritingFragmentsAllowed, uintptr(0))
	return string(objc.GoBytes(data)), data != 0
}

func (cocoa) BundleVersion(identifier string) (string, error) {
	if err := objc.LoadFrameworks(); err != nil {
		return "", err
	}
	bundle := send(class("NSBundle"), "bundleWithIdentifier:", objc.NSString(identifier))
	if bundle == 0 {
		return "", errors.New("failed to locate " + identifier + " bundle")
	}
	info := send(ID(bundle), "infoDictionary")
	if info == 0 {
		return "", errors.New("failed to get WebKit info dictionary")
	}
	version := ID(send(ID(info), "objectForKey:", objc.NSString("CFBundleVersion")))
	if version == 0 {
		return "", errors.New("failed to get WebKit version")
	}
	if !get[bool](version, "isKindOfClass:", obj(class("NSString"))) {
		return "", errors.New("failed to parse WebKit version")
	}
	return text(obj(version)), nil
}
