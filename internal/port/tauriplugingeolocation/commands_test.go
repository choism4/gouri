package tauriplugingeolocation

import (
	"testing"

	"github.com/choism4/gouri/internal/port/plugincommand/plugintest"
)

func TestDesktopGeolocation(t *testing.T) {
	p := plugintest.Page{Plugin: Init(), Event: func(event string) { t.Errorf("unexpected position %s", event) }}
	const prompt = `{"location":"prompt","coarseLocation":"prompt"}`
	const zero = `{"timestamp":0,"coords":{"latitude":0.0,"longitude":0.0,"accuracy":0.0,"altitudeAccuracy":null,"altitude":null,"speed":null,"heading":null}}`
	type args = map[string]any
	options := args{"enableHighAccuracy": true, "timeout": 3000, "maximumAge": 0}
	for _, tc := range []struct {
		command string
		values  args
		want    string
	}{
		{"check_permissions", nil, prompt},
		{"request_permissions", nil, prompt},
		{"request_permissions", args{"permissions": []any{"location", args{"coarseLocation": nil}}}, prompt},
		{"request_permissions", args{"permissions": []string{"oops"}}, "error invalid args `permissions` for command `request_permissions`: unknown variant `oops`, expected `location` or `coarseLocation`"},
		{"get_current_position", nil, zero},
		{"get_current_position", args{"options": options}, zero},
		{"get_current_position", args{"options": []any{false, 0, 42}}, zero},
		{"get_current_position", args{"options": args{}}, "error invalid args `options` for command `get_current_position`: missing field `enableHighAccuracy`"},
		{"watch_position", args{"options": options, "channel": plugintest.Channel}, "null"},
		{"watch_position", args{"channel": plugintest.Channel}, "error invalid args `options` for command `watch_position`: command watch_position missing required key options"},
		{"clear_watch", args{"channelId": 123}, "null"},
		{"clear_watch", args{"channelId": -1}, "error invalid args `channelId` for command `clear_watch`: invalid value: integer `-1`, expected u32"},
	} {
		if got := p.Call(t, tc.command, tc.values); got != tc.want {
			t.Errorf("%s(%v): %s, want %s", tc.command, tc.values, got, tc.want)
		}
	}
}
