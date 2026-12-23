// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/wry"
)

// contractType makes a runtime with a fake system of its own each time.
type contractType struct{ os OS }

func (c contractType) kind() Type { return Type{System: newFakeSystem(c.os), Devtools: true} }

func (c contractType) New(args tauriruntime.RuntimeInitArgs) (tauriruntime.Runtime, error) {
	return c.kind().New(args)
}
func (c contractType) NewAnyThread(args tauriruntime.RuntimeInitArgs) (tauriruntime.Runtime, error) {
	return c.kind().NewAnyThread(args)
}

// The builders do not belong to one runtime.
func (c contractType) NewWindowBuilder() tauriruntime.WindowBuilder {
	return c.kind().NewWindowBuilder()
}
func (c contractType) NewWindowBuilderWithConfig(config *tauriutils.WindowConfig) tauriruntime.WindowBuilder {
	return c.kind().NewWindowBuilderWithConfig(config)
}

// TestContract runs the rules of tauriruntime against the runtime of this package.
func TestContract(t *testing.T) {
	for os, goos := range map[OS]string{OSMacOS: "darwin", OSWindows: "windows", OSLinux: "linux", OSIOS: "ios", OSAndroid: "android"} {
		subject := runtimetest.Subject{
			Type: contractType{os},
			GOOS: goos,
			Queued: func(r tauriruntime.Runtime) int {
				q := r.(*Wry).context.Proxy.queue
				q.mu.Lock()
				defer q.mu.Unlock()
				return len(q.queued)
			},
			SendWebviewEvent: func(r tauriruntime.Runtime, v tauriruntime.DetachedWebview) {
				w := r.(*Wry)
				d := v.Dispatcher.(WryWebviewDispatcher)
				for _, window := range w.context.mainThread.windows.windows {
					for _, view := range window.webviews {
						if view.id == d.webviewID {
							fake := w.context.system.(*fakeSystem).webview(view.WebView)
							fake.attributes.DragDropHandler(wry.DragDropLeave{})
						}
					}
				}
			},
		}
		subject.RealObjects = os == OSWindows // the webview takes the environment over
		if !os.desktop() {
			subject.Turn = func(r tauriruntime.Runtime, callback func(tauriruntime.RunEvent)) error {
				w := r.(*Wry)
				w.context.system.(*fakeSystem).loop.run(w.context.eventHandler(callback, true))
				return nil
			}
		}
		t.Run(goos, func(t *testing.T) { runtimetest.Check(t, subject) })
	}
}
