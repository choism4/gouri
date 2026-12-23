package main

import (
	"reflect"
	"testing"

	"github.com/choism4/gouri/e2e/parity/oracle"
)

func TestWindowKey(t *testing.T) {
	for title, want := range map[string]string{
		"Parity App": "main", "Parity second": "second", "Parity hidden": "hidden", "": "", "drag source": "",
	} {
		if got := windowKey(title); got != want {
			t.Errorf("%q: got %q want %q", title, got, want)
		}
	}
}

func TestScenarioNamesAreUniqueOnEveryOS(t *testing.T) {
	savedMac, savedWin := mac, win
	defer func() { mac, win = savedMac, savedWin }()
	for _, goos := range []string{"darwin", "windows"} {
		mac, win = goos == "darwin", goos == "windows"
		seen := map[string]bool{}
		for _, s := range scenarios() {
			if s.name == "" || s.title == "" || s.do == nil || seen[s.name] {
				t.Errorf("%s: bad scenario %+v", goos, s)
			}
			seen[s.name] = true
		}
	}
}

// TestStreamsKeepEachObserversOrder feeds messages in the order IPC delivered
// them and expects the order the page saw.
func TestStreamsKeepEachObserversOrder(t *testing.T) {
	a := &app{messages: []message{
		{Kind: "page", Label: "main", Seq: 1, Event: "before the mark"},
		{Kind: "page", Label: "main", Seq: 3, Event: "dom:blur"},
		{Kind: "host", Event: "started", Data: map[string]any{"pid": 7.0, "windows": 1.0}},
		{Kind: "reply", ID: 1},
		{Kind: "page", Label: "main", Seq: 4, Event: "tauri://focus"},
		{Kind: "page", Label: "main", Seq: 2, Event: "tauri://move", Data: map[string]any{"payload": map[string]any{"x": 1.0}}},
	}, native: []nativeEvent{{Name: "show@main"}}}
	got := a.streams(1, 0)
	want := map[string][]oracle.Event{
		"runtime:main": {{Name: "tauri://move", Data: map[string]any{"payload.x": 1.0}}, {Name: "tauri://focus", Data: map[string]any{}}},
		"dom:main":     {{Name: "blur", Data: map[string]any{}}},
		"host":         {{Name: "started", Data: map[string]any{"windows": 1.0}}},
		"native":       {{Name: "show@main", Data: map[string]any{}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}
