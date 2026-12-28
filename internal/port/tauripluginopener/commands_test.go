package tauripluginopener

import (
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

func TestRevealArgumentByVersion(t *testing.T) {
	const both = `{"path":"old","paths":["new","second"]}`
	for _, tc := range []struct {
		version string
		raw     string
		want    []string
		err     string
	}{
		{"2.0.0", both, []string{"old"}, ""},
		{"2.4.0", both, []string{"old"}, ""},
		{"2.5.0", both, []string{"new", "second"}, ""},
		{"", both, []string{"new", "second"}, ""},
		{"2.7.3", `{"paths":[]}`, []string{}, ""},
		{"2.4.0", `{"paths":[]}`, nil, "missing required key path"},
		{"2.5.0", `{"path":"old"}`, nil, "missing required key paths"},
		{"2.3.0", `{"path":["x"]}`, nil, "invalid type: sequence, expected path string"},
		{"2.7.3", `{"paths":["x",null]}`, nil, "invalid type: null, expected path string"},
	} {
		const cmd = "reveal_item_in_dir"
		m := ipc.NewInvokeMessage(nil, cmd, ipc.NewInvokeBodyJSON([]byte(tc.raw)), nil)
		got, invalid := revealPaths(ipc.CommandItem{Name: cmd, Message: &m}, tc.version)
		if tc.err != "" {
			if invalid == nil || !strings.Contains(string(invalid.Value), tc.err) {
				t.Errorf("%q %s: want %s, got %v", tc.version, tc.raw, tc.err, invalid)
			}
		} else if invalid != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%q %s: want %q, got %q (%v)", tc.version, tc.raw, tc.want, got, invalid)
		}
	}
}
