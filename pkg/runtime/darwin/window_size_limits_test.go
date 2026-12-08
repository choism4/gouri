//go:build darwin

package darwin

import (
	"math"
	"testing"
)

func TestContentMaxSizeAxis(t *testing.T) {
	if got := contentMaxSizeAxis(0, 2); got != math.MaxFloat32 {
		t.Fatalf("unset axis = %v, want f32::MAX", got)
	}
	if got := contentMaxSizeAxis(1600, 2); got != 800 {
		t.Fatalf("1600 physical at scale 2 = %v points, want 800", got)
	}
	if got := contentMaxSizeAxis(900, 0); got != 900 {
		t.Fatalf("scale 0 falls back to 1: got %v", got)
	}
}
