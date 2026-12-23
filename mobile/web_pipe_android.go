// Process UI looper adapter and K1 fixture. A2 owns the worker looper.
package main

/*
#include <jni.h>
#include <stdint.h>
#include <unistd.h>
int registerWeb(int);
static int sameReceiver(JNIEnv *e,uintptr_t a,uintptr_t b){return (*e)->IsSameObject(e,(jobject)a,(jobject)b);}
*/
import "C"

import (
	"errors"
	"fmt"
	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	"github.com/choism4/gouri/internal/port/wry"
	w "github.com/choism4/gouri/internal/port/wry/android"
	"os"
	"sync"
)

type uiHost struct {
	mu             sync.Mutex
	reader, writer *os.File
}

var ui uiHost
var views = w.NewMainPipe(&ui, "org.example.probe.a3", false)

func setupWeb(e env, r a.Ref) error { return views.AndroidSetup(webEnv{e}, w.Ref(r)) }
func (*uiHost) OnUI() bool          { return C.gettid() == C.getpid() }
func (*uiHost) WithEnv(fn func(w.Env) error) error {
	return withEnv(javaVM.Load(), func(e env, _ bool) error { return fn(webEnv{e}) })
}
func (h *uiHost) start() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.OnUI() || h.reader != nil {
		return errors.New("unexpected web pipe registration")
	}
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	if C.registerWeb(C.int(r.Fd())) != 1 {
		return errors.Join(errors.New("register web pipe failed"), r.Close(), w.Close())
	}
	h.reader, h.writer = r, w
	return nil
}
func (h *uiHost) Wake() error {
	h.mu.Lock()
	writer := h.writer
	h.mu.Unlock()
	if writer == nil {
		return w.ErrGone
	}
	_, err := writer.Write([]byte{1})
	return err
}

//export WebReady
func WebReady() C.int {
	status := protect(func() error {
		var buf [1]byte
		if _, err := ui.reader.Read(buf[:]); err != nil {
			return err
		}
		return views.Recv()
	})
	if status != 0 {
		// Returning zero from the NDK callback unregisters the descriptor.
		// Also unwind after a panic recovered at the Go callback boundary.
		protect(func() error {
			cleanup := ui.WithEnv(func(e w.Env) error { views.Shutdown(e); return nil })
			ui.mu.Lock()
			defer ui.mu.Unlock()
			return errors.Join(cleanup, ui.reader.Close(), ui.writer.Close())
		})
	}
	return status
}

//export WebDestroy
func WebDestroy(raw *C.JNIEnv, activity, id C.uintptr_t) C.int {
	return protect(func() error {
		e := webEnv{env{raw}}
		return e.frame(func() error {
			key, err := e.Call(w.Ref(activity), "getId", "()I")
			if err != nil {
				return err
			}
			changing, err := e.Call(w.Ref(activity), "isChangingConfigurations", "()Z")
			if err != nil {
				return err
			}
			if err = views.DestroyMatched(w.ActivityID(key.Int), e.stringValue(a.Ref(id)), changing.Int != 0, func(global w.Ref) bool { return C.sameReceiver(raw, C.uintptr_t(global), activity) != 0 }); err != nil {
				if errors.Is(err, w.ErrGone) {
					return nil
				}
				return err
			}
			if changing.Int == 0 {
				return views.Dispatch(func(w.Context) {
					logLine("A3", fmt.Sprintf("globals-%d", globals.Load()))
				})
			}
			return nil
		})
	})
}

// Called on a worker after K1's first-activity hook has registered the pipe.
func buildView(id a.ActivityID) {
	protect(func() error {
		page := "<h1>Android WebView</h1>"
		manager := w.WindowHandle(func(e w.Env) (w.Ref, error) { return webRef(glue.ActivityWindowManager(e.(webEnv).env, id)) })
		_, err := views.New(manager, &wry.WebViewAttributes{HTML: &page}, &wry.PlatformSpecificWebViewAttributes{OnWebViewCreated: func(any) error {
			logLine("A3", "created")
			go func() {
				protect(func() error {
					version, err := views.WebViewVersion()
					if err != nil {
						return err
					}
					if version == "" {
						return errors.New("empty version")
					}
					return views.ForActivity(w.ActivityID(id), func(c w.Context) {
						if !ui.OnUI() || c.WebView == 0 {
							return
						}
						if _, err := c.Env.Call(c.Activity, "stepForTest", "()V"); err == nil {
							logLine("A3", "ui-ok")
						} else {
							logLine("A3", err.Error())
						}
					})
				})
			}()
			return nil
		}})
		return err
	})
}
