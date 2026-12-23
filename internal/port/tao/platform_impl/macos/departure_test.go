package macos

import (
	"strings"
	"testing"
)

// departures are the lines of the comparison with Tauri in which the translation is different
// on purpose: what waits in the main queue does not reach a window that has been closed. See
// Departures in port/ARCHITECTURE.md. Each is accepted only with exactly this state on both
// sides; the other lines of these scenarios have to be the same.
var departures = map[string]struct{ tauri, gouri string }{
	"close-queued-maximize | at-once maximize,close": {
		"zoomed movable shadow zoom-button style=0x800f level=0 sharing=1 behavior=0x0 title=0 options=0x0 rect=visible-frame api: closed",
		closedAsCreated,
	},
	"close-queued-fullscreen | at-once fullscreen-on,close": {fullscreenThoughClosed, closedAsCreated},
	"close-queued-fullscreen | look":                        {fullscreenThoughClosed, closedAsCreated},
}

const (
	closedAsCreated        = "movable shadow zoom-button style=0x800f level=0 sharing=1 behavior=0x0 title=0 options=0x0 rect=first api: closed"
	fullscreenThoughClosed = "visible movable zoom-button style=0xc00f level=0 sharing=1 behavior=0x0 title=0 options=0x405 rect=screen api: closed"
)

// departs tells whether two lines are different in the way that is expected.
func departs(tauri, gouri string) bool {
	for step, d := range departures {
		if tauri == step+" | "+d.tauri && gouri == step+" | "+d.gouri {
			return true
		}
	}
	return false
}

func TestDepartures(t *testing.T) {
	const step = "close-queued-fullscreen | look"
	line := func(step, state string) string { return step + " | " + state }
	expected := departures[step]
	if !departs(line(step, expected.tauri), line(step, expected.gouri)) {
		t.Error("the expected difference is not accepted")
	}
	for name, lines := range map[string][2]string{
		"the other way round": {line(step, expected.gouri), line(step, expected.tauri)},
		"another scenario":    {line("close-fullscreen | close", expected.tauri), line("close-fullscreen | close", expected.gouri)},
		"another step":        {line("close-queued-fullscreen | created", expected.tauri), line("close-queued-fullscreen | created", expected.gouri)},
		"Tauri changes":       {line(step, strings.Replace(expected.tauri, "visible ", "", 1)), line(step, expected.gouri)},
		"Gouri changes":       {line(step, expected.tauri), line(step, strings.Replace(expected.gouri, "level=0", "level=5", 1))},
		"another line":        {line(step, expected.tauri), "(none)"},
	} {
		if departs(lines[0], lines[1]) {
			t.Error("accepted:", name)
		}
	}
}
