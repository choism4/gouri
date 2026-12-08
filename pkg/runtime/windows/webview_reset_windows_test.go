package windows

import (
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

// Plugins with per-webview state (fetch rids) rely on the runtime to say when
// a webview starts a new page or goes away, with or without a host
// PageLoad callback.
func TestWebviewResetListenersFollowPageLoadAndRemoveWindow(t *testing.T) {
	a := &App{}
	if cb := a.getOnPageLoad(); cb != nil {
		t.Fatal("no host callback and no listeners should leave page load unobserved")
	}
	var got []string
	a.AddWebviewResetListener(func(label string) { got = append(got, label) })
	cb := a.getOnPageLoad()
	if cb == nil {
		t.Fatal("a reset listener must observe page loads without a host callback")
	}
	cb(core.PageLoadEvent{WindowLabel: "main", Event: core.PageLoadFinished})
	cb(core.PageLoadEvent{WindowLabel: "main", Event: core.PageLoadStarted})
	var host []core.PageLoadEventType
	a.onPageLoad = func(ev core.PageLoadEvent) { host = append(host, ev.Event) }
	a.getOnPageLoad()(core.PageLoadEvent{WindowLabel: "other", Event: core.PageLoadStarted})
	if len(host) != 1 {
		t.Fatalf("host callback ran %d times, want 1", len(host))
	}
	w := &Window{id: "gone"}
	a.windows = append(a.windows, w)
	if n := a.removeWindow(w); n != 0 {
		t.Fatalf("removeWindow left %d windows", n)
	}
	if want := []string{"main", "other", "gone"}; len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("resets = %v, want %v", got, want)
	}
}
