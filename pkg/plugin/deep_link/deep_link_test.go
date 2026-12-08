package deep_link

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type mockBackend struct {
	mu      sync.Mutex
	schemes map[string]RegistrationConfig
}

func newMockBackend() *mockBackend {
	return &mockBackend{schemes: make(map[string]RegistrationConfig)}
}

func (b *mockBackend) Register(scheme string, cfg RegistrationConfig) error {
	b.mu.Lock()
	b.schemes[scheme] = cfg
	b.mu.Unlock()
	return nil
}

func (b *mockBackend) IsRegistered(scheme string, _ RegistrationConfig) (bool, error) {
	b.mu.Lock()
	_, ok := b.schemes[scheme]
	b.mu.Unlock()
	return ok, nil
}

type mockApp struct {
	mu      sync.Mutex
	router  *ipc.Router
	emitted []struct {
		name    string
		payload any
	}
}

func newMockApp() *mockApp {
	return &mockApp{router: ipc.NewRouter()}
}

func (a *mockApp) Configure(core.Config) error                          { return nil }
func (a *mockApp) Bind(cmd string, h core.InvokeHandler)                { a.router.Bind(cmd, h) }
func (a *mockApp) BindStruct(r any) error                               { return a.router.BindStruct(r) }
func (a *mockApp) CreateWindow(core.WindowOptions) (core.Window, error) { return nil, nil }
func (a *mockApp) Run() error                                           { return nil }
func (a *mockApp) Quit()                                                {}
func (a *mockApp) Emit(event string, payload any) error {
	a.mu.Lock()
	a.emitted = append(a.emitted, struct {
		name    string
		payload any
	}{name: event, payload: payload})
	a.mu.Unlock()
	return nil
}

func TestNormalizeSchemeAndDesktopRender(t *testing.T) {
	got, err := NormalizeScheme("My-App://")
	if err != nil || got != "my-app" {
		t.Fatalf("NormalizeScheme = %q, err=%v", got, err)
	}
	if _, err := NormalizeScheme("123bad"); err == nil {
		t.Fatal("expected error for scheme starting with digit")
	}
	if _, err := NormalizeScheme("bad_scheme"); err == nil {
		t.Fatal("expected error for underscore in scheme")
	}

	desktop := RenderLinuxDesktopHandler("myapp", RegistrationConfig{
		Identifier:     "com.example.myapp",
		AppName:        "My App",
		ExecutablePath: "/opt/my app/myapp",
	})
	if !strings.Contains(desktop, `Exec="/opt/my app/myapp" %u`) || !strings.Contains(desktop, "MimeType=x-scheme-handler/myapp;") {
		t.Fatalf("unexpected desktop handler:\n%s", desktop)
	}
}

func TestDeepLinkQueuingCallbacksAndIPC(t *testing.T) {
	be := newMockBackend()
	app := newMockApp()

	p := New(
		WithIdentifier("com.example.deeplink"),
		WithSchemes("myapp"),
		WithStartupArgs([]string{"--flag", "https://ignored.example", "myapp://open/doc?id=42"}),
		WithBackend(be),
	)
	if err := p.Register(app); err != nil {
		t.Fatal(err)
	}

	var observed [][]string
	p.OnOpenURL(func(urls []string) {
		observed = append(observed, urls)
	})

	invoke := func(cmd string, args any) any {
		t.Helper()
		raw, _ := json.Marshal(args)
		resp := app.router.Handle(context.Background(), core.InvokeRequest{ID: "1", Cmd: cmd, Args: raw})
		if !resp.OK {
			t.Fatalf("%s failed: %s", cmd, resp.Error)
		}
		return resp.Data
	}

	// Startup URL should be returned by get_current.
	cur := invoke(CmdGetCurrent, nil).([]string)
	if !reflect.DeepEqual(cur, []string{"myapp://open/doc?id=42"}) {
		t.Fatalf("initial get_current = %v", cur)
	}

	// Register & is_registered over IPC.
	if reg := invoke(CmdIsRegistered, map[string]any{"protocol": "myapp"}).(bool); reg {
		t.Fatal("expected unregistered initially")
	}
	invoke(CmdRegister, map[string]any{"protocol": "myapp"})
	if reg := invoke(CmdIsRegistered, map[string]any{"protocol": "myapp"}).(bool); !reg {
		t.Fatal("expected registered after register command")
	}

	// Simulate OS open-URL delivery (e.g. from darwin.WithOnOpenURLs).
	p.HandleOpenURLs([]string{"myapp://oauth/callback?code=abc"})
	if len(observed) != 1 || !reflect.DeepEqual(observed[0], []string{"myapp://oauth/callback?code=abc"}) {
		t.Fatalf("unexpected OnOpenURL callbacks: %+v", observed)
	}

	// Simulate single-instance forwarded args.
	extracted := p.HandleArgs([]string{"binary", "--focus", "myapp://workspace/99"})
	if !reflect.DeepEqual(extracted, []string{"myapp://workspace/99"}) {
		t.Fatalf("HandleArgs extracted = %v", extracted)
	}
	if !reflect.DeepEqual(p.GetCurrent(), []string{"myapp://workspace/99"}) {
		t.Fatalf("GetCurrent after HandleArgs = %v", p.GetCurrent())
	}

	app.mu.Lock()
	emittedCount := len(app.emitted)
	lastEvent := app.emitted[emittedCount-1]
	app.mu.Unlock()
	if emittedCount != 2 || lastEvent.name != EventNewURL {
		t.Fatalf("expected 2 %s emissions, got %d (%+v)", EventNewURL, emittedCount, lastEvent)
	}
}
