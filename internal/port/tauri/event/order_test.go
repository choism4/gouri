package event_test

import (
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/event"
)

type orderWV struct{ got *[][]event.EventId }

func (orderWV) Label() string { return "main" }
func (w orderWV) EmitJS(_ event.EmitArgs, ids []event.EventId) error {
	*w.got = append(*w.got, ids)
	return nil
}

// Each event goes to the listeners in the same order.
func TestOrderOfListeners(t *testing.T) {
	l, name := event.NewListeners(), event.EventNameFromStatic("e")
	var want, native []event.EventId
	for id := range event.EventId(20) {
		l.ListenJS(name, "main", event.TargetOfAny(), id)
		want = append(want, id)
		l.Listen(name, event.TargetOfAny(), func(event.Event) { native = append(native, id) })
	}
	var got [][]event.EventId
	args := event.NewEmitArgsStr(name, "1")
	for range 3 {
		if err := l.EmitJS([]event.WebviewEmitter{orderWV{&got}}, args); err != nil || !slices.Equal(got[len(got)-1], want) {
			t.Fatal(got, err)
		}
		if native = nil; l.Emit(args) != nil || !slices.Equal(native, want) {
			t.Fatal(native)
		}
	}
}
