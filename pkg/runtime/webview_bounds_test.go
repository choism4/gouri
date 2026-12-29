//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"reflect"
	"testing"

	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

func TestWebviewBoundsPreserveUnits(t *testing.T) {
	for _, p := range []WindowPosition{LogicalPosition{X: -12.25, Y: 14.5}, PhysicalPosition{X: -273, Y: 104}} {
		for _, s := range []WindowSize{LogicalSize{Width: 300.5, Height: 14.75}, PhysicalSize{Width: 550, Height: 360}} {
			before := rt.Rect{Position: p, Size: s}
			wire, err := boundsResult(before)
			if err != nil {
				t.Fatal(err)
			}
			after, err := nativeBounds(wire)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal(before, after, err)
			}
		}
	}
	// A zero dimension is a supplied value, not an absent variant.
	good := tauricmd.DefaultRect()
	if v, err := nativeBounds(good); err != nil || !reflect.DeepEqual(v, rt.DefaultRect()) {
		t.Fatal(v, err)
	}
	for _, bad := range []tauricmd.Rect{
		{Position: good.Position},
		{Size: good.Size},
		{Position: tauricmd.Position{Logical: good.Position.Logical, Physical: &tauricmd.PhysicalPosition[int32]{}}, Size: good.Size},
		{Position: good.Position, Size: tauricmd.Size{Logical: good.Size.Logical, Physical: &tauricmd.PhysicalSize[uint32]{}}},
	} {
		if _, err := nativeBounds(bad); err == nil {
			t.Fatal("accepted missing or mixed variants", bad)
		}
	}
	if _, err := boundsResult(rt.Rect{}); err == nil {
		t.Fatal("accepted an absent native rectangle")
	}
	if v := WindowWebviews("main"); v != nil {
		t.Fatal("accepted bare window label")
	}
}
