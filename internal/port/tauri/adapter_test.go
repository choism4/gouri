// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The lifecycle of internal/desktopadapter on the real application, manager and tauriruntimewry of
// the port, down to an event loop in memory. These tests are here because the port has no window
// constructors and core plugins yet, and only a test of this package can stand in for them.

package tauri_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopcontract"
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// desk is an application on a memorySystem and what happened to it.
type desk struct {
	t      *testing.T
	system *memorySystem
	hooks  desktopadapter.Callbacks // changed before the application is made
	*desktopadapter.App

	mu     sync.Mutex
	events []string
	log    bytes.Buffer
	handle *tauri.AppHandle
}

func (d *desk) note(format string, args ...any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.events = append(d.events, fmt.Sprintf(format, args...))
}

func (d *desk) want(events ...string) {
	d.t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	if !slices.Equal(d.events, events) {
		d.t.Errorf("got  %q\nwant %q", d.events, events)
	}
	d.events = nil
}

func (d *desk) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.log.Write(p)
}

func (d *desk) logged(message string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return strings.Count(d.log.String(), message)
}

// onEach runs test on the fake of every desktop system. A test that hangs ends with all stacks.
func onEach(t *testing.T, change func(*desk, *desktopadapter.Options), test func(*desk)) {
	for name, os := range map[string]wryrt.OS{"macOS": wryrt.OSMacOS, "Windows": wryrt.OSWindows, "Linux": wryrt.OSLinux} {
		t.Run(name, func(t *testing.T) {
			stuck := time.AfterFunc(30*time.Second, func() {
				stacks := make([]byte, 1<<20)
				panic("the test hangs\n" + string(stacks[:runtime.Stack(stacks, true)]))
			})
			defer stuck.Stop()
			desktopowner.ReleaseForTest(t)
			d := &desk{t: t, system: newMemorySystem(os)}
			app, err := desktopadapter.New(func() (desktopadapter.Options, error) {
				o := desktopadapter.Options{
					Settings: desktopadapter.Settings{GOOS: runtime.GOOS},
					Logger:   slog.New(slog.NewTextHandler(d, nil)),
					Runtime:  wryrt.Type{System: d.system},
					Thread:   func() (uint64, bool) { id := goroutine(); return id, id == d.system.owner },
					Builder:  tauri.HeadlessBuilder,
					Windows: func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
						d.handle = h
						made, err := tauri.HeadlessWindow(h, w.Config)
						if err == nil {
							d.note("new %s", w.Config.Label)
						}
						return made, err
					},
				}
				d.hooks.OnDestroyed = func(label string) { d.note("destroyed %s", label) }
				if change != nil {
					change(d, &o)
				}
				if o.Hooks == nil {
					o.Hooks = desktopadapter.NewHooks(d.hooks)
				}
				return o, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			d.App = app
			test(d)
		})
	}
}

func (d *desk) run(want error) {
	d.t.Helper()
	if err := d.Run(); !errors.Is(err, want) || (err == nil) != (want == nil) {
		d.t.Errorf("Run: %v, want %v", err, want)
	}
	d.note("returned")
}

func (d *desk) create(label string) *desktopadapter.NativeWindow {
	d.t.Helper()
	w, err := d.CreateWindow(core.WindowOptions{Label: label})
	if err != nil {
		panic(err) // also from other goroutines
	}
	return w
}

func (d *desk) configure(labels ...string) {
	d.t.Helper()
	cfg := core.Config{ProductName: "Demo", Identifier: "org.example.demo"}
	for _, label := range labels {
		cfg.App.Windows = append(cfg.App.Windows, core.WindowOptions{Label: label})
	}
	if err := d.Configure(cfg); err != nil {
		d.t.Fatal(err)
	}
}

func (d *desk) running() {
	d.t.Helper()
	if err := d.Call(func() {}); err != nil {
		d.t.Error(err)
	}
}

func (d *desk) ended() {
	d.t.Helper()
	d.stopped()
	elsewhere := make(chan struct{})
	go func() { d.stopped(); close(elsewhere) }()
	<-elsewhere
}

// stopped is called on the owner thread and away from it.
func (d *desk) stopped() {
	t := d.t
	n := len(d.system.windows)
	if _, err := d.CreateWindow(core.WindowOptions{Label: "late"}); !errors.Is(err, desktopadapter.ErrStopped) {
		t.Error("CreateWindow:", err)
	}
	if err := d.Post(func() { t.Error("late work ran") }); !errors.Is(err, desktopadapter.ErrStopped) {
		t.Error("Post:", err)
	}
	before := d.logged("main_thread_work_refused")
	d.DispatchMainSync(func() { t.Error("late work ran") })
	d.DispatchMainAsync(func() { t.Error("late work ran") })
	if got := d.logged("main_thread_work_refused") - before; got != 2 {
		t.Errorf("%d of 2 refusals in the log", got)
	}
	if err := d.Run(); !errors.Is(err, desktopadapter.ErrStopped) {
		t.Error("second Run:", err)
	}
	if err := d.Configure(core.Config{}); !errors.Is(err, desktopadapter.ErrStopped) {
		t.Error("Configure:", err)
	}
	d.Quit()
	if len(d.system.windows) != n || d.system.loops > 1 {
		t.Error("something native was made")
	}
	if d.system.loops == 1 && !d.system.closed {
		t.Error("the event loop is still open")
	}
}

func TestAdapterRun(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onEach(t, nil, func(d *desk) {
		d.configure("main", "second")
		go func() {
			d.running()
			d.note("quit")
			d.Quit()
			d.Quit()
		}()
		d.run(nil)
		d.want("new main", "new second", "quit", "destroyed main", "destroyed second", "returned")
		d.ended()
	})
}

// The scenes that desktopcontract.TestLifecycle plays on the current backends.
func TestAdapterLikeTheBackends(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	for _, name := range desktopcontract.LifecycleScenes() {
		var l desktopcontract.Lifecycle
		onEach(t, func(d *desk, _ *desktopadapter.Options) {
			l = desktopcontract.Lifecycle{}
			d.hooks.OnDestroyed, d.hooks.OnCloseRequested, d.hooks.OnExitRequested = l.Destroyed, l.CloseRequested, l.ExitRequested
		}, func(d *desk) {
			if err := l.Play(name, desktopcontract.LifecycleApp{
				Configure: d.Configure,
				Create: func(o core.WindowOptions) (func() error, error) {
					w, err := d.CreateWindow(o)
					if err != nil {
						return nil, err
					}
					return w.Close, nil
				},
				RequestClose: func(string) error {
					d.system.windows[0].event(tao.WindowEventCloseRequested{})
					return nil
				},
				Async: d.DispatchMainAsync,
				Sync:  d.DispatchMainSync,
				Quit:  d.Quit,
				Run:   d.Run,
			}); err != nil {
				d.t.Errorf("%s: %v", name, err)
			}
		})
	}
}

func TestAdapterConfigure(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		factory := o.Windows
		o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			d.note("title %s", w.Config.Title)
			return factory(h, w)
		}
	}, func(d *desk) {
		cfg := core.Config{ProductName: "Demo", Identifier: "org.example.demo"}
		cfg.App.Windows = []core.WindowOptions{{Label: "main"}}
		if err := d.Configure(cfg); err != nil {
			t.Fatal(err)
		}
		cfg.App.Windows[0].Label = "changed later"
		d.Quit()
		d.run(nil)
		d.want("title Demo", "new main", "destroyed main", "returned")
	})
}

// After the first window Configure is for later ones. What the application has used by then cannot
// change, and what has no effect is in the log.
func TestAdapterConfigureLate(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	demo := core.Config{ProductName: "Demo", Identifier: "org.example.demo"}
	late := func(name string, labels ...string) core.Config {
		cfg := demo
		cfg.ProductName, cfg.App.WithGlobalTauri, cfg.App.MacOSPrivateApi = name, true, true
		for _, label := range labels {
			cfg.App.Windows = append(cfg.App.Windows, core.WindowOptions{Label: label})
		}
		return cfg
	}
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		factory := o.Windows
		o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			d.note("%s %v %v", w.Config.Title, w.GlobalTauri, w.MacOSPrivateAPI)
			return factory(h, w)
		}
	}, func(d *desk) {
		if err := d.Configure(demo); err != nil {
			t.Fatal(err)
		}
		first := d.create("first")
		var refused desktopadapter.LateConfigureError
		other := late("Refused", "refused")
		other.Identifier, other.Version = "org.example.other", "2.0.0"
		if err := d.Configure(other); !errors.As(err, &refused) || !slices.Equal(refused.Fields, []string{"version", "identifier"}) {
			t.Error(err)
		}
		var label desktopadapter.InvalidLabelError
		if err := d.Configure(late("Refused", "a b")); !errors.As(err, &label) {
			t.Error(err)
		}
		if d.logged("late_configure_ignored") != 0 {
			t.Error(d.log.String())
		}
		if err := d.Configure(late("Late", "configured")); err != nil {
			t.Error(err)
		}
		if d.logged("late_configure_ignored") != 1 || d.logged("productName") != 1 || d.logged("app.windows") != 0 {
			t.Error(d.log.String())
		}
		_ = first.Close() // so Run makes the configured one
		go func() {
			d.running()
			if err := d.Configure(late("Running", "too-late")); err != nil {
				t.Error(err)
			}
			d.create("last")
			d.Quit()
		}()
		d.run(nil)
		if d.logged("app.windows") != 1 {
			t.Error(d.log.String())
		}
		d.want("Demo false false", "new first", "destroyed first", "Late true true", "new configured",
			"Running true true", "new last", "destroyed configured", "destroyed last", "returned")
		d.ended()
	})
	// Once Run has begun the list stays, also before the windows are made.
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			return b, d.Configure(late("Demo", "ignored"))
		})
	}, func(d *desk) {
		d.configure("main")
		d.Quit()
		d.run(nil)
		d.want("new main", "destroyed main", "returned")
		if d.logged("app.windows") != 1 {
			t.Error(d.log.String())
		}
	})
	// Without a configuration the first one is late too, and compared with the defaults.
	onEach(t, nil, func(d *desk) {
		d.create("main")
		if err := d.Configure(core.Config{Version: core.DefaultVersion}); err != nil {
			t.Error(err)
		}
		if err := d.Configure(demo); err == nil || err.Error() != "runtime: Configure cannot change identifier any more; call it right after NewApp" {
			t.Error(err)
		}
		d.Quit()
		d.run(nil)
	})
}

// The program starts again once, inside the last event of the loop as in Tauri: the application is cleaned up and
// takes no work any more, but its window and the loop are still there. Then Run returns.
func TestAdapterRestart(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	fail := errors.New("fault")
	for _, result := range []error{nil, fail} {
		var r *resource
		onEach(t, func(d *desk, o *desktopadapter.Options) {
			d.system.onExit = func() { d.note("last event") }
			d.system.afterExit = func() { d.note("event over") }
			o.Restart = func(tauriutils.Env) error {
				if d.system.closed || d.system.windows[0].closed {
					t.Error("the teardown has begun")
				}
				if r.closed != 1 {
					t.Error("cleaned up", r.closed, "times")
				}
				if err := d.Post(func() {}); !errors.Is(err, desktopadapter.ErrStopped) {
					t.Error("the application still takes work:", err)
				}
				d.note("restart")
				return result
			}
		}, func(d *desk) {
			d.create("main")
			r = d.resource()
			go func() {
				d.running()
				_ = d.handle.Restart()
				_ = d.handle.Restart() // once is enough
			}()
			d.run(result)
			d.want("new main", "last event", "destroyed main", "restart", "event over", "returned")
			if r.closed != 1 {
				t.Error("cleaned up", r.closed, "times")
			}
			if d.system.windows[0].leaked() {
				t.Error("the native window is open")
			}
			d.ended()
		})
	}
	// Also if the system announces the end twice.
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		d.system.twice = true
		o.Restart = func(tauriutils.Env) error { d.note("restart"); return nil }
	}, func(d *desk) {
		d.create("main")
		_ = d.handle.RequestRestart()
		d.run(nil)
		d.want("new main", "destroyed main", "restart", "returned")
	})
	// Nothing else starts it.
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		o.Restart = func(tauriutils.Env) error { t.Error("restarted"); return nil }
	}, func(d *desk) {
		d.create("main")
		_ = d.handle.Exit(3)
		d.run(desktopadapter.ExitError{Code: 3})
	})
	// Meanwhile nobody can end the process, which then would not start again.
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		o.Restart = func(tauriutils.Env) error {
			if !errors.Is(d.Exit(7), desktopadapter.ErrStopped) || !errors.Is(d.Restart(), desktopadapter.ErrStopped) {
				t.Error("an exit after the end is not an error")
			}
			// As in Tauri, the loop still takes these and never gets to them.
			if err := errors.Join(d.handle.Exit(7), elsewhere(func() error { return d.handle.Exit(7) }), d.handle.RequestRestart()); err != nil {
				t.Error(err)
			}
			d.note("restart")
			return nil
		}
	}, func(d *desk) {
		d.create("main")
		_ = d.handle.RequestRestart()
		d.run(nil)
		d.want("new main", "destroyed main", "restart", "returned")
	})
}

// A restart uses the arguments and the AppImage that the application was built with. A program can
// take its subcommand off the arguments, and keep APPIMAGE from its children.
func TestAdapterRestartEnvironment(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	t.Setenv("APPIMAGE", "/home/demo.AppImage")
	args := os.Args
	defer func() { os.Args = args }()
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		os.Args = []string{"demo", "open", "file"}
		os.Setenv("APPIMAGE", "/home/demo.AppImage")
		o.Restart = func(env tauriutils.Env) error {
			d.note("%q %s", env.ArgsOS, env.AppImage)
			return nil
		}
	}, func(d *desk) {
		d.create("main")
		os.Args[1] = "changed"
		os.Args = os.Args[:1]
		os.Unsetenv("APPIMAGE")
		_ = d.handle.RequestRestart()
		d.run(nil)
		// Env uses the build target, independently of the simulated event loop.
		image := ""
		if runtime.GOOS == "linux" {
			image = "/home/demo.AppImage"
		}
		d.want("new main", "destroyed main", `["demo" "open" "file"] `+image, "returned")
	})
}

// Quit before Run still makes the configured windows, like the current backends and like Tauri.
func TestAdapterQuitBeforeRun(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onEach(t, nil, func(d *desk) {
		d.configure("main")
		d.Quit()
		d.want()
		d.run(nil)
		d.want("new main", "destroyed main", "returned")
		d.ended()
	})
	onEach(t, nil, func(d *desk) {
		d.create("a")
		d.Quit()
		d.run(nil)
		d.want("new a", "destroyed a", "returned")
		d.ended()
	})
}

func TestAdapterWindowsBeforeRun(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onEach(t, nil, func(d *desk) {
		d.configure("main")
		w := d.create("own")
		if len(d.system.windows) != 1 || w.ID() != "own" {
			t.Error("no window before Run")
		}
		if _, err := d.CreateWindow(core.WindowOptions{Label: " own "}); err == nil || err.Error() != `window "own" already exists` {
			t.Error("label twice:", err)
		}
		d.Post(func() { d.note("work"); w.Close() })
		d.want("new own")
		// The configured window is not made beside it, and the last window ends the application.
		d.run(nil)
		d.want("work", "destroyed own", "returned")
		d.ended()
	})
}

// A window closed before Run does not end the application, as only a running one ends with its last.
func TestAdapterCloseBeforeRun(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onEach(t, nil, func(d *desk) {
		w := d.create("own")
		if err := errors.Join(w.Close(), w.Close()); err != nil {
			t.Error(err)
		}
		d.want("new own", "destroyed own")
		go func() {
			d.running()
			time.Sleep(20 * time.Millisecond) // the loop is told about the window
			d.running()
			d.note("still running")
			d.create("next").Close()
		}()
		d.run(nil)
		d.want("still running", "new next", "destroyed next", "returned")
		if !d.system.windows[0].closed || !d.system.windows[1].closed {
			t.Error("a native window is open")
		}
	})
}

func TestAdapterClose(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var a, b, c, last *desktopadapter.NativeWindow
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		d.hooks.OnDestroyed = func(label string) {
			d.note("destroyed %s", label)
			if label == "b" {
				a.Close() // the window that is just being closed
				b.Close()
				c.Close()
				if _, err := d.CreateWindow(core.WindowOptions{Label: "b"}); err == nil {
					t.Error("the label is free while its window is reported")
				}
			}
		}
	}, func(d *desk) {
		a, b, c, last = d.create("a"), d.create("b"), d.create("c"), d.create("last")
		go func() {
			a.Close() // from another goroutine: reported before it returns
			d.note("a closed")
			d.running()
			d.Call(func() {
				if !d.system.windows[0].closed || d.system.windows[1].closed {
					t.Error("the native window does not follow Close")
				}
				b.Close()
				d.note("b closed")
			})
			d.system.windows[3].event(tao.WindowEventCloseRequested{}) // the user
		}()
		d.run(nil)
		d.want("new a", "new b", "new c", "new last", "destroyed a", "a closed",
			"destroyed b", "destroyed c", "b closed", "destroyed last", "returned")
		last.Close()
		d.want()
		d.ended()
	})
}

func TestAdapterSetupFails(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	fail := errors.New("fault")
	waiting := func(d *desk) (result chan error) {
		result = make(chan error)
		go func() {
			_, err := d.CreateWindow(core.WindowOptions{Label: "elsewhere"})
			result <- err
		}()
		for d.logged("main_thread_work_waits_for_run") == 0 {
			time.Sleep(time.Millisecond)
		}
		return result
	}
	// The plugin fails after the event loop was made.
	plugin := func(_ *desk, o *desktopadapter.Options) {
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			return b.Plugin(&tauri.Plugin{Name: "bad", Initialize: func(*tauri.AppHandle, json.RawMessage) error { return fail }})
		})
	}
	onEach(t, plugin, func(d *desk) {
		result := waiting(d)
		d.run(fail)
		if err := <-result; !errors.Is(err, desktopadapter.ErrStopped) || !errors.Is(err, fail) {
			t.Error("the waiting CreateWindow:", err)
		}
		d.want("returned")
		d.ended()
	})
	onEach(t, plugin, func(d *desk) {
		if _, err := d.CreateWindow(core.WindowOptions{}); !errors.Is(err, fail) {
			t.Error(err)
		}
		d.run(fail) // and not a second attempt
		d.ended()
	})
	onEach(t, func(_ *desk, o *desktopadapter.Options) {
		o.Connect = append(o.Connect, func(*tauri.Builder, *tauri.Context, desktopadapter.Application) (*tauri.Builder, error) {
			return nil, fail
		})
	}, func(d *desk) { d.run(fail); d.ended() })
	// A panic is final too, and nobody waits for a Run that cannot work.
	onEach(t, func(_ *desk, o *desktopadapter.Options) {
		o.Connect = append(o.Connect, func(*tauri.Builder, *tauri.Context, desktopadapter.Application) (*tauri.Builder, error) {
			panic(fail)
		})
	}, func(d *desk) {
		result := waiting(d)
		func() {
			defer func() {
				if recover() != fail {
					t.Error("the panic is lost")
				}
			}()
			_, _ = d.CreateWindow(core.WindowOptions{})
		}()
		if err := <-result; !errors.Is(err, desktopadapter.ErrStopped) {
			t.Error("the waiting CreateWindow:", err)
		}
		d.ended()
	})
	onEach(t, func(d *desk, _ *desktopadapter.Options) { d.system.loopErr = fail }, func(d *desk) {
		d.run(fail)
		d.ended()
	})

	// The second of three windows fails.
	onEach(t, func(d *desk, _ *desktopadapter.Options) { d.system.windowErr = map[int]error{1: fail} }, func(d *desk) {
		result := waiting(d)
		d.configure("a", "b", "c")
		err := d.Run()
		if err == nil || !strings.HasPrefix(err.Error(), `create configured window "b": `) {
			t.Error(err)
		}
		if err := <-result; !errors.Is(err, desktopadapter.ErrStopped) {
			t.Error("the waiting CreateWindow:", err)
		}
		d.want("new a", "destroyed a")
		if !d.system.windows[0].closed {
			t.Error("the first window is still open")
		}
		d.ended()
	})

	// The setup hook runs when the loop is ready. Tauri panics if it fails; here Run has the error.
	onEach(t, func(_ *desk, o *desktopadapter.Options) {
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			return b.Setup(func(*tauri.App) error { return fail })
		})
	}, func(d *desk) {
		result := waiting(d)
		d.create("main")
		r := d.resource()
		d.Quit()
		d.run(fail)
		if err := <-result; !errors.Is(err, desktopadapter.ErrStopped) || !errors.Is(err, fail) {
			t.Error("the waiting CreateWindow:", err)
		}
		d.want("new main", "destroyed main", "returned")
		if r.closed != 1 || !d.system.windows[0].closed {
			t.Error("left open:", r.closed, d.system.windows[0].closed)
		}
		d.ended()
	})

	// What is refused before the first native object leaves the application as it was.
	onEach(t, nil, func(d *desk) {
		var label desktopadapter.InvalidLabelError
		if _, err := d.CreateWindow(core.WindowOptions{Label: "a b"}); !errors.As(err, &label) {
			t.Error(err)
		}
		if err := d.Configure(core.Config{App: core.AppConfig{Windows: []core.WindowOptions{{Label: "a.b"}}}}); !errors.As(err, &label) {
			t.Error(err)
		}
		if d.system.loops != 0 {
			t.Error("an event loop for a refused label")
		}
		d.configure("main")
		d.Quit()
		d.run(nil)
	})
}

// Quit comes while the first window is being made, from inside and from another goroutine that
// also wants a window.
func TestAdapterQuitWhileWindowsAreMade(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		factory := o.Windows
		o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			if w.Config.Label == "a" {
				if err := d.Run(); !errors.Is(err, desktopadapter.ErrRunning) {
					t.Error("Run inside Run:", err)
				}
				done := errs()
				go func() { d.Quit(); close(done) }()
				<-done
			}
			return factory(h, w)
		}
	}, func(d *desk) {
		d.configure("a", "b")
		d.run(nil)
		d.want("new a", "new b", "destroyed a", "destroyed b", "returned")
		d.ended()
	})
}

// On macOS the system can end the process after the last event, and Run never returns.
func TestAdapterReportsBeforeTheLoopReturns(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onEach(t, nil, func(d *desk) {
		d.create("a")
		d.create("b")
		d.system.afterExit = func() { d.note("the loop is over") }
		d.Quit()
		d.run(nil)
		d.want("new a", "new b", "destroyed a", "destroyed b", "the loop is over", "returned")
	})
}

// The last finished window goes while another one is being made, and that one fails. Nothing is left
// that could end the application later.
func TestAdapterCloseWhileAWindowIsMade(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var first *desktopadapter.NativeWindow
	for _, half := range []bool{false, true} { // half of the window is there and has to go again
		onEach(t, func(_ *desk, o *desktopadapter.Options) {
			factory := o.Windows
			o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
				if w.Config.Label != "bad" {
					return factory(h, w)
				}
				first.Close()
				if half {
					made, err := tauri.HeadlessWindow(h, w.Config)
					if err != nil {
						t.Error(err)
						return nil, err
					}
					_ = made.Window.Dispatcher().Destroy()
				}
				return nil, errors.New("fault")
			}
		}, func(d *desk) {
			first = d.create("first")
			go func() {
				if _, err := d.CreateWindow(core.WindowOptions{Label: "bad"}); err == nil {
					t.Error("no error")
				}
			}()
			d.run(nil)
			d.want("new first", "destroyed first", "returned")
		})
	}
}

// What a plugin of the port sees when the last window goes is what the runtime of Tauri sends, once.
// So a plugin that prevents the exit without a code, and no other, keeps an application in the tray.
func TestAdapterLastWindow(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	for how, order := range map[string][]string{
		"Close elsewhere": {"destroyed main", "plugin: destroyed"},
		"Close":           {"destroyed main", "plugin: destroyed"},
		"the user":        {"plugin: destroyed", "destroyed main"},
	} {
		for _, tray := range []bool{false, true} {
			onEach(t, func(d *desk, o *desktopadapter.Options) {
				d.hooks.OnExitRequested = func() bool { d.note("asked"); return false }
				o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
					return b.Plugin(&tauri.Plugin{Name: "tray", OnEvent: func(h *tauri.AppHandle, e tauri.RunEvent) {
						switch v := e.Runtime.(type) {
						case tauriruntime.RunEventWindowEvent:
							if _, ok := v.Event.(tauriruntime.WindowEventDestroyed); ok {
								d.note("plugin: destroyed")
							}
						case tauriruntime.RunEventExitRequested:
							if v.Code != nil {
								d.note("plugin: exit with %d", *v.Code)
								return
							}
							d.note("plugin: exit, %d windows", len(h.Windows()))
							if tray {
								_ = e.PreventExit()
							}
						case tauriruntime.RunEventExit:
							d.note("plugin: the end")
						}
					}})
				})
			}, func(d *desk) {
				w := d.create("main")
				want := append(append([]string{"new main"}, order...), "plugin: exit, 0 windows")
				if tray {
					want = append(want, "in the tray", "new again", "destroyed again", "plugin: destroyed",
						"plugin: exit, 0 windows", "in the tray", "plugin: exit with 0")
				}
				go func() {
					d.running()
					switch how {
					case "Close elsewhere":
						w.Close()
					case "Close":
						d.Call(func() { w.Close() })
					default:
						d.system.windows[0].event(tao.WindowEventCloseRequested{})
					}
					if !tray {
						return
					}
					settle := func() {
						for range 5 { // everything that follows from it is over
							d.running()
						}
						d.note("in the tray")
					}
					settle()
					d.create("again").Close()
					settle()
					d.Quit()
				}()
				d.run(nil)
				d.want(append(want, "plugin: the end", "returned")...)
			})
		}
	}
}

func errs() chan error { return make(chan error) }

func TestAdapterWork(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		d.hooks.OnDestroyed = func(string) { // the loop is over
			ran := false
			if err := d.Call(func() { ran = true }); err != nil || !ran {
				t.Error("Call on the owner thread:", err)
			}
			if err := d.Post(func() { t.Error("work after the loop") }); !errors.Is(err, desktopadapter.ErrStopped) {
				t.Error("Post:", err)
			}
			if _, err := d.CreateWindow(core.WindowOptions{Label: "late"}); !errors.Is(err, desktopadapter.ErrStopped) {
				t.Error("CreateWindow:", err)
			}
			other := errs()
			go func() { other <- d.Call(func() { t.Error("work after the loop") }) }()
			if err := <-other; !errors.Is(err, desktopadapter.ErrStopped) {
				t.Error("Call from elsewhere:", err)
			}
			d.note("checked")
		}
	}, func(d *desk) {
		d.configure("main")
		for i := range 3 {
			d.Post(func() {
				if goroutine() != d.system.owner {
					t.Error("not on the owner thread")
				}
				d.note("%d", i)
				if i == 1 {
					d.Post(func() { d.note("later"); d.Quit() })
					d.Call(func() { d.note("at once") })
					d.note("end of 1")
				}
			})
		}
		d.Post(nil)
		d.Call(nil)
		d.want()
		d.run(nil)
		d.want("new main", "0", "1", "at once", "end of 1", "2", "later", "checked", "returned")
		d.ended()
	})
}

// Work that is still queued when the loop ends does not vanish: who waits gets an error, and the
// log has the rest.
func TestAdapterDropsWorkLoudly(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onEach(t, nil, func(d *desk) {
		result := errs()
		var once sync.Once
		d.create("main")
		d.system.onExit = func() {
			once.Do(func() {
				d.Post(func() { t.Error("dropped work ran") })
				d.Post(func() { t.Error("dropped work ran") })
				queued := make(chan struct{})
				go func() {
					go func() { time.Sleep(20 * time.Millisecond); close(queued) }()
					result <- d.Call(func() { t.Error("dropped work ran") })
				}()
				<-queued
			})
		}
		d.Quit()
		d.run(nil)
		if err := <-result; !errors.Is(err, desktopadapter.ErrStopped) {
			t.Error("Call:", err)
		}
		if d.logged("main_thread_work_dropped") != 1 || d.logged("count=2") != 1 {
			t.Error(d.log.String())
		}
	})
}

// Many goroutines work while the application quits. Each Call either ran or says that it did not.
func TestAdapterWorkRacesWithTheEnd(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	for range 5 {
		onEach(t, nil, func(d *desk) {
			d.configure("main")
			var wg sync.WaitGroup
			var ran, returned, refused atomic.Int32
			for i := range 16 {
				wg.Go(func() {
					for {
						if err := d.Call(func() { ran.Add(1) }); err != nil {
							refused.Add(1)
							return
						}
						if returned.Add(1) == 60 {
							d.Quit()
						}
						if i%4 == 0 {
							if w, err := d.CreateWindow(core.WindowOptions{Label: fmt.Sprintf("w%d-%d", i, ran.Load())}); err == nil {
								w.Close()
							}
						}
					}
				})
			}
			d.run(nil)
			wg.Wait()
			if ran.Load() != returned.Load() || refused.Load() != 16 {
				t.Errorf("%d ran, %d returned, %d refused", ran.Load(), returned.Load(), refused.Load())
			}
			for _, w := range d.system.windows {
				if w.leaked() {
					t.Error("a native window is open")
				}
			}
		})
	}
}

func TestAdapterExitRequests(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var allow atomic.Bool
	ask := func(d *desk, o *desktopadapter.Options) {
		allow.Store(false)
		d.hooks.OnExitRequested = func() bool { d.note("asked"); return allow.Load() }
	}
	// From the page or a plugin, with a code.
	onEach(t, ask, func(d *desk) {
		d.create("main")
		go func() {
			d.running()
			_ = d.handle.Exit(3)
			d.running()
			if d.RequestExit() {
				t.Error("RequestExit ignores the hook")
			}
			d.note("still running")
			allow.Store(true)
			_ = d.handle.Exit(3)
		}()
		d.run(desktopadapter.ExitError{Code: 3})
		d.want("new main", "asked", "asked", "still running", "asked", "destroyed main", "returned")
	})
	// Quit and the last window do not ask.
	onEach(t, ask, func(d *desk) {
		d.create("main")
		d.Quit()
		d.run(nil)
		d.want("new main", "destroyed main", "returned")
	})
	onEach(t, ask, func(d *desk) {
		d.create("main")
		d.system.windows[0].event(tao.WindowEventCloseRequested{})
		d.run(nil)
		d.want("new main", "destroyed main", "returned")
	})
	// A menu asks once.
	onEach(t, ask, func(d *desk) {
		d.create("main")
		allow.Store(true)
		if !d.RequestExit() {
			t.Error("refused")
		}
		d.run(nil)
		d.want("new main", "asked", "destroyed main", "returned")
	})
	// A restart cannot be refused in Tauri. It is not connected here, and Run says so. No way to ask for
	// one ends the process, blocks, or cleans up while the application goes on.
	for name, restart := range map[string]func(*desk) error{
		"request":   func(d *desk) error { return d.handle.RequestRestart() },
		"owner":     func(d *desk) error { return d.handle.Restart() },
		"elsewhere": func(d *desk) error { return elsewhere(func() error { return d.handle.Restart() }) },
	} {
		onEach(t, ask, func(d *desk) {
			d.create("main")
			r := d.resource()
			d.Post(func() {
				if err := restart(d); err != nil || r.closed != 0 {
					t.Error(name, err, r.closed)
				}
				d.note("goes on")
			})
			d.run(desktopadapter.ErrRestart)
			d.want("new main", "goes on", "destroyed main", "returned")
			if r.closed != 1 {
				t.Error(name, "cleaned up", r.closed, "times")
			}
			if restart(d) == nil {
				t.Error(name, "after the end is not an error")
			}
		})
	}
	// A plugin of Tauri can prevent an exit. The next Quit is a new request, and others ask again.
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		ask(d, o)
		prevent := 2
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			return b.Plugin(&tauri.Plugin{Name: "prevent", OnEvent: func(_ *tauri.AppHandle, e tauri.RunEvent) {
				if _, ok := e.Runtime.(tauriruntime.RunEventExitRequested); ok && prevent > 0 {
					prevent--
					d.note("prevented")
					_ = e.PreventExit()
				}
			}})
		})
	}, func(d *desk) {
		d.Quit() // before the loop exists these are one request
		d.Quit()
		d.create("main")
		go func() {
			d.running()
			d.Quit()
			d.running()
			_ = d.handle.Exit(3)
			d.running()
			d.note("still running")
			d.Quit()
		}()
		d.run(nil)
		d.want("new main", "prevented", "prevented", "asked", "still running", "destroyed main", "returned")
	})
}

func TestAdapterExitStatusByRuntimeVersion(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	for _, tc := range []struct {
		version string
		result  error
	}{
		{"2.7.2", nil},
		{"2.11.4", nil},
		{"2.12.0", desktopadapter.ExitError{Code: 37}},
		{"", desktopadapter.ExitError{Code: 37}},
	} {
		t.Run("wry-"+tc.version, func(t *testing.T) {
			onEach(t, func(d *desk, o *desktopadapter.Options) {
				o.Connect = append(o.Connect, func(b *tauri.Builder, ctx *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
					ctx.TauriDependencies = map[string]string{"tauri/tauri-runtime-wry": tc.version}
					return b, nil
				})
				o.OnRunEvent = func(e tauri.RunEvent) {
					if exit, ok := e.Runtime.(tauriruntime.RunEventExitRequested); ok && exit.Code != nil {
						d.note("requested %d", *exit.Code)
					}
				}
			}, func(d *desk) {
				d.create("main")
				if err := d.handle.Exit(37); err != nil {
					d.t.Fatal(err)
				}
				d.run(tc.result)
				d.want("new main", "requested 37", "destroyed main", "returned")
			})
		})
	}
}

// An exit with a code is over once it was answered. If a plugin of Tauri prevented it, the next request, which
// is that of a page, asks again.
func TestAdapterExitWithACodeIsOneRequest(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		asked := 0
		d.hooks.OnExitRequested = func() bool { d.note("asked"); asked++; return asked > 1 }
		prevent := true
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			return b.Plugin(&tauri.Plugin{Name: "prevent", OnEvent: func(_ *tauri.AppHandle, e tauri.RunEvent) {
				if _, ok := e.Runtime.(tauriruntime.RunEventExitRequested); ok && prevent {
					prevent = false
					d.note("prevented")
					_ = e.PreventExit()
				}
			}})
		})
	}, func(d *desk) {
		d.create("main")
		go func() {
			d.running()
			_ = d.Exit(42)
			d.running()
			_ = d.handle.Exit(3)
			d.running()
			d.note("still running")
			_ = d.Exit(42)
		}()
		d.run(desktopadapter.ExitError{Code: 42})
		d.want("new main", "prevented", "asked", "still running", "destroyed main", "returned")
	})
}

func elsewhere(f func() error) error {
	result := errs()
	go func() { result <- f() }()
	return <-result
}

// resource is something of the application that must be closed once. It asks for the main thread
// while it closes, which must not block.
type resource struct {
	d      *desk
	closed int
}

func (*resource) ResourceName() string { return "resource" }
func (r *resource) Close() {
	r.closed++
	_ = r.d.handle.RunOnMainThread(func() {})
}

func (d *desk) resource() *resource {
	r := &resource{d: d}
	d.handle.ResourcesTable().Add(r)
	return r
}

// Run is called where a window or the application is being made. It is refused and changes nothing.
func TestAdapterRunWhileAWindowIsMade(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	refused := func(d *desk) {
		if err := d.Run(); !errors.Is(err, desktopadapter.ErrBusy) {
			t.Error(err)
		}
		d.note("refused")
	}
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			refused(d)
			return b, nil
		})
		made := o.Windows
		o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			refused(d)
			if w.Config.Label == "a" { // nested
				d.create("b")
			}
			native, err := made(h, w)
			d.Quit()
			refused(d)
			return native, err
		}
	}, func(d *desk) {
		d.create("a")
		if _, err := d.RequestContext("a"); err != nil || d.system.closed {
			t.Error("the window is gone:", err)
		}
		d.run(nil)
		d.want("refused", "refused", "refused", "new b", "refused", "new a", "refused", "destroyed a", "destroyed b", "returned")
		d.ended()
	})
}

func TestAdapterPanics(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	recovered := func(f func()) (r any) {
		defer func() { r = recover() }()
		f()
		return nil
	}
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		d.hooks.OnDestroyed = func(string) { panic("in a hook") }
		d.hooks.OnExitRequested = func() bool { panic("in a hook") }
	}, func(d *desk) {
		d.create("main")
		go func() {
			if r := recovered(func() { _ = d.Call(func() { panic("in work") }) }); r != "in work" {
				t.Error("the caller got", r)
			}
			if !d.RequestExit() {
				t.Error("a hook that panics refuses the exit")
			}
		}()
		d.run(nil)
		if d.logged("on_window_destroyed_panic") != 1 || d.logged("on_exit_requested_panic") != 1 {
			t.Error(d.log.String())
		}
	})
	// Nobody waits for this one, so it goes through Run. Others are still answered.
	onEach(t, nil, func(d *desk) {
		d.create("main")
		r := d.resource()
		result := errs()
		d.Post(func() {
			go func() { result <- d.Call(func() { t.Error("ran") }) }()
			time.Sleep(20 * time.Millisecond)
			panic("in posted work")
		})
		if r := recovered(func() { _ = d.Run() }); r != "in posted work" {
			t.Error("Run gave", r)
		}
		if err := <-result; !errors.Is(err, desktopadapter.ErrStopped) {
			t.Error(err)
		}
		d.want("new main", "destroyed main")
		if r.closed != 1 {
			t.Error("cleaned up", r.closed, "times")
		}
		if err := d.Run(); !errors.Is(err, desktopadapter.ErrStopped) {
			t.Error("Run after the panic:", err)
		}
	})
}

func TestAdapterThreads(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onEach(t, nil, func(d *desk) {
		d.configure("main")
		elsewhere := func(want error) {
			t.Helper()
			result := errs()
			go func() { result <- d.Run() }()
			if err := <-result; !errors.Is(err, want) {
				t.Errorf("Run on another thread: %v, want %v", err, want)
			}
		}
		elsewhere(desktopadapter.ErrWrongThread)
		if d.system.loops != 0 {
			t.Error("an event loop on the wrong thread")
		}
		go func() {
			d.create("elsewhere") // waits for Run
			if err := d.Run(); !errors.Is(err, desktopadapter.ErrRunning) {
				t.Error("second Run:", err)
			}
			_ = d.Call(func() {
				if err := d.Run(); !errors.Is(err, desktopadapter.ErrRunning) {
					t.Error("Run inside Run:", err)
				}
			})
			d.Quit()
		}()
		for d.logged("main_thread_work_waits_for_run") == 0 {
			time.Sleep(time.Millisecond)
		}
		second := errs()
		go func() { second <- d.Call(func() {}) }()
		time.Sleep(20 * time.Millisecond)
		d.run(nil)
		if err := <-second; err != nil || d.logged("main_thread_work_waits_for_run") != 1 {
			t.Error("one warning is enough:", err, d.log.String())
		}
		d.want("new main", "new elsewhere", "destroyed main", "destroyed elsewhere", "returned")
		elsewhere(desktopadapter.ErrStopped)
	})
}

func TestAdapterSmokeTest(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	smoke := func(timeout time.Duration) func(*desk, *desktopadapter.Options) {
		return func(_ *desk, o *desktopadapter.Options) {
			o.Settings.SmokeTest, o.SmokeTimeout = true, timeout
		}
	}
	onEach(t, smoke(30*time.Millisecond), func(d *desk) {
		d.configure("main")
		if err := d.Run(); err == nil || err.Error() != "smoke test timed out after 30ms" {
			t.Error(err)
		}
		d.want("new main", "destroyed main")
	})
	// Long enough for Run to end first on a busy machine.
	onEach(t, smoke(500*time.Millisecond), func(d *desk) {
		d.Quit()
		d.run(nil)
		time.Sleep(550 * time.Millisecond)
		if d.logged("smoke_test_timeout") != 0 {
			t.Error("the time runs on after Run")
		}
	})
	onEach(t, smoke(0), func(d *desk) {
		d.Quit()
		d.run(nil)
		if d.logged("smoke_test_started timeout=10s") != 1 {
			t.Error(d.log.String())
		}
	})
	const hangLimit = 5 * time.Second
	waitPending := func(d *desk) bool {
		limit := time.Now().Add(hangLimit)
		for {
			if d.logged("smoke_test_shutdown_pending") > 0 {
				return true
			}
			if d.logged("smoke_test_timeout") > 0 || time.Now().After(limit) {
				return false
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	// Quit called before timeout must not fail as timed out if shutdown runs past the deadline,
	// and the deadline must still log a truthful pending-shutdown line.
	for _, tc := range []struct {
		name string
		wait func(tauri.RunEvent) bool
	}{
		{"during ExitRequested", func(e tauri.RunEvent) bool {
			_, ok := e.Runtime.(tauriruntime.RunEventExitRequested)
			return ok
		}},
		{"during Exit", func(e tauri.RunEvent) bool {
			_, ok := e.Runtime.(tauriruntime.RunEventExit)
			return ok
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const timeout = 500 * time.Millisecond
			onEach(t, func(d *desk, o *desktopadapter.Options) {
				o.Settings.SmokeTest, o.SmokeTimeout = true, timeout
				o.OnRunEvent = func(e tauri.RunEvent) {
					if _, ok := e.Runtime.(tauriruntime.RunEventReady); ok {
						d.Quit()
					}
					if tc.wait(e) && !waitPending(d) {
						d.t.Errorf("did not log smoke_test_shutdown_pending: %s", d.log.String())
					}
				}
			}, func(d *desk) {
				d.configure("main")
				if err := d.Run(); err != nil {
					d.t.Errorf("Quit before timeout returned %v, want nil", err)
				}
				if d.logged("smoke_test_timeout") != 0 {
					d.t.Errorf("logged smoke_test_timeout after Quit: %s", d.log.String())
				}
				if d.logged("smoke_test_shutdown_pending") != 1 {
					d.t.Errorf("expected one smoke_test_shutdown_pending line at deadline: %s", d.log.String())
				}
			})
		})
	}
	// ExitRequested accepted before the deadline moves the deadline by one timeout, so a gap
	// between ExitRequested and RunEventExit past the original deadline must not time out.
	t.Run("gap between ExitRequested and Exit", func(t *testing.T) {
		const timeout = time.Second
		onEach(t, func(d *desk, o *desktopadapter.Options) {
			o.Settings.SmokeTest, o.SmokeTimeout = true, timeout
			var started time.Time
			o.OnRunEvent = func(e tauri.RunEvent) {
				switch e.Runtime.(type) {
				case tauriruntime.RunEventReady:
					started = time.Now()
					d.Quit()
				case tauriruntime.RunEventExitRequested:
					time.Sleep(time.Until(started.Add(timeout / 2)))
				}
			}
			d.system.onExit = func() {
				time.Sleep(time.Until(started.Add(timeout + 100*time.Millisecond)))
			}
		}, func(d *desk) {
			d.configure("main")
			if err := d.Run(); err != nil {
				d.t.Errorf("gap between ExitRequested and Exit returned %v, want nil", err)
			}
			if d.logged("smoke_test_timeout") != 0 {
				d.t.Errorf("logged smoke_test_timeout in shutdown gap: %s", d.log.String())
			}
		})
	})
	// If Quit is prevented and nobody quits again, the smoke test must still time out one timeout later.
	t.Run("prevented after Quit", func(t *testing.T) {
		const timeout = 500 * time.Millisecond
		var preventedAt atomic.Pointer[time.Time]
		onEach(t, func(d *desk, o *desktopadapter.Options) {
			o.Settings.SmokeTest, o.SmokeTimeout = true, timeout
			preventedAt.Store(nil)
			prevented := false
			o.OnRunEvent = func(e tauri.RunEvent) {
				switch e.Runtime.(type) {
				case tauriruntime.RunEventReady:
					d.Quit()
				case tauriruntime.RunEventExitRequested:
					if !prevented {
						prevented = true
						now := time.Now()
						preventedAt.Store(&now)
						_ = e.PreventExit()
					}
				}
			}
		}, func(d *desk) {
			d.configure("main")
			var hung atomic.Bool
			safety := time.AfterFunc(hangLimit, func() {
				hung.Store(true)
				d.Quit()
			})
			defer safety.Stop()
			err := d.Run()
			endedAt := time.Now()
			if hung.Load() {
				d.t.Errorf("smoke test hung after prevented Quit (err=%v)", err)
			} else if err == nil || err.Error() != "smoke test timed out after 500ms" {
				d.t.Errorf("err = %v, want smoke test timed out after 500ms", err)
			} else if at := preventedAt.Load(); at == nil {
				d.t.Errorf("did not record prevented event")
			} else if elapsed := endedAt.Sub(*at); elapsed < timeout {
				d.t.Errorf("timed out too soon after prevented Quit: %v < %v", elapsed, timeout)
			}
		})
	})
}

// The first page can ask for something while its window is still being made.
func TestAdapterRequestContext(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	fail := errors.New("fault")
	var early context.Context
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		factory := o.Windows
		o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			ctx, err := d.RequestContext(w.Config.Label)
			if err != nil || ctx.Err() != nil || ipc.NativeWindowLabelFromContext(ctx) != w.Config.Label {
				t.Errorf("while %q is made: %v, %v", w.Config.Label, ctx, err)
			}
			early = ctx
			switch w.Config.Label {
			case "bad":
				return nil, fail
			case "panics":
				panic(fail)
			}
			return factory(h, w)
		}
		d.hooks.OnDestroyed = func(label string) {
			if ctx, err := d.RequestContext(label); err != nil || ctx.Err() == nil {
				t.Error("requests go on while the window is reported:", err)
			}
		}
	}, func(d *desk) {
		gone := func(label string, ctx context.Context) {
			t.Helper()
			if c, err := d.RequestContext(label); c != nil || err == nil {
				t.Errorf("%q has a context", label)
			}
			if ctx.Err() == nil {
				t.Errorf("requests of %q go on", label)
			}
		}
		for range 2 { // the label is free again
			if _, err := d.CreateWindow(core.WindowOptions{Label: "bad"}); err != fail {
				t.Error(err)
			}
			gone("bad", early)
			func() {
				defer func() {
					if recover() != fail {
						t.Error("the panic is lost")
					}
				}()
				_, _ = d.CreateWindow(core.WindowOptions{Label: "panics"})
			}()
			gone("panics", early)
		}
		w := d.create("one")
		one := early
		d.create("two")
		two := early
		w.Close()
		gone("one", one)
		if two.Err() != nil {
			t.Error("the other window is cancelled too")
		}
		d.Quit()
		d.run(nil)
		gone("two", two)
	})
}

func TestAdapterOwnsTheProcess(t *testing.T) {
	guitest.Headless(t, "no application is built")
	desktopowner.ReleaseForTest(t)
	fail := errors.New("fault")
	complete := func() (desktopadapter.Options, error) {
		return desktopadapter.Options{
			Runtime: wryrt.Type{System: newMemorySystem(wryrt.OSLinux)},
			Thread:  func() (uint64, bool) { return 1, true },
			Windows: func(*tauri.AppHandle, desktopadapter.Window) (*tauri.WebviewWindow, error) { return nil, nil },
			Builder: func(rt tauriruntime.RuntimeType) *tauri.Builder {
				b, err := tauri.NewBuilder(rt).EnableMacOSDefaultMenu(false)
				if err != nil {
					t.Fatal(err)
				}
				return b
			},
		}, nil
	}
	if _, err := desktopadapter.New(func() (desktopadapter.Options, error) {
		if _, err := desktopadapter.New(complete); !errors.Is(err, desktopowner.ErrOwnerExists) {
			t.Error("an option made a second application:", err)
		}
		return desktopadapter.Options{}, fail
	}); !errors.Is(err, fail) {
		t.Error(err)
	}
	for name, remove := range map[string]func(*desktopadapter.Options){
		"runtime":        func(o *desktopadapter.Options) { o.Runtime = tauriruntime.RuntimeType(nil) },
		"thread":         func(o *desktopadapter.Options) { o.Thread = nil },
		"window factory": func(o *desktopadapter.Options) { o.Windows = nil },
	} {
		_, err := desktopadapter.New(func() (desktopadapter.Options, error) {
			o, _ := complete()
			remove(&o)
			return o, nil
		})
		if !errors.Is(err, desktopowner.ErrUnavailable) || !strings.HasSuffix(err.Error(), "no "+name) {
			t.Errorf("without %s: %v", name, err)
		}
	}
	app, err := desktopadapter.New(complete)
	if app == nil || err != nil {
		t.Fatal(app, err)
	}
	if _, err := desktopadapter.New(complete); !errors.Is(err, desktopowner.ErrOwnerExists) {
		t.Error("two applications:", err)
	}
	// Without a logger of its own, the application ends as soon as its loop turns.
	app.Quit()
	if err := app.Run(); err != nil {
		t.Error("the builder of the port:", err)
	}
	app.DispatchMainAsync(func() { t.Error("late work ran") })
}

func TestLastWindowDuringDestroyedHook(t *testing.T) {
	guitest.Headless(t, "in-memory window")
	var release chan struct{}
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		release = make(chan struct{})
		d.system.hasty = true
		d.hooks.OnDestroyed = func(string) {
			d.system.windows[0].event(tao.WindowEventCloseRequested{})
			<-release
		}
		o.OnRunEvent = func(e tauri.RunEvent) {
			if x, ok := e.Runtime.(tauriruntime.RunEventExitRequested); ok && x.Code == nil {
				_ = d.Post(func() {
					d.t.Error("last-window exit was prevented")
					d.Quit()
				})
			}
		}
	}, func(d *desk) {
		w := d.create("main")
		done := make(chan struct{})
		go func() {
			defer close(done)
			d.running()
			_ = w.Close()
		}()
		d.run(nil)
		close(release)
		<-done
	})
}

func TestConfigureBeforeFirstBuild(t *testing.T) {
	guitest.Headless(t, "in-memory window")
	for _, global := range []bool{false, true} {
		onGlass(t, func(d *desk, o *desktopadapter.Options) {
			connectPage(d, o, "")
			thread := o.Thread
			var calls atomic.Int32
			o.Thread = func() (uint64, bool) {
				if calls.Add(1) == 2 { // Call checked the thread once. Now build is about to take the lock.
					next := core.Config{ProductName: "Next", Identifier: "org.example.demo"}
					next.App.WithGlobalTauri = global
					if err := d.Configure(next); err != nil {
						d.t.Fatal(err)
					}
				}
				return thread()
			}
		}, func(d *desk, g *glass) {
			cfg := core.Config{ProductName: "Demo", Identifier: "org.example.demo"}
			cfg.App.WithGlobalTauri = !global
			if err := d.Configure(cfg); err != nil {
				d.t.Fatal(err)
			}
			d.create("main")
			installed := false
			for _, s := range g.pages[0].attrs.InitializationScripts {
				installed = installed || strings.Contains(s.Script, tauri.GlobalTauriScript())
			}
			if title := g.panes[0].title; title != "Next" || installed != global {
				d.t.Errorf("title %q, global script %t, want Next and %t", title, installed, global)
			}
			d.Quit()
			d.run(nil)
		})
	}
}

func TestConfigureDuringWindowConversion(t *testing.T) {
	guitest.Headless(t, "in-memory window")
	seen := errors.New("checked the window options")
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		o.Windows = func(_ *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			if (w.Config.Title == "Next") != w.GlobalTauri {
				d.t.Errorf("mixed configurations: title %q, global %t", w.Config.Title, w.GlobalTauri)
			}
			return nil, seen
		}
	}, func(d *desk) {
		d.configure()
		// Leave time for Configure between conversion of the title and the page settings.
		opts := core.WindowOptions{Label: "main", URL: strings.Repeat(" ", 128<<10) + "about:blank"}
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			cfg := core.Config{Identifier: "org.example.demo"}
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				cfg.ProductName = []string{"Demo", "Next"}[i%2]
				cfg.App.WithGlobalTauri = i%2 == 1
				if err := d.Configure(cfg); err != nil {
					d.t.Error(err)
					return
				}
			}
		}()
		for range 32 {
			if _, err := d.CreateWindow(opts); err != seen {
				d.t.Error(err)
				break
			}
		}
		close(stop)
		<-done
		d.Quit()
		d.run(nil)
	})
}

func TestUnsupportedStoreFetch(t *testing.T) {
	s := newMemorySystem(wryrt.OSMacOS)
	r, err := (wryrt.Type{System: s}).New(tauriruntime.RuntimeInitArgs{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	h := r.Handle()
	fetch := func() error {
		return h.FetchDataStoreIdentifiers(func([][16]byte) {
			t.Error("unexpected successful fetch")
		})
	}
	if err := fetch(); err == nil {
		t.Error("backend rejected the fetch but the caller received success")
	}
	done := make(chan error, 1)
	go func() { done <- fetch() }()
	s.next(true) // queued, but the loop ends before the request runs
	r.Close()
	select {
	case err := <-done:
		if !errors.Is(err, tauriruntime.FailedToReceiveMessageError{}) {
			t.Errorf("dropped fetch returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("dropped fetch still waiting")
	}
	if err := fetch(); !errors.Is(err, tauriruntime.FailedToSendMessageError{}) {
		t.Errorf("fetch after close returned %v", err)
	}
}
