// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Geometry and lifetime regression tests for the iOS host.
package ios

import (
	"bytes"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	t "github.com/choism4/gouri/internal/port/tao"
	p "github.com/choism4/gouri/internal/port/tao/platform"
)

type shiftedKit struct {
	*kit
	frame, boundsWrite CGRect
	hidden             bool
}

func (k *shiftedKit) Bounds(id ID) CGRect {
	if id == 1 {
		return CGRect{Origin: CGPoint{3, 4}, Size: CGSize{21, 13}}
	}
	return k.bounds
}
func (k *shiftedKit) Frame(id ID) CGRect        { return k.frame }
func (k *shiftedKit) SetFrame(id ID, r CGRect)  { k.log("frame%d", id); k.frame = r }
func (k *shiftedKit) ScreenScale(ID) float64    { return 3 }
func (k *shiftedKit) SetBounds(id ID, r CGRect) { k.boundsWrite = r }
func (k *shiftedKit) Convert(id, screen ID, r CGRect, from bool) CGRect {
	k.log("convert%d/%d/%t/%g", id, screen, from, r.Size.Width)
	if from {
		r.Origin.X -= 10
		r.Origin.Y -= 17
	} else {
		r.Origin.X += 10
		r.Origin.Y += 17
	}
	return r
}
func (k *shiftedKit) SetMode(screen, mode ID) { k.log("mode%d/%d", screen, mode) }
func (k *shiftedKit) DisableOverscan(id ID)   { k.log("overscan%d", id) }
func (k *shiftedKit) SetHidden(_ ID, h bool)  { k.hidden = h }
func (k *shiftedKit) Hidden(ID) bool          { return k.hidden }

func TestShiftedGeometry(test *testing.T) {
	l, k := fixture(test)
	u := &shiftedKit{kit: k}
	l.ui = u
	k.scale = 2
	l.WillLaunch(k.handle)
	l.DidFinishLaunching()
	w := makeWindow(test, l)
	if len(k.events) != 3 {
		test.Fatal(k.calls)
	}
	scale := k.events[1].(t.EventWindow).Event.(t.WindowEventScaleFactorChanged)
	size := k.events[2].(t.EventWindow).Event.(t.WindowEventResized).Size
	if scale.ScaleFactor != 2 || size != (dpi.PhysicalSize{Width: 42, Height: 26}) || u.frame != (CGRect{CGPoint{10, 17}, CGSize{21, 13}}) {
		test.Fatal(scale, size, u.frame)
	}
	xy, _ := w.InnerPosition()
	if xy != (dpi.PhysicalPosition{X: 22, Y: 40}) || w.InnerSize() != (dpi.PhysicalSize{Width: 194, Height: 86}) {
		test.Fatal(xy, w.InnerSize())
	}
	w.SetOuterPosition(dpi.PhysicalPosition{X: 88, Y: 102})
	if u.boundsWrite != (CGRect{CGPoint{34, 34}, CGSize{100, 50}}) {
		test.Fatal(u.boundsWrite)
	}
	k.calls = nil
	l.Layout(3)
	l.Layout(3)
	order(test, k, "convert1/4/false/100", "frame1", "tao.WindowEventResized", "convert1/4/false/100", "tao.WindowEventResized")
	if got := k.events[3].(t.EventWindow).Event.(t.WindowEventResized).Size; got != (dpi.PhysicalSize{Width: 300, Height: 150}) {
		test.Fatal(got)
	}
	w.SetVisible(false)
	if !u.hidden || w.IsVisible() {
		test.Fatal("hide")
	}
	w.SetVisible(true)
	if u.hidden || !w.IsVisible() {
		test.Fatal("show")
	}
	m := l.monitor(4)
	defer m.Close()
	first, second := m.mode(11), m.mode(13)
	defer second.Close()
	if first.Equal(second) {
		test.Fatal("native mode identity ignored")
	}
	mode := t.NewVideoMode(first)
	defer mode.Close()
	k.calls = nil
	u.frame = CGRect{}
	if err := w.SetFullscreen(&t.Fullscreen{Exclusive: &mode}); err != nil {
		test.Fatal(err)
	}
	order(test, k, "mode4/11", "frame3", "overscan4")
	if u.frame != k.bounds {
		test.Fatal(u.frame)
	}
}

type manyKit struct {
	*kit
	next     ID
	assigned map[ID]ID
}

func (k *manyKit) NewView(ID, CGRect) ID { k.next += 10; return k.alloc(k.next + 1) }
func (k *manyKit) NewController() ID     { return k.alloc(k.next + 2) }
func (k *manyKit) NewWindow(CGRect) ID   { return k.alloc(k.next + 3) }
func (k *manyKit) Scene(id ID) ID        { return k.assigned[id] }
func (k *manyKit) SetScene(id, scene ID) { k.assigned[id] = scene; k.log("scene%d/%d", id, scene) }
func (k *manyKit) Windows(scene ID) (ids []ID) {
	for id, s := range k.assigned {
		if k.refs[id] > 0 && (scene == 0 || s == scene) {
			ids = append(ids, id)
		}
	}
	return
}

func TestSeveralWindows(test *testing.T) {
	l, k := fixture(test)
	u := &manyKit{kit: k, assigned: map[ID]ID{}}
	l.ui = u
	l.WillLaunch(k.handle)
	l.DidFinishLaunching()
	a, b := makeWindow(test, l), makeWindow(test, l)
	k.calls = nil
	l.ConnectScene(7, 8)
	k.scene = 7
	order(test, k, "scene13/7", "-13", "scene23/7", "-23")
	a.Close()
	if slices.Contains(k.calls, "destroy7") {
		test.Fatal(k.calls)
	}
	k.multi = true
	k.calls = nil
	requester := "7"
	_, err := l.NewWindow(l, t.WindowAttributes{}, p.WindowBuilderIOS{RequestingSceneIdentifier: &requester})
	if err != nil {
		test.Fatal(err)
	}
	if !slices.Contains(k.calls, "activate7/0/true") {
		test.Fatal(k.calls)
	}
	d := makeWindow(test, l)
	k.calls = nil
	l.ConnectScene(9, 10)
	l.ConnectScene(11, 12)
	order(test, k, "scene33/9", "-33", "scene43/11", "-43")
	if u.assigned[d.id] != 11 {
		test.Fatal(u.assigned)
	}
	b.Close()
	if !slices.Contains(k.calls, "destroy7") {
		test.Fatal(k.calls)
	}
}

func TestLinksAndPastDeadline(test *testing.T) {
	l, k := fixture(test)
	now := t.Instant{}.Add(100 * time.Second)
	l.now = func() t.Instant { return now }
	l.WillLaunch(func(e t.Event, target *t.EventLoopWindowTarget, flow *t.ControlFlow) {
		k.handle(e, target, flow)
		*flow = t.ControlFlowWaitUntil{Instant: now.Add(-time.Second)}
	})
	l.DidFinishLaunching()
	var buf bytes.Buffer
	prior := slog.Default()
	defer slog.SetDefault(prior)
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	links := []string{"myapp://auth/100%", "myapp://ho%20st/", "myapp://auth#50%", "myapp://u:p%ss@h/"}
	if !l.OpenURLs("scene:openURLContexts:", append(links, "myapp://host:99999/")) || !strings.Contains(buf.String(), "tao: failed to parse URL") {
		test.Fatal(buf.String())
	}
	urls := k.events[1].(t.EventOpened).URLs
	if len(urls) != len(links) {
		test.Fatal(urls)
	}
	for i, u := range urls {
		if u.String() != links[i] {
			test.Fatal(i, u)
		}
	}
	l.MainEventsCleared()
	l.EventsCleared()
	if !slices.Equal(k.dates, []float64{-math.MaxFloat64, -math.MaxFloat64}) {
		test.Fatal(k.dates)
	}
	l.Wakeup()
	if _, ok := k.events[len(k.events)-1].(t.EventNewEvents).Cause.(t.StartCauseResumeTimeReached); !ok {
		test.Fatal(fmt.Sprint(k.events))
	}
}

func TestOpenedComponentsAndSource(test *testing.T) {
	l, k := fixture(test)
	l.WillLaunch(k.handle)
	l.DidFinishLaunching()
	var buf bytes.Buffer
	prior := slog.Default()
	defer slog.SetDefault(prior)
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	for _, source := range []string{"scene:openURLContexts:", "scene:continueUserActivity:", "application:openURL:options:", "application:continueUserActivity:restorationHandler:"} {
		buf.Reset()
		if l.OpenURLs(source, []string{"%"}) || !strings.Contains(buf.String(), "failed to parse URL % from "+source+" ") {
			test.Fatal(source, buf.String())
		}
	}
	if !l.OpenURLs("application:openURL:options:", []string{"myapp://auth?code=1#", "https://example.org/x#"}) {
		test.Fatal("links rejected")
	}
	urls := k.events[1].(t.EventOpened).URLs
	if len(urls) != 2 {
		test.Fatal(urls)
	}
	for i, want := range []struct {
		text, host, path, query string
		hasQuery                bool
	}{
		{"myapp://auth?code=1#", "auth", "", "code=1", true},
		{"https://example.org/x#", "example.org", "/x", "", false},
	} {
		u := urls[i]
		q, hasQuery := u.Query()
		f, hasFragment := u.Fragment()
		if u.String() != want.text || u.HostStr() != want.host || u.Path() != want.path || q != want.query || hasQuery != want.hasQuery || f != "" || !hasFragment {
			test.Errorf("lost URL components for %s", want.text)
		}
	}
}

func (k *shiftedKit) SetScale(id ID, scale float64) { k.log("scale%d/%g", id, scale); k.scale = scale }

func TestExclusiveCreationWithBuilderScale(test *testing.T) {
	l, k := fixture(test)
	l.ui = &shiftedKit{kit: k}
	l.WillLaunch(k.handle)
	l.DidFinishLaunching()
	m := l.monitor(4)
	defer m.Close()
	mode := t.NewVideoMode(m.mode(11))
	defer mode.Close()
	k.calls = nil
	_, err := l.NewWindow(l, t.WindowAttributes{Fullscreen: &t.Fullscreen{Exclusive: &mode}}, p.WindowBuilderIOS{}.WithScaleFactor(2))
	if err != nil {
		test.Fatal(err)
	}
	order(test, k, "+1", "scale1/2", "+2", "prop0=0", "prop1=26", "prop2=0", "prop3=0", "view", "+3", "+3", "root2", "mode4/11", "screen4", "key",
		"convert1/4/false/21", "tao.WindowEventScaleFactorChanged", "convert3/4/false/100", "frame1", "tao.WindowEventResized")
	if k.events[1].(t.EventWindow).Event.(t.WindowEventScaleFactorChanged).ScaleFactor != 2 {
		test.Fatal(k.events)
	}
}

type sceneKit struct{ *kit }

func (k *sceneKit) IsWindowScene(id ID) bool { return id != 6 }

func TestClosedWindowAwaitingScene(test *testing.T) {
	l, k := fixture(test)
	l.ui = &sceneKit{k}
	k.multi, k.manifest = true, true
	l.WillLaunch(k.handle)
	l.ConnectScene(1, 2)
	w := makeWindow(test, l)
	k.calls = nil
	l.ConnectScene(6, 8)
	order(test, k)
	w.Close()
	if k.refs[3] != 1 {
		test.Fatal(k.refs)
	}
	k.calls = nil
	l.ConnectScene(7, 8)
	order(test, k, "-3")
}
