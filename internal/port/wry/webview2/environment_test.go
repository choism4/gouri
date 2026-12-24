// SPDX-License-Identifier: Apache-2.0 OR MIT

package webview2

import (
	"testing"

	"github.com/choism4/gouri/internal/port/wry"
)

// sceneBackend is a wry.WebViewBackend on the fakes of a scene.
type sceneBackend struct{ host Host }

func (b sceneBackend) New(window wry.HasWindowHandle, a *wry.WebViewAttributes, p *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	w, err := New(b.host, window, *a, *p)
	if err == nil {
		err = w.Close()
	}
	return nil, err
}
func (b sceneBackend) NewAsChild(window wry.HasWindowHandle, a *wry.WebViewAttributes, p *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return b.New(window, a, p)
}
func (sceneBackend) WebViewVersion() (string, error) { return "", nil }

type noWindow struct{}

func (noWindow) WindowHandle() (any, error) { return nil, nil }

// The environment moves from the caller to the builder and on to the web view. What the caller
// kept for itself is all that is left.
func TestEnvironmentOfTheBuilder(t *testing.T) {
	s := newScene(false)
	environment := func(name string) (*fakeEnvironment, Owned[Environment]) {
		e := &fakeEnvironment{newObject(s.sys, name)}
		return e, Own[Environment](e)
	}
	replaced, first := environment("Replaced")
	given, second := environment("Given")
	mine := second.Clone()
	b := wry.NewWebViewBuilder().WithEnvironment(first).WithEnvironment(second).WithEnvironment(second)
	equal(t, "references of the replaced one", replaced.refs, 0)
	equal(t, "references before", given.refs, 2)
	_, err := b.BuildWith(sceneBackend{s.host}, fakeHandle{raw: s.parent})
	equal(t, "error", err, nil)
	equal(t, "references after", given.refs, 1)
	equal(t, "environments made", s.sys.count["CreateCoreWebView2EnvironmentWithOptions"], 0)

	if _, err := wry.NewWebViewBuilder().WithEnvironment(mine.Clone()).BuildWith(sceneBackend{s.host}, noWindow{}); err == nil {
		t.Error("a web view without a window")
	}
	wry.NewWebViewBuilder().WithEnvironment(mine.Clone()).Close()
	if _, err := wry.NewWebViewBuilder().WithEnvironment(mine.Clone()).BuildWith(nil, fakeHandle{raw: s.parent}); err == nil {
		t.Error("a web view without a backend")
	}
	equal(t, "references at the end", given.refs, 1)
	mine.Release()
	s.sys.checkReleased(t)
}
