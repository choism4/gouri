//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/desktopadapter"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/tauriplugin"
)

func made(opts ...Option) *App {
	a := &App{hooks: desktopadapter.NewHooks(desktopadapter.Callbacks{}), schemes: map[string]scheme{}}
	for _, o := range opts {
		o(a)
	}
	return a
}

type nothing struct{}

func (nothing) ServeAsset(string) ([]byte, string, error) { return nil, "", nil }

func TestOptions(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := func(context.Context, []byte) (string, error) { return "", nil }
	here := t.TempDir()
	for name, tc := range map[string]struct {
		option Option
		set    func(*App) bool
	}{
		"WithSetup":                        {WithSetup(func(core.App) error { return nil }), func(a *App) bool { return a.set.setup != nil }},
		"WithLogger":                       {WithLogger(logger), func(a *App) bool { return a.Logger() == logger }},
		"WithInitScript":                   {WithInitScript("a"), func(a *App) bool { return slices.Equal(a.set.initScripts, []string{"a"}) }},
		"WithRouter":                       {WithRouter(router), func(a *App) bool { return a.set.router != nil }},
		"WithMainThreadCommands":           {WithMainThreadCommands("plugin:fs|readFile"), func(a *App) bool { return a.set.mainThread["plugin:fs|read_file"] }},
		"WithDirectIPCHandler":             {WithDirectIPCHandler(func(context.Context, core.InvokeRequest) core.InvokeResponse { return core.InvokeResponse{} }), func(a *App) bool { return a.set.direct != nil }},
		"WithAssetProvider":                {WithAssetProvider(" Custom ", nothing{}), func(a *App) bool { return a.schemes["custom"].provider != nil && !a.answersApp() }},
		"WithSchemeHandler":                {WithSchemeHandler("gouri", SchemeHandlerFunc(func(SchemeTask) {})), func(a *App) bool { return a.schemes["gouri"].handler != nil && a.answersApp() }},
		"WithSmokeTest":                    {WithSmokeTest(0), func(a *App) bool { return a.set.settings.SmokeTest && a.set.smoke.SmokeTimeout == 10*time.Second }},
		"WithDevMode":                      {WithDevMode(true), func(a *App) bool { return a.set.settings.DevMode }},
		"WithMenu":                         {WithMenu([]core.MenuItem{{ID: "a"}}), func(a *App) bool { return len(a.menuItems) == 1 }},
		"WithMenuHandler":                  {WithMenuHandler(func(string) {}), func(a *App) bool { return a.menuHandler != nil }},
		"WithUserAgent":                    {WithUserAgent("x"), func(a *App) bool { return a.set.settings.UserAgent == "x" }},
		"WithDataDirectory":                {WithDataDirectory(here), func(a *App) bool { return a.set.dataDirectory == here && a.set.err == nil }},
		"WithDataDirectory, relative":      {WithDataDirectory("data"), func(a *App) bool { return a.set.dataDirectory == "" && a.set.err != nil }},
		"WithLocalOrigins":                 {WithLocalOrigins("http://127.0.0.1:8080"), func(a *App) bool { return slices.Equal(a.set.origins, []string{"http://127.0.0.1:8080"}) }},
		"WithLocalOrigins, a pattern":      {WithLocalOrigins("http://*"), func(a *App) bool { return a.set.err != nil && a.set.origins == nil }},
		"WithTauriPlugins":                 {WithTauriPlugins(tauriplugin.Dialog(), tauriplugin.Opener()), func(a *App) bool { return len(a.set.plugins) == 2 && a.set.err == nil }},
		"WithTauriPlugins, another one":    {WithTauriPlugins(tauriplugin.Plugin{Name: "x"}), func(a *App) bool { return a.set.err != nil && a.set.plugins == nil }},
		"WithCapabilityRouter":             {WithCapabilityRouter(ipc.NewRouter()), func(a *App) bool { return a.set.capabilityRouter != nil }},
		"WithIPCPolicy":                    {WithIPCPolicy(&ipc.IPCPolicy{DefaultDeny: true}), func(a *App) bool { return a.policy != nil && a.policy.DefaultDeny }},
		"WithOnWindowCloseRequested":       {WithOnWindowCloseRequested(func(string) bool { return true }), hook("OnCloseRequested")},
		"WithOnExitRequested":              {WithOnExitRequested(func() bool { return true }), hook("OnExitRequested")},
		"WithOnReopen":                     {WithOnReopen(func(bool) bool { return true }), hook("OnReopen")},
		"WithOnOpenURLs":                   {WithOnOpenURLs(func([]string) {}), hook("OnOpenURLs")},
		"WithOnNavigation":                 {WithOnNavigation(func(core.NavigationRequest) bool { return true }), hook("OnNavigation")},
		"WithOnPageLoad":                   {WithOnPageLoad(func(core.PageLoadEvent) {}), hook("OnPageLoad")},
		"WithOnDownload":                   {WithOnDownload(func(core.DownloadEvent) core.DownloadDecision { return core.DownloadDecision{} }), hook("OnDownload")},
		"WithOnWindowFocusChanged":         {WithOnWindowFocusChanged(func(string, bool) {}), hook("OnFocused")},
		"WithOnWindowResized":              {WithOnWindowResized(func(string, int, int) {}), hook("OnResized")},
		"WithOnWindowMoved":                {WithOnWindowMoved(func(string, int, int) {}), hook("OnMoved")},
		"WithOnWindowDestroyed":            {WithOnWindowDestroyed(func(string) {}), hook("OnDestroyed")},
		"WithOnWindowLiveResize":           {WithOnWindowLiveResize(func(string, bool) {}), hook("OnLiveResize")},
		"WithOnWindowDPIChanged":           {WithOnWindowDPIChanged(func(string, float64) {}), hook("OnDPIChanged")},
		"WithOnWebContentProcessTerminate": {WithOnWebContentProcessTerminate(func(string) {}), hook("OnWebContentProcessTerminate")},
	} {
		if tc.set(made(WithLogger(nil), WithLocalOrigins(), WithSchemeHandler("", nil), WithAssetProvider("x", nil))) {
			t.Errorf("%s: set without the option", name)
		}
		if !tc.set(made(tc.option)) {
			t.Errorf("%s has no effect", name)
		}
	}
}

func hook(name string) func(*App) bool {
	return func(a *App) bool { return !reflect.ValueOf(a.hooks.Get()).FieldByName(name).IsNil() }
}

// SetWindowLifecycleHooks changes the hooks that it has and leaves the others.
func TestLifecycleHooks(t *testing.T) {
	a := made(WithOnReopen(func(bool) bool { return true }),
		WithWindowLifecycleHooks(core.WindowLifecycleHooks{OnResized: func(string, int, int) {}}))
	if !hook("OnReopen")(a) || !hook("OnResized")(a) || hook("OnFocused")(a) {
		t.Fatalf("%+v", a.hooks.Get())
	}
}

func TestSmokeTestOptionsFromEnv(t *testing.T) {
	t.Setenv("GOURI_SMOKE_TEST", "")
	if o := SmokeTestOptionsFromEnv(); len(o) != 0 {
		t.Fatal("a smoke test that nobody asked for")
	}
	t.Setenv("GOURI_SMOKE_TEST", "Yes")
	t.Setenv("GOURI_SMOKE_TIMEOUT", "30s")
	if a := made(SmokeTestOptionsFromEnv()...); !a.set.settings.SmokeTest || a.set.smoke.SmokeTimeout != 30*time.Second {
		t.Fatalf("%+v", a.set)
	}
}

// A task ends once: by an answer, a failure or a stop.
func TestSchemeTask(t *testing.T) {
	log := &strings.Builder{}
	a := made(WithLogger(slog.New(slog.NewTextHandler(log, nil))))
	var tasks []SchemeTask
	handle := a.tasks(SchemeHandlerFunc(func(task SchemeTask) { tasks = append(tasks, task) }))
	ctx := ipc.WithNativeWindowLabel(context.Background(), "main")
	var got []int
	ask := func() SchemeTask {
		handle(ctx, "POST", "x://localhost/a", map[string]string{"A": "b"}, []byte("body"), func(status int, _ map[string]string, _ []byte) { got = append(got, status) })
		return tasks[len(tasks)-1]
	}
	first := ask()
	if first.Method() != "POST" || first.URL() != "x://localhost/a" || first.Headers()["A"] != "b" || string(first.Body()) != "body" || first.WindowLabel() != "main" {
		t.Fatalf("%+v", first)
	}
	first.Headers()["A"] = "changed"
	if first.Headers()["A"] != "b" {
		t.Error("the headers of a task can be changed from outside")
	}
	if SchemeTaskContext(first) != ctx {
		t.Error("the context is another one")
	}
	if err := first.Respond(0, nil, nil); err != nil { // no status is 200
		t.Fatal(err)
	}
	if first.Respond(200, nil, nil) == nil {
		t.Error("a second answer")
	}
	ask().Fail(errTaskDone)
	if !slices.Equal(got, []int{200, 500}) || !strings.Contains(log.String(), "scheme_task_failed") {
		t.Fatalf("%v\n%s", got, log)
	}
}

func TestCommandKey(t *testing.T) {
	for _, x := range [][3]string{
		{"Cmd+Z", "linux", "CmdOrCtrl+Z"},
		{"Shift+command+Z", "linux", "Shift+CmdOrCtrl+Z"},
		{"Cmd++", "linux", "CmdOrCtrl++"},
		{"Super+Z", "linux", "Super+Z"},
		{"", "linux", ""},
		{"Cmd+Z", "darwin", "Cmd+Z"},
		{"Cmd+Z", "windows", "Cmd+Z"},
	} {
		if got := commandKey(x[0], x[1]); got != x[2] {
			t.Errorf("commandKey(%q, %q) = %q, want %q", x[0], x[1], got, x[2])
		}
	}
}

func TestExplicitDevtools(t *testing.T) {
	t.Setenv("GOURI_DEV", "1")
	t.Setenv("GOURI_DEV_URL", "http://localhost:3000")
	for _, tc := range []struct{ production, explicit, want bool }{
		{true, true, true},
		{true, false, false},
		{false, false, true},
	} {
		restore := buildmode.SetProductionForTest(tc.production)
		a := made(WithDevMode(tc.explicit))
		a.bindings = desktopadapter.NewBindings(desktopadapter.BindingOptions{})
		o, err := a.options(nil)
		restore()
		if err != nil {
			t.Fatal(err)
		}
		rt := o.Runtime.(wryrt.Type)
		if rt.Devtools != tc.want || rt.DebugAssertions {
			t.Errorf("production=%t explicit=%t: devtools=%t debug=%t", tc.production, tc.explicit, rt.Devtools, rt.DebugAssertions)
		}
		if tc.production && (o.Settings.EnvDevURL != "" || o.Settings.EnvDev != "") {
			t.Error("production used the development environment")
		}
	}
}

func TestGuestOnlyDoesNotRegister(t *testing.T) {
	fs := tauriplugin.FS()
	guest := tauriplugin.GuestOnly(tauriplugin.GuestOnly(fs))
	a := made(WithTauriPlugins(guest, tauriplugin.OS()))
	if a.set.err != nil || !slices.Equal(a.set.guestOnly, []string{"fs"}) || len(a.set.plugins) != 1 || a.set.plugins[0].Name != "os" {
		t.Fatalf("registered guests %v, plugins %v: %v", a.set.guestOnly, a.set.plugins, a.set.err)
	}
	override := made(WithTauriPlugins(guest), WithTauriPlugins(fs))
	if len(override.set.plugins) != 1 || len(override.set.globalAPIs) != 1 {
		t.Error("a compiled script must occur only once when adding an explicit backend")
	}
	both := made(WithTauriPlugins(fs, tauriplugin.OS()))
	if len(both.set.plugins) != 2 || len(a.set.globalAPIs) != 2 || !slices.Equal(a.set.globalAPIs, both.set.globalAPIs) {
		t.Fatal("missing a compiled JavaScript API or modified the original registration")
	}
}

func TestImportedMainThreadCommandNames(t *testing.T) {
	const camel = "plugin:reader|listEntries"
	const snake = "plugin:reader|list_entries"
	for _, name := range []string{camel, snake} {
		var a App
		WithMainThreadCommands(name)(&a)
		for _, command := range []string{camel, snake} {
			if a.set.async(command, true) != (command != name) || a.set.async(snake, false) {
				t.Errorf("registered %q, dispatch %q", name, command)
			}
		}
	}
}
