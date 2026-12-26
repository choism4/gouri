// Copyright Gouri contributors
// SPDX-License-Identifier: MIT OR Apache-2.0

package clap

import (
	"encoding/json"
	"os"
	"testing"
)

// testdata/text.json has what strip_str of anstream 1.0.0 and jaro of strsim 0.11.1 make of random texts.
func TestText(t *testing.T) {
	data, err := os.ReadFile("testdata/text.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Strips [][2]string
		Jaro   [][3]any
	}
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatal(err)
	}
	for _, c := range recorded.Strips {
		if got := strip(c[0]); got != c[1] {
			t.Errorf("%q: %q, want %q", c[0], got, c[1])
		}
	}
	if got := displayWidth("한\ngap m!"); got != 2 {
		t.Error(got)
	}
	if got := notAByte("-99999999999999999999"); got != "number too small to fit in target type" {
		t.Error(got)
	}
	for _, c := range recorded.Jaro {
		if got := jaro(c[0].(string), c[1].(string)); got != c[2] {
			t.Errorf("%q: %v, want %v", c[:2], got, c[2])
		}
	}
}
