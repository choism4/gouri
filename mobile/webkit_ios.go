// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Typed non-ARC mobile WebKit bridge.

package main

/*
#include "webkit_ios.h"
*/
import "C"
import (
	"errors"
	"log/slog"
	"runtime/cgo"
	"unsafe"

	"github.com/choism4/gouri/internal/port/wry"
	wk "github.com/choism4/gouri/internal/port/wry/wkwebview"
)

type webHost struct{ appleHost }
type webID = wk.ID

func strID(s string) C.uintptr_t {
	return C.wkString(unsafe.Pointer(unsafe.StringData(s)), C.long(len(s)))
}
func dataBytes(id C.uintptr_t) []byte {
	return C.GoBytes(C.wkBytes(id), C.int(C.wkLength(id)))
}
func readString(s C.uintptr_t) (string, bool) {
	data := C.wkUTF8(s)
	return string(dataBytes(data)), data != 0
}
func textID(s C.uintptr_t) string         { v, _ := readString(s); return v }
func (webHost) AutoreleasePool(fn func()) { p := C.wkPool(); defer C.wkDrain(p); fn() }
func (webHost) ExecAsync(fn func()) error { C.wkQueue(completion(func(webID) { fn() })); return nil }
func completion(fn func(webID)) C.uintptr_t {
	if fn == nil {
		return 0
	}
	return C.uintptr_t(cgo.NewHandle(fn))
}
func (webHost) ViewFrame(id webID) wk.NSRect {
	b := C.wkFrame(C.uintptr_t(id))
	return wk.NSRect{Origin: wk.NSPoint{X: float64(b.x), Y: float64(b.y)}, Size: wk.NSSize{Width: float64(b.w), Height: float64(b.h)}}
}
func (webHost) InitWryWebView(id webID, r wk.NSRect, config webID) webID {
	return webID(C.wkInit(C.uintptr_t(id), C.Box{x: C.double(r.Origin.X), y: C.double(r.Origin.Y), w: C.double(r.Size.Width), h: C.double(r.Size.Height)}, C.uintptr_t(config)))
}
func (webHost) Color(v *wry.RGBA) webID {
	if v == nil {
		return webID(C.wkDefaultColor())
	}
	return webID(C.wkColor(C.double(v.R)/255, C.double(v.G)/255, C.double(v.B)/255, C.double(v.A)/255))
}

func (webHost) Retain(a webID) webID           { return webID(C.wkRetain(C.uintptr_t(a))) }
func (webHost) Release(a webID)                { C.wkRelease(C.uintptr_t(a)) }
func (webHost) RunLoopAcceptInput(a float64)   { C.wkRunLoopAcceptInput(C.double(a)) }
func (webHost) AllocWryWebView() webID         { return webID(C.wkAllocWryWebView()) }
func (webHost) AllocWryWebViewParent() webID   { return webID(C.wkAllocWryWebViewParent()) }
func (webHost) AllocWryWebViewDelegate() webID { return webID(C.wkAllocWryWebViewDelegate()) }
func (webHost) AllocDocumentTitleChangedObserver() webID {
	return webID(C.wkAllocDocumentTitleChangedObserver())
}
func (webHost) AllocURLSchemeHandler() webID { return webID(C.wkAllocURLSchemeHandler()) }
func (webHost) InitObject(a webID) webID     { return webID(C.wkInitObject(C.uintptr_t(a))) }
func (webHost) NewConfiguration() webID      { return webID(C.wkNewConfiguration()) }
func (webHost) ConfigurationWebsiteDataStore(a webID) webID {
	return webID(C.wkConfigurationWebsiteDataStore(C.uintptr_t(a)))
}
func (webHost) ConfigurationUserContentController(a webID) webID {
	return webID(C.wkConfigurationUserContentController(C.uintptr_t(a)))
}
func (webHost) ConfigurationPreferences(a webID) webID {
	return webID(C.wkConfigurationPreferences(C.uintptr_t(a)))
}
func (webHost) ScrollView(a webID) webID { return webID(C.wkScrollView(C.uintptr_t(a))) }
func (webHost) WebViewConfiguration(a webID) webID {
	return webID(C.wkWebViewConfiguration(C.uintptr_t(a)))
}
func (webHost) WebViewURL(a webID) webID    { return webID(C.wkWebViewURL(C.uintptr_t(a))) }
func (webHost) ViewWindow(a webID) webID    { return webID(C.wkViewWindow(C.uintptr_t(a))) }
func (webHost) ViewSuperview(a webID) webID { return webID(C.wkViewSuperview(C.uintptr_t(a))) }
func (webHost) RequestURL(a webID) webID    { return webID(C.wkRequestURL(C.uintptr_t(a))) }
func (webHost) RequestHTTPBodyStream(a webID) webID {
	return webID(C.wkRequestHTTPBodyStream(C.uintptr_t(a)))
}
func (webHost) TaskRequest(a webID) webID { return webID(C.wkTaskRequest(C.uintptr_t(a))) }
func (webHost) ConfigurationSetWebsiteDataStore(a webID, b webID) {
	C.wkConfigurationSetWebsiteDataStore(C.uintptr_t(a), C.uintptr_t(b))
}
func (webHost) HandlesURLScheme(a string) bool { return C.wkHandlesURLScheme(strID(a)) != 0 }
func (webHost) ConfigurationURLSchemeHandler(a webID, b string) webID {
	return webID(C.wkConfigurationURLSchemeHandler(C.uintptr_t(a), strID(b)))
}
func (webHost) ConfigurationSetURLSchemeHandler(a webID, b webID, c string) {
	C.wkConfigurationSetURLSchemeHandler(C.uintptr_t(a), C.uintptr_t(b), strID(c))
}
func (webHost) ConfigurationDisallowContentJavaScript(a webID) {
	C.wkConfigurationDisallowContentJavaScript(C.uintptr_t(a))
}
func (webHost) ConfigurationSetMediaTypesRequiringUserActionForPlayback(a webID, b uint) {
	C.wkConfigurationSetMediaTypesRequiringUserActionForPlayback(C.uintptr_t(a), C.ulong(b))
}
func (webHost) PreferencesSetElementFullscreenEnabled(a webID, b bool) {
	C.wkPreferencesSetElementFullscreenEnabled(C.uintptr_t(a), cbool(b))
}
func (webHost) SetLimitsNavigationsToAppBoundDomains(a webID) {
	C.wkSetLimitsNavigationsToAppBoundDomains(C.uintptr_t(a))
}
func (webHost) SetBoolForKey(a webID, b string, c bool) {
	if C.wkSetBoolForKey(C.uintptr_t(a), strID(b), cbool(c)) == 0 {
		slog.Warn("wry: WebKit refused preference", "key", b)
	}
}
func (webHost) SetIntForKey(a webID, b string, c int32) {
	if C.wkSetIntForKey(C.uintptr_t(a), strID(b), C.int32_t(c)) == 0 {
		slog.Warn("wry: WebKit refused preference", "key", b)
	}
}
func (webHost) DefaultDataStore() webID           { return webID(C.wkDefaultDataStore()) }
func (webHost) NonPersistentDataStore() webID     { return webID(C.wkNonPersistentDataStore()) }
func (webHost) DataStoreRemoveAllData(a webID)    { C.wkDataStoreRemoveAllData(C.uintptr_t(a)) }
func (webHost) DataStoreManagesIdentifiers() bool { return C.wkDataStoreManagesIdentifiers() != 0 }
func (webHost) ControllerAddUserScriptAtDocumentStart(a webID, b string, c bool) {
	C.wkControllerAddUserScriptAtDocumentStart(C.uintptr_t(a), strID(b), cbool(c))
}
func (webHost) ControllerAddScriptMessageHandler(a webID, b webID, c string) {
	C.wkControllerAddScriptMessageHandler(C.uintptr_t(a), C.uintptr_t(b), strID(c))
}
func (webHost) ControllerRemoveScriptMessageHandler(a webID, b string) {
	C.wkControllerRemoveScriptMessageHandler(C.uintptr_t(a), strID(b))
}
func (webHost) WebViewSetHidden(a webID, b bool) { C.wkWebViewSetHidden(C.uintptr_t(a), cbool(b)) }
func (webHost) WebViewRespondsToSetInspectable(a webID) bool {
	return C.wkWebViewRespondsToSetInspectable(C.uintptr_t(a)) != 0
}
func (webHost) WebViewSetInspectable(a webID, b bool) {
	C.wkWebViewSetInspectable(C.uintptr_t(a), cbool(b))
}
func (webHost) WebViewSetNavigationDelegate(a webID, b webID) {
	C.wkWebViewSetNavigationDelegate(C.uintptr_t(a), C.uintptr_t(b))
}
func (webHost) WebViewSetUIDelegate(a webID, b webID) {
	C.wkWebViewSetUIDelegate(C.uintptr_t(a), C.uintptr_t(b))
}
func (webHost) WebViewSetAllowsLinkPreview(a webID, b bool) {
	C.wkWebViewSetAllowsLinkPreview(C.uintptr_t(a), cbool(b))
}
func (webHost) WebViewSetCustomUserAgent(a webID, b string) {
	C.wkWebViewSetCustomUserAgent(C.uintptr_t(a), strID(b))
}
func (webHost) WebViewSetPageZoom(a webID, b float64) {
	C.wkWebViewSetPageZoom(C.uintptr_t(a), C.double(b))
}
func (webHost) WebViewLoadRequest(a webID, b webID) {
	C.wkWebViewLoadRequest(C.uintptr_t(a), C.uintptr_t(b))
}
func (webHost) WebViewLoadHTMLString(a webID, b string) {
	C.wkWebViewLoadHTMLString(C.uintptr_t(a), strID(b))
}
func (webHost) WebViewReload(a webID)            { C.wkWebViewReload(C.uintptr_t(a)) }
func (webHost) WebViewGoForward(a webID)         { C.wkWebViewGoForward(C.uintptr_t(a)) }
func (webHost) WebViewGoBack(a webID)            { C.wkWebViewGoBack(C.uintptr_t(a)) }
func (webHost) WebViewCanGoBack(a webID) bool    { return C.wkWebViewCanGoBack(C.uintptr_t(a)) != 0 }
func (webHost) WebViewCanGoForward(a webID) bool { return C.wkWebViewCanGoForward(C.uintptr_t(a)) != 0 }
func (webHost) WebViewTitle(a webID) string      { return textID(C.wkWebViewTitle(C.uintptr_t(a))) }
func (webHost) WebViewObserveTitle(a webID, b webID) {
	C.wkWebViewObserveTitle(C.uintptr_t(a), C.uintptr_t(b))
}
func (webHost) WebViewRemoveTitleObserver(a webID, b webID) {
	C.wkWebViewRemoveTitleObserver(C.uintptr_t(a), C.uintptr_t(b))
}
func (webHost) ViewAddSubview(a webID, b webID) { C.wkViewAddSubview(C.uintptr_t(a), C.uintptr_t(b)) }
func (webHost) ViewRemoveFromSuperview(a webID) { C.wkViewRemoveFromSuperview(C.uintptr_t(a)) }
func (webHost) ViewSetAutoresizingMask(a webID, b uint) {
	C.wkViewSetAutoresizingMask(C.uintptr_t(a), C.ulong(b))
}
func (webHost) SetViewBackground(a webID, b webID) {
	C.wkSetViewBackground(C.uintptr_t(a), C.uintptr_t(b))
}
func (webHost) SetOpaque(a webID, b bool)    { C.wkSetOpaque(C.uintptr_t(a), cbool(b)) }
func (webHost) SetBounces(a webID, b bool)   { C.wkSetBounces(C.uintptr_t(a), cbool(b)) }
func (webHost) BecomeFirstResponder(a webID) { C.wkBecomeFirstResponder(C.uintptr_t(a)) }
func (webHost) URLWithString(a string) webID { return webID(C.wkURLWithString(strID(a))) }
func (webHost) URLAbsoluteString(a webID) (string, bool) {
	return readString(C.wkURLAbsoluteString(C.uintptr_t(a)))
}
func (webHost) RequestWithURL(a webID) webID { return webID(C.wkRequestWithURL(C.uintptr_t(a))) }
func (webHost) RequestAddHeader(a webID, b string, c string) {
	C.wkRequestAddHeader(C.uintptr_t(a), strID(b), strID(c))
}
func (webHost) RequestHTTPMethod(a webID) (string, bool) {
	return readString(C.wkRequestHTTPMethod(C.uintptr_t(a)))
}
func (webHost) StreamOpen(a webID)  { C.wkStreamOpen(C.uintptr_t(a)) }
func (webHost) StreamClose(a webID) { C.wkStreamClose(C.uintptr_t(a)) }
func (webHost) StreamHasBytesAvailable(a webID) bool {
	return C.wkStreamHasBytesAvailable(C.uintptr_t(a)) != 0
}
func (webHost) MessageBody(a webID) (string, bool) {
	return readString(C.wkMessageBody(C.uintptr_t(a)))
}
func (webHost) MessageFrameURL(a webID) (string, bool) {
	return readString(C.wkMessageFrameURL(C.uintptr_t(a)))
}

var _ wk.UIKitHost = webHost{}

func (webHost) DataStoreForIdentifier(uuid [16]byte) webID {
	return webID(C.wkStore(unsafe.Pointer(&uuid[0])))
}
func (webHost) FetchAllDataStoreIdentifiers(done func([][16]byte)) {
	C.wkStores(completion(func(ids webID) {
		a := C.uintptr_t(ids)
		result := make([][16]byte, int(C.gouri_count(a)))
		for i := range result {
			C.wkUUID(C.gouri_at(a, C.long(i)), unsafe.Pointer(&result[i][0]))
		}
		done(result)
	}))
}
func (webHost) RemoveDataStoreForIdentifier(uuid [16]byte, done func(bool)) {
	C.wkDeleteStore(unsafe.Pointer(&uuid[0]), completion(func(failed webID) { done(failed != 0) }))
}
func (webHost) StoreGetAllCookies(store webID, done func([]wk.NativeCookie)) {
	C.wkCookies(C.uintptr_t(store), completion(func(ids webID) {
		a := C.uintptr_t(ids)
		result := make([]wk.NativeCookie, int(C.gouri_count(a)))
		for i := range result {
			c := C.wkFields(C.gouri_at(a, C.long(i)))
			result[i] = wk.NativeCookie{Name: textID(c.name), Value: textID(c.value), Domain: textID(c.domain), Path: textID(c.path), SameSite: textID(c.site), Secure: c.secure != 0, HTTPOnly: c.http != 0}
			if c.expires != 0 {
				date := float64(c.date)
				result[i].Expires = &date
			}
		}
		done(result)
	}))
}
func (webHost) StoreSetCookie(store, cookie webID, done func()) {
	C.wkChangeCookie(C.uintptr_t(store), C.uintptr_t(cookie), 0, completion(func(webID) { done() }))
}
func (webHost) StoreDeleteCookie(store, cookie webID, done func()) {
	C.wkChangeCookie(C.uintptr_t(store), C.uintptr_t(cookie), 1, completion(func(webID) { done() }))
}
func (webHost) CookieWithProperties(properties []wk.CookieProperty) webID {
	d := C.wkDict()
	for _, p := range properties {
		k := strID(p.Key)
		if p.Symbol {
			k = C.wkKey(k)
			if k == 0 {
				return 0
			}
		}
		switch v := p.Value.(type) {
		case string:
			C.wkPut(d, k, strID(v))
		case float64:
			C.wkPut(d, k, C.wkDate(C.double(v)))
		default:
			return 0
		}
	}
	return webID(C.wkCookie(d))
}
func (webHost) WebViewEvaluateJavaScript(view webID, js string, done func(webID)) {
	C.wkEval(C.uintptr_t(view), strID(js), completion(done))
}
func (webHost) RequestHeaders(request webID) [][2]string {
	h := C.wkHeaders(C.uintptr_t(request))
	out := make([][2]string, int(C.gouri_count(h))/2)
	for i := range out {
		out[i] = [2]string{textID(C.gouri_at(h, C.long(2*i))), textID(C.gouri_at(h, C.long(2*i+1)))}
	}
	return out
}
func (webHost) RequestHTTPBody(request webID) ([]byte, bool) {
	b := C.wkBody(C.uintptr_t(request))
	return dataBytes(b), b != 0
}
func (webHost) StreamRead(stream webID, buf []byte) int {
	return int(C.wkRead(C.uintptr_t(stream), unsafe.Pointer(unsafe.SliceData(buf)), C.long(len(buf))))
}
func sendTask(task webID, kind C.int, response webID, data []byte) {
	if C.wkSend(C.uintptr_t(task), kind, C.uintptr_t(response), unsafe.Pointer(unsafe.SliceData(data)), C.long(len(data))) == 0 {
		wk.UIKitTaskFailed(task)
	}
}
func (webHost) TaskDidReceiveResponse(task, response webID) { sendTask(task, 0, response, nil) }
func (webHost) TaskDidReceiveData(task webID, data []byte)  { sendTask(task, 1, 0, data) }
func (webHost) TaskDidFinish(task webID)                    { sendTask(task, 2, 0, nil) }
func (webHost) NewHTTPURLResponse(url webID, status int, version string, headers map[string]string) webID {
	var h C.uintptr_t
	if headers != nil {
		h = C.wkDict()
		for k, v := range headers {
			C.wkPut(h, strID(k), strID(v))
		}
	}
	return webID(C.wkResponse(C.uintptr_t(url), C.long(status), strID(version), h))
}
func (webHost) JSON(value webID) (string, bool) {
	data := C.wkJSON(C.uintptr_t(value))
	return string(dataBytes(data)), data != 0
}
func (webHost) BundleVersion(identifier string) (string, error) {
	var code C.int
	value := C.wkVersion(strID(identifier), &code)
	if code == 0 {
		return textID(value), nil
	}
	return "", errors.New([]string{"", "failed to locate " + identifier + " bundle", "failed to get WebKit info dictionary", "failed to get WebKit version", "failed to parse WebKit version"}[code])
}
