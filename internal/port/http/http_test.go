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

	// First error wins in RequestBuilder.
	_, err = BuildRequest(
		NewRequestBuilder().Method("bad method").URI("http://").Header("bad name", "v"),
		"",
	)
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

	// First error wins in ResponseBuilder.
	_, err = BuildResponse(
		NewResponseBuilder().Status(99).Header("bad name", "v"),
		"",
	)
	if err == nil || err.Error() != "invalid status code" {
		t.Fatalf("ResponseBuilder first error = %v, want 'invalid status code'", err)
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
