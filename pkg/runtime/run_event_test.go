//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"reflect"
	goruntime "runtime"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/url"
)

func TestRunEventExit(t *testing.T) {
	guitest.Headless(t, "the event loop uses runtimetest.Fake")
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	var got []string
	var opts AppOptions
	WithRunEvent(func(AppHandle, RunEvent) { t.Fatal("superseded callback") })(&opts)
	WithRunEvent(func(a AppHandle, event RunEvent) {
		if a != (appHandle{app.Handle()}) {
			t.Fatal("handler received another app")
		}
		switch e := event.(type) {
		case RunEventReady:
			got = append(got, "ready")
			if err := a.Exit(23); err != nil {
				t.Fatal(err)
			}
		case RunEventExitRequested:
			if e.Code == nil {
				t.Fatal("missing exit code")
			}
			switch *e.Code {
			case 23:
				got = append(got, "prevented")
				*e.Code = RestartExitCode
				if err := e.PreventExit(); err != nil {
					t.Fatal(err)
				}
				if err := a.Exit(41); err != nil {
					t.Fatal(err)
				}
			case 41:
				got = append(got, "allowed")
				*e.Code = 0
			default:
				t.Fatalf("exit code %d", *e.Code)
			}
		case RunEventExit:
			got = append(got, "exit")
		}
	})(&opts)
	code, err := app.RunReturn(nativeRunHandler(opts.RunEvent))
	if err != nil || code != 41 || !slices.Equal(got, []string{"ready", "prevented", "allowed", "exit"}) {
		t.Fatalf("returned %d, %v, %v", code, err, got)
	}
}

func TestRunEventRequests(t *testing.T) {
	var last RunEventExitRequested
	handle := nativeRunHandler(func(_ AppHandle, e RunEvent) {
		last = e.(RunEventExitRequested)
		if last.Code != nil {
			*last.Code = 0
		}
		if err := last.PreventExit(); err != nil {
			t.Fatal(err)
		}
	})
	tx, rx := rt.NewChannel[rt.ExitRequestedEventAction]()
	code := int32(RestartExitCode)
	handle(nil, tauri.RunEvent{Runtime: rt.RunEventExitRequested{Code: &code, Tx: tx}})
	if _, ok := rx.TryRecv(); ok || code != RestartExitCode {
		t.Fatal("prevented restart")
	}
	handle(nil, tauri.RunEvent{Runtime: rt.RunEventExitRequested{Tx: tx}})
	if value, ok := rx.TryRecv(); !ok || value != rt.ExitRequestedEventActionPrevent || last.Code != nil {
		t.Fatal("last-window request not prevented")
	}
	rx.Close()
	if last.PreventExit() == nil {
		t.Error("accepted a late request")
	}
}

func TestRunEventVariants(t *testing.T) {
	u, err := url.Parse("example://host/one%20two")
	if err != nil {
		t.Fatal(err)
	}
	tx, rx := rt.NewChannel[bool]()
	defer rx.Close()
	closeEvent := rt.WindowEventCloseRequested{SignalTx: tx}
	drag := rt.WebviewEventDragDrop{Event: rt.DragDropEventLeave{}}
	tray := tauri.TrayIconEvent{ID: "status"}
	var got []RunEvent
	deliver := nativeRunHandler(func(_ AppHandle, e RunEvent) { got = append(got, e) })
	for _, e := range []rt.RunEvent{
		rt.RunEventReady{}, rt.RunEventResumed{}, rt.RunEventMainEventsCleared{},
		rt.RunEventWindowEvent{Label: "frame", Event: closeEvent},
		rt.RunEventWebviewEvent{Label: "editor", Event: drag},
		rt.RunEventUserEvent{Event: tauri.MenuEvent{ID: "quit"}},
		rt.RunEventUserEvent{Event: tray}, rt.RunEventUserEvent{Event: struct{}{}},
		rt.RunEventOpened{URLs: []*url.URL{u}}, rt.RunEventReopen{HasVisibleWindows: true}, rt.RunEventExit{},
	} {
		deliver(nil, tauri.RunEvent{Runtime: e})
	}
	want := []RunEvent{RunEventReady{}, RunEventResumed{}, RunEventMainEventsCleared{},
		RunEventWindowEvent{"frame", closeEvent}, RunEventWebviewEvent{"editor", drag},
		RunEventMenuEvent{"quit"}, RunEventTrayIconEvent{tray}, RunEventOpened{[]string{"example://host/one%20two"}}, RunEventReopen{true}, RunEventExit{}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events %#v", got)
	}
	if err := got[3].(RunEventWindowEvent).Event.(WindowEventCloseRequested).PreventClose(); err != nil {
		t.Fatal(err)
	}
	if stop, ok := rx.TryRecv(); !stop || !ok {
		t.Fatal("lost close request")
	}
	if _, err := RunReturn(nil); err == nil {
		t.Error("missing desktop app")
	}
}
