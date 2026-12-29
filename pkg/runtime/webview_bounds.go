//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"

	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

// WindowWebviews returns the webviews in a single native window. A child
// that has been reparented appears under its new parent. As in Tauri, the
// order is unspecified. An empty window produces an empty slice.
func WindowWebviews(owner any) []Webview {
	w := desktopWindow(owner)
	if w == nil || w.GetWindow(w.Label()) != w {
		return nil
	}
	// Compare the actual parent. A closed window's label can be reused.
	out := make([]Webview, 0)
	for _, v := range w.Webviews() {
		if v.Window() == w {
			out = append(out, commandWebview{v})
		}
	}
	return out
}

// Position and size are independent tagged variants. Converting them
// through physical pixels would lose fractions on scaled displays.
func boundsResult(native rt.Rect) (tauricmd.Rect, error) {
	var out tauricmd.Rect
	switch p := native.Position.(type) {
	case LogicalPosition:
		x := tauricmd.LogicalPosition[float64](p)
		out.Position.Logical = &x
	case PhysicalPosition:
		x := tauricmd.PhysicalPosition[int32](p)
		out.Position.Physical = &x
	default:
		return tauricmd.Rect{}, errors.New("webview: invalid position")
	}
	switch s := native.Size.(type) {
	case LogicalSize:
		x := tauricmd.LogicalSize[float64](s)
		out.Size.Logical = &x
	case PhysicalSize:
		x := tauricmd.PhysicalSize[uint32](s)
		out.Size.Physical = &x
	default:
		return tauricmd.Rect{}, errors.New("webview: invalid size")
	}
	return out, nil
}

func nativeBounds(r tauricmd.Rect) (rt.Rect, error) {
	var out rt.Rect
	p, s := r.Position, r.Size
	if (p.Logical == nil) == (p.Physical == nil) {
		return out, errors.New("webview: expected one position variant")
	}
	if (s.Logical == nil) == (s.Physical == nil) {
		return out, errors.New("webview: expected one size variant")
	}
	if p.Logical != nil {
		out.Position = LogicalPosition(*p.Logical)
	} else {
		out.Position = PhysicalPosition(*p.Physical)
	}
	if s.Logical != nil {
		out.Size = LogicalSize(*s.Logical)
	} else {
		out.Size = PhysicalSize(*s.Physical)
	}
	return out, nil
}

func (v commandWebview) Bounds() (tauricmd.Rect, error) {
	r, err := v.Webview.Bounds()
	if err != nil {
		return tauricmd.Rect{}, err
	}
	return boundsResult(r)
}

func (v commandWebview) SetBounds(r tauricmd.Rect) error {
	native, err := nativeBounds(r)
	if err != nil {
		return err
	}
	return v.Webview.SetBounds(native)
}
