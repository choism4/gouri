// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriutils

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/url"
)

func TestNewWindowConfigRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  OnNewWindow
	}{
		{`{}`, OnNewWindow{Action: NewWindowDeny}},
		{`{"on-new-window":{"action":"deny","urls":["ignored"]}}`, OnNewWindow{Action: NewWindowDeny}},
		{`{"onNewWindow":{"action":"allowTauriWindow","urls":[]}}`, OnNewWindow{Action: NewWindowAllowTauri, URLs: []string{}}},
		{`{"onNewWindow":{"action":"allowDefault"}}`, OnNewWindow{Action: NewWindowAllowDefault}},
		{`{"on-new-window":{"action":"allowDefault","urls":["https://example.org"]}}`, OnNewWindow{Action: NewWindowAllowDefault, URLs: []string{"https://example.org"}}},
	} {
		cfg, err := DecodeWindowConfig([]byte(tc.input))
		if err != nil || !reflect.DeepEqual(cfg.OnNewWindow, tc.want) {
			t.Fatalf("%s: %+v, %v", tc.input, cfg.OnNewWindow, err)
		}
		data, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := DecodeWindowConfig(data)
		if err != nil || !reflect.DeepEqual(decoded.OnNewWindow, tc.want) {
			t.Errorf("round trip %s: %+v, %v", tc.input, decoded.OnNewWindow, err)
		}
	}
}

func TestNewWindowURLScope(t *testing.T) {
	for _, tc := range []struct {
		inputs  []string
		pattern bool
		target  string
		allowed bool
	}{
		{nil, false, "https://example.org/", true},
		{[]string{}, false, "https://example.org/", false},
		{[]string{"https://example.org"}, false, "https://example.org/a/b?c=d#e", true},
		{[]string{"https://example.org"}, false, "https://other.test/", false},
		{[]string{"https://*.test/path/*"}, false, "https://a.test/path/1", true},
		{[]string{"https://*.test/path/*"}, false, "https://a.test/path/1/2", false},
		{[]string{"https://other.test", "https://example.org/**"}, false, "https://example.org/a/.file", true},
		{[]string{"https://*.test"}, true, "https://a.test/a/b?c=d#e", true},
		{[]string{"https://example.org/:language/start"}, true, "https://example.org/en/start", true},
		{[]string{"https://example.org/:language/start"}, true, "https://example.org/start", false},
	} {
		check, err := (OnNewWindow{Action: NewWindowAllowTauri, URLs: tc.inputs}).URLMatcher(tc.pattern)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(tc.target)
		if err != nil {
			t.Fatal(err)
		}
		if (check == nil || check(u)) != tc.allowed || u.String() != tc.target {
			t.Errorf("pattern=%v, %v for %q, want allowed=%v", tc.pattern, tc.inputs, tc.target, tc.allowed)
		}
	}
	for _, tc := range []struct {
		input   string
		pattern bool
	}{
		{"https://example.test/[", false}, {"not-a-url", true},
	} {
		if _, err := (OnNewWindow{Action: NewWindowAllowTauri, URLs: []string{tc.input}}).URLMatcher(tc.pattern); err == nil || !strings.Contains(err.Error(), "invalid URL scope") {
			t.Errorf("%s: %v", tc.input, err)
		}
	}
}
