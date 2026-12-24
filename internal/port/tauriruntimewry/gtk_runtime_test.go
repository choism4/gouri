// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriruntimewry

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/wry"
)

type testGTKView struct {
	wry.InnerWebView
	refs int
}
type testGTKRef struct{ v *testGTKView }

func (v *testGTKView) RawWebView() any          { v.refs++; return &testGTKRef{v} }
func (v *testGTKView) ReparentWidget(any) error { return nil }
func (r *testGTKRef) Get() uintptr              { return 11 }
func (r *testGTKRef) Release()                  { r.v.refs-- }

func TestGTKResizeSignals(t *testing.T) {
	var calls []string
	type signal = func(uintptr, unsafe.Pointer) int32
	signals := map[string]signal{}
	top := uintptr(32)
	x, y := -93.25, 41.9
	button := uint32(1)
	typ := int32(37)
	device := uintptr(81)
	var max, decorated int32
	resizable, hasRoot, isWindow := int32(1), int32(1), int32(1)
	viewWindow := uintptr(41)
	g := &gtkRuntime{
		addEvents: func(v uintptr, mask int32) { calls = append(calls, fmt.Sprintf("events %d %x", v, mask)) },
		connect: func(v uintptr, name string, fn signal) uintptr {
			if v != 11 {
				t.Fatal(v)
			}
			calls = append(calls, name)
			signals[name] = fn
			return 1
		},
		toplevel: func(v uintptr) uintptr {
			if v != 11 {
				t.Fatal(v)
			}
			return top
		},
		windowType: func() uintptr { return 2 },
		isA: func(v, kind uintptr) int32 {
			if v != top || kind != 2 {
				t.Fatal(v, kind)
			}
			return isWindow
		},
		decorated: func(uintptr) int32 { return decorated }, resizable: func(uintptr) int32 { return resizable }, maximized: func(uintptr) int32 { return max },
		window: func(v uintptr) uintptr {
			if v == 11 {
				return viewWindow
			}
			return v + 100
		},
		scale: func(uintptr) int32 { return 2 }, width: func(uintptr) int32 { return 500 }, height: func(uintptr) int32 { return 400 },
		position: func(win uintptr, a, b *int32) {
			if win != top+100 {
				t.Fatal(win)
			}
			*a, *b = -100, 40
		},
		root:      func(_ unsafe.Pointer, a, b *float64) int32 { *a, *b = x, y; return hasRoot },
		button:    func(_ unsafe.Pointer, b *uint32) int32 { *b = button; return 1 },
		time:      func(unsafe.Pointer) uint32 { return 4096 },
		eventType: func(unsafe.Pointer) int32 { return typ },
		device:    func(unsafe.Pointer) uintptr { return device },
		display: func(v uintptr) uintptr {
			if v != 41 {
				t.Fatal(v)
			}
			return 99
		},
		cursor: func(d uintptr, c gdkCursorType) uintptr {
			calls = append(calls, fmt.Sprint("cursor ", d, c))
			return 88
		},
		setCursor: func(v, c uintptr) { calls = append(calls, fmt.Sprint("set ", v, c)) },
		unref:     func(o uintptr) { calls = append(calls, fmt.Sprint("unref ", o)) },
		drag: func(w uintptr, e gdkWindowEdge, b, x, y int32, time uint32) {
			calls = append(calls, fmt.Sprint("drag ", w, e, b, x, y, time))
		},
		dragDevice: func(w uintptr, e gdkWindowEdge, d uintptr, b, x, y int32, time uint32) {
			calls = append(calls, fmt.Sprint("touch ", w, e, d, b, x, y, time))
		},
	}
	v := &testGTKView{}
	s := &systemLinux{gtk: g}
	s.ResizeHandler().AttachWebview(wry.NewWebView(v))
	if v.refs != 0 || !slices.Equal(calls, []string{"events 11 400124", "motion-notify-event", "button-press-event", "touch-event"}) {
		t.Fatal(v.refs, calls)
	}
	motion, press, touch := signals[calls[1]], signals[calls[2]], signals[calls[3]]
	calls = nil
	if motion(11, nil) != 1 || press(11, nil) != 1 {
		t.Fatal("lost event")
	}
	top = 45 // reparent to a different window between signals
	if touch(11, nil) != 0 {
		t.Fatal("touch was consumed")
	}
	if !slices.Equal(calls, []string{"cursor 99 134", "set 41 88", "unref 88", "drag 132 0 1 -93 41 4096", "touch 145 0 81 0 -93 41 4096"}) {
		t.Fatal(calls)
	}
	calls = nil
	for _, p := range []*int32{&max, &decorated, &resizable, &hasRoot, &isWindow} {
		*p = 1 - *p
		if motion(11, nil) != 0 || press(11, nil) != 0 || touch(11, nil) != 0 {
			t.Fatal("claimed event")
		}
		*p = 1 - *p
	}
	viewWindow = 0
	button = 3
	typ = 38
	if motion(11, nil) != 0 || press(11, nil) != 0 || touch(11, nil) != 0 {
		t.Fatal("claimed event")
	}
	typ = 37
	device = 0
	touch(11, nil)
	viewWindow = 41
	button = 1
	device = 81
	x, y = 100, 200
	if motion(11, nil) != 0 || press(11, nil) != 0 || touch(11, nil) != 0 || len(calls) > 0 {
		t.Fatal(calls)
	}
	top = 0
	if motion(11, nil) != 0 || press(11, nil) != 0 || touch(11, nil) != 0 || len(calls) > 0 {
		t.Fatal(calls)
	}
}

func TestGTKRuntimeOptionsAndReferences(t *testing.T) {
	id := "org.example.probe"
	opts := gtkBuilder(EventLoopOptions{AppID: &id, AnyThread: true})
	id = "changed"
	a := reflect.ValueOf(opts.PlatformSpecific)
	if !a.FieldByName("AnyThread").Bool() || a.FieldByName("AppID").Elem().String() != "org.example.probe" {
		t.Fatal(a)
	}
	var held int
	g := &gtkRuntime{ref: func(p uintptr) uintptr { held++; return p }, unref: func(p uintptr) {
		if p != 23 {
			t.Fatal(p)
		}
		held--
	}}
	s := &systemLinux{gtk: g}
	for _, cfg := range []*tauriutils.WindowConfig{nil, {}} {
		b := newWindowBuilderWithConfig(s, cfg).SkipTaskbar(true).(WindowBuilderWrapper)
		p := reflect.ValueOf(s.BuilderAttributes(b.inner.Platform))
		if !p.FieldByName("DefaultVBox").Bool() || !p.FieldByName("SkipTaskbar").Bool() || p.FieldByName("CursorMoved").Bool() != (cfg == nil) {
			t.Fatal(p)
		}
		b.Close()
	}
	r := ownedGTK(s, uintptr(23)).(*GTKReference)
	duplicate := *r
	if held != 1 || r.Get() != 23 {
		t.Fatal(held)
	}
	r.Release()
	duplicate.Release()
	if held != 0 || duplicate.Get() != 0 {
		t.Fatal(held)
	}
	v := &testGTKView{}
	w := wry.NewWebView(v)
	p, release := s.Webview(nil, w)
	if p != uintptr(11) || v.refs != 1 {
		t.Fatal(p, v.refs)
	}
	release()
	owned, err := s.NewWindowWebview(w)
	if err != nil || v.refs != 1 {
		t.Fatal(err, v.refs)
	}
	owned.(ownedWebkit).Release()
	if v.refs != 0 {
		t.Fatal(v.refs)
	}
}

func TestGTKBuilderCopy(t *testing.T) {
	s := &gtkTestBuilder{fakeSystem: newFakeSystem(OSLinux)}
	b := newWindowBuilder(s).TransientFor(uintptr(9))
	b, err := b.Icon(tauriruntime.Icon{RGBA: make([]byte, 4), Width: 1, Height: 1})
	if err != nil || s.held != 1 {
		t.Fatalf("icon replacement lost parent: %v, held %d", err, s.held)
	}
	other := b.Clone()
	b = b.TransientFor(uintptr(10))
	if s.held != 2 {
		t.Fatal(s.held)
	}
	b.Close()
	b.Close()
	if s.held != 1 || other.(WindowBuilderWrapper).inner.Platform.TransientFor.(*gtkTestParent).closed {
		t.Fatal("clone lost parent")
	}
	other.Close()
	if s.held != 0 {
		t.Fatal(s.held)
	}
}

type gtkTestContext struct {
	wry.WebContextImpl
	wry.WebContextFactory
	closes int
}

func (c *gtkTestContext) New(*string) wry.WebContextImpl { return c }
func (c *gtkTestContext) Close() error                   { c.closes++; return nil }

func TestGTKContextLifetime(t *testing.T) {
	impl := &gtkTestContext{}
	c := &Context{system: newFakeSystem(OSLinux)}
	c.mainThread.windows = &windowsStore{}
	c.mainThread.WebContext = &WebContextStore{contexts: map[webContextKey]*WebContext{
		{}: {Inner: wry.NewWebContextWithFactory(nil, impl)},
	}}
	c.drop()
	c.drop()
	if impl.closes != 1 {
		t.Fatal(impl.closes)
	}
}

func TestGTKUnavailableWebKit(t *testing.T) {
	// A missing WebKit installation does not make the GTK loop unusable.
	// Every WebViewBackend / WebViewGTKBackend method must return webKitErr
	// instead of falling through to an unloaded backend.
	backend := fakeWebviews{newFakeSystem(OSLinux)}
	wantErr := fmt.Errorf("no library")
	s := &systemLinux{backend: backend, webKitErr: wantErr}
	wv := s.Webviews()
	if _, err := wv.WebViewVersion(); err != wantErr {
		t.Fatalf("WebViewVersion() err = %v, want %v", err, wantErr)
	}
	if _, err := wv.New(nil, nil, nil); err != wantErr {
		t.Fatalf("New() err = %v, want %v", err, wantErr)
	}
	if _, err := wv.NewAsChild(nil, nil, nil); err != wantErr {
		t.Fatalf("NewAsChild() err = %v, want %v", err, wantErr)
	}
	gtkBackend, ok := wv.(wry.WebViewGTKBackend)
	if !ok {
		t.Fatal("unavailable webview backend does not implement WebViewGTKBackend")
	}
	if _, err := gtkBackend.NewGTK(nil, nil, nil); err != wantErr {
		t.Fatalf("NewGTK() err = %v, want %v", err, wantErr)
	}
	s.webKitErr = nil
	if v, err := s.Webviews().WebViewVersion(); err != nil || v != "1" {
		t.Fatal(v, err)
	}
}
