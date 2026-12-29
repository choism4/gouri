//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

func TestWebviewWindowDocument(t *testing.T) {
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	pair, err := tauri.NewWebviewWindowBuilder(app.Handle(), "editor", tauriutils.DefaultWebviewUrl()).
		OnNavigation(func(u *url.URL) bool { return u.String() != "https://example.com/blocked" }).Build()
	if err != nil {
		t.Fatal(err)
	}
	h := appHandle{app.Handle()}
	w, ok := h.GetWebviewWindow("editor")
	if !ok {
		t.Fatal("missing editor window")
	}
	v, ok := h.GetWebview("editor")
	if !ok {
		t.Fatal("missing editor webview")
	}

	if err := w.Navigate("relative.html"); err == nil {
		t.Fatal("accepted relative URL")
	}
	if err := w.Navigate("tauri://localhost#문서 2"); err != nil {
		t.Fatal(err)
	}
	if got, err := v.URL(); err != nil || got != "tauri://localhost#%EB%AC%B8%EC%84%9C%202" {
		t.Fatal(got, err)
	}
	if err := v.Navigate("https://example.com/ok"); err != nil {
		t.Fatal(err)
	}
	if err := w.Navigate("https://example.com/blocked"); err != nil {
		t.Fatal(err)
	}
	if got, err := w.URL(); err != nil || got != "https://example.com/ok" {
		t.Fatal(got, err)
	}
	var result string
	if err := w.EvalWithCallback("null", func(s string) { result = s }); err != nil || result != "null" {
		t.Fatalf("callback result %q, error %v", result, err)
	}
	if err := w.EvalWithCallback("1", nil); err == nil {
		t.Fatal("accepted a missing callback")
	}
	if err := w.Print(); err != nil {
		t.Fatal(err)
	}
	if err := pair.SetCookie(rt.Cookie{Name: "test", Value: "value"}); err != nil {
		t.Fatal(err)
	}
	if err := w.ClearAllBrowsingData(); err != nil {
		t.Fatal(err)
	}
	if got, err := pair.Cookies(); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	if err := v.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := w.URL(); err == nil || got != "" {
		t.Fatalf("closed webview returned %q, %v", got, err)
	}
}
