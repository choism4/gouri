// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
)

// countedObject is a native object of the opener, with the references that are made of it.
type countedObject struct {
	t      *testing.T
	thread uint64
	refs   []*countedRef
}

type countedRef struct {
	object   *countedObject
	released int
}

func (r *countedRef) Release() {
	if thread := goroutine(); thread != r.object.thread {
		r.object.t.Errorf("released on thread %d, not %d", thread, r.object.thread)
	}
	r.released++
}

type lentObject struct {
	*countedObject
	lending *Lending
}

func (o lentObject) CloneNativeRef() tauriruntime.NativeRef {
	return o.lending.Clone(func() (any, func()) {
		ref := &countedRef{object: o.countedObject}
		o.refs = append(o.refs, ref)
		return ref, ref.Release
	})
}

type cloner interface{ CloneNativeRef() tauriruntime.NativeRef }

// opened runs handler as that of a page which opens a window, and returns the object of its opener.
func opened(t *testing.T, s *fakeSystem, r *Wry, handler func(opener cloner)) *countedObject {
	t.Helper()
	object := &countedObject{t: t, thread: goroutine()}
	w := pendingWindow(t, s, "opener", true)
	called := false
	w.Webview.NewWindowHandler = func(_ *url.URL, features tauriruntime.NewWindowFeatures) tauriruntime.NewWindowResponse {
		called = true
		if s.os == OSWindows {
			handler(features.Opener().Environment.(cloner))
		} else if s.os == OSLinux {
			handler(features.Opener().WebView.(cloner))
		} else {
			handler(features.Opener().TargetConfiguration.(cloner))
		}
		return tauriruntime.NewWindowResponseDeny{}
	}
	if _, err := r.CreateWindow(w, nil); err != nil {
		t.Fatal(err)
	}
	opener := wry.NewWindowOpener{TargetConfiguration: object}
	if s.os == OSWindows {
		opener = wry.NewWindowOpener{Environment: object}
	} else if s.os == OSLinux {
		opener = wry.NewWindowOpener{WebView: object}
	}
	s.webviews[len(s.webviews)-1].attributes.NewWindowReqHandler("https://a.b/", wry.NewWindowFeatures{Opener: opener})
	if !called {
		t.Fatal("the handler is not called")
	}
	return object
}

func onOpeners(t *testing.T, f func(t *testing.T, s *fakeSystem, r *Wry)) {
	for name, os := range map[string]OS{"macOS": OSMacOS, "Windows": OSWindows, "Linux": OSLinux} {
		t.Run(name, func(t *testing.T) {
			s := newFakeSystem(os)
			r := newRuntime(t, s)
			defer r.Close()
			f(t, s, r)
		})
	}
}

// A clone that is kept after the call is the reference that wry gets for a later window.
func TestOpenerForALaterWindow(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onOpeners(t, func(t *testing.T, s *fakeSystem, r *Wry) {
		var kept, unused tauriruntime.NativeRef
		object := opened(t, s, r, func(opener cloner) { kept, unused = opener.CloneNativeRef(), opener.CloneNativeRef() })
		if len(object.refs) != 2 || object.refs[0].released+object.refs[1].released != 0 {
			t.Fatalf("%d references", len(object.refs))
		}
		w := pendingWindow(t, s, "later", true)
		attributes := &w.Webview.WebviewAttributes
		if s.os == OSWindows {
			attributes.Environment = kept
		} else if s.os == OSLinux {
			attributes.RelatedView = kept
		} else {
			attributes.WebviewConfiguration = kept
		}
		if _, err := r.CreateWindow(w, nil); err != nil {
			t.Fatal(err)
		}
		platform := s.webviews[len(s.webviews)-1].platform
		given := platform.WebViewConfiguration
		if s.os == OSWindows {
			given = platform.Environment
		} else if s.os == OSLinux {
			given = platform.RelatedView
		}
		if given != any(object.refs[0]) {
			t.Fatalf("wry got %v", given)
		}
		if s.os == OSLinux {
			// WebKitGTK borrows the view until the create call returns.
			if object.refs[0].released != 1 {
				t.Errorf("related view released %d times after build", object.refs[0].released)
			}
		} else {
			given.(*countedRef).Release() // the other backends take ownership
		}
		kept.Release()
		unused.Release()
		unused.Release()
		for i, ref := range object.refs {
			if ref.released != 1 {
				t.Errorf("reference %d is released %d times", i, ref.released)
			}
		}
	})
}

// A reference that another thread releases goes back to the main thread, there once.
func TestOpenerReleasedElsewhere(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onOpeners(t, func(t *testing.T, s *fakeSystem, r *Wry) {
		var kept tauriruntime.NativeRef
		object := opened(t, s, r, func(opener cloner) { kept = opener.CloneNativeRef() })
		done := make(chan struct{})
		go func() { defer close(done); kept.Release(); kept.Release() }()
		<-done
		if n := object.refs[0].released; n != 0 {
			t.Errorf("released %d times before the main thread ran", n)
		}
		r.Close()
		if n := object.refs[0].released; n != 1 {
			t.Errorf("released %d times", n)
		}
	})
}

// After the call and on another thread nobody touches the object, and the reference is empty.
func TestOpenerOnlyInsideTheCall(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onOpeners(t, func(t *testing.T, s *fakeSystem, r *Wry) {
		var late cloner
		object := opened(t, s, r, func(opener cloner) {
			late = opener
			done := make(chan tauriruntime.NativeRef)
			go func() { runtime.LockOSThread(); done <- opener.CloneNativeRef() }()
			if ref := <-done; ref.Get() != nil {
				t.Error("a reference for another thread")
			}
		})
		if ref := late.CloneNativeRef(); ref.Get() != nil {
			t.Error("a reference after the call")
		}
		if len(object.refs) != 0 {
			t.Errorf("%d references", len(object.refs))
		}
	})
}

// A handler that panics ends the loan too.
func TestOpenerAfterAPanic(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onOpeners(t, func(t *testing.T, s *fakeSystem, r *Wry) {
		var late cloner
		var object *countedObject
		func() {
			defer func() { _ = recover() }()
			object = opened(t, s, r, func(opener cloner) { late = opener; panic("application") })
		}()
		if late == nil || object != nil || late.CloneNativeRef().Get() != nil {
			t.Error("the loan goes on after a panic")
		}
	})
}
