package tauri_test

import (
	"context"
	"errors"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopadapter/publicassets"
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	tauriipc "github.com/choism4/gouri/internal/port/tauri/ipc"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/plugin/single_instance"
)

// connectPage gives the application what pkg/runtime gives it, with the capabilities of a new project and the
// process plugin on the router. The function it returns is an invoke of the page of the first window: it goes
// through the scheme handler of the web view, the authority and the policy, like that of a real page.
func connectPage(d *desk, o *desktopadapter.Options, permissions string) (invoke func(cmd, args string) (ok bool, answer string)) {
	policy, err := ipc.LoadCapabilities(fstest.MapFS{"capabilities/default.json": {Data: []byte(
		`{"identifier":"default","windows":["main"],"permissions":[` + permissions + `]}`)}}, "capabilities", core.SecurityConfig{})
	if err != nil {
		d.t.Fatal(err)
	}
	router := ipc.NewRouter()
	router.SetPolicy(policy)
	if err := plugin.NewProcessPlugin().RegisterOnRouter(router); err != nil {
		d.t.Fatal(err)
	}
	pub := publicassets.Options{Handler: func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		return 200, nil, nil
	}, RequestContext: func(view string) (context.Context, error) { return d.RequestContext(view) }}
	o.Settings.AppScheme, o.Policy = pub.AppScheme(), policy
	bindings := desktopadapter.NewBindings(desktopadapter.BindingOptions{Router: func(ctx context.Context, raw []byte) (string, error) {
		return ipc.FormatResolveJSContext(ctx, router.HandleRaw(ctx, raw))
	}})
	connectIPC := desktopadapter.ConnectIPC(desktopadapter.IPCOptions{Policy: policy, DocumentContext: func(_, view string) context.Context {
		ctx, _ := d.RequestContext(view)
		return ctx
	}})
	var converted desktopadapter.Application
	o.Connect = append(o.Connect, func(b *tauri.Builder, c *tauri.Context, app desktopadapter.Application) (*tauri.Builder, error) {
		converted = app
		return publicassets.Connect(pub)(b, c, app)
	})
	o.IPC = func(b *tauri.Builder, c *tauri.Context, _ func(string) (desktopadapter.IPCAccess, error)) (*tauri.Builder, error) {
		b, err := connectIPC(b, c, converted)
		if err != nil {
			return nil, err
		}
		return bindings.Connect(b, c, converted)
	}
	g := o.Runtime.(wryrt.Type).System.(*glass)
	origin := "gouri://localhost"
	if runtime.GOOS == "windows" {
		origin = "http://gouri.localhost"
	}
	return func(cmd, args string) (bool, string) {
		const document = "0123456789abcdef0123456789abcdef"
		answer := make(chan http.Response[[]byte], 1)
		d.on(func() {
			page := g.pages[0]
			page.attrs.OnPageLoadHandler(wry.PageLoadFinished, origin+"/")
			request := func() *http.RequestBuilder {
				return http.NewRequestBuilder().Method("POST").
					Extension(wry.RequestSender{ThisWebView: true, URL: origin + "/", MainFrame: true}).
					Extension(tauriipc.CommittedSender{Label: "main", URL: origin + "/", MainFrame: true})
			}
			for _, s := range page.attrs.InitializationScripts { // the page says which document it is
				if m := announcement.FindStringSubmatch(s.Script); m != nil {
					r, err := http.BuildRequest(request().URI(origin+"/"), m[1]+document+":"+origin+"/")
					if err != nil {
						panic(err)
					}
					page.attrs.IPCHandler(r)
				}
			}
			r, err := http.BuildRequest(request().URI("ipc://localhost/"+cmd).Header("Origin", origin).
				Header("Content-Type", "application/json").Header("Tauri-Invoke-Key", d.handle.InvokeKey()).
				Header(tauriipc.DocumentHeader, document).Header("Tauri-Callback", "1").Header("Tauri-Error", "2"), []byte(args))
			if err != nil {
				panic(err)
			}
			page.attrs.CustomProtocols["ipc"](page.ID(), r, wry.NewRequestAsyncResponder(func(r http.Response[[]byte]) { answer <- r }))
		})
		r := <-answer
		kind, _ := r.Headers.GetStr("Tauri-Response")
		return r.Status.Uint16() == 200 && string(kind.Bytes()) == "ok", string(r.Body)
	}
}

var announcement = regexp.MustCompile(`\}\)\('([0-9a-f]{32})'\)`)

type closer struct{ closed int }

func (c *closer) Close() error { c.closed++; return nil }

func TestAdapterProcessAndDialogServices(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")

	t.Run("exit_code_skips_veto", func(t *testing.T) {
		var asked bool
		var invoke func(cmd, args string) (bool, string)
		onGlass(t, func(d *desk, o *desktopadapter.Options) {
			asked = false
			d.hooks.OnExitRequested = func() bool { asked = true; return true } // a refusal would hang
			invoke = connectPage(d, o, `"core:default","process:default"`)
		}, func(d *desk, _ *glass) {
			svc := desktopowner.ProcessService()
			if svc == nil {
				t.Fatal("desktopowner.ProcessService() is nil after desktopadapter.New")
			}
			if err := svc.Exit(42); !errors.Is(err, desktopadapter.ErrNoApplication) {
				t.Fatalf("Exit before Run = %v, want ErrNoApplication", err)
			}
			d.create("main")
			go func() {
				d.running()
				if ok, answer := invoke(plugin.CmdProcessExit, `{"code":42}`); !ok {
					t.Errorf("plugin:process|exit failed: %s", answer)
					d.Quit()
				}
			}()
			d.run(desktopadapter.ExitError{Code: 42})
			if asked {
				t.Error("plugin:process|exit asks OnExitRequested")
			}
			if err := svc.Exit(1); !errors.Is(err, desktopadapter.ErrStopped) {
				t.Errorf("Exit after Run = %v, want ErrStopped", err)
			}
			svc.Cleanup() // safe after end
		})
	})

	t.Run("a page without the permission", func(t *testing.T) {
		var invoke func(cmd, args string) (bool, string)
		onGlass(t, func(d *desk, o *desktopadapter.Options) {
			o.Restart = func(tauriutils.Env) error { t.Error("restarted"); return nil }
			invoke = connectPage(d, o, `"core:default"`)
		}, func(d *desk, _ *glass) {
			d.create("main")
			go func() {
				d.running()
				for _, cmd := range []string{plugin.CmdProcessExit, plugin.CmdProcessRelaunch} {
					if ok, answer := invoke(cmd, `{"code":42}`); ok || !strings.Contains(answer, "is not in allowlist") {
						t.Errorf("%s: %v %s", cmd, ok, answer)
					}
				}
				d.running()
				d.Quit()
			}()
			d.run(nil)
		})
	})

	// The new process has to find the lock of single_instance free, or it takes this one for a running
	// application and ends.
	t.Run("restart_via_process_plugin", func(t *testing.T) {
		restarts := 0
		var dir string
		lock := func() (bool, error) {
			_, primary, err := single_instance.Acquire("org.example.restart", single_instance.WithDir(dir))
			return primary, err
		}
		var invoke func(cmd, args string) (bool, string)
		onGlass(t, func(d *desk, o *desktopadapter.Options) {
			restarts, dir = 0, d.t.TempDir()
			o.Restart = func(tauriutils.Env) error {
				restarts++
				if d.system.closed {
					t.Error("not in the last event")
				}
				if primary, err := lock(); !primary || err != nil {
					t.Errorf("the new process finds the old one: %v", err)
				}
				return nil
			}
			invoke = connectPage(d, o, `"core:default","process:default"`)
		}, func(d *desk, _ *glass) {
			if primary, err := lock(); !primary || err != nil { // before there is an application, as in main
				t.Fatal("no lock:", err)
			}
			defer desktopowner.Cleanup()
			svc := desktopowner.ProcessService()
			if err := svc.Restart(); !errors.Is(err, desktopadapter.ErrNoApplication) {
				t.Fatalf("Restart before Run = %v, want ErrNoApplication", err)
			}
			d.create("main")
			go func() {
				d.running()
				if ok, answer := invoke(plugin.CmdProcessRelaunch, `{}`); !ok {
					t.Errorf("plugin:process|relaunch failed: %s", answer)
					d.Quit()
				}
			}()
			d.run(nil)
			if restarts != 1 {
				t.Errorf("Options.Restart was called %d times", restarts)
			}
			if err := svc.Restart(); !errors.Is(err, desktopadapter.ErrStopped) {
				t.Errorf("Restart after Run = %v, want ErrStopped", err)
			}
		})
	})

	// The updater calls it before it ends the process itself.
	t.Run("cleanup", func(t *testing.T) {
		onGlass(t, nil, func(d *desk, _ *glass) {
			d.create("main")
			r := d.resource()
			held := &closer{}
			desktopowner.OnCleanup(held)
			go func() {
				d.running()
				desktopowner.ProcessService().Cleanup()
				if r.closed != 1 || held.closed != 1 {
					t.Errorf("Cleanup closed a resource %d times and what the process holds %d times", r.closed, held.closed)
				}
				d.Quit()
			}()
			d.run(nil)
			if r.closed != 1 || held.closed != 1 {
				t.Errorf("closed %d and %d times after the end", r.closed, held.closed)
			}
		})
	})

	t.Run("dialog_call_and_parent", func(t *testing.T) {
		onGlass(t, func(d *desk, o *desktopadapter.Options) {
			o.Settings.GOOS = map[string]string{"macOS": "darwin", "Windows": "windows", "Linux": "linux"}[d.t.Name()[len(d.t.Name())-len("macOS"):]]
			if o.Settings.GOOS == "" {
				for k, v := range map[string]string{"macOS": "darwin", "Windows": "windows", "Linux": "linux"} {
					if len(d.t.Name()) >= len(k) && d.t.Name()[len(d.t.Name())-len(k):] == k {
						o.Settings.GOOS = v
					}
				}
			}
		}, func(d *desk, _ *glass) {
			svc := desktopowner.DialogService()
			if svc == nil {
				t.Errorf("desktopowner.DialogService() is nil after desktopadapter.New")
				return
			}
			d.create("main")
			var onOwner bool
			var parent, missing, empty uintptr
			go func() {
				d.running()
				if err := svc.Call(func() {
					onOwner = goroutine() == d.system.owner
					parent = svc.Parent("main")
					missing = svc.Parent("gone")
					empty = svc.Parent("")
				}); err != nil {
					t.Errorf("Dialog.Call: %v", err)
				}
				d.Quit()
			}()
			if err := d.Run(); err != nil {
				t.Errorf("Run() = %v", err)
				return
			}
			if !onOwner {
				t.Errorf("Dialog.Call did not run on owner thread")
			}
			if parent == 0 {
				t.Errorf("Dialog.Parent(main) = 0, want non-zero borrowed handle")
			}
			if missing != 0 || empty != 0 {
				t.Errorf("unexpected non-zero parent for missing=%#x empty=%#x", missing, empty)
			}
			if err := svc.Call(func() { t.Error("called after stop") }); !errors.Is(err, desktopadapter.ErrStopped) {
				t.Errorf("Call after Run = %v, want ErrStopped", err)
			}
		})
	})
}
