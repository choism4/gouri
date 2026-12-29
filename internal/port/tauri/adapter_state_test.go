//go:build (darwin && !ios) || windows || (linux && !android)

package tauri_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

type stateDocument struct {
	ipc.ChannelSender
	view *tauri.Webview
	err  error
}

func (d stateDocument) CommandWebview() (*tauri.Webview, error) { return d.view, d.err }

func TestDesktopManagedState(t *testing.T) {
	guitest.Headless(t, "in-memory Tauri managed state")
	type count int
	type other int
	for _, src := range []any{nil, traySetupApp{}, struct{}{}, (*tauri.Window)(nil)} {
		if gourirt.Manage(src, count(0)) {
			t.Fatalf("managed state without a running owner %T", src)
		}
	}
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		d.create("other")
		app := traySetupApp{handle: d.handle}
		win := d.handle.GetWindow("main")
		view := d.handle.GetWebview("other")
		ctx := ipc.WithChannelSender(context.Background(), stateDocument{view: view})
		if !gourirt.Manage(app, count(7)) || gourirt.Manage(win, count(9)) || !gourirt.Manage(view, other(12)) {
			d.t.Fatal("unexpected registration")
		}
		s, err := tauricmd.StateFromContext[count](ctx, "itemCount", "read")
		if err != nil || *s.Inner() != 7 {
			d.t.Fatalf("state in other view: %v %v", s, err)
		}
		*s.Inner() = 10
		winState, ok := gourirt.TryState[count](d.handle.GetWebviewWindow("main"))
		if !ok || s.Inner() != winState.Inner() {
			d.t.Fatal("state was copied")
		}
		old, ok := gourirt.Unmanage[count](win)
		if !ok || old != s.Inner() || *old != 10 {
			d.t.Fatal("wrong value returned")
		}
		if _, err = tauricmd.StateFromContext[count](ctx, "itemCount", "read"); err == nil || err.Error() != tauri.StateFromCommandError("itemCount", "read").Error() {
			d.t.Fatalf("state error: %v", err)
		}
		if !gourirt.Manage(app, count(11)) || *s.Inner() != 10 {
			d.t.Fatal("old handles must stay valid")
		}
		if v, ok := gourirt.TryState[other](app); !ok || *v.Inner() != 12 {
			d.t.Fatal("distinct state types aliased")
		}
		expired := errors.New("replaced document")
		stale := ipc.WithChannelSender(ctx, stateDocument{err: expired})
		if _, err := tauricmd.StateFromContext[count](stale, "count", "read"); !errors.Is(err, expired) {
			d.t.Fatal(err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := tauricmd.StateFromContext[count](canceled, "count", "read"); !errors.Is(err, context.Canceled) {
			d.t.Fatal(err)
		}
		var wins atomic.Int64
		var group sync.WaitGroup
		for i := range 24 {
			group.Go(func() {
				if gourirt.Manage(win, int64(i)) {
					wins.Add(1)
				}
			})
		}
		group.Wait()
		if wins.Load() != 1 {
			d.t.Fatal("multiple registrations of a single type")
		}
	})
}
