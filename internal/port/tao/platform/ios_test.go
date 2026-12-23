package platform

import "testing"

type device struct {
	WindowBuilderIOS
	badge int32
}

func (*device) Idiom() Idiom                               { return Pad }
func (*device) UIWindow() uintptr                          { return 1 }
func (*device) UIViewController() uintptr                  { return 2 }
func (*device) UIView() uintptr                            { return 3 }
func (*device) UIScreen() uintptr                          { return 4 }
func (*device) PreferredVideoMode() int                    { return 5 }
func (*device) OperatingSystemVersion() (int, int, int)    { return 17, 2, 1 }
func (*device) SceneIdentifier() string                    { return "scene" }
func (d *device) SetScaleFactor(f float64)                 { d.ScaleFactor = &f }
func (d *device) SetValidOrientations(o ValidOrientations) { d.ValidOrientations = o }
func (d *device) SetPrefersHomeIndicatorHidden(v bool)     { d.PrefersHomeIndicatorHidden = v }
func (d *device) SetPreferredScreenEdgesDeferringSystemGestures(e ScreenEdge) {
	d.PreferredScreenEdgesDeferringSystemGestures = e
}
func (d *device) SetPrefersStatusBarHidden(v bool) { d.PrefersStatusBarHidden = v }
func (d *device) SetBadgeCount(n int32)            { d.badge = n }

func TestExtensions(t *testing.T) {
	var base WindowBuilderIOS
	b := base.WithRootViewClass(7).WithScaleFactor(0).WithValidOrientations(Portrait).
		WithPrefersHomeIndicatorHidden(true).WithPreferredScreenEdgesDeferringSystemGestures(EdgeBottom).
		WithPrefersStatusBarHidden(true).WithRequestingSceneIdentifier("first").WithRequestingSceneIdentifier("")
	if base.ScaleFactor != nil || base.RequestingSceneIdentifier != nil || base.ValidOrientations != LandscapeAndPortrait ||
		b.RootViewClass != 7 || *b.ScaleFactor != 0 || *b.RequestingSceneIdentifier != "" || b.ValidOrientations != Portrait ||
		!b.PrefersHomeIndicatorHidden || b.PreferredScreenEdgesDeferringSystemGestures != 4 || !b.PrefersStatusBarHidden {
		t.Fatal(b)
	}
	d := new(device)
	w := WindowIOS{Native: d}
	m := MonitorHandleIOS[int]{Inner: d}
	if (EventLoopIOS{d}).Idiom() != Pad || w.UIWindow() != 1 || w.UIViewController() != 2 || w.UIView() != 3 ||
		m.UIScreen() != 4 || m.PreferredVideoMode() != 5 || w.SceneIdentifier() != "scene" {
		t.Fatal("forwarding")
	}
	w.SetScaleFactor(2)
	w.SetValidOrientations(Landscape)
	w.SetPrefersHomeIndicatorHidden(true)
	w.SetPreferredScreenEdgesDeferringSystemGestures(EdgeLeft)
	w.SetPrefersStatusBarHidden(true)
	w.SetBadgeCount(5)
	if *d.ScaleFactor != 2 || d.ValidOrientations != Landscape || !d.PrefersHomeIndicatorHidden ||
		d.PreferredScreenEdgesDeferringSystemGestures != 2 || !d.PrefersStatusBarHidden || d.badge != 5 {
		t.Fatal(d)
	}
	EventLoopWindowTargetIOS{Badge: d.SetBadgeCount}.SetBadgeCount(0)
	a, bv, c := OperatingSystemVersion(d)
	if d.badge != 0 || a != 17 || bv != 2 || c != 1 {
		t.Fatal("target or version")
	}
}
