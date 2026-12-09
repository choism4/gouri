package ipc

import (
	"sort"
	"testing"
	"time"
)

// maxGlobalTauriBundle bounds the one-time cost GlobalTauriScript adds to the
// first window of an app with withGlobalTauri. Over it, the script should be
// bundled at build time instead.
const maxGlobalTauriBundle = 5 * time.Millisecond

func TestGlobalTauriBundleIsCheap(t *testing.T) {
	if raceEnabled {
		t.Skip("timing is not meaningful under -race")
	}
	samples := make([]time.Duration, 5)
	for i := range samples {
		start := time.Now()
		if _, err := bundleGlobalTauri(); err != nil {
			t.Fatal(err)
		}
		samples[i] = time.Since(start)
	}
	sorted := append([]time.Duration(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	median := sorted[len(sorted)/2]
	t.Logf("bundling window.__TAURI__: median %v, samples %v", median, samples)
	if median > maxGlobalTauriBundle {
		t.Fatalf("bundling window.__TAURI__ takes %v (median of %v), over the %v budget", median, samples, maxGlobalTauriBundle)
	}
}
