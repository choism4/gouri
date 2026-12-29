package desktopadapter

import (
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

func TestWindowEventHandlersKeepOrderAndSignal(t *testing.T) {
	tx, rx := rt.NewChannel[bool]()
	window := new(tauri.Window)
	var got []int
	makeHook := func(i int) func(*tauri.Window, tauri.WindowEvent) {
		return func(w *tauri.Window, ev tauri.WindowEvent) {
			if w != window {
				t.Error("event was redirected to a replacement window")
			}
			got = append(got, i)
			if req, ok := ev.(rt.WindowEventCloseRequested); ok && i == 1 {
				if err := req.PreventClose(); err != nil {
					t.Error(err)
				}
			}
		}
	}
	hooks := NewHooks(Callbacks{WindowEvents: []func(*tauri.Window, tauri.WindowEvent){makeHook(1), makeHook(2)}})
	app := App{opts: Options{Hooks: hooks}}
	ev := rt.WindowEventCloseRequested{SignalTx: tx}
	app.windowEvent(window, ev)
	if v, ok := rx.TryRecv(); !ok || !v {
		t.Error("close request did not reach runtime")
	}
	rx.Close()
	if ev.PreventClose() == nil {
		t.Fatal("retained event changed a completed request")
	}
	app.windowEvent(window, rt.WindowEventDestroyed{})
	if !reflect.DeepEqual(got, []int{1, 2, 1, 2}) {
		t.Fatalf("handler order %v", got)
	}
}
