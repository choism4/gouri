//go:build darwin && !ios

package darwin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
	pureobjc "github.com/ebitengine/purego/objc"
)

func TestCompileTimeInterfaces(t *testing.T) {
	var _ core.App = (*App)(nil)
	var _ core.Window = (*Window)(nil)
	var _ plugin.WindowController = (*App)(nil)
	var _ plugin.WindowDragController = (*App)(nil)
	var _ plugin.WindowListController = (*App)(nil)
	var _ plugin.WindowFlagsController = (*App)(nil)
	var _ plugin.WindowCreateController = (*App)(nil)
	var _ plugin.WindowFocusController = (*App)(nil)
	var _ plugin.WindowVisibilityController = (*App)(nil)
	var _ plugin.WindowEventController = (*App)(nil)
	var _ plugin.FullWindowController = (*App)(nil)
	var _ func(*App, []byte) error = (*App).SetAppIcon
	var _ func(*App) string = (*App).AppIdentifier
	var _ func([]byte) Option = WithIcon
}

type sampleAPI struct{}

func (s *sampleAPI) Ping() string {
	return "pong"
}

func (s *sampleAPI) Greet(_ context.Context, args struct {
	Name string `json:"name"`
}) (string, error) {
	return "hello " + args.Name, nil
}

func (s *sampleAPI) EchoRaw(raw json.RawMessage) json.RawMessage {
	return raw
}

func TestBindAndBindStruct(t *testing.T) {
	guitest.Require(t)
	var buf bytes.Buffer
	app, err := NewApp(WithLogger(slog.New(slog.NewJSONHandler(&buf, nil))))
	if err != nil {
		t.Fatalf("NewApp() error: %v", err)
	}

	app.Bind("manual", func(_ context.Context, payload json.RawMessage) (any, error) {
		return string(payload), nil
	})
	if app.lookupHandler("manual") == nil {
		t.Fatal("expected manual handler to be registered")
	}

	if err := app.BindStruct(nil); err == nil {
		t.Fatal("BindStruct(nil) expected error")
	}
	if err := app.BindStruct((*sampleAPI)(nil)); err == nil {
		t.Fatal("BindStruct(typed nil) expected error")
	}
	if err := app.BindStruct(&sampleAPI{}); err != nil {
		t.Fatalf("BindStruct(&sampleAPI{}) error: %v", err)
	}

	res, err := app.lookupHandler("ping")(context.Background(), nil)
	if err != nil || res != "pong" {
		t.Fatalf("ping = (%v, %v), want (pong, nil)", res, err)
	}

	res, err = app.lookupHandler("greet")(context.Background(), json.RawMessage(`{"name":"Gouri"}`))
	if err != nil || res != "hello Gouri" {
		t.Fatalf("greet = (%v, %v), want (hello Gouri, nil)", res, err)
	}

	res, err = app.lookupHandler("echoRaw")(context.Background(), json.RawMessage(`{"k":1}`))
	if err != nil || string(res.(json.RawMessage)) != `{"k":1}` {
		t.Fatalf("echoRaw = (%v, %v)", res, err)
	}
}

func TestConfigureAndSmokeOptionsFromEnv(t *testing.T) {
	guitest.Require(t)
	app, err := NewApp()
	if err != nil {
		t.Fatalf("NewApp() error: %v", err)
	}
	cfg := core.Config{
		ProductName: "TestApp",
		Identifier:  "io.github.choism4.gouri.test",
		Version:     "0.1.0",
	}
	if err := app.Configure(cfg); err != nil {
		t.Fatalf("Configure() error: %v", err)
	}

	t.Setenv("GOURI_SMOKE_TEST", "1")
	t.Setenv("GOURI_SMOKE_TIMEOUT", "3s")
	opts := SmokeTestOptionsFromEnv()
	if len(opts) == 0 {
		t.Fatal("expected SmokeTestOptionsFromEnv() to return options when GOURI_SMOKE_TEST=1")
	}
	app2, err := NewApp(opts...)
	if err != nil {
		t.Fatalf("NewApp(opts...) error: %v", err)
	}
	if !app2.smokeTest || app2.smokeTimeout != 3*time.Second {
		t.Fatalf("smokeTest=%v timeout=%v, want true / 3s", app2.smokeTest, app2.smokeTimeout)
	}

	// Verify flag parsing from os.Args without touching global flag.CommandLine.
	t.Setenv("GOURI_SMOKE_TEST", "")
	origArgs := os.Args
	defer func() { os.Args = origArgs }()
	os.Args = []string{"gouri", "--smoke-test"}
	if got := SmokeTestOptionsFromEnv(); len(got) == 0 {
		t.Fatal("expected SmokeTestOptionsFromEnv() to detect --smoke-test in os.Args")
	}
}

// The options must reach tao as tauri-runtime-wry 2.12.5 passes them on.
func TestWindowAttributes(t *testing.T) {
	no := false
	attrs, platform := windowAttributes(core.WindowOptions{Title: "t", Width: 640, Height: 480, Resizable: true})
	if attrs.Title != "t" || attrs.InnerSize != (dpi.LogicalSize{Width: 640, Height: 480}) {
		t.Errorf("title %q, size %v", attrs.Title, attrs.InnerSize)
	}
	if !attrs.Visible || !attrs.Resizable || !attrs.Decorations || !attrs.Maximizable || !attrs.Minimizable || !attrs.Closable || !attrs.Focused {
		t.Errorf("defaults are off: %+v", attrs)
	}
	if attrs.Position != nil || attrs.Fullscreen != nil || attrs.PreferredTheme != nil || attrs.BackgroundColor != nil || attrs.InnerSizeConstraints.HasMin() {
		t.Errorf("something is set that nobody asked for: %+v", attrs)
	}
	if platform.AutomaticTabbing || !platform.HasShadow || platform.TrafficLightInset != nil {
		t.Errorf("platform defaults: %+v", platform)
	}

	attrs, platform = windowAttributes(core.WindowOptions{
		Width: 640, Height: 480, MinWidth: 200, Visible: &no, Decorations: &no, Maximizable: &no, Minimizable: &no,
		Shadow: &no, AlwaysOnTop: true, Fullscreen: true, Transparent: true, HiddenTitle: true, Theme: " Dark ",
		BackgroundColor: "#11223344", TrafficLightPosition: &core.Position{X: 12, Y: 24},
	})
	if attrs.Visible || attrs.Resizable || attrs.Decorations || attrs.Maximizable || attrs.Minimizable || platform.HasShadow {
		t.Errorf("something is still on: %+v %+v", attrs, platform)
	}
	if !attrs.AlwaysOnTop || !attrs.Fullscreen.IsBorderless() || !attrs.Transparent || !platform.TitleHidden {
		t.Errorf("something is not on: %+v %+v", attrs, platform)
	}
	if attrs.PreferredTheme == nil || *attrs.PreferredTheme != tao.ThemeDark {
		t.Errorf("theme %v", attrs.PreferredTheme)
	}
	if attrs.BackgroundColor == nil || *attrs.BackgroundColor != (tao.RGBA{R: 0x11, G: 0x22, B: 0x33, A: 0x44}) {
		t.Errorf("background %v", attrs.BackgroundColor)
	}
	if c := attrs.InnerSizeConstraints; c.MinWidth != logicalUnit(200) || c.MinHeight != nil {
		t.Errorf("minimum %v x %v", c.MinWidth, c.MinHeight)
	}
	if platform.TrafficLightInset != (dpi.LogicalPosition{X: 12, Y: 24}) {
		t.Errorf("traffic lights at %v", platform.TrafficLightInset)
	}
}

func TestTitleBarStyle(t *testing.T) {
	for style, want := range map[string][3]bool{
		"": {false, true, true}, "Visible": {false, true, true}, "transparent": {true, false, true},
		" Overlay ": {true, true, true}, "none": {false, true, false},
	} {
		transparent, fullsize, ok := titleBarStyle(style)
		if got := [3]bool{transparent, fullsize, ok}; got != want {
			t.Errorf("titleBarStyle(%q) = %v, want %v", style, got, want)
		}
	}
}

func TestCenterPosition(t *testing.T) {
	monitor := core.MonitorInfo{ScaleFactor: 2, WorkArea: core.MonitorWorkArea{
		Position: core.MonitorPosition{X: 100, Y: 50}, Size: core.MonitorSize{Width: 2000, Height: 1000},
	}}
	got := centerPosition(dpi.LogicalSize{Width: 400, Height: 300}, monitor)
	if want := (dpi.LogicalPosition{X: 350, Y: 125}); got != want {
		t.Errorf("centerPosition = %v, want %v", got, want)
	}
}

func TestNormalizeRGBAFloatAndMethodSignatures(t *testing.T) {
	// Compile-time signature parity checks for additive chrome/background methods.
	var _ func(*Window, float64, float64, float64, float64) error = (*Window).SetBackgroundColor
	var _ func(*Window, string) error = (*Window).SetTitleBarStyle

	got, err := normalizeRGBAFloat(-0.2, 0.5, 1.5, 0.75)
	if err != nil {
		t.Fatalf("normalizeRGBAFloat valid error: %v", err)
	}
	want := [4]float64{0, 0.5, 1, 0.75}
	if got != want {
		t.Fatalf("normalizeRGBAFloat = %v, want %v", got, want)
	}
	if _, err := normalizeRGBAFloat(math.NaN(), 0, 0, 1); err == nil {
		t.Fatalf("expected error for NaN")
	}
	if _, err := normalizeRGBAFloat(0, 0, math.Inf(-1), 1); err == nil {
		t.Fatalf("expected error for -Inf")
	}
}

func TestResolveInitialURL(t *testing.T) {
	guitest.Require(t)
	cfgWithDevURL := core.Config{
		ProductName: "TestApp",
		Identifier:  "com.example.test",
		Version:     "0.1.0",
		Build: core.BuildConfig{
			DevURL: "http://localhost:1420",
		},
	}

	t.Run("production ignores Build.DevURL", func(t *testing.T) {
		t.Setenv("GOURI_DEV", "")
		t.Setenv("GOURI_DEV_URL", "")
		app, err := NewApp()
		if err != nil {
			t.Fatalf("NewApp() error: %v", err)
		}
		if err := app.Configure(cfgWithDevURL); err != nil {
			t.Fatalf("Configure() error: %v", err)
		}
		if got := app.resolveInitialURL(core.WindowOptions{}); got != defaultGouriEntryURL {
			t.Fatalf("resolveInitialURL() = %q, want %q", got, defaultGouriEntryURL)
		}
	})

	t.Run("smoke-test ignores Build.DevURL even if GOURI_DEV=1", func(t *testing.T) {
		t.Setenv("GOURI_DEV", "1")
		t.Setenv("GOURI_DEV_URL", "")
		app, err := NewApp(WithSmokeTest(5*time.Second), WithDevMode(true))
		if err != nil {
			t.Fatalf("NewApp() error: %v", err)
		}
		if err := app.Configure(cfgWithDevURL); err != nil {
			t.Fatalf("Configure() error: %v", err)
		}
		if got := app.resolveInitialURL(core.WindowOptions{}); got != defaultGouriEntryURL {
			t.Fatalf("resolveInitialURL() = %q, want %q", got, defaultGouriEntryURL)
		}
	})

	t.Run("GOURI_DEV=1 non-smoke uses Build.DevURL", func(t *testing.T) {
		t.Setenv("GOURI_DEV", "1")
		t.Setenv("GOURI_DEV_URL", "")
		app, err := NewApp()
		if err != nil {
			t.Fatalf("NewApp() error: %v", err)
		}
		if err := app.Configure(cfgWithDevURL); err != nil {
			t.Fatalf("Configure() error: %v", err)
		}
		if got := app.resolveInitialURL(core.WindowOptions{}); got != "http://localhost:1420" {
			t.Fatalf("resolveInitialURL() = %q, want %q", got, "http://localhost:1420")
		}
	})

	t.Run("GOURI_DEV_URL overrides even in smoke-test", func(t *testing.T) {
		t.Setenv("GOURI_DEV", "")
		t.Setenv("GOURI_DEV_URL", "http://127.0.0.1:9999")
		app, err := NewApp(WithSmokeTest(5 * time.Second))
		if err != nil {
			t.Fatalf("NewApp() error: %v", err)
		}
		if err := app.Configure(cfgWithDevURL); err != nil {
			t.Fatalf("Configure() error: %v", err)
		}
		if got := app.resolveInitialURL(core.WindowOptions{}); got != "http://127.0.0.1:9999" {
			t.Fatalf("resolveInitialURL() = %q, want %q", got, "http://127.0.0.1:9999")
		}
	})

	t.Run("explicit WindowOptions.URL always wins", func(t *testing.T) {
		t.Setenv("GOURI_DEV", "1")
		t.Setenv("GOURI_DEV_URL", "http://127.0.0.1:9999")
		app, err := NewApp()
		if err != nil {
			t.Fatalf("NewApp() error: %v", err)
		}
		if err := app.Configure(cfgWithDevURL); err != nil {
			t.Fatalf("Configure() error: %v", err)
		}
		if got := app.resolveInitialURL(core.WindowOptions{URL: "https://example.com/custom"}); got != "https://example.com/custom" {
			t.Fatalf("resolveInitialURL() = %q, want %q", got, "https://example.com/custom")
		}
	})

	t.Run("relative WindowOptions.URL resolves against gouri://localhost/ in production", func(t *testing.T) {
		t.Setenv("GOURI_DEV", "")
		t.Setenv("GOURI_DEV_URL", "")
		app, err := NewApp()
		if err != nil {
			t.Fatalf("NewApp() error: %v", err)
		}
		if err := app.Configure(cfgWithDevURL); err != nil {
			t.Fatalf("Configure() error: %v", err)
		}
		cases := []struct {
			url  string
			want string
		}{
			{"index.html", "gouri://localhost/index.html"},
			{"/project-manager", "gouri://localhost/project-manager"},
			{"project-manager.html", "gouri://localhost/project-manager.html"},
			{"?window=project-manager", "gouri://localhost/?window=project-manager"},
		}
		for _, tc := range cases {
			if got := app.resolveInitialURL(core.WindowOptions{URL: tc.url}); got != tc.want {
				t.Errorf("resolveInitialURL(%q) = %q, want %q", tc.url, got, tc.want)
			}
		}
	})

	t.Run("relative WindowOptions.URL resolves against DevURL when GOURI_DEV=1", func(t *testing.T) {
		t.Setenv("GOURI_DEV", "1")
		t.Setenv("GOURI_DEV_URL", "")
		app, err := NewApp()
		if err != nil {
			t.Fatalf("NewApp() error: %v", err)
		}
		if err := app.Configure(cfgWithDevURL); err != nil {
			t.Fatalf("Configure() error: %v", err)
		}
		if got := app.resolveInitialURL(core.WindowOptions{URL: "/hub"}); got != "http://localhost:1420/hub" {
			t.Fatalf("resolveInitialURL(\"/hub\") = %q, want http://localhost:1420/hub", got)
		}
		if got := app.resolveInitialURL(core.WindowOptions{URL: "?window=hub"}); got != "http://localhost:1420/?window=hub" {
			t.Fatalf("resolveInitialURL(\"?window=hub\") = %q, want http://localhost:1420/?window=hub", got)
		}
	})
}

func TestParseAccelerator(t *testing.T) {
	cases := []struct {
		accel    string
		wantKey  string
		wantMask uintptr
	}{
		{"", "", 0},
		{"CmdOrCtrl+S", "s", nsEventModifierFlagCommand},
		{"Shift+Cmd+Z", "z", nsEventModifierFlagCommand | nsEventModifierFlagShift},
		{"Alt+Cmd+I", "i", nsEventModifierFlagCommand | nsEventModifierFlagOption},
		{"Ctrl+Option+K", "k", nsEventModifierFlagControl | nsEventModifierFlagOption},
		{"Command+Comma", ",", nsEventModifierFlagCommand},
		{"Cmd+.", ".", nsEventModifierFlagCommand},
		{"Cmd+/", "/", nsEventModifierFlagCommand},
		{"Cmd++", "+", nsEventModifierFlagCommand},
		{"Cmd+-", "-", nsEventModifierFlagCommand},
		{"Cmd+Enter", "\r", nsEventModifierFlagCommand},
		{"Escape", "\x1b", 0},
		{"Cmd+Backspace", "\x08", nsEventModifierFlagCommand},
		{"Cmd+Tab", "\t", nsEventModifierFlagCommand},
		{"Cmd+Space", " ", nsEventModifierFlagCommand},
		{"Up", string(rune(0xF700)), 0},
		{"Down", string(rune(0xF701)), 0},
		{"Left", string(rune(0xF702)), 0},
		{"Right", string(rune(0xF703)), 0},
		{"F1", string(rune(0xF704)), 0},
		{"Shift+F12", string(rune(0xF70F)), nsEventModifierFlagShift},
	}

	for _, tc := range cases {
		gotKey, gotMask := parseAccelerator(tc.accel)
		if gotKey != tc.wantKey || gotMask != tc.wantMask {
			t.Errorf("parseAccelerator(%q) = (%q, %#x), want (%q, %#x)",
				tc.accel, gotKey, gotMask, tc.wantKey, tc.wantMask)
		}
	}
}

func TestInstallDefaultMainMenu(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "GOURI_DARWIN_SMOKE_CHILD=main_menu")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("main_menu child failed: %v\noutput:\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "MAIN_MENU_OK") {
		t.Fatalf("expected MAIN_MENU_OK in output, got:\n%s", string(out))
	}
}

func runSmokeMainMenuChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var exitCode int
	objc.AutoreleasePool(func() {
		if err := objc.LoadFrameworks(); err != nil {
			fmt.Fprintf(os.Stderr, "load frameworks: %v\n", err)
			exitCode = 1
			return
		}
		nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
		if nsApp == 0 {
			fmt.Fprintln(os.Stderr, "NSApplication sharedApplication returned 0")
			exitCode = 1
			return
		}
		nsApp.Send(objc.Sel("setActivationPolicy:"), nsApplicationActivationPolicyAccessory)

		mainMenu := installDefaultMainMenu("GouriTest")
		if mainMenu == 0 {
			fmt.Fprintln(os.Stderr, "installDefaultMainMenu returned 0")
			exitCode = 1
			return
		}

		numItems := objc.SendUintptr(mainMenu, objc.Sel("numberOfItems"))
		if numItems != 3 {
			fmt.Fprintf(os.Stderr, "numberOfItems = %d, want 3\n", numItems)
			exitCode = 1
			return
		}

		wantTitles := []string{"GouriTest", "Edit", "Window"}
		for i, want := range wantTitles {
			item := mainMenu.Send(objc.Sel("itemAtIndex:"), uintptr(i))
			if item == 0 {
				fmt.Fprintf(os.Stderr, "itemAtIndex(%d) returned 0\n", i)
				exitCode = 1
				return
			}
			sub := item.Send(objc.Sel("submenu"))
			if sub == 0 {
				fmt.Fprintf(os.Stderr, "submenu(%d) returned 0\n", i)
				exitCode = 1
				return
			}
			gotTitle := objc.GoString(sub.Send(objc.Sel("title")))
			if gotTitle != want {
				fmt.Fprintf(os.Stderr, "submenu(%d).title = %q, want %q\n", i, gotTitle, want)
				exitCode = 1
				return
			}
		}

		if winMenu := nsApp.Send(objc.Sel("windowsMenu")); winMenu == 0 {
			fmt.Fprintln(os.Stderr, "NSApp windowsMenu is 0")
			exitCode = 1
			return
		}

		fmt.Println("MAIN_MENU_OK")
	})
	return exitCode
}

func TestCustomMenuAndMenuEvent(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "GOURI_DARWIN_SMOKE_CHILD=custom_menu")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("custom_menu child failed: %v\noutput:\n%s", err, string(out))
	}
	if !strings.Contains(string(out), `"smoke_custom_menu_verified"`) {
		t.Fatalf("expected smoke_custom_menu_verified in output, got:\n%s", string(out))
	}
}

func TestMultiWindowLifecycleAndEmitTo(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "GOURI_DARWIN_SMOKE_CHILD=multi_window")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("multi_window child failed: %v\noutput:\n%s", err, string(out))
	}
	if !strings.Contains(string(out), `"smoke_multi_window_verified"`) {
		t.Fatalf("expected smoke_multi_window_verified in output, got:\n%s", string(out))
	}
}

func TestWindowNSViewAndWindowIsVisibleSafeBehavior(t *testing.T) {
	guitest.Require(t)
	var nilApp *App
	if got := nilApp.WindowNSView("main"); got != 0 {
		t.Fatalf("nilApp.WindowNSView(main) = %d, want 0", got)
	}
	if got := nilApp.WindowIsVisible("main"); got {
		t.Fatalf("nilApp.WindowIsVisible(main) = true, want false")
	}

	app, err := NewApp()
	if err != nil {
		t.Fatalf("NewApp() error: %v", err)
	}
	for _, label := range []string{"", "main", "unknown-window"} {
		if got := app.WindowNSView(label); got != 0 {
			t.Fatalf("headless app.WindowNSView(%q) = %d, want 0", label, got)
		}
		if got := app.WindowIsVisible(label); got {
			t.Fatalf("headless app.WindowIsVisible(%q) = true, want false", label)
		}
	}

	// Closed window entry must still safely return 0 / false.
	closedWin := &Window{
		id:          "closed",
		app:         app,
		closed:      true,
		contentView: pureobjc.ID(0x1234),
	}
	app.mu.Lock()
	app.windows = append(app.windows, closedWin)
	app.mu.Unlock()
	if got := app.WindowNSView("closed"); got != 0 {
		t.Fatalf("closed window WindowNSView = %d, want 0", got)
	}
	if got := app.WindowIsVisible("closed"); got {
		t.Fatalf("closed window WindowIsVisible = true, want false")
	}

	// Verify extractIPCWindowLabel falls back to win.id then core.DefaultWindowLabel.
	winWithLabel := &Window{id: "inspector"}
	if got := winWithLabel.extractIPCWindowLabel([]byte(`{"id":"1","cmd":"ping","windowLabel":"hub"}`)); got != "hub" {
		t.Fatalf("extractIPCWindowLabel explicit = %q, want hub", got)
	}
	if got := winWithLabel.extractIPCWindowLabel([]byte(`{"id":"1","cmd":"ping"}`)); got != "inspector" {
		t.Fatalf("extractIPCWindowLabel fallback = %q, want inspector", got)
	}
	if got := (&Window{}).extractIPCWindowLabel([]byte(`not-json`)); got != core.DefaultWindowLabel {
		t.Fatalf("extractIPCWindowLabel default = %q, want %q", got, core.DefaultWindowLabel)
	}

	// Verify handleIPCMessage forwards extracted windowLabel into router context.
	var seenLabel string
	routerApp, err := NewApp(WithRouter(func(ctx context.Context, _ []byte) (string, error) {
		seenLabel = ipc.WindowLabelFromContext(ctx)
		return "", nil
	}))
	if err != nil {
		t.Fatalf("NewApp(WithRouter) error: %v", err)
	}
	w := &Window{id: "inspector", app: routerApp, closed: true}
	w.handleIPCMessage([]byte(`{"id":"1","cmd":"ping","windowLabel":"hub"}`))
	if seenLabel != "hub" {
		t.Fatalf("router saw windowLabel %q, want hub", seenLabel)
	}
	w.handleIPCMessage([]byte(`{"id":"2","cmd":"ping"}`))
	if seenLabel != "inspector" {
		t.Fatalf("router fallback saw windowLabel %q, want inspector", seenLabel)
	}
}

func TestExtractScriptMessageBodyValueRejectsInvalidJSON(t *testing.T) {
	if err := objc.LoadFrameworks(); err != nil {
		t.Fatalf("LoadFrameworks() error: %v", err)
	}
	objc.AutoreleasePool(func() {
		if got := extractScriptMessageBodyValue(0); got != nil {
			t.Fatalf("extractScriptMessageBodyValue(0) = %v, want nil", got)
		}

		strBody := objc.NSString(`{"id":"1","cmd":"ping"}`)
		if got := string(extractScriptMessageBodyValue(strBody)); got != `{"id":"1","cmd":"ping"}` {
			t.Fatalf("NSString body = %q, want JSON string", got)
		}

		validDict := objc.NSDictionary(map[string]string{"cmd": "ping"})
		gotValid := extractScriptMessageBodyValue(validDict)
		var decoded map[string]string
		if err := json.Unmarshal(gotValid, &decoded); err != nil || decoded["cmd"] != "ping" {
			t.Fatalf("valid NSDictionary body = %q (err=%v), want {\"cmd\":\"ping\"}", string(gotValid), err)
		}

		// NSDictionary containing NSDecimalNumber.notANumber must fail isValidJSONObject:
		// and return nil safely instead of throwing NSInvalidArgumentException.
		nanNum := pureobjc.ID(objc.Class("NSDecimalNumber")).Send(objc.Sel("notANumber"))
		nanDict := pureobjc.ID(objc.Class("NSMutableDictionary")).Send(objc.Sel("dictionaryWithCapacity:"), uintptr(1))
		nanDict.Send(objc.Sel("setObject:forKey:"), nanNum, objc.NSString("value"))
		if got := extractScriptMessageBodyValue(nanDict); got != nil {
			t.Fatalf("NSDictionary with NaN = %q, want nil", string(got))
		}

		// Top-level scalar NSNumber and NSNull are also not valid top-level JSON objects.
		scalarNum := pureobjc.ID(objc.Class("NSNumber")).Send(objc.Sel("numberWithInt:"), uintptr(42))
		if got := extractScriptMessageBodyValue(scalarNum); got != nil {
			t.Fatalf("top-level NSNumber = %q, want nil", string(got))
		}
		nsNull := pureobjc.ID(objc.Class("NSNull")).Send(objc.Sel("null"))
		if got := extractScriptMessageBodyValue(nsNull); got != nil {
			t.Fatalf("top-level NSNull = %q, want nil", string(got))
		}
	})
}

func TestAppIconOptionAndIdentifierHeadless(t *testing.T) {
	var nilApp *App
	if err := nilApp.SetAppIcon([]byte{1, 2, 3}); err == nil {
		t.Fatalf("(*App)(nil).SetAppIcon expected error")
	}
	if got := nilApp.AppIdentifier(); got != "" {
		t.Fatalf("(*App)(nil).AppIdentifier() = %q, want empty", got)
	}

	raw := []byte{0x89, 'P', 'N', 'G'}
	var app App
	WithIcon(raw)(&app)
	raw[0] = 0x00 // mutating caller slice must not affect stored copy
	if len(app.appIcon) != 4 || app.appIcon[0] != 0x89 {
		t.Fatalf("WithIcon did not defensively copy bytes: %x", app.appIcon)
	}
	if err := app.Configure(core.Config{ProductName: "Demo", Identifier: "  com.example.demo  "}); err != nil {
		t.Fatalf("Configure() error: %v", err)
	}
	if got := app.AppIdentifier(); got != "com.example.demo" {
		t.Fatalf("AppIdentifier() = %q, want com.example.demo", got)
	}
}
