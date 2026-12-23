// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Upstream unit tests carried over from http 1.5.0 (error.rs, method.rs,
// status.rs, header/name.rs, header/value.rs, header/map.rs, request.rs,
// response.rs) plus additional boundary checks.

package http

import (
	"errors"
	"fmt"
	"testing"
)

func TestInnerErrorIsInvalidStatusCode(t *testing.T) {
	// Upstream: error.rs::tests::inner_error_is_invalid_status_code
	_, err := StatusCodeFromUint16(6666)
	if err == nil {
		t.Fatal("bad status allowed")
	}
	wrapped := wrapError(err)
	var inv InvalidStatusCode
	if !errors.As(wrapped, &inv) {
		t.Fatalf("expected wrapped error to match InvalidStatusCode, got %T", wrapped)
	}
	if errors.Is(wrapped, ErrInvalidHeaderValue) {
		t.Fatal("should not match ErrInvalidHeaderValue")
	}
}

func TestMethodUpstream(t *testing.T) {
	if MethodGET != DefaultMethod() || MethodGET.String() != "GET" {
		t.Fatalf("default method = %q, want GET", DefaultMethod().String())
	}
	for _, bad := range [][]byte{{}, {0xc0}, {0x10}, []byte("GET "), []byte("G/T")} {
		if _, err := ParseMethodBytes(bad); err == nil {
			t.Fatalf("expected error for invalid method %v", bad)
		}
	}
	if m, err := ParseMethod("get"); err != nil || m.String() != "get" || m == MethodGET {
		t.Fatalf("custom lowercase 'get' must preserve case and not equal GET: %q %v", m.String(), err)
	}
	if m, err := ParseMethod("wOw!!"); err != nil || m.String() != "wOw!!" {
		t.Fatalf("extension method failed: %q %v", m.String(), err)
	}
	const validMethodChars = "!#$%&'*+-.^_`|~0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	for i := 0; i < len(validMethodChars); i++ {
		c := validMethodChars[i : i+1]
		m, err := ParseMethod(c)
		if err != nil || m.String() != c {
			t.Fatalf("char %q rejected: %v", c, err)
		}
	}
	// Safety and idempotency (src/method.rs:155-169,469-482)
	for _, m := range []Method{MethodOPTIONS, MethodGET, MethodPUT, MethodDELETE, MethodHEAD, MethodTRACE, MethodQUERY} {
		if !m.IsIdempotent() {
			t.Fatalf("%s should be idempotent", m)
		}
	}
	for _, m := range []Method{MethodPOST, MethodCONNECT, MethodPATCH} {
		if m.IsIdempotent() {
			t.Fatalf("%s should not be idempotent", m)
		}
	}
	for _, m := range []Method{MethodGET, MethodHEAD, MethodOPTIONS, MethodTRACE, MethodQUERY} {
		if !m.IsSafe() {
			t.Fatalf("%s should be safe", m)
		}
	}
	for _, m := range []Method{MethodPUT, MethodDELETE, MethodPOST, MethodCONNECT, MethodPATCH} {
		if m.IsSafe() {
			t.Fatalf("%s should not be safe", m)
		}
	}
}

func TestStatusCodeUpstreamAndBoundaries(t *testing.T) {
	if DefaultStatusCode() != StatusOK || StatusOK.Uint16() != 200 || StatusOK.String() != "200 OK" {
		t.Fatalf("unexpected default status: %s", DefaultStatusCode())
	}
	for _, bad := range []uint16{0, 1, 99, 1000, 65535} {
		if _, err := StatusCodeFromUint16(bad); err == nil {
			t.Fatalf("expected error for status %d", bad)
		}
	}
	for _, okCode := range []uint16{100, 199, 200, 203, 299, 300, 399, 400, 499, 500, 599, 600, 999} {
		sc, err := StatusCodeFromUint16(okCode)
		if err != nil || sc.Uint16() != okCode {
			t.Fatalf("StatusCodeFromUint16(%d) = %v, %v", okCode, sc, err)
		}
	}
	// Exact reason phrase quirk on 203 (no hyphen).
	if r, ok := StatusNonAuthoritativeInformation.CanonicalReason(); !ok || r != "Non Authoritative Information" {
		t.Fatalf("203 reason = %q, %v", r, ok)
	}
	// Unknown status formatting.
	sc777, _ := StatusCodeFromUint16(777)
	if sc777.String() != "777 <unknown status code>" {
		t.Fatalf("777 String() = %q", sc777.String())
	}
	if _, ok := sc777.CanonicalReason(); ok {
		t.Fatal("777 should have no canonical reason")
	}
	if sc777.IsInformational() || sc777.IsSuccess() || sc777.IsRedirection() || sc777.IsClientError() || sc777.IsServerError() {
		t.Fatal("777 must not match any class predicate")
	}
	// Class ranges.
	if sc, _ := StatusCodeFromUint16(199); !sc.IsInformational() || sc.IsSuccess() {
		t.Fatal("199 class mismatch")
	}
	if sc, _ := StatusCodeFromUint16(299); !sc.IsSuccess() || sc.IsRedirection() {
		t.Fatal("299 class mismatch")
	}
	if sc, _ := StatusCodeFromUint16(399); !sc.IsRedirection() || sc.IsClientError() {
		t.Fatal("399 class mismatch")
	}
	if sc, _ := StatusCodeFromUint16(499); !sc.IsClientError() || sc.IsServerError() {
		t.Fatal("499 class mismatch")
	}
	if sc, _ := StatusCodeFromUint16(599); !sc.IsServerError() {
		t.Fatal("599 class mismatch")
	}
}

func TestHeaderMapCapacityReserveBeforeLookup(t *testing.T) {
	const wantMaxKeys = 24576
	m := NewHeaderMap()
	for i := 0; i < wantMaxKeys; i++ {
		if _, _, err := m.TryInsert(MustParseHeaderName(fmt.Sprintf("x-%d", i)), MustHeaderValue("v")); err != nil {
			t.Fatalf("unexpected error at %d: %v", i, err)
		}
	}
	if _, _, err := m.TryInsert(MustParseHeaderName("x-0"), MustHeaderValue("v2")); !errors.Is(err, ErrMaxSizeReached) {
		t.Fatalf("expected ErrMaxSizeReached replacing existing key at capacity, got %v", err)
	}
	if _, err := m.TryAppend(MustParseHeaderName("x-0"), MustHeaderValue("v3")); !errors.Is(err, ErrMaxSizeReached) {
		t.Fatalf("expected ErrMaxSizeReached appending existing key at capacity, got %v", err)
	}
	if vals := m.GetAllStr("x-0"); len(vals) != 1 || !vals[0].Equal(MustHeaderValue("v")) {
		t.Fatalf("x-0 changed after failed capacity ops: %v", vals)
	}
	m.RemoveStr("x-1")
	if prev, existed, err := m.TryInsert(MustParseHeaderName("x-0"), MustHeaderValue("v2")); err != nil || !existed || !prev.Equal(MustHeaderValue("v")) {
		t.Fatalf("insert after remove failed: prev=%q existed=%v err=%v", prev.Bytes(), existed, err)
	}
}

type testHTTPExt struct{ tag string }

func TestRequestAndResponseBuildersAndDefaults(t *testing.T) {
	req, err := BuildRequest(NewRequestBuilder(), "body")
	if err != nil {
		t.Fatalf("default BuildRequest failed: %v", err)
	}
	if req.Method != MethodGET || req.URI.String() != "/" || req.Version != HTTP11 || req.Body != "body" {
		t.Fatalf("unexpected default request: %+v", req)
	}
	mappedReq := MapRequest(req, func(s string) int { return len(s) })
	if mappedReq.Body != 4 || mappedReq.Method != MethodGET {
		t.Fatalf("MapRequest mismatch: %+v", mappedReq)
	}

	// Non-default RequestBuilder values, Extensions, HeadersMut replacement, and detach.
	rb := NewRequestBuilder().
		Method("POST").
		URI("/items?a=1").
		Version(HTTP2).
		Header("X-Test", "one").
		Header("x-test", "two").
		Extension(testHTTPExt{tag: "req-a"})
	rh := rb.HeadersMut()
	re := rb.head.Extensions
	if rh == nil {
		t.Fatal("expected non-nil HeadersMut on valid RequestBuilder")
	}
	// SetFirst replaces only the first value while keeping later values.
	if prev, ok := rh.SetFirstStr("X-TEST", MustHeaderValue("one-first")); !ok || !prev.Equal(MustHeaderValue("one")) {
		t.Fatalf("SetFirstStr returned %q, %v; want 'one', true", prev.Bytes(), ok)
	}
	if vals := rh.GetAllStr("x-test"); len(vals) != 2 || !vals[0].Equal(MustHeaderValue("one-first")) || !vals[1].Equal(MustHeaderValue("two")) {
		t.Fatalf("SetFirstStr corrupted values: %v", vals)
	}
	// Insert replaces all values.
	rh.Insert(MustParseHeaderName("X-Test"), MustHeaderValue("replaced"))
	if vals := rh.GetAllStr("x-test"); len(vals) != 1 || !vals[0].Equal(MustHeaderValue("replaced")) {
		t.Fatalf("HeadersMut Insert did not replace repeated header: %v", vals)
	}
	builtReq, err := BuildRequest(rb, "payload")
	if err != nil {
		t.Fatalf("non-default BuildRequest failed: %v", err)
	}
	if builtReq.Method != MethodPOST || builtReq.URI.String() != "/items?a=1" || builtReq.Version != HTTP2 {
		t.Fatalf("non-default Request fields mismatch: %+v", builtReq)
	}
	if ext, ok := GetExtension[testHTTPExt](builtReq.Extensions); !ok || ext.tag != "req-a" {
		t.Fatalf("Request extension mismatch: %+v, %v", ext, ok)
	}
	// Mutating builder and previously captured HeadersMut pointer after build must not change builtReq.
	if rb.HeadersMut() != nil {
		t.Fatal("consumed RequestBuilder.HeadersMut() must return nil")
	}
	rb.Header("X-Test", "after").Extension(testHTTPExt{tag: "req-b"}).Method("DELETE")
	rh.Append(MustParseHeaderName("X-Test"), MustHeaderValue("aliased"))
	re.Insert(testHTTPExt{tag: "req-ext-aliased"})
	if vals := builtReq.Headers.GetAllStr("x-test"); len(vals) != 1 || !vals[0].Equal(MustHeaderValue("replaced")) {
		t.Fatalf("built Request headers mutated after build: %v", vals)
	}
	if ext, ok := GetExtension[testHTTPExt](builtReq.Extensions); !ok || ext.tag != "req-a" {
		t.Fatalf("built Request extension mutated after build: %+v, %v", ext, ok)
	}
	if _, err := BuildRequest(rb, ""); !errors.Is(err, errBuilderConsumed) {
		t.Fatalf("second BuildRequest err = %v, want errBuilderConsumed", err)
	}

	// First error wins and HeadersMut returns nil after error.
	badRB := NewRequestBuilder().Method("bad method").URI("http://").Header("bad name", "v")
	if badRB.HeadersMut() != nil {
		t.Fatal("errored RequestBuilder.HeadersMut() must return nil")
	}
	_, err = BuildRequest(badRB, "")
	if err == nil || err.Error() != "invalid HTTP method" {
		t.Fatalf("RequestBuilder first error = %v, want 'invalid HTTP method'", err)
	}

	res, err := BuildResponse(NewResponseBuilder(), "ok")
	if err != nil {
		t.Fatalf("default BuildResponse failed: %v", err)
	}
	if res.Status != StatusOK || res.Version != HTTP11 || res.Body != "ok" {
		t.Fatalf("unexpected default response: %+v", res)
	}
	mappedRes := MapResponse(res, func(s string) int { return len(s) })
	if mappedRes.Body != 2 || mappedRes.Status != StatusOK {
		t.Fatalf("MapResponse mismatch: %+v", mappedRes)
	}

	// Non-default ResponseBuilder values, Extensions, HeadersMut replacement, and detach.
	resb := NewResponseBuilder().
		Status(404).
		Version(HTTP2).
		Header("Content-Type", "text/plain").
		Header("Content-Type", "text/html").
		Extension(testHTTPExt{tag: "res-a"})
	resh := resb.HeadersMut()
	rese := resb.head.Extensions
	if resh == nil {
		t.Fatal("expected non-nil HeadersMut on valid ResponseBuilder")
	}
	resh.Insert(MustParseHeaderName("Content-Type"), MustHeaderValue("multipart/byteranges"))
	builtRes, err := BuildResponse(resb, "not found")
	if err != nil {
		t.Fatalf("non-default BuildResponse failed: %v", err)
	}
	if builtRes.Status != StatusNotFound || builtRes.Version != HTTP2 {
		t.Fatalf("non-default Response fields mismatch: %+v", builtRes)
	}
	if ext, ok := GetExtension[testHTTPExt](builtRes.Extensions); !ok || ext.tag != "res-a" {
		t.Fatalf("Response extension mismatch: %+v, %v", ext, ok)
	}
	if resb.HeadersMut() != nil {
		t.Fatal("consumed ResponseBuilder.HeadersMut() must return nil")
	}
	resb.Header("Content-Type", "after").Extension(testHTTPExt{tag: "res-b"}).Status(500)
	resh.Append(MustParseHeaderName("Content-Type"), MustHeaderValue("aliased"))
	rese.Insert(testHTTPExt{tag: "res-ext-aliased"})
	if vals := builtRes.Headers.GetAllStr("content-type"); len(vals) != 1 || !vals[0].Equal(MustHeaderValue("multipart/byteranges")) {
		t.Fatalf("built Response headers mutated after build: %v", vals)
	}
	if ext, ok := GetExtension[testHTTPExt](builtRes.Extensions); !ok || ext.tag != "res-a" {
		t.Fatalf("built Response extension mutated after build: %+v, %v", ext, ok)
	}
	if _, err := BuildResponse(resb, ""); !errors.Is(err, errBuilderConsumed) {
		t.Fatalf("second BuildResponse err = %v, want errBuilderConsumed", err)
	}

	// First error wins and HeadersMut returns nil after error.
	badResB := NewResponseBuilder().Status(99).Header("bad name", "v")
	if badResB.HeadersMut() != nil {
		t.Fatal("errored ResponseBuilder.HeadersMut() must return nil")
	}
	_, err = BuildResponse(badResB, "")
	if err == nil || err.Error() != "invalid status code" {
		t.Fatalf("ResponseBuilder first error = %v, want 'invalid status code'", err)
	}

	// Missing and invalid names for SetFirst / SetFirstStr.
	if _, ok := NewHeaderMap().SetFirstStr("missing", MustHeaderValue("x")); ok {
		t.Fatal("SetFirstStr on missing key should return false")
	}
	if _, ok := NewHeaderMap().SetFirstStr("bad name", MustHeaderValue("x")); ok {
		t.Fatal("SetFirstStr on invalid key should return false")
	}
}

func TestVersionStringsAndDefault(t *testing.T) {
	if DefaultVersion() != HTTP11 {
		t.Fatalf("DefaultVersion() = %v, want HTTP11", DefaultVersion())
	}
	cases := []struct {
		v    Version
		want string
	}{
		{HTTP09, "HTTP/0.9"},
		{HTTP10, "HTTP/1.0"},
		{HTTP11, "HTTP/1.1"},
		{HTTP2, "HTTP/2.0"},
		{HTTP3, "HTTP/3.0"},
		{Version(99), "Version(99)"},
	}
	for _, tc := range cases {
		if got := tc.v.String(); got != tc.want {
			t.Fatalf("Version(%d).String() = %q, want %q", tc.v, got, tc.want)
		}
	}
}
