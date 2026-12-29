//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
)

func TestChildWebviewURL(t *testing.T) {
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	_, err = tauri.NewWindowBuilder(app.Handle(), "frame").Build()
	if err != nil {
		t.Fatal(err)
	}
	w, ok := (appHandle{app.Handle()}).GetWindow("frame")
	if !ok {
		t.Fatal("missing frame")
	}
	targets := []WebviewURL{
		{Kind: WebviewURLExternal, Value: "about:blank#pane"},
		{Kind: WebviewURLCustomProtocol, Value: "https://example.test/page"},
		{Kind: WebviewURLApp, Value: "folder/view.html"},
	}
	for i, target := range targets {
		label := []string{"blank", "external", "asset"}[i]
		b := NewWebviewBuilderWithURL(label, target)
		if b.target != target {
			t.Fatalf("variant changed from %#v to %#v", target, b.target)
		}
		v, err := b.Build(w, LogicalPosition{}, LogicalSize{Width: 160, Height: 240})
		if err != nil {
			t.Fatal(err)
		}
		want := target.Value
		if target.Kind == WebviewURLApp {
			want = desktopadapter.TauriOrigin(runtime.GOOS, false) + "/folder/view.html"
		}
		if got, err := v.URL(); err != nil || got != want {
			t.Errorf("%s URL = %q, %v, want %q", label, got, err, want)
		}
	}
	for _, target := range []WebviewURL{
		{Kind: WebviewURLExternal, Value: "relative"},
		{Kind: WebviewURLCustomProtocol, Value: "/preview.html"},
		{Kind: WebviewURLKind(-1), Value: "about:blank"},
	} {
		if _, err := NewWebviewBuilderWithURL("invalid", target).Build(w, LogicalPosition{}, LogicalSize{Width: 160, Height: 240}); err == nil {
			t.Errorf("accepted %#v", target)
		}
	}
}
