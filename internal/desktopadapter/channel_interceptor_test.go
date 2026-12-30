//go:build (darwin && !ios) || windows || (linux && !android)

package desktopadapter

import (
	"bytes"
	"context"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestAppChannelInterceptor(t *testing.T) {
	guitest.Headless(t, "test channel interception on an in-memory runtime")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var view *tauri.Webview
	type call struct {
		id    uint32
		index int
		kind  port.InvokeResponseBodyKind
		n     int
	}
	var calls []call
	a := &App{opts: Options{Hooks: NewHooks(Callbacks{
		ChannelInterceptor: func(v *tauri.Webview, id uint32, index int, body port.InvokeResponseBody) bool {
			if v != view {
				t.Error("wrong sending view")
			}
			calls = append(calls, call{id, index, body.Kind, len(body.Raw) + len(body.JSON)})
			if len(body.Raw) != 0 {
				body.Raw[0] = 77
			}
			return index == 0
		},
	})}}
	b, err := a.connectWebviewEvents(tauri.AdapterBuilderForTest(&runtimetest.Fake{}))
	if err != nil {
		t.Fatal(err)
	}
	app, err := b.Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if _, err = tauri.NewWebviewWindowBuilder(app.Handle(), "main", tauriutils.DefaultWebviewUrl()).Build(); err != nil {
		t.Fatal(err)
	}
	view = app.Handle().GetWebview("main")
	if view == nil {
		t.Fatal("missing view")
	}
	q := view.ChannelQueue()
	current := true
	d := bindingDocument(view, port.InvokeRequest{Context: context.Background(), Sender: port.CommittedSender{IsCurrent: func() bool { return current }}})
	migrated := ipc.NewTauriChannel[any](0, ipc.ChannelSenderFromContext(d.ctx))
	raw := bytes.Repeat([]byte{255}, 1024)
	for _, v := range []any{ipc.NewRawBinary(raw, ""), ipc.NewRawBinary(raw, ""), strings.Repeat("a", 8186) + "\u2028"} {
		if err := migrated.Send(v); err != nil {
			t.Fatal(err)
		}
	}
	if n := q.Len("main"); n != 1 {
		t.Fatalf("queued %d messages", n)
	}
	got, ok := q.Remove("main", 0)
	if !ok || !bytes.Equal(got.Raw, raw) || raw[0] != 255 {
		t.Fatal("interceptor changed queued data")
	}
	if err := migrated.Close(); err != nil {
		t.Fatal(err)
	}
	native := (port.JavaScriptChannelID{Callback: 41}).ChannelOn(view)
	if err := native.Send(port.NewInvokeResponseBodyRaw(raw)); err != nil {
		t.Fatal(err)
	}
	if err := native.Send(port.NewInvokeResponseBodyJSON("42")); err != nil {
		t.Fatal(err)
	}
	native.Close()
	current = false
	late := ipc.NewTauriChannel[any](0, ipc.ChannelSenderFromContext(d.ctx))
	if err := late.Send("old"); err != ErrWindowClosed {
		t.Fatal(err)
	}
	want := []call{
		{0, 0, port.InvokeResponseBodyRaw, 1024},
		{0, 1, port.InvokeResponseBodyRaw, 1024},
		{0, 2, port.InvokeResponseBodyJSON, 8191},
		{41, 0, port.InvokeResponseBodyRaw, 1024},
		{41, 1, port.InvokeResponseBodyJSON, 2},
	}
	if !slices.Equal(calls, want) || q.Len("main") != 0 {
		t.Fatalf("interceptions %v, queued %d", calls, q.Len("main"))
	}
}
