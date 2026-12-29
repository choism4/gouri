package tauripluginsingleinstance

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
)

func TestSemverCompatString(t *testing.T) {
	cases := map[string]string{
		"1.2.3":        "1_x_x",
		"0.2.3":        "0_2_x",
		"0.0.3":        "0_0_3",
		"1.2.3-beta1":  "1_2_3_beta1",
		"0.0.4+pack.1": "0_0_4",
		"1.2.3+dist-2": "1_x_x",
	}
	for in, want := range cases {
		if got := SemverCompatString(in); got != want {
			t.Fatalf("SemverCompatString(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuilderAndInit(t *testing.T) {
	p := Init(func(*tauri.AppHandle, []string, string) {})
	if p == nil || p.Name != "single-instance" {
		t.Fatalf("unexpected plugin: %+v", p)
	}
}
