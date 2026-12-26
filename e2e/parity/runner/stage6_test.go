package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"reflect"
	"strings"
	"testing"
)

func TestMinimalPNGDecodes(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(minimalPNG))
	if err != nil {
		t.Fatalf("png.Decode(minimalPNG): %v", err)
	}
	if b := img.Bounds(); b.Dx() != 16 || b.Dy() != 16 {
		t.Fatalf("bounds = %v, want 16x16", b)
	}
}

func TestCorruptMinisignSignaturePreservesStructure(t *testing.T) {
	f, err := newUpdaterFixture()
	if err != nil {
		t.Fatal(err)
	}
	defer f.close()
	valid := f.sign([]byte("parity-update-01"), "9.9.9")
	bad := corruptMinisignSignature(valid)
	if bad == valid {
		t.Fatal("corruptMinisignSignature did not change signature")
	}
	vd, err := base64.StdEncoding.DecodeString(valid)
	if err != nil {
		t.Fatalf("valid not base64: %v", err)
	}
	bd, err := base64.StdEncoding.DecodeString(bad)
	if err != nil {
		t.Fatalf("bad not base64: %v", err)
	}
	vl := strings.Split(strings.TrimSpace(string(vd)), "\n")
	bl := strings.Split(strings.TrimSpace(string(bd)), "\n")
	if len(vl) != 4 || len(bl) != 4 {
		t.Fatalf("line counts valid=%d bad=%d, want 4", len(vl), len(bl))
	}
	if vl[0] != bl[0] || vl[2] != bl[2] || vl[3] != bl[3] || vl[1] == bl[1] {
		t.Fatalf("unexpected diff between valid and bad minisign lines")
	}
	if _, err := base64.StdEncoding.DecodeString(bl[1]); err != nil {
		t.Fatalf("bad signature line is not valid base64: %v", err)
	}
}

func TestNormalizeSingleInstanceData(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "mac resolved symlink cwd",
			in:   `{"args":["/tmp/Parity App","--parity-arg","hello"],"cwd":"/private/var/folders/kl/T/par123/storage-abc123-999/cwd2"}`,
			want: `{"args":["<bin>","--parity-arg","hello"],"cwd":"<cwd2>"}`,
		},
		{
			name: "windows backslash cwd",
			in:   `{"args":["D:/a/gouri/parity-app.exe","--parity-arg","hello"],"cwd":"C:\\Users\\x\\storage-abc123-999\\cwd2"}`,
			want: `{"args":["<bin>","--parity-arg","hello"],"cwd":"<cwd2>"}`,
		},
	}
	for _, tc := range cases {
		got := string(normalizeSingleInstanceData(json.RawMessage(tc.in)))
		if got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

// The frame is that of real Tauri on a runner, and the screenshot of that step shows No from 846 to 956.
func TestAlertButton(t *testing.T) {
	frame := func(name string, f ...any) nativeEvent {
		return nativeEvent{Name: name, Data: map[string]any{"frame": f}}
	}
	events := []nativeEvent{
		frame("NSWindowDidResize@_NSAlertPanel", 290.0, 199.0, 260.0, 204.0),
		frame("NSWindowDidMove@_NSAlertPanel", 830.0, 408.0, 260.0, 204.0),
		frame("NSWindowDidMove@main", 10.0, 20.0, 900.0, 640.0),
		{Name: "NSWindowDidBecomeKey@_NSAlertPanel"},
	}
	p, ok := alertButton(events)
	if !ok || p.X < 890 || p.X > 912 || p.Y != 582 {
		t.Errorf("the button is at %v, %v; want about 901,582", p, ok)
	}
	if p, ok := alertButton(events[2:]); ok {
		t.Errorf("no alert, but a button at %v", p)
	}
}

func TestWaitDialogResult(t *testing.T) {
	a := &app{}
	a.receive([]byte(`{"kind":"page","event":"dialog:result","data":{"tag":"ask","ok":true}}`))
	a.cutMessages = 1
	a.receive([]byte(`{"kind":"page","event":"dialog:result","data":{"tag":"other","ok":true}}`))
	a.receive([]byte(`{"kind":"host","event":"dialog:result","data":{"tag":"ask","ok":true}}`))
	if got := a.waitDialogResult("ask", 0); got != nil {
		t.Fatalf("unrelated message ended the wait: %v", got)
	}
	a.receive([]byte(`{"kind":"page","event":"dialog:result","data":{"tag":"ask","ok":false}}`))
	if got := a.waitDialogResult("ask", 0); got["ok"] != false || len(a.messages) != 4 || a.cutMessages != 1 {
		t.Errorf("rejection lost or trace consumed: %v", got)
	}
}

func TestStreamsApart(t *testing.T) {
	event := func(name, payload string) any { return map[string]any{"event": name, "payload": payload} }
	for _, order := range [][]any{
		{event("Stdout", "1"), event("Stdout", "2"), event("Stderr", "3"), event("Stderr", "4"), event("Terminated", "")},
		{event("Stderr", "3"), event("Stdout", "1"), event("Stderr", "4"), event("Stdout", "2"), event("Terminated", "")},
	} {
		got := streamsApart(map[string]any{"events": order, "killOk": true})
		want := map[string]any{"events": []any{event("Stdout", "1"), event("Stdout", "2"), event("Stderr", "3"), event("Stderr", "4"), event("Terminated", "")}, "killOk": true}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%v", got)
		}
	}
	// An end before the last line is wrong, and stays visible.
	early := []any{event("Stderr", "1"), event("Terminated", ""), event("Stdout", "2")}
	if got := streamsApart(map[string]any{"events": early}).(map[string]any)["events"].([]any); !reflect.DeepEqual(got, early) || got[1].(map[string]any)["event"] != "Terminated" {
		t.Errorf("%v", got)
	}
	if got := streamsApart("no map"); got != "no map" {
		t.Errorf("%v", got)
	}
}
