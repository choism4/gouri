// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntime

import (
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

var errTest = errors.New("cause")

// native is a native reference that counts its releases.
func native(released *int) NativeRef { return NewNativeRef("object", nil, func() { *released++ }) }

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func pendingWebview(label string) *PendingWebview {
	return must(NewPendingWebview(NewWebviewAttributes(tauriutils.DefaultWebviewUrl()), label))
}

func wantErr(t *testing.T, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

func second[T any](_ T, err error) error { return err }

func elsewhere(f func()) {
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	<-done
}

type testBuilder struct {
	WindowBuilder
	done   bool
	closed *int
}

func (b *testBuilder) Close() {
	if !b.done {
		b.done = true
		*b.closed++
	}
}

func TestPendingOwnership(t *testing.T) {
	builders := 0
	builder := func() WindowBuilder { return &testBuilder{closed: &builders} }
	refs := func() (*PendingWebview, *int) {
		released := new(int)
		a := NewWebviewAttributes(tauriutils.DefaultWebviewUrl())
		a.Environment, a.RelatedView, a.WebviewConfiguration = native(released), native(released), native(released)
		return must(NewPendingWebview(a, "w")), released
	}

	p, released := refs()
	p.Close()
	p.Close()
	if *released != 3 {
		t.Errorf("released %d times", *released)
	}
	wantErr(t, "take after close", second(p.Take()), AlreadyUsedError{"pending webview"})

	p, released = refs()
	p.NavigationHandler = func(*url.URL) bool { return true }
	p.RegisterUriSchemeProtocol("a", nil)
	p.URL = "a://b"
	taken := must(p.Take())
	p.Close()
	if *released != 0 || taken.NavigationHandler == nil || len(taken.UriSchemeProtocols) != 1 || taken.URL != "a://b" || taken.Label != "w" {
		t.Errorf("released %d, %+v", *released, taken)
	}
	if p.WebviewAttributes.Environment.Get() != nil || p.UriSchemeProtocols != nil {
		t.Errorf("the taken value is still in %+v", p)
	}
	wantErr(t, "take twice", second(p.Take()), AlreadyUsedError{"pending webview"})
	taken.Close()
	if *released != 3 {
		t.Errorf("released %d times", *released)
	}

	// SetWebview drops the one before, but not the same one.
	one, releasedOne := refs()
	two, releasedTwo := refs()
	w := must(NewPendingWindow(builder(), "w")).SetWebview(one).SetWebview(one)
	if *releasedOne != 0 {
		t.Errorf("the same webview was released")
	}
	w.SetWebview(two)
	if *releasedOne != 3 || *releasedTwo != 0 {
		t.Errorf("released %d and %d", *releasedOne, *releasedTwo)
	}
	used := must(NewPendingWindow(builder(), "used")).SetWebview(one)
	wantErr(t, "a webview that is closed", second(used.Take()), AlreadyUsedError{"pending webview"})
	if builders != 1 {
		t.Errorf("the builder is closed %d times", builders)
	}
	builders = 0
	inner := must(w.Take())
	wantErr(t, "a webview that went with the window", second(two.Take()), AlreadyUsedError{"pending webview"})
	if w.WindowBuilder != nil || w.Webview != nil {
		t.Errorf("the taken value is still in %+v", w)
	}
	w.Close()
	inner.Close()
	inner.Close()
	if *releasedTwo != 3 {
		t.Errorf("released %d times", *releasedTwo)
	}
	if builders != 1 {
		t.Errorf("the builder is closed %d times", builders)
	}

	// A label that is not valid drops what was given.
	*releasedOne = 0
	a := WebviewAttributes{Environment: native(releasedOne)}
	wantErr(t, "webview label", second(NewPendingWebview(a, "a b")), InvalidWindowLabelError{})
	wantErr(t, "window label", second(NewPendingWindow(builder(), "a b")), InvalidWindowLabelError{})
	if *releasedOne != 1 {
		t.Errorf("released %d times", *releasedOne)
	}
	if builders != 2 {
		t.Errorf("the builder is closed %d times", builders)
	}
	(*PendingWindow)(nil).Close()
	(*PendingWebview)(nil).Close()
}

// TestPendingWebviewTakesEverything fails when a field is added that Take forgets.
func TestPendingWebviewTakesEverything(t *testing.T) {
	p := pendingWebview("w")
	v := reflect.ValueOf(p).Elem()
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.Func {
			f.Set(reflect.MakeFunc(f.Type(), nil))
		}
	}
	p.Extension.ProcessTerminated = func() {}
	taken := reflect.ValueOf(must(p.Take())).Elem()
	for i := range taken.NumField() {
		if taken.Type().Field(i).IsExported() && taken.Field(i).IsZero() {
			t.Errorf("%s is lost", taken.Type().Field(i).Name)
		}
	}
}

func TestChannel(t *testing.T) {
	tx, rx := NewChannel[bool]()
	if _, ok := rx.TryRecv(); ok {
		t.Error("a value in an empty channel")
	}
	elsewhere(func() { _ = tx.Send(false) })
	_ = tx.Send(true)
	for _, want := range []bool{false, true} {
		if v, ok := rx.TryRecv(); v != want || !ok {
			t.Errorf("%v, %v", v, ok)
		}
	}
	_ = tx.Send(true)
	rx.Close()
	rx.Close()
	if _, ok := rx.TryRecv(); ok {
		t.Error("a value after Close")
	}
	wantErr(t, "closed", tx.Send(true), SendError{})
	wantErr(t, "zero", Sender[bool]{}.Send(true), SendError{})
	Receiver[bool]{}.Close()
	if _, ok := (Receiver[bool]{}).TryRecv(); ok {
		t.Error("a value in no channel")
	}
}

func TestDetached(t *testing.T) {
	a := DetachedWindow{ID: 1, Label: "a", Webview: &DetachedWindowWebview{DetachedWebview{Label: "v"}, true}}
	b := a.Clone()
	b.Webview.UseHTTPSScheme = false
	b.ID = 2
	if !a.Webview.UseHTTPSScheme || !a.Equal(b) || a.Equal(DetachedWindow{ID: 1}) {
		t.Errorf("%+v, %+v", a, b)
	}
	if c := (DetachedWindow{Label: "c"}).Clone(); c.Webview != nil || c.Label != "c" {
		t.Errorf("%+v", c)
	}
	v := a.Webview.Clone().Webview.Clone()
	if !v.Equal(DetachedWebview{Label: "v"}) || v.Equal(DetachedWebview{}) {
		t.Errorf("%+v", v)
	}
}

func TestNewWindowFeatures(t *testing.T) {
	size, position := &dpi.LogicalSize{Width: 1}, &dpi.LogicalPosition{X: 2}
	f := NewNewWindowFeatures(size, position, NewWindowOpener{WebView: 3})
	size.Width = 9
	f.Position().X = 9
	if f.Size().Width != 1 || f.Position().X != 2 || f.Opener().WebView != 3 {
		t.Errorf("%+v", f)
	}
	if f = NewNewWindowFeatures(nil, nil, NewWindowOpener{}); f.Size() != nil || f.Position() != nil {
		t.Errorf("%+v", f)
	}
}

func TestAttributesDoNotShare(t *testing.T) {
	base := NewWebviewAttributes(tauriutils.DefaultWebviewUrl()).WithInitializationScript("0")
	base.InitializationScripts = append(make([]InitializationScript, 0, 8), base.InitializationScripts...)
	a, b := base.WithInitializationScript("a"), base.WithInitializationScriptOnAllFrames("b")
	if len(base.InitializationScripts) != 1 || a.InitializationScripts[1].Script != "a" || b.InitializationScripts[1].Script != "b" {
		t.Errorf("%v, %v, %v", base.InitializationScripts, a.InitializationScripts, b.InitializationScripts)
	}
	effects := tauriutils.WindowEffectsConfig{Effects: []tauriutils.WindowEffect{"mica"}, Radius: new(float64)}
	a = base.WithWindowEffects(effects)
	effects.Effects[0], *effects.Radius = "blur", 1
	if a.WindowEffects.Effects[0] != "mica" || *a.WindowEffects.Radius != 0 {
		t.Errorf("%+v", a.WindowEffects)
	}
}

// TestFromConfigPerSystem has the parts of From<&WindowConfig> that the recording, made on macOS,
// does not have.
func TestFromConfigPerSystem(t *testing.T) {
	defer func(old string) { goos = old }(goos)
	config := tauriutils.DefaultWindowConfig()
	config.ScrollBarStyle = tauriutils.ScrollBarStyleFluentOverlay
	config.TrafficLightPosition = &tauriutils.LogicalPosition{X: 1, Y: 2}
	config.LimitNavigationsToAppBoundDomain = true
	config.DisableInputAccessoryView = true
	for _, system := range []string{"windows", "darwin", "linux", "ios", "android"} {
		goos = system
		a := must(WebviewAttributesFromConfig(&config))
		if got := a.ScrollBarStyle == ScrollBarStyleFluentOverlay; got != (system == "windows") {
			t.Errorf("%s: scrollbar %v", system, a.ScrollBarStyle)
		}
		if got := a.TrafficLightPosition == dpi.Position(dpi.LogicalPosition{X: 1, Y: 2}); got != (system == "darwin") {
			t.Errorf("%s: position %v", system, a.TrafficLightPosition)
		}
		if a.LimitNavigationsToAppBoundDomains != (system == "ios") || (a.InputAccessoryViewBuilder != nil) != (system == "ios") {
			t.Errorf("%s: %+v", system, a)
		}
		if a.InputAccessoryViewBuilder != nil && a.InputAccessoryViewBuilder(1) != nil {
			t.Error("there is an accessory view")
		}
	}
	proxy := "no url"
	config.ProxyURL = &proxy
	wantErr(t, "proxy", second(WebviewAttributesFromConfig(&config)), InvalidProxyURLError{})
	wantErr(t, "nil", second(WebviewAttributesFromConfig(nil)), InvalidArgumentError{"the window config is nil"})
}

func TestOnWebviewCreated(t *testing.T) {
	p := pendingWebview("w")
	p.WithOnWebviewCreated(func(c CreationContext) error { return c.Env.(error) })
	wantErr(t, "handler", p.OnWebviewCreated(CreationContext{Env: errTest}), errTest)
}

// TestNativeRef: copies are one reference, whose object is released once, by its owner.
func TestNativeRef(t *testing.T) {
	released := 0
	var queue []func()
	owner := func(f func()) error { queue = append(queue, f); return nil }
	ref := NewNativeRef("object", owner, func() { released++ })
	if ref.Get() != "object" {
		t.Errorf("got %v", ref.Get())
	}
	copied := ref
	copied.Release()
	ref.Release()
	if released != 0 || len(queue) != 1 || ref.Get() != nil || ref.Take() != nil {
		t.Errorf("released %d times without the owner, %d queued, %v", released, len(queue), ref.Get())
	}
	queue[0]()
	if released != 1 {
		t.Errorf("released %d times", released)
	}

	ref = native(&released)
	copied = ref
	if copied.Take() != "object" || ref.Take() != nil {
		t.Error("the object cannot be taken once")
	}
	ref.Release()
	NewNativeRef("object", func(func()) error { return errTest }, func() { released++ }).Release()
	if released != 1 {
		t.Errorf("released %d times", released)
	}
	NativeRef{}.Release()
	if (NativeRef{}).Get() != nil || (NativeRef{}).Take() != nil {
		t.Error("an object in the zero value")
	}
}

// TestNativeRefRace: of any number of users at once exactly one gets the object.
func TestNativeRefRace(t *testing.T) {
	for range 2000 {
		var got atomic.Int32
		ref := NewNativeRef("object", nil, func() { got.Add(1) })
		var all sync.WaitGroup
		for i := range 6 {
			all.Go(func() {
				if i%2 == 0 {
					ref.Release()
				} else if ref.Take() != nil {
					got.Add(1)
				}
			})
		}
		all.Wait()
		if got.Load() != 1 {
			t.Fatalf("%d users got the object", got.Load())
		}
	}
}

func TestDownloadEventSetFileName(t *testing.T) {
	defer func(old string) { goos = old }(goos)
	for _, tc := range []struct{ os, original, name, want string }{
		{"linux", "/Downloads/a.txt", "부록 1.txt", "/Downloads/부록 1.txt"},
		{"linux", "/Downloads/a.txt", "/archive/b.txt", "/archive/b.txt"},
		{"darwin", "/a/../downloads/a.txt", "b.txt", "/a/../downloads/b.txt"},
		{"windows", `C:\Downloads\a.txt`, "b.txt", `C:\Downloads\b.txt`},
		{"windows", `C:\Downloads\a.txt`, `D:\Archive\b.txt`, `D:\Archive\b.txt`},
	} {
		goos = tc.os
		path := tc.original
		event := DownloadEventRequested{Destination: &path}
		event.SetFileName(tc.name)
		if path != tc.want {
			t.Errorf("%s set_file_name(%q, %q) = %q, want %q", tc.os, tc.original, tc.name, path, tc.want)
		}
	}
}
