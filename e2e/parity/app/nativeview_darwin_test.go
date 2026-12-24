//go:build darwin && !ios

package main

import (
	"io"
	"os"
	"runtime"
	"testing"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/core"
)

func init() { runtime.LockOSThread() } // the main goroutine keeps the main thread

var onMain = make(chan func())

// TestMain lends the main thread to the tests: AppKit wants its views there.
func TestMain(m *testing.M) {
	code := make(chan int)
	go func() { code <- m.Run() }()
	for {
		select {
		case f := <-onMain:
			f()
		case c := <-code:
			os.Exit(c)
		}
	}
}

// TestTheNativeViewLiesWhereThePageSays uses views without a window, so nothing
// shows. A plain NSView stands for the webview.
func TestTheNativeViewLiesWhereThePageSays(t *testing.T) {
	done := make(chan struct{})
	onMain <- func() {
		defer close(done)
		if err := objc.LoadFrameworks(); err != nil {
			t.Error(err)
			return
		}
		objc.AutoreleasePool(func() { checkNativeViews(t) })
	}
	<-done
}

func checkNativeViews(t *testing.T) {
	plain := func(frame objc.NSRect) pureobjc.ID {
		return pureobjc.ID(objc.Class("NSView")).Send(objc.Sel("alloc")).Send(objc.Sel("initWithFrame:"), frame)
	}
	content, webview := plain(objc.NSMakeRect(0, 0, 900, 640)), plain(objc.NSMakeRect(0, 0, 900, 640))
	content.Send(objc.Sel("addSubview:"), webview)
	// What AttachNativeChildView does.
	attach := func(view pureobjc.ID, order core.NativeZOrder) error {
		position := 1
		if order == core.NativeZOrderBelow {
			position = -1
		}
		content.Send(objc.Sel("addSubview:positioned:relativeTo:"), view, position, webview)
		return nil
	}
	hit := func(x, y float64) pureobjc.ID {
		return pureobjc.Send[pureobjc.ID](content, objc.Sel("hitTest:"), objc.NSMakePoint(x, y))
	}
	// The viewport is 28 points shorter: the title bar covers the top.
	at := func(name, mode string, x, y, w, h float64) nativeView {
		return nativeView{Name: name, Mode: mode, X: x, Y: y, W: w, H: h, Inner: 612}
	}
	for _, c := range []struct {
		v      nativeView
		clicks string
		frame  objc.NSRect
		hits   bool // the view, and not the webview, is under the mouse
		index  uint // among the subviews
	}{
		{at("own", "above", 10, 420, 870, 172), "taken", objc.NSMakeRect(10, 20, 870, 172), true, 1},
		{at("corner", "through", 610, 10, 270, 150), "passed by hitTest", objc.NSMakeRect(610, 452, 270, 150), false, 1},
		{at("under", "below", 300, 200, 100, 100), "taken", objc.NSMakeRect(300, 312, 100, 100), false, 0},
	} {
		key := viewKey{"main", c.v.Name}
		clicks, err := placeView(content, webview, key, c.v, attach)
		if err != nil || clicks != c.clicks {
			t.Fatalf("%s: %q, %v", c.v.Name, clicks, err)
		}
		view := viewOf[key]
		if got := objc.SendRect(view, objc.Sel("frame")); got != c.frame {
			t.Errorf("%s: frame %v, want %v", c.v.Name, got, c.frame)
		}
		if got := hit(c.frame.Origin.X+c.frame.Size.Width/2, c.frame.Origin.Y+c.frame.Size.Height/2); (got == view) != c.hits || !c.hits && got != webview {
			t.Errorf("%s: under the mouse is %#x (view %#x, webview %#x)", c.v.Name, got, view, webview)
		}
		views := content.Send(objc.Sel("subviews"))
		if got := objc.SendUintptr(views, objc.Sel("count")); got < 2 || views.Send(objc.Sel("objectAtIndex:"), c.index) != view {
			t.Errorf("%s: is not at place %d of %d", c.v.Name, c.index, got)
		}
		if got := objc.GoString(view.Send(objc.Sel("identifier"))); got != c.v.Name {
			t.Errorf("%s: identifier %q", c.v.Name, got)
		}
		if got := objc.GoString(pureobjc.ID(view.Send(objc.Sel("layer")).Class()).Send(objc.Sel("description"))); got != "CAMetalLayer" {
			t.Errorf("%s: layer %q", c.v.Name, got)
		}
		// The same call again moves the view and makes no second one.
		before := objc.SendUintptr(views, objc.Sel("count"))
		c.v.X++
		if _, err := placeView(content, webview, key, c.v, attach); err != nil || viewOf[key] != view {
			t.Errorf("%s: moved to %#x, %v", c.v.Name, viewOf[key], err)
		}
		if got := objc.SendRect(view, objc.Sel("frame")); got.Origin.X != c.frame.Origin.X+1 {
			t.Errorf("%s: moved to %v", c.v.Name, got)
		}
		if got := objc.SendUintptr(content.Send(objc.Sel("subviews")), objc.Sel("count")); got != before {
			t.Errorf("%s: %d subviews after the move, %d before", c.v.Name, got, before)
		}
	}
	// The view speaks for itself: a press, and that it is taken out of a window.
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	own := viewOf[viewKey{"main", "own"}]
	own.Send(objc.Sel("mouseDown:"), pureobjc.ID(0))
	own.Send(objc.Sel("viewWillMoveToWindow:"), pureobjc.ID(0))
	os.Stdout = old
	_ = w.Close()
	said, _ := io.ReadAll(r)
	if want := `{"data":{"label":"main","name":"own"},"event":"native-view-down","kind":"host"}` + "\n" +
		`{"data":{"label":"main","name":"own"},"event":"native-view-gone","kind":"host"}` + "\n"; string(said) != want {
		t.Errorf("the view said %q, want %q", said, want)
	}
	beside := nativeView{Name: "side", Mode: "beside", Leave: 200}
	if _, err := placeView(content, webview, viewKey{"main", "side"}, beside, attach); err != nil {
		t.Fatal(err)
	}
	if got := objc.SendRect(webview, objc.Sel("frame")); got != objc.NSMakeRect(0, 0, 700, 640) {
		t.Errorf("the webview beside the view is %v", got)
	}
	if got := objc.SendRect(viewOf[viewKey{"main", "side"}], objc.Sel("frame")); got != objc.NSMakeRect(700, 0, 200, 640) {
		t.Errorf("the view beside the webview is %v", got)
	}
}
