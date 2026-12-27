package desktopadapter

import (
	"context"
	"testing"

	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/pkg/ipc"
)

type channelView struct {
	commandView
	window     string
	registered bool
	scripts    []string
}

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
