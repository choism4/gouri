//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

type fakeFilterSource struct {
	gotName    string
	gotPayload any
	gotFilter  func(EventTarget) bool
}

func (f *fakeFilterSource) Emit(string, any) error { return nil }
func (f *fakeFilterSource) EmitFilter(name string, payload any, filter func(EventTarget) bool) error {
	f.gotName = name
	f.gotPayload = payload
	f.gotFilter = filter
	return nil
}

type unstartedApp struct{}

func (unstartedApp) Emit(string, any) error { return nil }
func (unstartedApp) TauriHandle() any       { return (*tauri.AppHandle)(nil) }

func TestEmitFilter(t *testing.T) {
	if err := EmitFilter(nil, "ev", "x", nil); err == nil {
		t.Fatal("expected error for nil source")
	}
	if err := EmitFilter(unstartedApp{}, "ev", "x", nil); err == nil {
		t.Fatal("expected error for unstarted app")
	}

	fake := &fakeFilterSource{}
	want := func(tgt EventTarget) bool { return tgt.Kind == TargetWebviewWindow && tgt.Label == "main" }
	if err := EmitFilter(fake, "open-file", "/a", want); err != nil {
		t.Fatalf("EmitFilter fake: %v", err)
	}
	if fake.gotName != "open-file" || fake.gotPayload != "/a" || !fake.gotFilter(EventTarget{Kind: TargetWebviewWindow, Label: "main"}) || fake.gotFilter(EventTarget{Kind: TargetWindow, Label: "main"}) {
		t.Fatalf("unexpected EmitFilter dispatch: name=%q payload=%v", fake.gotName, fake.gotPayload)
	}

	// Real tauri.AppHandle path: delivers only to targets accepted by filter; nil broadcasts.
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatalf("build app: %v", err)
	}
	h := app.Handle()
	wv, err := tauri.NewWebviewWindowBuilder(h, "main", tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlApp, Value: "index.html"}).Build()
	if err != nil {
		t.Fatalf("build main window: %v", err)
	}
	var gotApp, gotWin []string
	if _, err := h.Listen("ev", func(e Event) { gotApp = append(gotApp, e.Payload()) }); err != nil {
		t.Fatal(err)
	}
	if _, err := wv.Listen("ev", func(e Event) { gotWin = append(gotWin, e.Payload()) }); err != nil {
		t.Fatal(err)
	}
	if err := EmitFilter(h, "ev", "only-app", func(tgt EventTarget) bool { return tgt.Kind == TargetApp }); err != nil {
		t.Fatalf("EmitFilter handle: %v", err)
	}
	if len(gotApp) != 1 || gotApp[0] != `"only-app"` || len(gotWin) != 0 {
		t.Fatalf("filtered delivery mismatch: app=%v win=%v", gotApp, gotWin)
	}
	if err := EmitFilter(h, "ev", "all", nil); err != nil {
		t.Fatalf("EmitFilter nil broadcast: %v", err)
	}
	if len(gotApp) != 2 || len(gotWin) != 1 || gotWin[0] != `"all"` {
		t.Fatalf("nil-filter broadcast mismatch: app=%v win=%v", gotApp, gotWin)
	}
}
