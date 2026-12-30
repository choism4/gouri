package tauriplugingeolocation

import (
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

func TestGeolocationDesktopServices(t *testing.T) {
	g := &Geolocation{}
	opts := PositionOptions{EnableHighAccuracy: true, Timeout: 123, MaximumAge: 456}
	if p, err := g.GetCurrentPosition(&opts); err != nil || p != (Position{}) {
		t.Fatal(p, err)
	}
	if p, err := g.CheckPermissions(); err != nil || p != (PermissionStatus{}) {
		t.Fatal(p, err)
	}
	if p, err := g.RequestPermissions([]PermissionType{"location", "coarseLocation"}); err != nil || p != (PermissionStatus{}) {
		t.Fatal(p, err)
	}
	probe := ipc.NewChannel(func(ipc.InvokeResponseBody) error { return nil })
	defer probe.Close()
	id, err := g.WatchPosition(opts, func(e WatchEvent) { t.Errorf("unexpected desktop update: %+v", e) })
	if err != nil || id != probe.ID()+1 {
		t.Fatalf("watch ID %v after %v: %v", id, probe.ID(), err)
	}
	for _, v := range []uint32{id, id, ^uint32(0)} {
		if err := g.ClearWatch(v); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGeolocationWatchEvents(t *testing.T) {
	const pos = `{"timestamp":7,"coords":{"latitude":1.25,"longitude":-2,"accuracy":5}}`
	update := watchEvent(ipc.NewInvokeResponseBodyJSON(pos))
	if update.Error != nil || update.Position.Timestamp != 7 || update.Position.Coords.Longitude != -2 {
		t.Fatal(update)
	}
	for _, tc := range []struct {
		payload ipc.InvokeResponseBody
		want    string
	}{
		{ipc.NewInvokeResponseBodyJSON(`""`), ""},
		{ipc.NewInvokeResponseBodyJSON(`"unavailable"`), "unavailable"},
		{ipc.NewInvokeResponseBodyRaw([]byte(pos)), "Unexpected watch event payload."},
		{ipc.NewInvokeResponseBodyJSON(`{"timestamp":-1}`), "Couldn't deserialize watch event payload: `data did not match any variant of untagged enum WatchEvent`"},
	} {
		event := watchEvent(tc.payload)
		if event.Error == nil || *event.Error != tc.want {
			t.Errorf("watch error: %+v", event)
		}
		b, err := json.Marshal(event)
		if err != nil || json.Unmarshal(b, &update) != nil || update.Error == nil || *update.Error != tc.want || update.Position != (Position{}) {
			t.Fatalf("round trip: %s, %v", b, err)
		}
	}
	if err := json.Unmarshal([]byte(pos), &update); err != nil || update.Error != nil {
		t.Fatal(update, err)
	}
	b, err := json.Marshal(update)
	if err != nil || json.Unmarshal(b, &update) != nil || update.Position.Timestamp != 7 {
		t.Fatalf("updated position: %s, %v", b, err)
	}
	if err := json.Unmarshal([]byte("null"), &update); err == nil {
		t.Fatal("accepted null event")
	}
}

func TestGeolocationPermissionStatus(t *testing.T) {
	var p PermissionStatus
	if err := json.Unmarshal([]byte(`{"location":"GrAnted","coarseLocation":"prompt-with-rationale"}`), &p); err != nil || p.Location != tauri.PermissionGranted || p.CoarseLocation != tauri.PermissionPromptWithRationale {
		t.Fatal(p, err)
	}
	for _, bad := range []string{"null", "0", "false", `"invalid"`} {
		if err := json.Unmarshal([]byte(bad), &p.Location); err == nil || p.Location != tauri.PermissionGranted {
			t.Fatal(bad, err)
		}
	}
}
