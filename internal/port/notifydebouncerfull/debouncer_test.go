package notifydebouncerfull

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/notify"
	"github.com/choism4/gouri/internal/port/rustpath"
)

// testdata/cases.json has the files of test_cases in notify-debouncer-full 0.6.0. These types are those of its testing.rs.
type (
	caseError struct {
		Kind  string
		Paths []string
	}
	caseEvent struct {
		Time    int
		Kind    string
		Paths   []string
		Flags   []string
		Tracker *uint32
		Info    string
		FileID  *uint64 `json:"file_id"`
	}
	caseState struct {
		Timeout     *int
		Queues      map[string]struct{ Events []caseEvent }
		Cache       map[string]uint64
		FileSystem  map[string]uint64 `json:"file_system"`
		RenameEvent *caseEvent        `json:"rename_event"`
		RescanEvent *caseEvent        `json:"rescan_event"`
		Events      map[string][]caseEvent
		Errors      []caseError
	}
	testCase struct {
		State, Expected caseState
		Events          []caseEvent
		Errors          []caseError
	}
	testCache struct{ paths, files map[string]uint64 }
)

func (c testCache) id(path string) any {
	if id, ok := c.paths[path]; ok {
		return id
	}
	return nil
}

func (c testCache) add(path string, recursive bool) {
	for p, id := range c.files {
		if p == path || recursive && rustpath.Host.StartsWith(p, path) {
			c.paths[p] = id
		}
	}
}
func (c testCache) remove(path string) { delete(c.paths, path) }

func (e caseEvent) event(start time.Time, path string) Event {
	out := Event{Time: start.Add(time.Duration(e.Time) * time.Millisecond)}
	parts := strings.SplitN(e.Kind, "-", 3)
	if parts[0] == "rename" {
		parts = append([]string{"modify"}, parts...)
	}
	parts = append(parts, "", "")
	out.Kind = notify.Kind{Type: parts[0], Kind: parts[1], Mode: parts[2]}
	for _, p := range e.Paths {
		out.Paths = append(out.Paths, strings.Replace(p, "*", path, 1))
		out.Tracker, out.Info = e.Tracker, e.Info
	}
	out.Rescan = len(e.Flags) > 0
	return out
}

func (s caseState) data(start time.Time) *data {
	timeout := 50
	if s.Timeout != nil {
		timeout = *s.Timeout
	}
	c := testCache{map[string]uint64{}, s.FileSystem}
	maps.Copy(c.paths, s.Cache)
	d := newData(c, time.Duration(timeout)*time.Millisecond)
	for path, q := range s.Queues {
		d.queues[path] = nil
		for _, e := range q.Events {
			d.queues[path] = append(d.queues[path], e.event(start, path))
		}
	}
	if e := s.RenameEvent; e != nil {
		d.rename = &renamed{event: e.event(start, "")}
		if e.FileID != nil {
			d.rename.id = *e.FileID
		}
	}
	if e := s.RescanEvent; e != nil {
		x := e.event(start, "")
		d.rescan = &x
	}
	return d
}

func text(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestCasesOfNotify(t *testing.T) { runCases(t, false) }

func TestCasesOfNotify08(t *testing.T) { runCases(t, true) }

func runCases(t *testing.T, modern bool) {
	t.Helper()
	raw, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string]testCase
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) != 39 {
		t.Fatal(len(cases), err)
	}
	if modern {
		// 0.8.0 keeps 36 of the 39 test cases in 0.6.0 unchanged.
		// Overlay the three replacements and eight additional fixtures.
		extra, err := os.ReadFile("testdata/changes08.json")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(extra, &cases); err != nil || len(cases) != 47 {
			t.Fatal(len(cases), err)
		}
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			now := start
			d := c.State.data(start)
			if modern {
				d.pending = &pendingRenames{}
				if d.rename != nil {
					d.pending.from = []renamed{*d.rename}
					d.rename = nil
				}
			}
			d.now = func() time.Time { return now }
			d.roots = []root{{"/", true}}
			for _, e := range c.Events {
				x := e.event(start, "")
				now = x.Time
				d.add(x.Event)
			}
			want := c.Expected.data(start)
			if !reflect.DeepEqual(d.queues, want.queues) {
				t.Errorf("queues\n%+v\nwant\n%+v", d.queues, want.queues)
			}
			if modern && len(d.pending.from) > 0 {
				if len(d.pending.from) != 1 {
					t.Errorf("unmatched renames: %+v", d.pending)
				}
				d.rename = &d.pending.from[0]
			}
			if !reflect.DeepEqual(d.rename, want.rename) {
				t.Errorf("rename %+v, want %+v", d.rename, want.rename)
			}
			if !reflect.DeepEqual(d.rescan, want.rescan) {
				t.Errorf("rescan %+v, want %+v", d.rescan, want.rescan)
			}
			if a, b := d.cache.(testCache).paths, want.cache.(testCache).paths; !maps.Equal(a, b) {
				t.Errorf("cache %v, want %v", a, b)
			}
			last, queues := now, d.queues
			for delay, events := range c.Expected.Events {
				d.queues = maps.Clone(queues)
				switch now = last; delay {
				case "none":
				case "short":
					now = now.Add(10 * time.Millisecond)
				case "long":
					now = now.Add(100 * time.Millisecond)
				default:
					n, err := strconv.Atoi(delay)
					if err != nil {
						t.Fatal(delay)
					}
					now = start.Add(time.Duration(n) * time.Millisecond)
				}
				got := d.debounced()
				if len(got) != len(events) {
					t.Fatalf("%s: %+v, want %+v", delay, got, events)
				}
				for i, e := range events {
					if x := e.event(start, ""); !reflect.DeepEqual(got[i], x) {
						t.Errorf("%s %d: %+v, want %+v", delay, i, got[i], x)
					}
				}
			}
		})
	}
}

// watched runs a debouncer on a folder and returns what it says, as JSON without the folder and the trackers.
func watched(t *testing.T, dir string, recursive bool, wait time.Duration) (next func(until string) []string) {
	t.Helper()
	out := make(chan string, 100)
	d, err := New(wait, func(events []Event, errs []error) {
		for _, e := range events {
			e.Tracker = nil
			for i, p := range e.Paths {
				e.Paths[i] = filepath.ToSlash(strings.TrimPrefix(p, dir))
			}
			out <- text(e.Event)
		}
		for _, err := range errs {
			out <- err.Error()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	if err := d.Watch(dir, recursive); err != nil {
		t.Fatal(err)
	}
	return func(until string) (got []string) {
		t.Helper()
		for {
			select {
			case s := <-out:
				got = append(got, s)
				if strings.Contains(s, until) {
					return got
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("no %s in %q", until, got)
			}
		}
	}
}

func TestRealFiles(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	at := func(name string) string { return filepath.Join(dir, name) }
	do(os.Mkdir(at("sub"), 0o755))
	do(os.WriteFile(at("sub/old"), nil, 0o600))
	next := watched(t, dir, true, 100*time.Millisecond)
	do(os.WriteFile(at("a"), []byte("1"), 0o600))
	next(`"paths":["/a"]`)
	do(os.Rename(at("sub/old"), at("sub/new")))
	// FSEvents puts all that happened to a file lately into each event, so new files do not show single steps there.
	exact := runtime.GOOS != "darwin"
	if !exact {
		next(`"/sub/new"]`)
	} else if got := next(`"mode":"both"`); !strings.Contains(got[len(got)-1], `"paths":["/sub/old","/sub/new"]`) {
		t.Errorf("%q", got)
	}
	do(os.Mkdir(at("later"), 0o755))
	next(`"/later"`)
	time.Sleep(50 * time.Millisecond)
	do(os.WriteFile(at("later/b"), nil, 0o600))
	next(`"/later/b"`)
	if do(os.Remove(at("a"))); exact {
		next(`"remove":{"kind"`)
	}

	flat := watched(t, at("sub"), false, 40*time.Millisecond)
	do(os.WriteFile(at("sub/c"), nil, 0o600))
	flat(`"/c"`)
}

func TestErrors(t *testing.T) {
	d, err := New(time.Second, func([]Event, []error) {})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	err = d.Watch(filepath.Join(t.TempDir(), "none"), true)
	var e *notify.Error
	if !errors.As(err, &e) {
		t.Fatal(err)
	}
	if want := "No path was found."; rustpath.Host == rustpath.Unix && !strings.HasPrefix(err.Error(), want) {
		t.Errorf("%v, want %s", err, want)
	}
}
