package tauripluginhaptics

import (
	"testing"

	"github.com/choism4/gouri/internal/port/plugincommand/plugintest"
)

func TestDesktopHaptics(t *testing.T) {
	p := plugintest.Page{Plugin: Init()}
	type args = map[string]any
	for _, tc := range []struct {
		command string
		values  args
		want    string
	}{
		{"vibrate", args{"duration": uint32(4294967295)}, "null"},
		{"vibrate", args{"duration": -1}, "error invalid args `duration` for command `vibrate`: invalid value: integer `-1`, expected u32"},
		{"impact_feedback", args{"style": "soft"}, "null"},
		{"impact_feedback", args{"style": args{"light": nil}}, "null"},
		{"impact_feedback", args{"style": "Light"}, "error invalid args `style` for command `impact_feedback`: unknown variant `Light`, expected one of `light`, `medium`, `heavy`, `soft`, `rigid`"},
		{"notification_feedback", args{"type": "success"}, "null"},
		{"notification_feedback", args{"type": "invalid"}, "error invalid args `type` for command `notification_feedback`: unknown variant `invalid`, expected one of `success`, `warning`, `error`"},
		{"selection_feedback", nil, "null"},
	} {
		if got := p.Call(t, tc.command, tc.values); got != tc.want {
			t.Errorf("%s(%v): %s, want %s", tc.command, tc.values, got, tc.want)
		}
	}
}
