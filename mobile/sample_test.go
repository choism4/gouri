package main

import "testing"

func TestRoundTrip(t *testing.T) {
	for raw, want := range map[string]string{
		`{"cmd":"echo","value":"hello"}`:             `{"result":"hello","event":"pulse","payload":42}`,
		`{"cmd":"report","value":"hello/42 tall"}`:   "PASS hello/42 tall",
		`{"cmd":"report","value":"hello/42 wide"}`:   "PASS hello/42 wide",
		`{"cmd":"report","value":"hello/null wide"}`: "invalid",
		`{"cmd":"unknown"}`:                          "invalid",
		"bad":                                        "invalid",
	} {
		if got := invoke(raw); got != want {
			t.Errorf("%s returned %q, want %q", raw, got, want)
		}
	}
}
