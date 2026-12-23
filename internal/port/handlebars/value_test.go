// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/json/value.rs (tests).

package handlebars

import (
	"math"
	"testing"
)

func TestJSONRender(t *testing.T) {
	raw := "<p>Hello world</p>\n<p thing=\"hello\"</p>"
	if got := Render(StringValue(raw)); got != raw {
		t.Fatalf("got %q, want %q", got, raw)
	}
}

func TestJSONNumberTruthy(t *testing.T) {
	if !IsTruthy(NumberValue{Raw: "16", F64: 16}, false) {
		t.Error("16 should be truthy")
	}
	if !IsTruthy(NumberValue{Raw: "16", F64: 16}, true) {
		t.Error("16 includeZero should be truthy")
	}
	if !IsTruthy(NumberValue{Raw: "0", F64: 0}, true) {
		t.Error("0 includeZero should be truthy")
	}
	if IsTruthy(NumberValue{Raw: "0", F64: 0}, false) {
		t.Error("0 should be falsy")
	}
	if !IsTruthy(NumberValue{Raw: "1.0", F64: 1.0}, false) {
		t.Error("1.0 should be truthy")
	}
	if IsTruthy(NullValue{}, false) || IsTruthy(NullValue{}, true) {
		t.Error("null should be falsy")
	}
	if IsTruthy(NumberValue{F64: math.NaN()}, false) || IsTruthy(NumberValue{F64: math.NaN()}, true) {
		t.Error("NaN should be falsy")
	}
}
