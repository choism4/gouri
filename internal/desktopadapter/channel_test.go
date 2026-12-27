package desktopadapter

import (
	"bytes"
	"context"
	"strings"
	"testing"

	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/pkg/ipc"
)

type channelView struct {
	commandView
	window     string
	registered bool
	scripts    []string
	queue      *port.ChannelDataIpcQueue
}

func (v *channelView) Label() string                                 { return "pane" }
func (v *channelView) StateManager() any                             { return nil }
func (v *channelView) ChannelInterceptor() port.ChannelInterceptorFn { return nil }
func (v *channelView) ChannelQueue() *port.ChannelDataIpcQueue       { return v.queue }

func (v *channelView) WindowLabel() string { return v.window }
func (v *channelView) IsRegistered() bool  { return v.registered }
func (v *channelView) Eval(js string) error {
	v.scripts = append(v.scripts, js)
	return nil
}

func TestChannelFollowsReparentedDocument(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	view := &channelView{window: "main", registered: true}
	current := true
	call := port.InvokeRequest{
		Context: (ipc.RuntimeGuard{}).Context(ctx, ipc.PageCall{Window: "main", Webview: "pane", Origin: "tauri://localhost"}),
		Sender:  port.CommittedSender{IsCurrent: func() bool { return current }},
	}
	doc := bindingDocument(view, call)
	sender := ipc.ChannelSenderFromContext(doc.ctx)
	if sender == nil || !doc.mayRun() {
		t.Fatal("missing calling document")
	}
	view.window = "desk"
	if doc.mayRun() {
		t.Fatal("new command retained old window authority")
	}
	if err := sender.Eval("update"); err != nil {
		t.Fatal(err)
	}
	current = false
	if err := sender.Eval("after navigation"); err != ErrWindowClosed {
		t.Fatalf("after navigation: %v", err)
	}
	current = true
	view.registered = false
	if err := sender.Eval("closed"); err != ErrWindowClosed {
		t.Fatalf("after closure: %v", err)
	}
	view.registered = true
	cancel()
	if err := sender.Eval("cancelled"); err != ErrWindowClosed {
		t.Fatalf("after cancellation: %v", err)
	}
	if len(view.scripts) != 1 || view.scripts[0] != "update" {
		t.Fatal(view.scripts)
	}
}

func TestMigratedChannelUsesWebviewQueue(t *testing.T) {
	q := port.NewChannelDataIpcQueue()
	view := &channelView{window: "main", registered: true, queue: q}
	current := true
	d := bindingDocument(view, port.InvokeRequest{Context: context.Background(), Sender: port.CommittedSender{IsCurrent: func() bool { return current }}})
	ch := ipc.NewTauriChannel[any](0, ipc.ChannelSenderFromContext(d.ctx))
	raw := bytes.Repeat([]byte{0xff}, 1024)
	text := strings.Repeat("x", 8190)
	for _, v := range []any{ipc.NewRawBinary(raw[:1023], ""), ipc.NewRawBinary(raw, ""), text[:8189], text} {
		if err := ch.Send(v); err != nil {
			t.Fatal(err)
		}
	}
	if len(view.scripts) != 4 || q.Len("pane") != 2 || q.Len("main") != 0 {
		t.Fatalf("scripts=%d queued=%d", len(view.scripts), q.Len("pane"))
	}
	for i, js := range view.scripts {
		if strings.Contains(js, port.FetchChannelDataCommand) != (i%2 == 1) {
			t.Errorf("message %d took wrong route", i)
		}
	}
	if !strings.Contains(view.scripts[0], "new Uint8Array(") {
		t.Fatal("expected inline ArrayBuffer")
	}
	raw[0] = 0
	b, ok := q.Remove("pane", 0)
	if !ok || b.Kind != port.InvokeResponseBodyRaw || len(b.Raw) != 1024 || b.Raw[0] != 255 {
		t.Fatal("raw snapshot lost")
	}
	j, ok := q.Remove("pane", 1)
	if !ok || j.Kind != port.InvokeResponseBodyJSON || j.JSON != "\""+text+"\"" {
		t.Fatal("JSON snapshot lost")
	}
	current = false
	if err := ch.Send(text); err != ErrWindowClosed || q.Len("pane") != 0 || len(view.scripts) != 4 {
		t.Fatalf("stale send: %v", err)
	}
}
