//go:build darwin && !ios

package darwin

import (
	"log/slog"
	"math"
	"slices"
	"testing"
	"time"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
	taomacos "github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
	"github.com/choism4/gouri/pkg/core"
)

func init() {
	registerNativeScenario("traffic_lights", scenarioTrafficLights)
	registerNativeScenario("full_size_content", scenarioFullSizeContent)
}

func focusEvent(id pureobjc.ID, focused bool) taomacos.EventWrapper {
	return taomacos.StaticEvent{Event: tao.EventWindow{
		WindowId: tao.NewWindowId(taomacos.Id(id)), Event: tao.WindowEventFocused{Focused: focused},
	}}
}

// Events of a window that is being created wait and keep their order, also with one that
// comes later. Those of a window nobody knows are dropped.
func TestEventsWaitUntilTheWindowIsRegistered(t *testing.T) {
	app := &App{}
	var got []bool
	app.SetOnWindowFocusChanged(func(id string, focused bool) {
		if id != "w" {
			t.Errorf("event for %q", id)
		}
		got = append(got, focused)
	})
	const id, other = pureobjc.ID(0x10), pureobjc.ID(0x20)
	w := &Window{id: "w", app: app}
	s := &windowEvents{windows: map[pureobjc.ID]*Window{}, early: map[pureobjc.ID][]taomacos.EventWrapper{}}

	s.QueueEvent(focusEvent(id, true))
	if len(s.early) != 0 {
		t.Fatal("an event is kept although no window is being created")
	}
	s.creating = 1
	s.QueueEvent(focusEvent(id, true))
	s.QueueEvent(focusEvent(other, true))
	if len(got) != 0 || len(s.early[id]) != 1 || len(s.early[other]) != 1 {
		t.Fatalf("delivered %v, early %v", got, s.early)
	}
	s.creating = 0
	w.holdEvents, w.heldEvents = true, s.early[id]
	s.windows[id] = w
	s.QueueEvent(focusEvent(id, false))
	if len(got) != 0 {
		t.Fatal("an event was delivered before the window was registered")
	}
	w.deliverHeldEventsOnMain()
	s.QueueEvent(focusEvent(id, true))
	if want := []bool{true, false, true}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// The buttons of the title bar stay where the application wants them.
func scenarioTrafficLights(app *App, _ *slog.Logger) error {
	wc, err := app.CreateWindow(core.WindowOptions{Label: "lights", Width: 400, Height: 300, Resizable: true, TitleBarStyle: "overlay", TrafficLightPosition: &core.Position{X: 30, Y: 24}})
	if err != nil {
		return err
	}
	w := wc.(*Window)
	nsWin, _ := nativeHandles(w)
	check := func(when string, x, y float64) error {
		var origin, height, container float64
		ok := waitFor(2*time.Second, func() bool {
			objc.DispatchMainSync(func() {
				button := nsWin.Send(objc.Sel("standardWindowButton:"), uintptr(0))
				frame := objc.SendRect(button, objc.Sel("frame"))
				bar := button.Send(objc.Sel("superview")).Send(objc.Sel("superview"))
				origin, height, container = frame.Origin.X, frame.Size.Height, objc.SendRect(bar, objc.Sel("frame")).Size.Height
			})
			return math.Abs(origin-x) < 0.5 && math.Abs(container-height-y) < 0.5
		})
		if !ok {
			return scenarioErrorf("%s: close button at x %v in a title bar of %v, want %v and %v", when, origin, container, x, y+height)
		}
		return nil
	}
	if err := check("created", 30, 24); err != nil {
		return err
	}
	w.SetSize(700, 500)
	if err := check("resized", 30, 24); err != nil {
		return err
	}
	w.SetTitle("other")
	if err := check("title", 30, 24); err != nil {
		return err
	}
	if err := w.SetTrafficLightPosition(50, 16); err != nil {
		return err
	}
	if err := check("moved", 50, 16); err != nil {
		return err
	}
	return w.Close()
}

func TestDarwinTrafficLightsStay(t *testing.T) { runNativeScenario(t, "traffic_lights") }

// The default title bar has the content below it, as in Tauri, so the requested size is that
// of the whole window. The transparent one stands above the content.
func scenarioFullSizeContent(app *App, _ *slog.Logger) error {
	for style, titleBarAdds := range map[string]bool{"": false, "overlay": false, "transparent": true} {
		wc, err := app.CreateWindow(core.WindowOptions{Label: "content" + style, Width: 400, Height: 300, TitleBarStyle: style})
		if err != nil {
			return err
		}
		w := wc.(*Window)
		scale := w.ScaleFactor()
		iw, ih := w.InnerSize()
		if iw != toPhysical(400, scale) || ih != toPhysical(300, scale) {
			return scenarioErrorf("%q: inner size %dx%d at scale %v", style, iw, ih, scale)
		}
		if _, oh := w.OuterSize(); (oh > ih) != titleBarAdds {
			return scenarioErrorf("%q: outer height %d, inner height %d", style, oh, ih)
		}
		if err := w.Close(); err != nil {
			return err
		}
	}
	return nil
}

func TestDarwinFullSizeContent(t *testing.T) { runNativeScenario(t, "full_size_content") }
