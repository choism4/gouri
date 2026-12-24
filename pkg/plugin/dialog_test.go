package plugin

import (
	"encoding/json"
	"slices"
	"testing"
)

// The labels of what @tauri-apps/plugin-dialog sends for its buttons, in every build.
func TestResolveButtonsOfTheGuest(t *testing.T) {
	for buttons, want := range map[string][]string{
		`"Ok"`:                               {"Ok"},
		`"OkCancel"`:                         {"Ok", "Cancel"},
		`"YesNo"`:                            {"Yes", "No"},
		`"YesNoCancel"`:                      {"Yes", "No", "Cancel"},
		`{"OkCustom":"Fine"}`:                {"Fine"},
		`{"OkCancelCustom":["Save","Drop"]}`: {"Save", "Drop"},
		`{"YesNoCancelCustom":["Save","Drop","Stay"]}`: {"Save", "Drop", "Stay"},
	} {
		if got := (MessageDialogOptions{Buttons: json.RawMessage(buttons)}).ResolveButtons(); !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", buttons, got, want)
		}
	}
}
