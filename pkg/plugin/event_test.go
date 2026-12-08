package plugin_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type recordedEvent struct {
	target  string
	event   string
	payload any
}

type mockEventEmitter struct {
	emitted []recordedEvent
}

func (m *mockEventEmitter) Emit(event string, payload any) error {
	m.emitted = append(m.emitted, recordedEvent{target: "*", event: event, payload: payload})
	return nil
}

func (m *mockEventEmitter) EmitTo(label string, event string, payload any) error {
	m.emitted = append(m.emitted, recordedEvent{target: label, event: event, payload: payload})
	return nil
}

func TestEventPluginIPCBroadcastAndTargeted(t *testing.T) {
	emitter := &mockEventEmitter{}
	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(r, plugin.WithEventEmitter(emitter)); err != nil {
		t.Fatalf("RegisterAllOnRouter error: %v", err)
	}

	resp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "ev_1",
		Cmd:  plugin.CmdEventEmit,
		Args: json.RawMessage(`{"event":"theme:changed","payload":{"dark":true}}`),
	})
	if !resp.OK {
		t.Fatalf("plugin:event|emit failed: %+v", resp)
	}

	respTo := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "ev_2",
		Cmd:  plugin.CmdEventEmitTo,
		Args: json.RawMessage(`{"target":{"kind":"Window","label":"settings"},"event":"reload","payload":{"tab":"general"}}`),
	})
	if !respTo.OK {
		t.Fatalf("plugin:event|emit_to failed: %+v", respTo)
	}

	if len(emitter.emitted) != 2 {
		t.Fatalf("expected 2 emitted events, got %d (%+v)", len(emitter.emitted), emitter.emitted)
	}
	if emitter.emitted[0].target != "*" || emitter.emitted[0].event != "theme:changed" {
		t.Fatalf("unexpected emit[0]: %+v", emitter.emitted[0])
	}
	if emitter.emitted[1].target != "settings" || emitter.emitted[1].event != "reload" {
		t.Fatalf("unexpected emit[1]: %+v", emitter.emitted[1])
	}

	// Verify IPCPolicy denial blocks plugin:event|emit and plugin:event|emit_to.
	policyRouter := ipc.NewRouter()
	policyRouter.SetPolicy(&ipc.IPCPolicy{
		Rules: []ipc.CapabilityRule{
			{Windows: []string{"main"}, AllowedCommands: []string{"plugin:app|*"}},
		},
	})
	if err := plugin.RegisterAllOnRouter(policyRouter, plugin.WithEventEmitter(emitter)); err != nil {
		t.Fatalf("RegisterAllOnRouter policy error: %v", err)
	}
	denied := policyRouter.HandleWithOrigin(context.Background(), "main", "gouri://localhost", core.InvokeRequest{
		ID:   "ev_denied",
		Cmd:  plugin.CmdEventEmit,
		Args: json.RawMessage(`{"event":"blocked"}`),
	})
	if denied.OK || !strings.Contains(denied.Error, "ERR_") {
		t.Fatalf("expected policy denial for plugin:event|emit, got %+v", denied)
	}

	// Verify RegisterAllOnRouter with only WithWindowController also wires EmitTo automatically.
	ctrl := newMockWindowController("main", "settings")
	ctrlRouter := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(ctrlRouter, plugin.WithWindowController(ctrl)); err != nil {
		t.Fatalf("RegisterAllOnRouter(WithWindowController) error: %v", err)
	}
	viaCtrl := ctrlRouter.Handle(context.Background(), core.InvokeRequest{
		ID:   "ev_ctrl",
		Cmd:  plugin.CmdEventEmit,
		Args: json.RawMessage(`{"event":"sync","payload":123}`),
	})
	if !viaCtrl.OK {
		t.Fatalf("plugin:event|emit via WindowController failed: %+v", viaCtrl)
	}
	if len(ctrl.emitCalls) != 1 || ctrl.emitCalls[0].label != "" || ctrl.emitCalls[0].event != "sync" {
		t.Fatalf("expected broadcast via WindowController.EmitTo(\"\"), got %+v", ctrl.emitCalls)
	}
}
