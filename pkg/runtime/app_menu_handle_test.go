//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	goruntime "runtime"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
)

func TestAppHandleRestartFromMenu(t *testing.T) {
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	if RequestRestart(nil) == nil || Restart(nil) == nil {
		t.Fatal("accepted a missing application")
	}
	var restarts int
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{
		HostCreatesWindows: true, ExitReturns: true, RestartProcess: func() error { restarts++; return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if err := RequestRestart(menuApp{app.Handle()}); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle().RuntimeHandle().RequestExit(1); err != nil {
		t.Fatal(err)
	}
	code, err := app.RunReturn(func(_ *tauri.AppHandle, e tauri.RunEvent) {})
	if err != nil || code != RestartExitCode || restarts != 1 {
		t.Fatal(code, restarts, err)
	}
}

func TestAppHandleMenuAndTray(t *testing.T) {
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	var h AppHandle = appHandle{app.Handle()}
	if h.Menu() != nil || h.DefaultWindowIcon() != nil {
		t.Fatal("unexpected menu or icon")
	}
	if old, err := h.SetMenu(nil); err == nil || old != nil {
		t.Fatal("accepted a nil menu")
	}
	if err = h.ShowMenu(); err != nil {
		t.Fatal(err)
	}
	if err = h.HideMenu(); err != nil {
		t.Fatal(err)
	}
	if prev, err := h.RemoveMenu(); prev != nil || err != nil {
		t.Fatal(prev, err)
	}
	name, invalid := "Folder", "NotANativeIcon"
	for _, opts := range []TrayIconOptions{
		{NativeIcon: &name, Icon: NewImage([]byte{0, 0, 0, 255}, 1, 1)},
		{NativeIcon: &name, DefaultWindowIcon: true},
		{NativeIcon: &name, IconData: []byte{}},
		{NativeIcon: &invalid},
	} {
		if icon, err := NewTrayIcon(h, opts); err == nil || icon != nil {
			t.Fatal("accepted invalid native icon", opts)
		}
	}
	if icon, ok := h.TrayByID("absent"); ok || icon != nil {
		t.Fatal("unexpected tray")
	}
	if icon, ok := h.RemoveTrayByID("absent"); ok || icon != nil {
		t.Fatal("removed a missing tray")
	}
	type settings struct{ Language string }
	if !Manage(h, settings{"ko"}) {
		t.Fatal("manage")
	}
	h.OnMenuEvent(nil)
	h.OnTrayIconEvent(nil)
	var calls []string
	listen := func(a MenuApp, id string) {
		got, err := AppHandleFor(a)
		if err != nil || got != h {
			t.Errorf("lost app handle in %q callback: %v", id, err)
		}
		if state, ok := TryState[settings](a); !ok || state.Get().Language != "ko" {
			t.Errorf("lost state for %s", id)
		}
		calls = append(calls, id)
	}
	for _, prefix := range []string{"first:", "second:"} {
		h.OnMenuEvent(func(a MenuApp, id string) { listen(a, prefix+id) })
		h.OnTrayIconEvent(func(a TrayApp, e TrayIconEvent) { listen(a, prefix+e.ID) })
	}
	proxy := app.Handle().RuntimeHandle().CreateProxy()
	if err := proxy.SendEvent(tauri.MenuEvent{ID: "choose"}); err != nil {
		t.Fatal(err)
	}
	if err := proxy.SendEvent(TrayIconEvent{Type: TrayIconEventLeave, ID: "icon"}); err != nil {
		t.Fatal(err)
	}
	if err := app.RunIteration(nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(calls, []string{"first:choose", "second:choose", "first:icon", "second:icon"}) {
		t.Fatalf("callback order: %q", calls)
	}
}
