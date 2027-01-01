//go:build (darwin && !ios) || windows || (linux && !android)

package scenes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing/fstest"
	"time"

	"github.com/choism4/gouri/internal/desktopadapter/publicassets"
	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/internal/desktopcontract"
	"github.com/choism4/gouri/internal/desktopdialog"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/tauriplugin"
)

// The scenes that every system plays.
const (
	Pages       = "pages"        // which pages may call the application
	Contract    = "contract"     // defaults, labels, controls, monitors, child views, events
	Smoke       = "smoke"        // a packaged page with commands and binary data
	Timeout     = "timeout"      // a smoke test that nobody ends
	Scripts     = "scripts"      // initialization scripts without IPC
	Closing     = "closing"      // the questions before a window closes
	Dialogs     = "dialogs"      // a dialog that a hook on the main thread waits for
	EarlyDialog = "early dialog" // dialogs before Run
	Hooks       = "hooks"        // a hook closes the window inside an operation
	Gone        = "gone"         // calls on a window that is closed
	Requests    = "requests"     // bodies, late answers and failures of a custom scheme
	QuitEarly   = "quit early"   // Quit before Run
	WrongThread = "wrong thread" // Run on another thread
	Elsewhere   = "elsewhere"    // New on another thread
	Menu        = "menu"         // the menu and its events
	Before      = "before"       // methods before the native part exists
	Geometry    = "geometry"     // sizes and positions
	Commands    = "commands"     // where the commands of a page run
	Asked       = "asked"        // the application is asked before a command of the runtime runs
	Both        = "both"         // the port and pkg/plugin have a plugin of the same name
	OnlyTauri   = "only tauri"   // plugins of pkg/tauriplugin without those of pkg/plugin
	TwoHTML     = "two html"     // LoadHTML again before the first document is there
	LiveResize  = "live resize"  // the user resizes a window; not on Linux
	Stores      = "stores"       // the data stores of WebKit; only on macOS
	Data        = "data"         // the directory for what pages store; not on macOS
)

// Everywhere lists the scenes above, but for Pages and Contract, which the packages report under names of their own, and
// for LiveResize, Stores and Data.
var Everywhere = []string{Smoke, Timeout, Scripts, Closing, Dialogs, EarlyDialog, Hooks, Gone, Requests, QuitEarly, WrongThread, Elsewhere, Menu, Before, Geometry, Commands, Asked, Both, OnlyTauri, TwoHTML, "blocked-large", "blocked-receipt", "blocked-view"}

var all = map[string]func() error{
	Pages: pages, Contract: contract, Smoke: smoke, Timeout: timeout, Scripts: scripts, Closing: closing, Dialogs: dialogs, EarlyDialog: earlyDialog, Hooks: hooks,
	Gone: gone, Requests: requests, QuitEarly: quitEarly, WrongThread: wrongThread, Elsewhere: elsewhere, Menu: menu, Before: before, Geometry: geometry,
	"blocked-view":    blockedView,
	"blocked-large":   func() error { return blockedLarge("'none'") },
	"blocked-receipt": func() error { return blockedLarge("ipc: http://ipc.localhost https://ipc.localhost") },
	TwoHTML:           twoHTML, Commands: commands, Asked: asked, Both: both, OnlyTauri: onlyTauri, LiveResize: liveResize, Stores: stores, Data: data,
	"CancelLoad": cancelLoad,
}

func blockedLarge(connect string) error {
	var calls atomic.Int32
	got := make(chan string, 1)
	return Play(func(a *desktopapp.App) error {
		a.Bind("large", func(context.Context, json.RawMessage) (any, error) {
			calls.Add(1)
			return strings.Repeat("x", 40000), nil
		})
		a.Bind("done", func(_ context.Context, b json.RawMessage) (any, error) {
			got <- string(b)
			return nil, nil
		})
		return nil
	}, func(a *desktopapp.App) error {
		_, err := a.CreateWindow(core.WindowOptions{Label: "probe", URL: "gouri://localhost/index.html", Visible: Hidden()})
		if err != nil {
			return err
		}
		select {
		case s := <-got:
			if s != `{"n":40000}` || calls.Load() != 1 {
				return fmt.Errorf("reply = %s after %d calls", s, calls.Load())
			}
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("no reply")
		}
	}, desktopapp.WithAssetProvider("gouri", site{"index.html": `<!doctype html><meta http-equiv="Content-Security-Policy" content="connect-src ` + connect + `"><script>
const call = window.__GOURI__.invoke
call('large', {}).then(s => s.length, () => -1).then(n => call('done', {n}))
</script>`}))
}

func blockedView() error {
	got := make(chan string, 2)
	return Play(func(a *desktopapp.App) error {
		a.Bind("view", func(_ context.Context, b json.RawMessage) (any, error) {
			data, ok := ipc.DecodeRawBody(b)
			if !ok {
				got <- string(b)
			} else {
				got <- string(data)
			}
			return nil, nil
		})
		return nil
	}, func(a *desktopapp.App) error {
		_, err := a.CreateWindow(core.WindowOptions{Label: "probe", URL: "gouri://localhost/index.html", Visible: Hidden()})
		if err != nil {
			return err
		}
		var failures []error
		for _, want := range []string{"AB", "CD"} {
			select {
			case data := <-got:
				if data != want {
					failures = append(failures, fmt.Errorf("received %q, want %q", data, want))
				}
			case <-time.After(10 * time.Second):
				return errors.New("command did not arrive")
			}
		}
		return errors.Join(failures...)
	}, desktopapp.WithAssetProvider("gouri", site{"index.html": `<!doctype html><meta http-equiv="Content-Security-Policy" content="connect-src 'none'"><script>
const call = window.__GOURI__.invoke
const buf = Uint8Array.of(0,65,66,0,67,68,0,0).buffer
call('view', new DataView(buf,1,2)).then(() => call('view', new Uint16Array(buf,4,1)))
</script>`}))
}

func pages() error {
	pages := &guitest.PageTrust{FramesReport: runtime.GOOS == "darwin"}
	return Play(func(app *desktopapp.App) error {
		pages.Key = func() string { return desktopapp.InvokeKey(app) }
		pages.Bind(func(cmd string, h func(context.Context, json.RawMessage) (any, error)) { app.Bind(cmd, h) })
		return nil
	}, func(app *desktopapp.App) error {
		w, err := app.CreateWindow(core.WindowOptions{Label: "pages", Width: 320, Height: 200})
		if err != nil {
			return err
		}
		if err := pages.Check(w.(*desktopapp.Window)); err != nil {
			return fmt.Errorf("%w\n%s", err, pages.Log())
		}
		return nil
	}, desktopapp.WithLogger(slog.New(slog.NewJSONHandler(pages, nil))), desktopapp.WithAssetProvider("gouri", pages.Assets()))
}

func contract() error {
	return Play(nil, func(app *desktopapp.App) error {
		errs := []error{
			desktopcontract.CheckWindowDefaults(app),
			desktopcontract.CheckLabelReuse(app),
			desktopcontract.CheckWindowControls(app, runtime.GOOS),
		}
		if host, ok := any(app).(interface {
			core.App
			core.NativeChildHost
		}); ok {
			errs = append(errs, desktopcontract.CheckChildView(host, runtime.GOOS))
		}
		return errors.Join(append(errs, wire(app))...)
	})
}

// wire looks at how an event and its payload arrive.
func wire(app *desktopapp.App) error {
	w, err := app.CreateWindow(core.WindowOptions{Label: "wire", Visible: Hidden()})
	if err != nil {
		return err
	}
	defer w.Close()
	if err := w.(*desktopapp.Window).LoadHTML(`<!doctype html><script>
window.addEventListener("gouri://x", e => document.title = "got:" + JSON.stringify(e.detail));
document.title = "listening";
</script>`, ""); err != nil {
		return err
	}
	title := func(want string) error {
		var last string
		err := Until("title "+want, func() bool {
			// The title of the document, which the runtime does not give to the window: only macOS and Linux would
			// tell it to the application. So the page says it with a command that everyone may call.
			last = DocumentTitle(app, w)
			return last == want
		})
		if err != nil {
			return fmt.Errorf("%w, it is %q", err, last)
		}
		return nil
	}
	if err := title("listening"); err != nil {
		return err
	}
	if err := app.Emit("x", "value"); err != nil {
		return err
	}
	return title(`got:"value"`)
}

var titles atomic.Value

// DocumentTitle asks the page for its title.
func DocumentTitle(app *desktopapp.App, w core.Window) string {
	return Ask(app, w, "document.title")
}

// Ask gives the value of an expression in the page, as text. It is empty if the page is slow.
func Ask(app *desktopapp.App, w core.Window, expression string) string {
	app.Bind("scene_title", func(_ context.Context, args json.RawMessage) (any, error) {
		var got struct{ Title string }
		err := json.Unmarshal(args, &got)
		titles.Store(got.Title)
		return nil, err
	})
	titles.Store("")
	_ = w.Eval(`window.__GOURI_INTERNALS__.invoke("scene_title", { title: String(` + expression + `) })`)
	time.Sleep(50 * time.Millisecond)
	s, _ := titles.Load().(string)
	return s
}

// twoHTML loads a document while the engine has the one before ready, but could not say so yet, because the main thread
// was busy. Both are the application's own.
func twoHTML() error {
	const page = `<!doctype html><script>window.__TAURI_INTERNALS__.invoke("%s").catch(e => document.title = e)</script>`
	const rounds = 10
	var asked, second atomic.Int32
	next := make(chan struct{}, 100)
	return Play(func(app *desktopapp.App) error {
		app.Bind("first", func(context.Context, json.RawMessage) (any, error) { return nil, nil })
		app.Bind("second", func(context.Context, json.RawMessage) (any, error) { second.Add(1); return nil, nil })
		return nil
	}, func(app *desktopapp.App) error {
		created, err := app.CreateWindow(core.WindowOptions{Label: "two", Visible: Hidden(), URL: "about:blank"})
		if err != nil {
			return err
		}
		w := created.(*desktopapp.Window)
		for round := int32(1); round <= rounds; round++ {
			for len(next) > 0 {
				<-next
			}
			if err := w.LoadHTML(fmt.Sprintf(page, "first"), ""); err != nil {
				return err
			}
			select {
			case <-next: // the engine asks about the first one, and gets its answer now
			case <-time.After(5 * time.Second): // it does not ask
			}
			app.DispatchMainSync(func() {
				time.Sleep(200 * time.Millisecond)
				err = w.LoadHTML(fmt.Sprintf(page, "second"), "")
			})
			if err != nil {
				return err
			}
			if err := Within(10*time.Second, "the call of the second document", func() bool { return second.Load() == round }); err != nil {
				return fmt.Errorf("round %d of %d, after %d questions: %w, the title is %q", round, rounds, asked.Load(), err, DocumentTitle(app, w))
			}
		}
		return nil
	}, desktopapp.WithOnNavigation(func(core.NavigationRequest) bool {
		asked.Add(1)
		select {
		case next <- struct{}{}:
		default:
		}
		return true
	}))
}

// commands has a page call a command that waits for the next one, and a command that waits for the main thread. With
// one thread for all, neither would end. Those of WithMainThreadCommands come one after the other.
func commands() error {
	released, reported := make(chan struct{}), make(chan string, 1)
	var order []int // of the main thread alone
	return Play(func(app *desktopapp.App) error {
		app.Bind("wait", func(context.Context, json.RawMessage) (any, error) {
			select {
			case <-released:
				return "waited", nil
			case <-time.After(10 * time.Second):
				return nil, errors.New("nobody has released it")
			}
		})
		app.Bind("release", func(context.Context, json.RawMessage) (any, error) {
			app.DispatchMainSync(func() {})
			close(released)
			return "released", nil
		})
		app.Bind("ordered", func(_ context.Context, args json.RawMessage) (any, error) {
			var a struct{ N int }
			err := json.Unmarshal(args, &a)
			order = append(order, a.N)
			return len(order), err
		})
		app.Bind("report", func(_ context.Context, args json.RawMessage) (any, error) {
			reported <- string(args)
			return nil, nil
		})
		return nil
	}, func(app *desktopapp.App) error {
		if _, err := app.CreateWindow(core.WindowOptions{Label: "commands", Visible: Hidden()}); err != nil {
			return err
		}
		select {
		case got := <-reported:
			if want := `{"got":["waited","released",1,2,3,4,5,6,7,8]}`; got != want {
				return fmt.Errorf("the page got %s, want %s", got, want)
			}
		case <-time.After(20 * time.Second):
			return errors.New("the page does not report")
		}
		var got []int
		app.DispatchMainSync(func() { got = order })
		if !slices.Equal(got, []int{0, 1, 2, 3, 4, 5, 6, 7}) {
			return fmt.Errorf("order %v", got)
		}
		return nil
	}, desktopapp.WithMainThreadCommands("ordered"), desktopapp.WithAssetProvider("gouri", site{"index.html": `<!doctype html><script>
const { invoke } = window.__TAURI_INTERNALS__;
Promise.all([invoke("wait"), invoke("release"), ...[0, 1, 2, 3, 4, 5, 6, 7].map(n => invoke("ordered", { n }))])
  .catch(e => [String(e)]).then(got => invoke("report", { got }));
</script>`}))
}

// stores asks WebKit for its data stores and to remove one that is not there. It answers later, on the main thread.
func stores() error {
	const list, remove = "plugin:app|fetch_data_store_identifiers", "plugin:app|remove_data_store"
	reported := make(chan string, 1)
	return Play(func(app *desktopapp.App) error {
		app.Bind("report", func(_ context.Context, args json.RawMessage) (any, error) {
			reported <- string(args)
			return nil, nil
		})
		return nil
	}, func(app *desktopapp.App) error {
		if _, err := app.CreateWindow(core.WindowOptions{Label: "stores", Visible: Hidden()}); err != nil {
			return err
		}
		select {
		case got := <-reported:
			fmt.Println(got)
			if want := `{"got":[true,"answered",true]}`; got != want {
				return fmt.Errorf("the page got %s, want %s", got, want)
			}
		case <-time.After(20 * time.Second):
			return errors.New("the page does not report")
		}
		return nil
	}, desktopapp.WithMainThreadCommands(list, remove), desktopapp.WithIPCPolicy(ipc.AllowAll()), desktopapp.WithAssetProvider("gouri", site{"index.html": `<!doctype html><script>
const { invoke } = window.__TAURI_INTERNALS__;
(async () => {
  const list = async () => { const l = await invoke("` + list + `"); return Array.isArray(l) || l; };
  const got = [await list(), await invoke("` + remove + `", { uuid: Array.from({ length: 16 }, (_, i) => i + 1) }).then(() => "answered", () => "answered"), await list()];
  return got;
})().catch(e => [String(e)]).then(got => invoke("report", { got }));
</script>`}))
}

// data has a page store something, and looks for it in the directory that the application chose.
func data() error {
	dir, err := os.MkdirTemp("", "gouri-data")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }() // The processes of the webview may still have files open.
	dir = filepath.Join(dir, "not there yet")
	return Play(nil, func(app *desktopapp.App) error {
		w, err := app.CreateWindow(core.WindowOptions{Label: "data", Visible: Hidden()})
		if err != nil {
			return err
		}
		stored := false
		for range 100 {
			stored = stored || Ask(app, w, `(localStorage.setItem("gouri", "kept"), localStorage.getItem("gouri"))`) == "kept"
			files, _ := os.ReadDir(dir)
			if stored && len(files) > 0 {
				return nil
			}
			time.Sleep(100 * time.Millisecond)
		}
		return fmt.Errorf("stored: %t, but nothing is in %s", stored, dir)
	}, desktopapp.WithDataDirectory(dir), desktopapp.WithIPCPolicy(ipc.AllowAll()), desktopapp.WithAssetProvider("gouri", site{"index.html": `<!doctype html><title>data</title>`}))
}

// asked has a CapabilityChecker wait for the main thread, and a function in front of the router refuse a command. Both
// are commands that the runtime carries out itself.
func asked() error {
	const checked, refused = "plugin:window|is_visible", "plugin:window|set_title"
	reported := make(chan string, 1)
	router := ipc.NewRouter()
	router.Bind("report", func(_ context.Context, args json.RawMessage) (any, error) {
		reported <- string(args)
		return nil, nil
	})
	return Play(func(app *desktopapp.App) error {
		router.SetCapabilityChecker(func(_ context.Context, cmd string) error {
			if cmd != checked {
				return nil
			}
			done := make(chan struct{})
			go func() { app.DispatchMainSync(func() {}); close(done) }()
			select {
			case <-done:
				return nil
			case <-time.After(10 * time.Second):
				return errors.New("the main thread waits for the checker")
			}
		})
		return nil
	}, func(app *desktopapp.App) error {
		if _, err := app.CreateWindow(core.WindowOptions{Label: "asked", Title: "before", Visible: Hidden()}); err != nil {
			return err
		}
		select {
		case got := <-reported:
			if want := `{"got":[false,"not this one"]}`; got != want {
				return fmt.Errorf("the page got %s, want %s", got, want)
			}
			return nil
		case <-time.After(20 * time.Second):
			return errors.New("the page does not report")
		}
	}, desktopapp.WithIPCPolicy(ipc.AllowAll()), desktopapp.WithDirectIPCHandler(func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
		if r.Cmd == refused {
			return core.InvokeResponse{ID: r.ID, Error: "not this one"}
		}
		return router.Handle(ctx, r)
	}), desktopapp.WithAssetProvider("gouri", site{"index.html": `<!doctype html><script>
const { invoke } = window.__TAURI_INTERNALS__;
Promise.all([invoke("` + checked + `", { label: "asked" }), invoke("` + refused + `", { label: "asked", value: "after" }).then(() => "ran", String)])
  .catch(e => [String(e)]).then(got => invoke("report", { got }));
</script>`}))
}

// onlyTauri has plugins of Tauri and a router that knows none of their commands. The capabilities decide.
func onlyTauri() error {
	policy, err := ipc.ParseTauriCapabilitiesFS(fstest.MapFS{"capabilities/main.json": {Data: []byte(`{"identifier":"main","windows":["only"],
		"permissions":["core:default","dialog:allow-message","window-state:allow-filename","notification:allow-is-permission-granted","shell:allow-execute",
			{"identifier":"opener:allow-open-url","allow":[{"url":"https://*.example.invalid/*"}]}]}`)}}, "capabilities")
	if err != nil {
		return err
	}
	reported := make(chan string, 1)
	return Play(func(app *desktopapp.App) error {
		app.Bind("report", func(_ context.Context, args json.RawMessage) (any, error) {
			reported <- string(args)
			return nil, nil
		})
		return nil
	}, func(app *desktopapp.App) error {
		if _, err := app.CreateWindow(core.WindowOptions{Label: "only", Visible: Hidden()}); err != nil {
			return err
		}
		select {
		case got := <-reported:
			if want := `{"got":["state.json","boolean","Not allowed to open url https://example.com/",` +
				`"program not allowed on the configured shell scope: sh","ERR_PERMISSION_DENIED","function",` +
				`"Command plugin:dialog|ask not allowed by ACL","Command plugin:dialog|confirm not allowed by ACL"]}`; got != want {
				return fmt.Errorf("the page got %s, want %s", got, want)
			}
			return nil
		case <-time.After(20 * time.Second):
			return errors.New("the page does not report")
		}
	}, desktopapp.WithIPCPolicy(policy), desktopapp.WithTauriPlugins(tauriplugin.WindowState(tauriplugin.StateFilename("state.json"), tauriplugin.WithoutWindows("only")),
		tauriplugin.Notification(), tauriplugin.Opener(), tauriplugin.Shell(), tauriplugin.Process(), tauriplugin.Dialog()),
		desktopapp.WithAssetProvider("gouri", site{"index.html": `<!doctype html><script>
const { invoke } = window.__TAURI_INTERNALS__, said = (cmd, args) => invoke(cmd, args).catch(e => String(e).replace(/^(ERR_PERMISSION_DENIED): .*/, "$1"));
Promise.all([said("plugin:window-state|filename"), said("plugin:notification|is_permission_granted").then(x => typeof x === "boolean" || x === null ? "boolean" : x),
  said("plugin:opener|open_url", { url: "https://example.com/" }), said("plugin:shell|execute", { program: "sh", args: [], options: {} }),
  said("plugin:process|exit", { code: 3 }), typeof window.Notification,
  said("plugin:dialog|ask", { message: "Ask" }), said("plugin:dialog|confirm", { message: "Confirm" })])
  .then(got => invoke("report", { got }));
</script>`}))
}

// both has the opener of Tauri and that of pkg/plugin. The bridge says which one the page means, and the application is
// asked about both.
func both() error {
	const open = "plugin:opener|open_url"
	reported := make(chan string, 1)
	var asked atomic.Int32
	router := ipc.NewRouter()
	router.Bind("report", func(_ context.Context, args json.RawMessage) (any, error) {
		reported <- string(args)
		return nil, nil
	})
	return Play(func(app *desktopapp.App) error {
		return plugin.RegisterAllOnRouter(router)
	}, func(app *desktopapp.App) error {
		if _, err := app.CreateWindow(core.WindowOptions{Label: "both", Visible: Hidden()}); err != nil {
			return err
		}
		select {
		case got := <-reported:
			if want := `{"got":["Not allowed to open url javascript:alert(1)","ERR_INVALID_ARGS: opener open_url rejected unsupported scheme \"javascript\""]}`; got != want {
				return fmt.Errorf("the page got %s, want %s", got, want)
			}
		case <-time.After(20 * time.Second):
			return errors.New("the page does not report")
		}
		if n := asked.Load(); n != 2 {
			return fmt.Errorf("the application was asked %d times", n)
		}
		return nil
	}, desktopapp.WithIPCPolicy(ipc.AllowAll()), desktopapp.WithTauriPlugins(tauriplugin.Opener()), desktopapp.WithDirectIPCHandler(func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
		if r.Cmd == open {
			asked.Add(1)
		}
		return router.Handle(ctx, r)
	}), desktopapp.WithAssetProvider("gouri", site{"index.html": `<!doctype html><script>
const url = "javascript:alert(1)", said = p => p.then(() => "opened", e => String(e && e.message || e));
Promise.all([said(window.__TAURI_INTERNALS__.invoke("` + open + `", { url })), said(window.__GOURI__.invoke("` + open + `", { url }))])
  .then(got => window.__TAURI_INTERNALS__.invoke("report", { got }));
</script>`}))
}

// site serves files of a test.
type site map[string]string

func (s site) ServeAsset(p string) ([]byte, string, error) {
	text, ok := s[p]
	if !ok {
		return nil, "", os.ErrNotExist
	}
	return []byte(text), "text/html; charset=utf-8", nil
}

type smokeAPI struct{}

func (smokeAPI) Greet(_ context.Context, args struct {
	Who string `json:"who"`
}) string {
	return "hi " + args.Who
}

func smoke() error {
	log := &Log{}
	binaries := ipc.NewBinaryRegistry()
	binaries.RegisterStatic("probe", []byte("GOURI-BIN"), "application/octet-stream")
	opts := append([]desktopapp.Option{
		desktopapp.WithLogger(slog.New(slog.NewJSONHandler(log, nil))),
		desktopapp.WithSmokeTest(30 * time.Second),
		desktopapp.WithInitScript(ipc.BridgeScript()),
		desktopapp.WithInitScript("window.fromScript = true"),
		desktopapp.WithAssetProvider("gouri", site{"index.html": `<!doctype html><script>
(async function () {
  var out = {};
  try {
    out.greet = await window.__TAURI_INTERNALS__.invoke("greet", { who: "you" });
    out.pong = await window.__GOURI__.invoke("ping", { n: 9007199254740991 });
    out.script = window.fromScript === true;` + smokeBinary + `
  } catch (e) { out.error = String(e); }
  await window.__GOURI__.invoke("report", out);
})();
</script>`}),
	}, withBinaries(binaries)...)
	app, err := desktopapp.New(publicassets.Serve, opts...)
	if err != nil {
		return err
	}
	if err := app.BindStruct(smokeAPI{}); err != nil {
		return err
	}
	app.Bind("ping", func(_ context.Context, args json.RawMessage) (any, error) { return args, nil })
	var got string
	app.Bind("report", func(_ context.Context, args json.RawMessage) (any, error) {
		got = string(args)
		app.Quit()
		return nil, nil
	})
	if _, err := app.CreateWindow(core.WindowOptions{Width: 480, Height: 320, URL: "gouri://localhost/index.html"}); err != nil {
		return err
	}
	if err := app.Run(); err != nil {
		return fmt.Errorf("%w\n%s", err, log)
	}
	if want := `{"greet":"hi you","pong":{"n":9007199254740991},"script":true` + smokeWant + `}`; got != want {
		return fmt.Errorf("the page reports %s, want %s\n%s", got, want, log)
	}
	return nil
}

func timeout() error {
	log := &Log{}
	app, err := desktopapp.New(publicassets.Serve, desktopapp.WithSmokeTest(250*time.Millisecond), desktopapp.WithLogger(slog.New(slog.NewJSONHandler(log, nil))))
	if err != nil {
		return err
	}
	if _, err := app.CreateWindow(core.WindowOptions{Label: "timeout", Width: 320, Height: 240}); err != nil {
		return err
	}
	if err = app.Run(); err == nil || !strings.Contains(log.String(), `"smoke_test_timeout"`) {
		return fmt.Errorf("Run = %v\n%s", err, log)
	}
	return nil
}

// reports serves a page that says, by a request, whether the script of the application ran and which objects of the
// bridge it sees: a page without IPC has no other way.
type reports struct {
	start    time.Time
	mu       sync.Mutex
	got      map[string]string
	created  map[string]time.Duration
	asked    map[string]time.Duration
	reported map[string]time.Duration
}

func newReports() *reports {
	return &reports{
		start:    time.Now(),
		got:      map[string]string{},
		created:  map[string]time.Duration{},
		asked:    map[string]time.Duration{},
		reported: map[string]time.Duration{},
	}
}

func (r *reports) markCreated(label string) {
	r.mu.Lock()
	r.created[label] = time.Since(r.start)
	r.mu.Unlock()
}

func (r *reports) diag(labels []string, elapsed time.Duration, loopRan bool, lastLoopTick time.Duration) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	fmtDur := func(m map[string]time.Duration, label string) string {
		d, ok := m[label]
		if !ok {
			return "never"
		}
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	var b strings.Builder
	for _, label := range labels {
		created := "no"
		if d, ok := r.created[label]; ok {
			created = fmt.Sprintf("yes (%dms)", d.Milliseconds())
		}
		fmt.Fprintf(&b, "window %q: created=%s page_first_asked=%s reported=%s value=%q\n",
			label, created, fmtDur(r.asked, label), fmtDur(r.reported, label), r.got[label])
	}
	if loopRan {
		fmt.Fprintf(&b, "event_loop_last_dispatched=%dms (%dms ago)",
			lastLoopTick.Milliseconds(), (elapsed - lastLoopTick).Milliseconds())
	} else {
		b.WriteString("event_loop_last_dispatched=never")
	}
	return b.String()
}

func (r *reports) ServeAsset(p string) ([]byte, string, error) {
	if rest, ok := strings.CutPrefix(p, "page-"); ok {
		if label, ok := strings.CutSuffix(rest, ".html"); ok {
			r.mu.Lock()
			if _, seen := r.asked[label]; !seen {
				r.asked[label] = time.Since(r.start)
			}
			r.mu.Unlock()
			p = "index.html"
		}
	}
	if p == "index.html" {
		return []byte(`<!doctype html><script>
new Image().src = "report-" + new URLSearchParams(location.search).get("w") + "-" + (typeof window.initRan) + "_" + ["__TAURI_INTERNALS__", "__GOURI_INTERNALS__", "__GOURI__", "isTauri"].map(function (k) { return k in window ? "1" : "0"; }).join("");
</script>`), "text/html; charset=utf-8", nil
	}
	if rest, ok := strings.CutPrefix(p, "report-"); ok {
		label, value, _ := strings.Cut(rest, "-")
		r.mu.Lock()
		if _, seen := r.reported[label]; !seen {
			r.reported[label] = time.Since(r.start)
		}
		r.got[label] = value
		r.mu.Unlock()
		return nil, "image/png", nil
	}
	return nil, "", os.ErrNotExist
}

func scripts() error {
	r := newReports()
	want := map[string]string{"with": "boolean_1111", "without": "boolean_0000", "configured": "boolean_0000"}
	labels := []string{"configured", "with", "without"}
	return Play(func(app *desktopapp.App) error {
		// A window that the configuration keeps from the IPC stays so if the call does not repeat it.
		return app.Configure(core.Config{App: core.AppConfig{Windows: []core.WindowOptions{{Label: "configured", DisableIPC: true}}}})
	}, func(app *desktopapp.App) error {
		var loopRan atomic.Bool
		var lastLoopTick atomic.Int64
		var inFlight atomic.Bool
		stop := make(chan struct{})
		defer close(stop)
		tickLoop := func() {
			if !inFlight.CompareAndSwap(false, true) {
				return
			}
			app.DispatchMainAsync(func() {
				lastLoopTick.Store(int64(time.Since(r.start)))
				loopRan.Store(true)
				inFlight.Store(false)
			})
		}
		tickLoop()
		go func() {
			t := time.NewTicker(500 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					tickLoop()
				}
			}
		}()

		for _, label := range labels {
			if _, err := app.CreateWindow(core.WindowOptions{Label: label, Width: 240, Height: 160, Visible: Hidden(),
				DisableIPC: label == "without", URL: "gouri://localhost/page-" + label + ".html?w=" + label}); err != nil {
				return err
			}
			r.markCreated(label)
		}
		err := Until("a report of every page", func() bool {
			r.mu.Lock()
			defer r.mu.Unlock()
			return len(r.got) == len(want)
		})
		r.mu.Lock()
		for _, label := range labels {
			if r.got[label] != want[label] {
				err = errors.Join(err, fmt.Errorf("window %q: %q, want %q", label, r.got[label], want[label]))
			}
		}
		r.mu.Unlock()
		if err != nil {
			err = fmt.Errorf("%w\n%s", err, r.diag(labels, time.Since(r.start), loopRan.Load(), time.Duration(lastLoopTick.Load())))
		}
		return err
	}, desktopapp.WithInitScript(ipc.BridgeScript()), desktopapp.WithInitScript("window.initRan = true"), desktopapp.WithAssetProvider("gouri", r))
}

func closing() error {
	var mu sync.Mutex
	var asked, destroyed []string
	allow := false
	return Play(nil, func(app *desktopapp.App) error {
		const label = "asks"
		w, err := app.CreateWindow(core.WindowOptions{Label: label, URL: "about:blank", Width: 300, Height: 200})
		if err != nil {
			return err
		}
		seen := func() (a, d int) {
			mu.Lock()
			defer mu.Unlock()
			return len(asked), len(destroyed)
		}
		if err := app.CloseWindow(label); err != nil {
			return err
		}
		if err := Until("the question", func() bool { a, _ := seen(); return a == 1 }); err != nil {
			return err
		}
		time.Sleep(200 * time.Millisecond)
		if !app.WindowExists(label) {
			return errors.New("the window closed against the answer")
		}
		mu.Lock()
		allow = true
		mu.Unlock()
		if err := app.CloseWindow(label); err != nil {
			return err
		}
		if err := Until("the end of the window", func() bool { _, d := seen(); return d == 1 && !app.WindowExists(label) }); err != nil {
			return err
		}
		if err := w.Eval("1"); !errors.Is(err, desktopapp.ErrWindowClosed) {
			return fmt.Errorf("Eval after the end: %v", err)
		}
		// Close asks nobody.
		w, err = app.CreateWindow(core.WindowOptions{Label: "silent", URL: "about:blank", Visible: Hidden()})
		if err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
		if err := Until("the end of the second window", func() bool { _, d := seen(); return d == 2 }); err != nil {
			return err
		}
		mu.Lock()
		defer mu.Unlock()
		if !slices.Equal(asked, []string{label, label}) || !slices.Equal(destroyed, []string{label, "silent"}) {
			return fmt.Errorf("asked %q, destroyed %q", asked, destroyed)
		}
		return nil
	}, desktopapp.WithOnWindowCloseRequested(func(label string) bool {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, label)
		return allow
	}), desktopapp.WithOnWindowDestroyed(func(label string) {
		mu.Lock()
		defer mu.Unlock()
		destroyed = append(destroyed, label)
	}))
}

// dialogs asks in OnWindowCloseRequested whether to close, as an application with unsaved changes does. The hook runs on
// the main thread and waits for the answer, so the dialog has to turn the loop there.
func dialogs() error {
	answers := make(chan string, 1)
	return Play(nil, func(app *desktopapp.App) error {
		const label = "unsaved"
		if _, err := app.CreateWindow(core.WindowOptions{Label: label, URL: "about:blank", Width: 300, Height: 200}); err != nil {
			return err
		}
		if err := app.CloseWindow(label); err != nil {
			return err
		}
		answered := ""
		answer := func() bool {
			select {
			case answered = <-answers:
				return true
			default:
				time.Sleep(100 * time.Millisecond)
				cancelDialog()
				return false
			}
		}
		if err := Until("the answer of the dialog", answer); err != nil {
			return err
		}
		if answered != "false <nil>" {
			return errors.New("the cancelled dialog answered " + answered)
		}
		// The loop goes on, and the window has stayed.
		app.DispatchMainSync(func() {})
		if !app.WindowExists(label) {
			return errors.New("the window closed against the answer")
		}
		// The same for a dialog that asks for files.
		go app.DispatchMainSync(func() {
			paths, chosen, err := desktopdialog.Open(context.Background(), desktopdialog.OpenDialogOptions{Title: "Open"})
			answers <- fmt.Sprint(paths, chosen, err)
		})
		if err := Until("the answer of the file dialog", answer); err != nil {
			return err
		}
		if answered != "[] false <nil>" {
			return errors.New("the cancelled file dialog answered " + answered)
		}
		app.DispatchMainSync(func() {})
		return nil
	}, desktopapp.WithOnWindowCloseRequested(func(label string) bool {
		yes, err := desktopdialog.Ask(ipc.WithNativeWindowLabel(context.Background(), label),
			desktopdialog.AskDialogOptions{Title: "Unsaved changes", Message: "Close without saving?"})
		answers <- fmt.Sprint(yes, err)
		return yes
	}))
}

// earlyDialog asks before Run, as a program does that cannot start: there is no loop yet, and at first no window. The
// application then runs as if nobody had asked.
func earlyDialog() error {
	ask := func(when string) error {
		done := make(chan struct{})
		defer close(done)
		go func() {
			for {
				select {
				case <-done:
					return
				case <-time.After(time.Second): // the dialog is there first, and with it what the system makes for it
					cancelDialog()
				}
			}
		}()
		yes, err := desktopdialog.Ask(context.Background(), desktopdialog.AskDialogOptions{Title: "Early", Message: when})
		if yes || err != nil {
			return fmt.Errorf("the cancelled dialog %s answered %v, %v", when, yes, err)
		}
		return nil
	}
	return Play(func(app *desktopapp.App) error {
		if err := ask("before the first window"); err != nil {
			return err
		}
		if _, err := app.CreateWindow(core.WindowOptions{Label: "early", URL: "about:blank", Width: 300, Height: 200}); err != nil {
			return err
		}
		return ask("before Run")
	}, func(app *desktopapp.App) error {
		if !app.WindowExists("early") {
			return errors.New("the window is gone")
		}
		return ownApplication(app)
	})
}

// hooks closes a window from the hook that an operation on it calls. The operation then works on a window that is
// going away, and must not touch what the system freed.
func hooks() error {
	return Play(nil, func(app *desktopapp.App) error {
		var target atomic.Pointer[desktopapp.Window]
		var ran atomic.Int32
		closeTarget := func(label string) {
			if w := target.Load(); w != nil && w.ID() == label && target.CompareAndSwap(w, nil) {
				ran.Add(1)
				_ = w.Close()
			}
		}
		app.SetOnWindowFocusChanged(func(label string, _ bool) { closeTarget(label) })
		app.SetOnWindowResized(func(label string, _, _ int) { closeTarget(label) })
		var errs []error
		for i, op := range []func(w *desktopapp.Window) error{
			func(w *desktopapp.Window) error { return errors.Join(w.Hide(), w.Show(), w.Focus()) },
			func(w *desktopapp.Window) error { w.SetSize(700, 500); return nil },
			func(w *desktopapp.Window) error { return errors.Join(w.SetFullscreen(true), w.SetFullscreen(false)) },
			func(w *desktopapp.Window) error {
				return errors.Join(w.Maximize(), w.SetPosition(10, 10), w.Unmaximize())
			},
			func(w *desktopapp.Window) error { return errors.Join(w.SetDecorations(false), w.SetDecorations(true)) },
			func(w *desktopapp.Window) error { return errors.Join(w.Minimize(), w.Unminimize()) },
		} {
			label := fmt.Sprintf("victim-%d", i)
			made, err := app.CreateWindow(core.WindowOptions{Label: label, URL: "about:blank", Width: 400, Height: 300, Resizable: true})
			if err != nil {
				return err
			}
			w := made.(*desktopapp.Window)
			time.Sleep(300 * time.Millisecond) // the events of the start
			target.Store(w)
			app.DispatchMainSync(func() {
				if err := op(w); err != nil && !onlyClosed(err) {
					errs = append(errs, fmt.Errorf("operation %d: %w", i, err))
				}
			})
			time.Sleep(700 * time.Millisecond) // the events it causes, an animation of the system among them
			target.Store(nil)
			_ = w.Close()
			if err := Until("the end of "+label, func() bool { return !app.WindowExists(label) }); err != nil {
				errs = append(errs, err)
			}
			if err := w.Show(); !errors.Is(err, desktopapp.ErrWindowClosed) {
				errs = append(errs, fmt.Errorf("Show after the end: %v", err))
			}
		}
		if ran.Load() < 3 {
			errs = append(errs, fmt.Errorf("only %d hooks ran, so this proves nothing", ran.Load()))
		}
		return errors.Join(errs...)
	})
}

func onlyClosed(err error) bool {
	if all, ok := err.(interface{ Unwrap() []error }); ok {
		return !slices.ContainsFunc(all.Unwrap(), func(e error) bool { return !onlyClosed(e) })
	}
	return errors.Is(err, desktopapp.ErrWindowClosed)
}

func gone() error {
	return Play(nil, func(app *desktopapp.App) error {
		made, err := app.CreateWindow(core.WindowOptions{Label: "gone", URL: "about:blank", Width: 300, Height: 200})
		if err != nil {
			return err
		}
		w := made.(*desktopapp.Window)
		// Calls from many goroutines, some of which come after the end.
		var wait sync.WaitGroup
		for range 20 {
			wait.Go(func() {
				for range 20 {
					_ = w.Eval("1")
					w.SetTitle("x")
					w.SetSize(310, 210)
					_ = app.EmitTo("gone", "x", 1)
					_, _ = w.InnerSize()
				}
			})
		}
		time.Sleep(20 * time.Millisecond)
		if err := w.Close(); err != nil {
			return err
		}
		wait.Wait()
		if err := Until("the end", func() bool { return !app.WindowExists("gone") }); err != nil {
			return err
		}
		for name, err := range map[string]error{"Eval": w.Eval("1"), "Show": w.Show(), "Focus": w.Focus(), "LoadURL": w.LoadURL("about:blank"),
			"LoadHTML": w.LoadHTML("x", ""), "SetFullscreen": w.SetFullscreen(true)} {
			if !errors.Is(err, desktopapp.ErrWindowClosed) {
				return fmt.Errorf("%s on a closed window: %v", name, err)
			}
		}
		width, height := w.InnerSize()
		if w.NativeHandle() != 0 || w.WebviewHandle() != 0 || w.IsVisible() || w.IsFullscreen() || width != 0 || height != 0 {
			return errors.New("a closed window has a handle, a size or a state")
		}
		if _, err := app.CreateWindow(core.WindowOptions{Label: w.ID(), URL: "about:blank", Visible: Hidden()}); err != nil {
			return err
		}
		if zoom, ok := made.(interface{ SetZoom(float64) error }); ok {
			if err := zoom.SetZoom(2); !errors.Is(err, desktopapp.ErrWindowClosed) {
				return fmt.Errorf("SetZoom after label reuse: %v", err)
			}
		}
		if icon, ok := made.(interface{ SetIcon([]byte, int, int) error }); ok {
			if err := icon.SetIcon([]byte{0, 0, 0, 255}, 1, 1); !errors.Is(err, desktopapp.ErrWindowClosed) {
				return fmt.Errorf("SetIcon after label reuse: %v", err)
			}
		}
		return nil
	})
}

// keeper answers a page of its own scheme.
type keeper struct {
	late, stopped chan desktopapp.SchemeTask
	result        chan string
}

func (k *keeper) StartURLSchemeTask(task desktopapp.SchemeTask) {
	switch u := task.URL(); {
	case strings.HasSuffix(u, "/page"):
		_ = task.Respond(200, map[string]string{"Content-Type": "text/html"}, []byte(`<!doctype html><script>
(async function () {
  var out;
  try {
    var r = await fetch("echo", { method: "POST", body: "body" });
    var text = await r.text(), failed;
    try { failed = !(await fetch("fails")).ok; } catch (e) { failed = true; }
    out = [r.status, r.headers.get("X-Window"), text, "failed " + failed, await (await fetch("soon")).text()].join("|");
  } catch (e) { out = String(e); }
  await fetch("result", { method: "POST", body: out });
  fetch("late");
})();
</script>`))
	case strings.HasSuffix(u, "/echo"):
		_ = task.Respond(201, map[string]string{"X-Window": task.WindowLabel()}, []byte(task.Method()+" "+string(task.Body())))
	case strings.HasSuffix(u, "/soon"):
		go func() {
			time.Sleep(100 * time.Millisecond)
			_ = task.Respond(200, nil, []byte("later"))
		}()
	case strings.HasSuffix(u, "/result"):
		k.result <- string(task.Body())
		_ = task.Respond(200, nil, nil)
	case strings.HasSuffix(u, "/late"):
		k.late <- task
	default:
		task.Fail(errors.New("refused"))
	}
}

func (k *keeper) StopURLSchemeTask(task desktopapp.SchemeTask) { k.stopped <- task }

func requests() error {
	k := &keeper{late: make(chan desktopapp.SchemeTask, 1), stopped: make(chan desktopapp.SchemeTask, 1), result: make(chan string, 1)}
	return Play(func(app *desktopapp.App) error {
		app.RegisterSchemeHandler("probe", k)
		return nil
	}, func(app *desktopapp.App) error {
		w, err := app.CreateWindow(core.WindowOptions{Label: "asks", URL: "probe://localhost/page", Visible: Hidden()})
		if err != nil {
			return err
		}
		wait := time.After(20 * time.Second)
		select {
		case got := <-k.result:
			if want := "201|asks|POST body|failed true|later"; got != want {
				return fmt.Errorf("the page got %q, want %q", got, want)
			}
		case <-wait:
			return errors.New("the page reported nothing")
		}
		var task desktopapp.SchemeTask
		select {
		case task = <-k.late:
		case <-wait:
			return errors.New("the last request did not come")
		}
		ctx := desktopapp.SchemeTaskContext(task)
		if ctx.Err() != nil {
			return fmt.Errorf("the context of a request that waits: %w", ctx.Err())
		}
		if err := w.Close(); err != nil {
			return err
		}
		select {
		case stopped := <-k.stopped:
			if stopped != task {
				return errors.New("another request was stopped")
			}
		case <-wait:
			return errors.New("the end of the window did not stop its request")
		}
		if ctx.Err() == nil {
			return errors.New("the context of the request survived its window")
		}
		if task.Respond(200, nil, []byte("too late")) == nil {
			return errors.New("a stopped request took an answer")
		}
		return nil
	})
}

func liveResize() error {
	var mu sync.Mutex
	var got []string
	return Play(nil, func(app *desktopapp.App) error {
		w, err := app.CreateWindow(core.WindowOptions{Label: "live", URL: "about:blank", Width: 300, Height: 200, Resizable: true})
		if err != nil {
			return err
		}
		// A page that is still loading can take the focus, which ends the resize.
		if err := errors.Join(w.(*desktopapp.Window).LoadHTML("<!doctype html><title>live</title>", ""),
			Until("the page", func() bool { return DocumentTitle(app, w) == "live" }),
			resizeByHand(app, w.(*desktopapp.Window))); err != nil {
			return err
		}
		if err := Until("the begin and the end", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return slices.Equal(got, []string{"live true", "live false"})
		}); err != nil {
			mu.Lock()
			defer mu.Unlock()
			return fmt.Errorf("%w, got %q", err, got)
		}
		return nil
	}, desktopapp.WithOnWindowLiveResize(func(label string, resizing bool) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, fmt.Sprint(label, " ", resizing))
	}))
}

func quitEarly() error {
	app, err := desktopapp.New(publicassets.Serve, desktopapp.WithSmokeTest(20*time.Second))
	if err != nil {
		return err
	}
	if _, err := app.CreateWindow(core.WindowOptions{URL: "about:blank", Visible: Hidden()}); err != nil {
		return err
	}
	app.Quit()
	return app.Run()
}

// elsewhere has a goroutine set the application up, which holds another thread. Its window waits for Run, and that of the
// main goroutine does not.
func elsewhere() error {
	var app *desktopapp.App
	made := make(chan error)
	go func() {
		runtime.LockOSThread()
		var err error
		app, err = desktopapp.New(publicassets.Serve, desktopapp.WithSmokeTest(limit))
		made <- err
		if err == nil {
			_, err = app.CreateWindow(core.WindowOptions{Label: "first", URL: "about:blank", Visible: Hidden()})
			made <- err
			app.Quit()
		}
	}()
	if err := <-made; err != nil {
		return err
	}
	if _, err := app.CreateWindow(core.WindowOptions{Label: "keep", URL: "about:blank", Visible: Hidden()}); err != nil {
		return err
	}
	select {
	case err := <-made:
		return fmt.Errorf("the window of the goroutine does not wait for Run: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	created := make(chan error, 1)
	go func() { created <- <-made }()
	return errors.Join(app.Run(), <-created)
}

func wrongThread() error {
	app, err := desktopapp.New(publicassets.Serve, desktopapp.WithSmokeTest(20*time.Second))
	if err != nil {
		return err
	}
	done := make(chan error)
	go func() {
		runtime.LockOSThread()
		done <- app.Run()
	}()
	select {
	case err := <-done:
		if err == nil {
			return errors.New("Run on another thread than the one of NewApp returned no error")
		}
		return nil
	case <-time.After(15 * time.Second):
		return errors.New("Run on another thread than the one of NewApp hangs")
	}
}

func menu() error {
	clicked := make(chan string, 1)
	file := core.MenuItem{Label: "File", Submenu: []core.MenuItem{{ID: "save", Label: "Save", Accelerator: "CmdOrCtrl+S"}, {Role: "separator"}, {Role: "quit"}}}
	edit := core.MenuItem{Label: "Edit", Submenu: []core.MenuItem{{ID: "other", Label: "Other"}, {Role: "copy"}, {Role: "paste"}}}
	return Play(nil, func(app *desktopapp.App) error {
		w, err := app.CreateWindow(core.WindowOptions{Label: "menu", URL: "about:blank", Width: 300, Height: 200})
		if err != nil {
			return err
		}
		for _, step := range []struct {
			set  []core.MenuItem
			want string
		}{{nil, "save"}, {[]core.MenuItem{edit, file}, "other"}, {[]core.MenuItem{file}, "save"}} {
			if step.set != nil {
				if err := app.SetMenu(step.set); err != nil {
					return err
				}
			}
			app.DispatchMainSync(func() { err = clickFirst(w.(*desktopapp.Window)) })
			if err != nil {
				return err
			}
			select {
			case got := <-clicked:
				if got != step.want {
					return fmt.Errorf("the first item is %q, want %q", got, step.want)
				}
			case <-time.After(10 * time.Second):
				return errors.New("no click arrived")
			}
		}
		return nil
	}, desktopapp.WithMenu([]core.MenuItem{file}), desktopapp.WithMenuHandler(func(id string) { clicked <- id }))
}

// before calls what an application may use between NewApp and its first window.
func before() error {
	exit, reopened := false, 0
	var opened []string
	app, err := desktopapp.New(publicassets.Serve,
		desktopapp.WithOnExitRequested(func() bool { return exit }),
		desktopapp.WithOnOpenURLs(func(urls []string) { opened = urls }),
		desktopapp.WithOnReopen(func(bool) bool { reopened++; return true }))
	if err != nil {
		return err
	}
	if app.RequestExit() {
		return errors.New("RequestExit against the answer")
	}
	if a, ok := any(app).(interface {
		DispatchOpenURLs([]string)
		HandleReopen(bool) bool
	}); ok { // not on macOS, where the system calls the hooks
		a.DispatchOpenURLs([]string{"a:1", "a:2"})
		if !a.HandleReopen(false) || reopened != 1 || !slices.Equal(opened, []string{"a:1", "a:2"}) {
			return fmt.Errorf("reopened %d times, opened %q", reopened, opened)
		}
	}
	if _, ok := app.GetWindow("main"); ok || len(app.Windows()) != 0 || len(app.ListWindows()) != 0 {
		return errors.New("there is a window")
	}
	for name, err := range map[string]error{
		"MinimizeWindow":                         app.MinimizeWindow("missing"),
		"MaximizeWindow":                         app.MaximizeWindow("missing"),
		"SetWindowFullscreen":                    app.SetWindowFullscreen("missing", true),
		"CenterWindow":                           app.CenterWindow("missing"),
		"SetWindowTheme":                         app.SetWindowTheme("missing", "dark"),
		"SetWindowDecorations":                   app.SetWindowDecorations("missing", false),
		"EmitTo a value that JSON does not have": app.EmitTo("missing", "x", make(chan int)),
	} {
		if err == nil {
			return errors.New(name + " returned no error")
		}
	}
	if err := app.Emit("x", nil); err != nil { // nobody hears it
		return err
	}
	exit = true
	if !app.RequestExit() {
		return errors.New("RequestExit against the answer, the second time")
	}
	return nil
}

// geometry sets sizes and positions in physical pixels and reads them back.
func geometry() error {
	return Play(nil, func(app *desktopapp.App) error {
		made, err := app.CreateWindow(core.WindowOptions{Label: "geometry", URL: "about:blank", Width: 320, Height: 220, Resizable: true})
		if err != nil {
			return err
		}
		w := made.(*desktopapp.Window)
		scale := w.ScaleFactor()
		near := func(what string, get func() (int, int), x, y int) error {
			var gx, gy int
			slack := int(scale) + 1
			err := Until(what, func() bool {
				gx, gy = get()
				return max(gx-x, x-gx) <= slack && max(gy-y, y-gy) <= slack
			})
			if err != nil {
				return fmt.Errorf("%w: %d,%d, want %d,%d at scale %g", err, gx, gy, x, y, scale)
			}
			return nil
		}
		if err := near("the first size", w.InnerSize, int(320*scale), int(220*scale)); err != nil {
			return err
		}
		width, height := int(400*scale), int(300*scale)
		w.SetSize(width, height)
		if err := near("SetSize", w.InnerSize, width, height); err != nil {
			return err
		}
		if err := w.SetPosition(120, 140); err != nil {
			return err
		}
		return near("SetPosition", w.OuterPosition, 120, 140)
	})
}

func cancelLoad() error {
	k := &keeper{late: make(chan desktopapp.SchemeTask, 1), stopped: make(chan desktopapp.SchemeTask, 1)}
	return Play(func(a *desktopapp.App) error {
		a.RegisterSchemeHandler("probe", k)
		return nil
	}, func(a *desktopapp.App) error {
		x, err := a.CreateWindow(core.WindowOptions{Label: "cancel", URL: "probe://localhost/late", Visible: Hidden()})
		if err != nil {
			return err
		}
		var task desktopapp.SchemeTask
		select {
		case task = <-k.late:
		case <-time.After(10 * time.Second):
			return errors.New("request did not start")
		}
		if err := x.(*desktopapp.Window).LoadHTML("<title>next</title>", ""); err != nil {
			return err
		}
		select {
		case stopped := <-k.stopped:
			if stopped != task {
				return errors.New("wrong task stopped")
			}
			return nil
		case <-time.After(5 * time.Second):
			return errors.New("navigation did not stop the pending task")
		}
	})
}
