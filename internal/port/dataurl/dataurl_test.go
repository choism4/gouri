// SPDX-License-Identifier: MIT OR Apache-2.0

package dataurl

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The answers in testdata are those of data-url 0.3.2.
func TestLikeTheCrate(t *testing.T) {
	var cases [][]any
	data, err := os.ReadFile(filepath.Join("testdata", "recorded.json"))
	if err == nil {
		err = json.Unmarshal(data, &cases)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		var got []any
		if d, err := Process(c[0].(string)); err != nil {
			got = []any{"error " + err.Error()}
		} else if body, err := d.Decode(); err != nil {
			got = []any{d.MIME.String(), "error " + err.Error()}
		} else {
			numbers := []any{}
			for _, b := range body {
				numbers = append(numbers, float64(b))
			}
			got = []any{d.MIME.String(), numbers}
		}
		if !reflect.DeepEqual(got, c[1:]) {
			t.Errorf("%q: %q, want %q", c[0], got, c[1:])
		}
	}
}
