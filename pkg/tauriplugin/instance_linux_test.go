//go:build linux && !android

package tauriplugin

import (
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/dbus"
	"github.com/choism4/gouri/internal/port/dbus/dbustest"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

func TestSingleInstanceReceivesRunningApp(t *testing.T) {
	dbustest.Session(t)
	type launch struct {
		manager Manager
		args    []string
		cwd     string
	}
	incoming := make(chan launch, 1)
	app := build(t, SingleInstanceWithApp(func(m Manager, args []string, cwd string) {
		incoming <- launch{m, args, cwd}
	}, DBusID("org.example.reader")))
	second, err := dbus.Session(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	args := []string{"reader", "한 글", "", "a|b"}
	if _, err = second.Call("org.example.reader.SingleInstance", "/org/example/reader/SingleInstance", "org.SingleInstance.DBus", "ExecuteCallback", args, "/second launch"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-incoming:
		if got.manager != app.(builtApp).handle || got.cwd != "/second launch" || !slices.Equal(got.args, args) {
			t.Fatalf("unexpected second launch from %T: %q %q", got.manager, got.args, got.cwd)
		}
		h, err := gourirt.AppHandleFor(got.manager)
		if err != nil {
			t.Fatal(err)
		}
		w, ok := h.GetWebviewWindow("main")
		if !ok {
			t.Fatal("missing original window")
		}
		if err = w.SetTitle("Reopened"); err != nil {
			t.Fatal(err)
		}
		if title, err := w.Title(); err != nil || title != "Reopened" {
			t.Fatal(title, err)
		}
	default:
		t.Fatal("callback missing when second launch returned")
	}
}
