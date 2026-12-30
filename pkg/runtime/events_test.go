//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	goruntime "runtime"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
)

func TestFilteredEvents(t *testing.T) {
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{GOOS: goruntime.GOOS}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	h, err := AppHandleFor(app)
	if err != nil {
		t.Fatal(err)
	}
	events, err := EventsFor(app.Handle())
	if err != nil {
		t.Fatal(err)
	}
	var anyTarget, addressed []string
	id, err := events.ListenAny("tick", func(e Event) { anyTarget = append(anyTarget, e.Payload()) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.Once("tick", func(e Event) { addressed = append(addressed, e.Payload()) }); err != nil {
		t.Fatal(err)
	}
	if err = events.EmitFilter("tick", "all", func(tgt EventTarget) bool { return tgt.Kind == TargetWindow }); err != nil {
		t.Fatal(err)
	}
	if err = h.EmitStrFilter("tick", `{"n":7}`, func(tgt EventTarget) bool { return tgt == (EventTarget{Kind: TargetApp}) }); err != nil {
		t.Fatal(err)
	}
	if err = h.EmitFilter("tick", true, nil); err != nil {
		t.Fatal(err)
	}
	h.Unlisten(id)
	if err = events.EmitStrFilter("tick", "null", nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(anyTarget, []string{`"all"`, `{"n":7}`, "true"}) || !slices.Equal(addressed, []string{`{"n":7}`}) {
		t.Fatalf("any %q app %q", anyTarget, addressed)
	}
	if err = events.EmitFilter("bad event", true, nil); err == nil {
		t.Fatal("accepted invalid event name")
	}
	if err = h.EmitStrFilter("bad event", "false", nil); err == nil {
		t.Fatal("accepted invalid raw event name")
	}
	if err = h.EmitFilter("tick", func() {}, nil); err == nil {
		t.Fatal("accepted unserializable payload")
	}
}
