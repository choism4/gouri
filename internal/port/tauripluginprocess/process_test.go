package tauripluginprocess

import (
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

func TestInitAndUnknownCommand(t *testing.T) {
	p := Init()
	if p.Name != "process" {
		t.Fatalf("Name = %q, want process", p.Name)
	}
	handled := p.ExtendAPI(ipc.Invoke{
		Message: ipc.NewInvokeMessage(nil, "unknown", ipc.DefaultInvokeBody(), nil),
	})
	if handled {
		t.Fatal("unknown command should return false")
	}
}

func TestExitBadArgs(t *testing.T) {
	p := Init()
	got := make(chan ipc.InvokeResponse, 1)
	body := ipc.NewInvokeBodyJSON(json.RawMessage(`{"code":"not-a-number"}`))
	res := ipc.NewInvokeResolver(nil, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) {
		got <- r
	}, "plugin:process|exit", 1, 2)
	if !p.ExtendAPI(ipc.Invoke{Message: ipc.NewInvokeMessage(nil, "exit", body, nil), Resolver: res}) {
		t.Fatal("exit should be handled")
	}
	r := <-got
	if !r.IsErr {
		t.Fatalf("expected error for invalid code arg, got %+v", r)
	}
}
