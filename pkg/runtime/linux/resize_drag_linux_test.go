//go:build linux

package linux

import "testing"

func TestGdkEdgeForMatchesTao(t *testing.T) {
	want := map[string]int32{
		"East": 4, "North": 1, "NorthEast": 2, "NorthWest": 0,
		"South": 6, "SouthEast": 7, "SouthWest": 5, "West": 3,
	}
	for d, edge := range want {
		if got, ok := gdkEdgeFor(d); !ok || got != edge {
			t.Fatalf("gdkEdgeFor(%q) = %d, %v; want %d", d, got, ok, edge)
		}
	}
	if _, ok := gdkEdgeFor("Up"); ok {
		t.Fatal("gdkEdgeFor accepted an unknown direction")
	}
}
