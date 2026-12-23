//go:build darwin && !ios

package darwin

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/sys/objc"
	taomacos "github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
	pureobjc "github.com/ebitengine/purego/objc"
)

func init() {
	registerNativeScenario("cmd_key_up", scenarioCmdKeyUp)
}

const keyPage = `<!doctype html><html><body><input id="i" autofocus spellcheck="false" autocomplete="off" autocorrect="off"><script>
function report(kind, e) { window.__GOURI_INTERNALS__.invoke("keyEvent", { kind: kind, key: e.key, meta: e.metaKey }); }
window.addEventListener("keydown", function(e) { report("down", e); }, true);
window.addEventListener("keyup", function(e) { report("up", e); }, true);
document.getElementById("i").focus();
window.__GOURI_INTERNALS__.invoke("keyReady", {});
</script></body></html>`

type keyReport struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
	Meta bool   `json:"meta"`
}

func postKeyEvent(nsWin pureobjc.ID, down bool, chars string, keyCode uint16, flags uintptr) {
	typ := uintptr(11) // NSEventTypeKeyUp
	if down {
		typ = 10 // NSEventTypeKeyDown
	}
	uptime := objc.SendFloat64(pureobjc.ID(objc.Class("NSProcessInfo")).Send(objc.Sel("processInfo")), objc.Sel("systemUptime"))
	ev := pureobjc.ID(objc.Class("NSEvent")).Send(
		objc.Sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:"),
		typ, objc.NSMakePoint(0, 0), flags, uptime, int(objc.SendUintptr(nsWin, objc.Sel("windowNumber"))), pureobjc.ID(0),
		objc.NSString(chars), objc.NSString(chars), false, keyCode,
	)
	sharedApplication().Send(objc.Sel("sendEvent:"), ev)
}

// AppKit never routes the keyUp of a Command shortcut to the key window, so the
// page never sees keyup for Cmd+<key>. tao's TaoApp sendEvent: override forwards
// it explicitly.
func scenarioCmdKeyUp(app *App, _ *slog.Logger) error {
	ready := make(chan struct{}, 1)
	reports := make(chan keyReport, 64)
	app.Bind("keyReady", func(context.Context, json.RawMessage) (any, error) {
		ready <- struct{}{}
		return nil, nil
	})
	app.Bind("keyEvent", func(_ context.Context, raw json.RawMessage) (any, error) {
		var r keyReport
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		reports <- r
		return nil, nil
	})
	wc, err := app.CreateWindow(core.WindowOptions{Label: "keys", Width: 320, Height: 240})
	if err != nil {
		return err
	}
	w := wc.(*Window)
	if err := w.LoadHTML(keyPage, ""); err != nil {
		return err
	}
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		return scenarioErrorf("page never loaded")
	}
	nsWin, _ := nativeHandles(w)
	objc.DispatchMainSync(func() {
		nsWin.Send(objc.Sel("makeKeyAndOrderFront:"), pureobjc.ID(0))
		postKeyEvent(nsWin, true, "a", 0, 0)
		postKeyEvent(nsWin, false, "a", 0, 0)
	})
	want := []keyReport{{"down", "a", false}, {"up", "a", false}}
	for _, wr := range want {
		select {
		case r := <-reports:
			if r != wr {
				return scenarioErrorf("plain key: got %+v, want %+v", r, wr)
			}
		case <-time.After(10 * time.Second):
			return scenarioErrorf("plain key event %+v never reached the page", wr)
		}
	}
	const cmd = uintptr(1 << 20)
	objc.DispatchMainSync(func() {
		postKeyEvent(nsWin, true, "k", 40, cmd)
		postKeyEvent(nsWin, false, "k", 40, cmd)
	})
	var got []keyReport
	timeout := time.After(10 * time.Second)
	for len(got) < 2 {
		select {
		case r := <-reports:
			got = append(got, r)
		case <-timeout:
			return scenarioErrorf("Cmd+K events reaching the page: %+v (want keydown and keyup)", got)
		}
	}
	if got[1].Kind != "up" || got[1].Key != "k" {
		return scenarioErrorf("Cmd+K events: %+v", got)
	}
	return w.Close()
}

func TestDarwinCommandKeyUpReachesWebView(t *testing.T) {
	runNativeScenario(t, "cmd_key_up")
}

func init() {
	registerNativeScenario("window_env_events", scenarioWindowEnvEvents)
}

const envEventsPage = `<!doctype html><html><body><script>
["gouri://tauri://scale-change", "gouri://tauri://theme-changed"].forEach(function(name) {
  window.addEventListener(name, function(e) {
    window.__GOURI_INTERNALS__.invoke("envEvent", { name: name, detail: e.detail });
  });
});
window.__GOURI_INTERNALS__.invoke("envReady", {});
</script></body></html>`

type envEvent struct {
	Name   string          `json:"name"`
	Detail json.RawMessage `json:"detail"`
}

// Scale factor and theme changes must reach the page as tauri://scale-change and
// tauri://theme-changed (tao ScaleFactorChanged / ThemeChanged); the JS
// onScaleChanged / onThemeChanged listeners never fired before.
func scenarioWindowEnvEvents(app *App, _ *slog.Logger) error {
	ready := make(chan struct{}, 1)
	events := make(chan envEvent, 16)
	app.Bind("envReady", func(context.Context, json.RawMessage) (any, error) {
		ready <- struct{}{}
		return nil, nil
	})
	app.Bind("envEvent", func(_ context.Context, raw json.RawMessage) (any, error) {
		var ev envEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			return nil, err
		}
		events <- ev
		return nil, nil
	})
	wc, err := app.CreateWindow(core.WindowOptions{Label: "env", Width: 300, Height: 200, Theme: "light"})
	if err != nil {
		return err
	}
	w := wc.(*Window)
	if err := w.LoadHTML(envEventsPage, ""); err != nil {
		return err
	}
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		return scenarioErrorf("page never loaded")
	}
	next := func(name string) (envEvent, error) {
		for {
			select {
			case ev := <-events:
				if ev.Name == name {
					return ev, nil
				}
			case <-time.After(3 * time.Second):
				return envEvent{}, scenarioErrorf("no %s event", name)
			}
		}
	}

	// Tauri reports a theme that the system has changed, not one that the application has
	// set. The delegate gets the notification of the system, as it does in tao.
	if err := w.SetTheme("dark"); err != nil {
		return err
	}
	select {
	case ev := <-events:
		return scenarioErrorf("SetTheme caused %s %s", ev.Name, ev.Detail)
	case <-time.After(time.Second):
	}
	nsWin, _ := nativeHandles(w)
	objc.DispatchMainSync(func() {
		aqua := pureobjc.ID(objc.Class("NSAppearance")).Send(objc.Sel("appearanceNamed:"), objc.NSString("NSAppearanceNameAqua"))
		sharedApplication().Send(objc.Sel("setAppearance:"), aqua)
		nsWin.Send(objc.Sel("delegate")).Send(objc.Sel("effectiveAppearanceDidChange:"), pureobjc.ID(0))
	})
	ev, err := next("gouri://tauri://theme-changed")
	if err != nil {
		return err
	}
	if string(ev.Detail) != `"light"` {
		return scenarioErrorf("theme-changed detail = %s, want \"light\"", ev.Detail)
	}

	// There is no second display with another scale to move the window to, so this is the
	// event that tao makes of such a move.
	scale := w.ScaleFactor()
	iw, ih := w.InnerSize()
	objc.DispatchMainSync(func() {
		taoEvents.QueueEvent(&taomacos.DpiChangedProxy{
			NsWindow:      taomacos.ID(objc.Retain(nsWin)),
			SuggestedSize: dpi.LogicalSize{Width: float64(iw) / scale, Height: float64(ih) / scale},
			ScaleFactor:   scale,
		})
	})
	if ev, err = next("gouri://tauri://scale-change"); err != nil {
		return err
	}
	var detail struct {
		ScaleFactor float64 `json:"scaleFactor"`
		Size        struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"size"`
	}
	if err := json.Unmarshal(ev.Detail, &detail); err != nil {
		return err
	}
	if detail.ScaleFactor != scale || detail.Size.Width != iw || detail.Size.Height != ih {
		return scenarioErrorf("scale-change detail %s, want scale %v size %dx%d", ev.Detail, scale, iw, ih)
	}
	return w.Close()
}

func TestDarwinScaleAndThemeChangeEventsReachPage(t *testing.T) {
	runNativeScenario(t, "window_env_events")
}

func init() {
	registerNativeScenario("devtools_dev_mode", scenarioDevtoolsDevMode)
}

// In development the Web Inspector must be available, as in Tauri debug builds.
func scenarioDevtoolsDevMode(app *App, _ *slog.Logger) error {
	app.mu.Lock()
	app.devMode = true
	app.mu.Unlock()
	wc, err := app.CreateWindow(core.WindowOptions{Label: "dev", Width: 200, Height: 150})
	if err != nil {
		return err
	}
	w := wc.(*Window)
	_, wv := nativeHandles(w)
	type state struct{ inspectable, responds, extras bool }
	st := onMain(func() state {
		var s state
		if objc.RespondsToSelector(wv, objc.Sel("isInspectable")) {
			s.responds = true
			s.inspectable = objc.SendBool(wv, objc.Sel("isInspectable"))
		}
		prefs := wv.Send(objc.Sel("configuration")).Send(objc.Sel("preferences"))
		v := prefs.Send(objc.Sel("valueForKey:"), objc.NSString("developerExtrasEnabled"))
		s.extras = v != 0 && objc.SendBool(v, objc.Sel("boolValue"))
		return s
	})
	if st.responds && !st.inspectable {
		return scenarioErrorf("web view is not inspectable in dev mode")
	}
	if !st.extras {
		return scenarioErrorf("developerExtrasEnabled is off in dev mode")
	}
	return w.Close()
}

func TestDarwinDevModeEnablesWebInspector(t *testing.T) {
	runNativeScenario(t, "devtools_dev_mode")
}

func TestDarwinQuitBeforeRunReturns(t *testing.T) {
	runNativeScenario(t, "quit_before_run")
}
