package ipc_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestWindowLabelContext(t *testing.T) {
	if got := ipc.WindowLabelFromContext(nil); got != core.DefaultWindowLabel {
		t.Fatalf("WindowLabelFromContext(nil) = %q, want %q", got, core.DefaultWindowLabel)
	}
	if got := ipc.WindowLabelFromContext(context.Background()); got != core.DefaultWindowLabel {
		t.Fatalf("WindowLabelFromContext(Background) = %q, want %q", got, core.DefaultWindowLabel)
	}

	ctx := ipc.WithWindowLabel(nil, "")
	if got := ipc.WindowLabelFromContext(ctx); got != core.DefaultWindowLabel {
		t.Fatalf("WithWindowLabel(nil, \"\") = %q, want %q", got, core.DefaultWindowLabel)
	}

	ctx = ipc.WithWindowLabel(context.Background(), "  inspector  ")
	if got := ipc.WindowLabelFromContext(ctx); got != "inspector" {
		t.Fatalf("WithWindowLabel(\"  inspector  \") = %q, want %q", got, "inspector")
	}

	r := ipc.NewRouter()
	r.Bind("who", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return ipc.WindowLabelFromContext(ctx), nil
	})

	resp := r.HandleRaw(context.Background(), []byte(`{"id":"1","cmd":"who","windowLabel":"settings"}`))
	if !resp.OK || resp.Data != "settings" {
		t.Fatalf("HandleRaw with windowLabel = %+v, want settings", resp)
	}

	resp = r.HandleRaw(context.Background(), []byte(`{"id":"2","cmd":"who"}`))
	if !resp.OK || resp.Data != core.DefaultWindowLabel {
		t.Fatalf("HandleRaw without windowLabel = %+v, want %q", resp, core.DefaultWindowLabel)
	}

	explicitCtx := ipc.WithWindowLabel(context.Background(), "hub")
	resp = r.HandleRaw(explicitCtx, []byte(`{"id":"3","cmd":"who","windowLabel":"settings"}`))
	if !resp.OK || resp.Data != "hub" {
		t.Fatalf("HandleRaw with explicit ctx = %+v, want hub", resp)
	}
}

func TestExactTauriLabelsReachCommand(t *testing.T) {
	r := ipc.NewRouter()
	r.Bind("who", func(ctx context.Context, _ json.RawMessage) (any, error) {
		if !ipc.HasNativeWindowLabel(ctx) {
			t.Error("lost native identity")
		}
		return [3]string{ipc.WindowLabelFromContext(ctx), ipc.NativeWindowLabelFromContext(ctx), ipc.NativeWebviewLabelFromContext(ctx)}, nil
	})
	guard := ipc.RuntimeGuard{Policy: ipc.AllowAll()}
	for _, labels := range [][2]string{{"", ""}, {"main", ""}, {"", "child"}} {
		w, v := labels[0], labels[1]
		ctx := guard.Context(context.Background(), ipc.PageCall{Window: w, Webview: v, ExactLabels: true, Origin: "gouri://localhost"})
		resp := r.HandleRaw(ctx, []byte(`{"id":"1","cmd":"who","windowLabel":"other"}`))
		if !resp.OK || resp.Data != [3]string{w, w, v} {
			t.Errorf("window %q view %q: %+v", w, v, resp)
		}
	}
	if ctx := ipc.WithNativeWindowLabel(nil, ""); !ipc.HasNativeWindowLabel(ctx) || ipc.WindowLabelFromContext(ctx) != "" {
		t.Fatal("registered empty label changed")
	}
	if ipc.HasNativeWindowLabel(ipc.WithWindowLabel(nil, "main")) {
		t.Fatal("client label used as native identity")
	}
}
