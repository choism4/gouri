package notifydebouncerfull

import (
	"slices"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/notify"
)

func TestRenameAcrossRoots08(t *testing.T) {
	for _, tc := range []struct {
		name     string
		from, to []string
		want     map[string]string
	}{
		{"same tracker at two roots", []string{"/a/one", "/b/one"}, []string{"/b/two", "/a/two"}, map[string]string{"/a/one": "/a/two", "/b/one": "/b/two"}},
		{"cross roots", []string{"/a/one"}, []string{"/b/two"}, map[string]string{"/a/one": "/b/two"}},
		{"nearest wins", []string{"/a/one", "/a/sub/one"}, []string{"/a/sub/two", "/a/two"}, map[string]string{"/a/one": "/a/two", "/a/sub/one": "/a/sub/two"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newData(noCache{}, time.Second)
			d.pending = &pendingRenames{}
			d.roots = []root{{"/a", true}, {"/b", true}, {"/a/sub", false}}
			now := time.Now()
			d.now = func() time.Time { return now }
			tracker := uint32(33)
			add := func(kind notify.Kind, p string) {
				d.add(notify.Event{Kind: kind, Tracker: &tracker, Paths: []string{p}})
			}
			for _, p := range tc.from {
				add(notify.RenameFrom, p)
			}
			for _, p := range tc.to {
				add(notify.RenameTo, p)
			}
			if got := d.debounced(); len(got) != 0 {
				t.Fatalf("early delivery: %+v", got)
			}
			now = now.Add(time.Second)
			got := d.debounced()
			if len(got) != len(tc.want) {
				t.Fatalf("got %+v", got)
			}
			for from, to := range tc.want {
				if !slices.ContainsFunc(got, func(e Event) bool { return e.Kind == notify.RenameBoth && slices.Equal(e.Paths, []string{from, to}) }) {
					t.Errorf("missing %s to %s in %+v", from, to, got)
				}
			}
			if got := d.debounced(); len(got) != 0 {
				t.Errorf("delivered twice: %+v", got)
			}
		})
	}
}

func TestRenameReplacement08(t *testing.T) {
	d := newData(noCache{}, time.Second)
	d.pending = &pendingRenames{}
	now := time.Now()
	d.now = func() time.Time { return now }
	tracker := uint32(8)
	for _, src := range []string{"/a", "/b"} {
		d.add(notify.Event{Kind: notify.RenameFrom, Tracker: &tracker, Paths: []string{src}})
		d.add(notify.Event{Kind: notify.RenameTo, Tracker: &tracker, Paths: []string{"/x"}})
		now = now.Add(100 * time.Millisecond)
	}
	now = now.Add(time.Second)
	got := d.debounced()
	if len(got) != 3 || got[0].Kind != notify.RemoveAny || got[0].Paths[0] != "/a" || got[1].Info != "override" || got[2].Kind != notify.RenameBoth || !slices.Equal(got[2].Paths, []string{"/b", "/x"}) {
		t.Errorf("replacement: %+v", got)
	}
}
