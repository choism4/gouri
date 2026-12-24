//go:build darwin && !ios

package windowvibrancy

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/objc"
)

func newObject() uintptr          { return send(send(class("NSObject"), "alloc"), "init") }
func retainCount(id uintptr) uint { return get[uint](id, "retainCount") }

// TestNativeAssociation uses the real runtime with plain objects. It makes no view.
func TestNativeAssociation(t *testing.T) {
	sys := NativeLiquidGlass()
	objc.AutoreleasePool(func() {
		container, first, second := newObject(), newObject(), newObject()
		defer sys.Release(first)
		defer sys.Release(second)
		count := func(want uint, what string) {
			t.Helper()
			if n := retainCount(first); n != want {
				t.Errorf("%s: %d references, not %d", what, n, want)
			}
		}
		sys.SetAssociatedObject(container, MovedContentKey, second, ObjCAssociationAssign)
		if n := retainCount(second); n != 1 {
			t.Errorf("assigned: %d references, not 1", n)
		}
		// The pool gives back what the getter retains, so each step has its own.
		objc.AutoreleasePool(func() {
			associateBackgroundView(sys, container, first)
			if sys.GetAssociatedObject(container, MovedContentKey) != second || sys.GetAssociatedObject(container, BackgroundViewKey) != first {
				t.Error("an association is not found")
			}
		})
		count(2, "associated")
		objc.AutoreleasePool(func() {
			if got := getAssociatedBackgroundView(sys, container); got != first {
				t.Errorf("got %#x", got)
			}
		})
		count(3, "got")
		sys.Release(first)
		associateBackgroundView(sys, container, second)
		count(1, "replaced")
		associateBackgroundView(sys, container, first)
		clearAssociatedBackground(sys, container)
		count(1, "cleared")
		if bg := getAssociatedBackgroundView(sys, container); bg != 0 {
			t.Errorf("cleared, and still %#x", bg)
		}
		associateBackgroundView(sys, container, first)
		sys.Release(container)
		count(1, "the container is gone")
	})
	if v := sys.AppKitVersion(); v < 2000 {
		t.Errorf("AppKit %v", v)
	}
}

const childVariable = "GOURI_WINDOW_VIBRANCY_CHILD"

// The native tests need the main thread, so a child process runs them. They make views, but no window.
func TestNativeViews(t *testing.T) { t.Logf("%s", runChild(t, "views")) }

// TestNativeLiquidGlassMatchesUpstream compares the views with those of the unmodified crate. The workflow
// macos-native-compare.yml makes the reference, with testdata/upstream of package wkwebview.
func TestNativeLiquidGlassMatchesUpstream(t *testing.T) { matchesUpstream(t, "glass") }

// TestNativeVibrancyMatchesUpstream does the same for NSVisualEffectView.
func TestNativeVibrancyMatchesUpstream(t *testing.T) { matchesUpstream(t, "vibrancy") }

func matchesUpstream(t *testing.T, what string) {
	t.Helper()
	guitest.Require(t)
	reference := os.Getenv("GOURI_NATIVE_REFERENCE")
	if reference == "" {
		t.Skip("GOURI_NATIVE_REFERENCE is not set")
	}
	want, err := os.ReadFile(filepath.Join(reference, what+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got := runChild(t, what); got != string(want) || got == "" {
		t.Errorf("Go:\n%s\nupstream:\n%s", got, want)
	} else {
		t.Logf("%s", got)
	}
}

func runChild(t *testing.T, name string) string {
	t.Helper()
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), childVariable+"="+name)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Errorf("%v\n%s%s", err, out, stderr.String())
	}
	return string(out)
}

func init() {
	if os.Getenv(childVariable) != "" {
		runtime.LockOSThread() // the main goroutine is on the main thread here, and stays
	}
}

func TestMain(m *testing.M) {
	var err error
	switch os.Getenv(childVariable) {
	case "":
		os.Exit(m.Run())
	case "glass":
		glassChild()
	case "vibrancy":
		vibrancyChild()
	default:
		err = viewsChild()
	}
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	os.Exit(0)
}

func viewsChild() error {
	var errs []error
	expect := func(what string, got, want any) {
		if got != want {
			errs = append(errs, fmt.Errorf("%s: %v, not %v", what, got, want))
		}
	}
	sys := NativeLiquidGlass()
	bounds := NSRect{Width: 100, Height: 80}
	var container, box uintptr
	objc.AutoreleasePool(func() {
		container = send(send(class("NSView"), "alloc"), "initWithFrame:", native(bounds))
		box = createBackgroundBox(sys, bounds)
		expect("box type", get[uint](box, "boxType"), uint(NSBoxCustom))
		expect("transparent", get[bool](box, "isTransparent"), false)
		expect("border", get[float64](box, "borderWidth"), 0.0)
		expect("fill color", get[bool](send(box, "fillColor"), "isEqual:", sys.WindowBackgroundColor()), true)
		expect("layer", get[bool](box, "wantsLayer"), true)
		expect("mask", get[uint](box, "autoresizingMask"), uint(18))
		expect("bounds", sys.Bounds(box), bounds)

		sys.AddSubviewPositionedRelativeTo(container, box, NSWindowOrderingBelow, 0)
		associateBackgroundView(sys, container, box)
		expect("superview", send(box, "superview"), container)
		clearAssociatedBackground(sys, container)
		sys.RemoveFromSuperview(box)
		expect("superview after removal", send(box, "superview"), uintptr(0))
	})
	sys.Release(box)

	radius := 8.0
	for range 2 {
		objc.AutoreleasePool(func() {
			o := opaque()
			o.Radius = &radius
			err := ApplyLiquidGlassMacOS(sys, container, o)
			if class("NSGlassEffectView") == 0 {
				var e *Error
				expect("error without glass", errors.As(err, &e) && e.Kind == ErrUnsupportedPlatformVersion, true)
				fmt.Println("no NSGlassEffectView here, AppKit", sys.AppKitVersion())
				return
			}
			expect("apply", err, nil)
			glass := sys.ViewWithTag(container, NSViewTagGlassView)
			expect("glass found", glass != 0, true)
			responds := get[bool](glass, "respondsToSelector:", objc.Sel("setEffectIsInteractive:"))
			expect("interactive", sys.SetEffectIsInteractive(glass, true), responds)
			expect("subviews", get[uint](send(container, "subviews"), "count"), uint(2))
			expect("glass radius", get[float64](glass, "cornerRadius"), radius)
			expect("box radius", sys.LayerCornerRadius(sys.GetAssociatedObject(container, BackgroundViewKey)), radius)
			ok, err := ClearLiquidGlassMacOS(sys, container)
			expect("clear", ok && err == nil, true)
			expect("subviews after clear", get[uint](send(container, "subviews"), "count"), uint(0))
		})
		expect("glass views left", len(glassViews), 0)
	}
	sys.Release(container)
	return errors.Join(errs...)
}

// vibrancyChild does the steps of vibrancy in testdata/upstream/src/main.rs, and prints the same lines.
func vibrancyChild() {
	sys := NativeVibrancy()
	bounds := NSRect{Width: 100, Height: 80}
	newView := func() uintptr { return send(send(class("NSView"), "alloc"), "initWithFrame:", native(bounds)) }
	container, page := newView(), newView()
	defer sys.Release(page)
	defer sys.Release(container)
	appKit{}.AddSubview(container, page)
	tree := func(step string) { printTree(step, container) }
	apply := func(material NSVisualEffectMaterial, state *NSVisualEffectState, radius *float64) {
		objc.AutoreleasePool(func() {
			if err := ApplyVibrancyMacOS(sys, container, material, state, radius); err != nil {
				panic(err)
			}
		})
	}
	remove := func() {
		var ok bool
		objc.AutoreleasePool(func() { ok, _ = ClearVibrancyMacOS(sys, container) })
		fmt.Println("clear", ok)
	}
	active, inactive, radius := StateActive, StateInactive, 12.0
	tree("start")
	apply(MaterialHudWindow, &active, &radius)
	tree("hud window")
	remove()
	tree("cleared")
	remove()
	apply(MaterialSidebar, nil, nil)
	apply(MaterialUltraDark, &inactive, nil)
	tree("two")
	remove()
	tree("one is left")
	remove()
	tree("cleared")
	if n := len(effectViews); n != 0 {
		fmt.Println("effect views left", n)
	}
}

// weak is a zeroing reference of the runtime, which says whether an object still exists.
type weak struct{ location uintptr }

// glassChild does the steps of glass in testdata/upstream/src/main.rs, and prints the same lines.
func glassChild() {
	sys := NativeLiquidGlass()
	var initWeak func(location unsafe.Pointer, object uintptr) uintptr
	var loadWeak func(location unsafe.Pointer) uintptr
	purego.RegisterLibFunc(&initWeak, purego.RTLD_DEFAULT, "objc_initWeak")
	purego.RegisterLibFunc(&loadWeak, purego.RTLD_DEFAULT, "objc_loadWeakRetained")

	bounds := NSRect{Width: 100, Height: 80}
	newView := func() uintptr { return send(send(class("NSView"), "alloc"), "initWithFrame:", native(bounds)) }
	container, page := newView(), newView()
	defer sys.Release(page)
	sys.AddSubview(container, page)
	eachView := func(fn func(view uintptr, box bool)) { eachSubview(container, fn) }
	tree := func(step string) { printTree(step, container) }
	radius := 8.0
	apply := func() {
		o := opaque()
		o.Style, o.Radius = GlassClear, &radius
		objc.AutoreleasePool(func() {
			if err := ApplyLiquidGlassMacOS(sys, container, o); err != nil {
				panic(err)
			}
		})
	}
	remove := func() {
		var ok bool
		objc.AutoreleasePool(func() { ok, _ = ClearLiquidGlassMacOS(sys, container) })
		fmt.Println("clear", ok)
	}
	boxes := func() (refs []*weak) {
		eachView(func(view uintptr, box bool) {
			if box {
				w := new(weak)
				initWeak(unsafe.Pointer(w), view)
				refs = append(refs, w)
			}
		})
		return refs
	}
	alive := func(prefix string, refs []*weak) {
		n := 0
		for _, w := range refs {
			if object := loadWeak(unsafe.Pointer(w)); object != 0 {
				n++
				sys.Release(object)
			}
		}
		fmt.Println(prefix+"boxes alive", n)
	}

	tree("start")
	apply()
	tree("apply")
	first := boxes()
	remove()
	tree("cleared")
	alive("", first)
	remove()
	apply()
	apply()
	tree("applied twice")
	two := boxes()
	remove()
	tree("cleared after two")
	alive("", two)
	apply()
	left := boxes()
	alive("", left)
	sys.Release(container)
	alive("container gone, ", left)
}

func eachSubview(container uintptr, fn func(view uintptr, box bool)) {
	objc.AutoreleasePool(func() {
		views := send(container, "subviews")
		for i := range get[uint](views, "count") {
			view := send(views, "objectAtIndex:", i)
			fn(view, get[bool](view, "isKindOfClass:", class("NSBox")))
		}
	})
}

func printTree(step string, container uintptr) {
	var sys appKit
	fmt.Println(step)
	eachSubview(container, func(view uintptr, box bool) {
		f := get[objc.NSRect](view, "frame")
		size := fmt.Sprintf("%vx%v mask %d", f.Size.Width, f.Size.Height, get[uint](view, "autoresizingMask"))
		switch {
		case box:
			fmt.Printf("  box %s type %d transparent %v border %v window color %v radius %v masks %v\n", size,
				get[uint](view, "boxType"), get[bool](view, "isTransparent"), get[float64](view, "borderWidth"),
				get[bool](send(view, "fillColor"), "isEqual:", sys.WindowBackgroundColor()),
				sys.LayerCornerRadius(view), sys.LayerMasksToBounds(view))
		case get[bool](view, "isKindOfClass:", class("NSGlassEffectView")):
			fmt.Printf("  glass %s style %d radius %v tag %d\n", size, get[int](view, "style"),
				get[float64](view, "cornerRadius"), get[int](view, "tag"))
		case get[bool](view, "isKindOfClass:", class("NSVisualEffectView")):
			fmt.Printf("  effect %s material %d blending %d state %d tag %d\n", size, get[int](view, "material"),
				get[int](view, "blendingMode"), get[int](view, "state"), get[int](view, "tag"))
		default:
			fmt.Printf("  view %s tag %d\n", size, get[int](view, "tag"))
		}
	})
}
