//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugindeeplink

import (
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

// start builds an application with the plugin and its settings.
func start(t *testing.T, d *DeepLink, settings string, args ...string) (*tauri.App, *tauri.Plugin, error) {
	t.Helper()
	return startVersion(t, d, "", settings, args...)
}

func startVersion(t *testing.T, d *DeepLink, version, settings string, args ...string) (*tauri.App, *tauri.Plugin, error) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	p := d.plugin(append([]string{"app"}, args...))
	b, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Plugin(p)
	if err != nil {
		t.Fatal(err)
	}
	var config tauriutils.Config
	config.Identifier = "io.github.choism4.gouri.test"
	if settings != "" {
		config.Plugins = tauriutils.PluginConfig{"deep-link": json.RawMessage(settings)}
	}
	app, err := b.Build(&tauri.Context{Config: config, TauriPluginVersions: map[string]string{"deep-link": version}})
	if err == nil {
		t.Cleanup(app.Close)
	}
	return app, p, err
}

func call(t *testing.T, p *tauri.Plugin, command, args string) string {
	t.Helper()
	got := make(chan ipc.InvokeResponse, 1)
	r := ipc.NewInvokeResolver(nil, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) { got <- r }, command, 1, 2)
	if !p.ExtendAPI(ipc.Invoke{Message: ipc.NewInvokeMessage(nil, command, ipc.NewInvokeBodyJSON(json.RawMessage(args)), nil), Resolver: r}) {
		t.Fatal(command, "is no command")
	}
	answer := <-got
	if answer.IsErr {
		return "error " + answer.Err.Error()
	}
	return answer.Ok.JSON
}

func TestURLOfTheCommandLine(t *testing.T) {
	const one, list = `{"desktop":{"schemes":["my-app"]}}`, `{"desktop":[{"schemes":["x"]},{"schemes":["my-app"],"name":"n","role":"None","domains":["d"]}]}`
	for _, c := range []struct {
		goos, settings string
		args           []string
		want           string
	}{
		{"linux", one, []string{"my-app://a/b c"}, `["my-app://a/b%20c"]`},
		{"windows", list, []string{"MY-APP:x"}, `["my-app:x"]`},
		{"darwin", one, []string{"my-app://a"}, "null"},
		{"linux", one, []string{"my-app://a", "b"}, "null"},
		{"linux", one, []string{"other://a"}, "null"},
		{"linux", one, []string{"no url"}, "null"},
		{"linux", one, nil, "null"},
		{"linux", "", []string{"my-app://a"}, "null"},
		{"linux", "null", []string{"my-app://a"}, "null"},
		{"linux", "{}", []string{"my-app://a"}, "null"},
	} {
		_, p, err := start(t, &DeepLink{goos: c.goos}, c.settings, c.args...)
		if err != nil {
			t.Errorf("%+v: %v", c, err)
			continue
		}
		if got := call(t, p, "get_current", "{}"); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

func TestSettings(t *testing.T) {
	const untagged = "data did not match any variant of untagged enum DesktopProtocol"
	for settings, want := range map[string]string{
		`{"desktop":{"scheme":["x"]}}`:           untagged,
		`{"desktop":["x"]}`:                      untagged,
		`{"desktop":{"schemes":"x"}}`:            untagged,
		`{"desktop":{"schemes":[],"role":"me"}}`: untagged,
		`{"desktop":null}`:                       untagged,
		`{"mobile":[{"host":"https://a.b"}]}`:    "host `https://a.b` cannot start with a scheme, please remove the `https://` prefix",
	} {
		_, _, err := start(t, &DeepLink{goos: "linux"}, settings)
		if err == nil || !strings.Contains(err.Error(), "Error deserializing 'plugins.deep-link' within your Tauri configuration: "+want) {
			t.Errorf("%s: %v", settings, err)
		}
	}
	if _, _, err := start(t, &DeepLink{goos: "linux"}, `{"mobile":[{"host":"a.b","scheme":["https"],"appLink":true},{"scheme":["x"]}],"desktop":[]}`); err != nil {
		t.Error(err)
	}
}

func TestOpenedURLs(t *testing.T) {
	d := &DeepLink{goos: "darwin"}
	app, p, err := start(t, d, "")
	if err != nil {
		t.Fatal(err)
	}
	var events []string
	if _, err := app.Handle().Listen(newURL, func(e event.Event) { events = append(events, e.Payload()) }); err != nil {
		t.Fatal(err)
	}
	var heard [][]string
	if err := d.OnOpenURL(func(urls []string) { heard = append(heard, urls) }); err != nil {
		t.Fatal(err)
	}
	a, err := url.Parse("my-app://a")
	if err != nil {
		t.Fatal(err)
	}
	p.OnEvent(app.Handle(), tauri.RunEvent{Runtime: tauriruntime.RunEventOpened{URLs: []*url.URL{a, a}}})
	if want := `["my-app://a","my-app://a"]`; len(events) != 1 || events[0] != want || call(t, p, "get_current", "{}") != want {
		t.Error(events)
	}
	// A page can send the event too. What is no list of URLs is not heard.
	for _, payload := range []any{"x", nil, []string{"no url"}, []any{1}, []any{"c:a", nil}, []string{}, []string{"b:c"}} {
		if err := app.Handle().Emit(newURL, payload); err != nil {
			t.Error(err)
		}
	}
	if len(heard) != 3 || heard[1] == nil || len(heard[1]) != 0 || !slices.Equal(heard[0], []string{"my-app://a", "my-app://a"}) || !slices.Equal(heard[2], []string{"b:c"}) {
		t.Errorf("%q", heard)
	}
	// Only macOS has the event of the system in the plugin.
	d.goos = "linux"
	p.OnEvent(app.Handle(), tauri.RunEvent{Runtime: tauriruntime.RunEventOpened{}})
	if len(d.Current()) != 2 {
		t.Error(d.Current())
	}
}

func TestSchemesOnMacOS(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("other systems can register")
	}
	d := &DeepLink{goos: "darwin"}
	_, p, err := start(t, d, `{"desktop":{"schemes":["a"]}}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"register", "unregister", "is_registered"} {
		if got := call(t, p, command, `{"protocol":"a"}`); got != "error unsupported platform" {
			t.Error(command, got)
		}
		if got := call(t, p, command, `{}`); !strings.Contains(got, "missing required key protocol") {
			t.Error(command, got)
		}
	}
	if d.RegisterAll() != ErrUnsupportedPlatform || (&DeepLink{}).RegisterAll() != nil {
		t.Error("register_all")
	}
}

func TestRegisterAllOfNothing(t *testing.T) {
	if err := (&DeepLink{}).RegisterAll(); err != nil {
		t.Error(err)
	}
}
