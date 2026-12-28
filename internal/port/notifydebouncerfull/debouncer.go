// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from notify-debouncer-full 0.6.0 and 0.8.0, src/lib.rs.

// Package notifydebouncerfull translates notify-debouncer-full 0.6.0 and
// the event handling used by tauri-plugin-fs with version 0.8.0.
package notifydebouncerfull

import (
	"container/heap"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/notify"
	"github.com/choism4/gouri/internal/port/rustpath"
)

// Event is DebouncedEvent.
type Event struct {
	notify.Event
	Time time.Time
}

// queue has the events of one path, the oldest first.
type queue []Event

func (q queue) created() bool {
	return len(q) > 0 && (q[0].Kind.Type == "create" || q[0].Kind == notify.RenameTo)
}

func (q queue) removed() bool {
	return len(q) > 0 && (q[0].Kind.Type == "remove" || q[0].Kind == notify.RenameFrom)
}

type root struct {
	path      string
	recursive bool
}

type renamed struct {
	event Event
	id    any // nil when it is not known
}

// data is DebounceDataInner.
type data struct {
	queues  map[string]queue
	roots   []root
	cache   cache
	rename  *renamed
	pending *pendingRenames // notify-debouncer-full 0.8
	rescan  *Event
	errors  []error
	timeout time.Duration
	now     func() time.Time
}

func newData(c cache, timeout time.Duration) *data {
	return &data{queues: map[string]queue{}, cache: c, timeout: timeout, now: time.Now}
}

// debounced takes the events that are old enough.
func (d *data) debounced() []Event {
	now := d.now()
	expired := func(e Event) bool { return max(now.Sub(e.Time), 0) >= d.timeout }
	var out []Event
	var waiting map[string]bool
	if d.pending != nil {
		if d.renameDue(expired) {
			d.finishRenames()
		}
		waiting = d.waiting(expired)
	}
	if e := d.rescan; e != nil && expired(*e) {
		out, d.rescan = append(out, *e), nil
	}
	for path, q := range d.queues {
		if waiting[path] {
			continue
		}
		var mine []Event
		for len(q) > 0 && expired(q[0]) {
			// Of one kind only the last stays.
			mine = slices.DeleteFunc(mine, func(e Event) bool { return e.Kind == q[0].Kind })
			mine, q = append(mine, q[0]), q[1:]
		}
		if d.pending != nil && len(q) > 0 {
			// A newer event of the same kind is still inside the quiet period.
			mine = slices.DeleteFunc(mine, func(e Event) bool { return e.Kind == q[0].Kind })
		}
		out = append(out, mine...)
		if d.queues[path] = q; len(q) == 0 {
			delete(d.queues, path)
		}
	}
	return sorted(out, d.pending != nil)
}

func (d *data) add(e notify.Event) {
	if d.pending != nil && len(d.pending.to) > 0 && !sameTracker(d.pending.to[0].Event, e) {
		d.finishRenames()
	}
	if e.Rescan {
		for _, r := range d.roots {
			d.cache.add(r.path, r.recursive)
		}
		d.rescan = &Event{e, d.now()}
		return
	}
	if len(e.Paths) == 0 {
		return
	}
	path := e.Paths[0]
	switch {
	case e.Kind.Type == "create":
		d.cache.add(path, d.recursive(path))
		d.push(e, d.now())
	case e.Kind.Type == "modify" && e.Kind.Kind == "rename":
		switch e.Kind {
		case notify.RenameAny:
			if _, err := os.Stat(path); err == nil {
				d.renameTo(e)
			} else {
				d.renameFrom(e)
			}
		case notify.RenameTo:
			d.renameTo(e)
		case notify.RenameFrom:
			d.renameFrom(e)
		} // notify.RenameBoth repeats the other two
	case e.Kind.Type == "remove":
		d.pushRemove(e, d.now())
	case e.Kind == notify.Other:
	default:
		if d.cache.id(path) == nil {
			d.cache.add(path, d.recursive(path))
		}
		d.push(e, d.now())
	}
}

func (d *data) recursive(path string) bool {
	for _, r := range d.roots {
		if (d.pending == nil || r.recursive) && rustpath.Host.StartsWith(path, r.path) {
			return r.recursive
		}
	}
	return false
}

func (d *data) renameFrom(e notify.Event) {
	now := d.now()
	src := renamed{Event{e, now}, d.cache.id(e.Paths[0])}
	if d.pending != nil {
		d.rememberSource(src)
	} else {
		d.rename = &src
	}
	d.cache.remove(e.Paths[0])
	d.push(e, now)
}

func (d *data) renameTo(e notify.Event) {
	path := e.Paths[0]
	d.cache.add(path, d.recursive(path))
	if d.pending != nil {
		d.matchDestination(e)
		return
	}
	from := d.rename
	d.rename = nil
	if from != nil {
		a, b := from.event.Tracker, e.Tracker
		if a != nil && b != nil && *a == *b || from.id != nil && from.id == d.cache.id(path) {
			d.pushRename(from.event.Paths[0], e, from.event.Time)
			return
		}
	}
	d.push(e, d.now()) // it came from outside
}

func (d *data) pushRename(from string, e notify.Event, at time.Time) {
	d.cache.remove(from)
	to := e.Paths[0]
	source := d.queues[from]
	delete(d.queues, from)
	if n := len(source); n > 0 {
		source = source[:n-1] // the rename from
	}
	source = slices.Clone(source)
	original := from
	if i := slices.IndexFunc(source, func(e Event) bool { return e.Kind == notify.RenameBoth }); i >= 0 {
		original, at = source[i].Paths[0], source[i].Time
		source = slices.Delete(source, i, i+1)
	}
	if source.removed() {
		d.queues[source[0].Paths[0]] = queue{source[0]}
		source = source[1:]
	}
	for i := range source {
		source[i].Paths = []string{to}
	}
	if !source.created() {
		both := e
		both.Kind, both.Paths = notify.RenameBoth, []string{original, to}
		source = append(queue{{both, at}}, source...)
	}
	if target, ok := d.queues[to]; ok && !target.created() {
		gone := notify.Event{Kind: notify.RemoveAny, Paths: []string{to}}
		if !target.removed() {
			gone.Info = "override"
		}
		source = append(queue{{gone, at}}, source...)
	}
	previous := d.queues[to]
	d.queues[to] = source
	if d.pending != nil {
		d.discardRename(previous, to)
	}
}

func (d *data) pushRemove(e notify.Event, at time.Time) {
	path := e.Paths[0]
	for p, q := range d.queues {
		if (p != path || d.pending != nil) && rustpath.Host.StartsWith(p, path) {
			delete(d.queues, p)
			if d.pending != nil {
				d.discardRename(q, path)
			}
		}
	}
	d.cache.remove(path)
	if q, ok := d.queues[path]; !ok {
		d.push(e, at)
	} else if q.created() {
		delete(d.queues, path)
	} else {
		d.queues[path] = queue{{e, at}}
	}
}

func (d *data) push(e notify.Event, at time.Time) {
	q, ok := d.queues[e.Paths[0]]
	if ok && q.created() && (e.Kind.Type == "create" || e.Kind.Type == "modify" && e.Kind.Kind != "rename") {
		return // is part of the creation
	}
	d.queues[e.Paths[0]] = append(q, Event{e, at})
}

// group has the events with one last path.
type group struct {
	path   string // with NUL as the separator, so that they compare as components
	events []Event
}

type groups []*group

func (g groups) Len() int      { return len(g) }
func (g groups) Swap(i, j int) { g[i], g[j] = g[j], g[i] }
func (g *groups) Push(x any)   { *g = append(*g, x.(*group)) }
func (g *groups) Pop() any {
	n := len(*g) - 1
	last := (*g)[n]
	*g = (*g)[:n]
	return last
}

func (g groups) Less(i, j int) bool {
	if a, b := g[i].events[0].Time, g[j].events[0].Time; !a.Equal(b) {
		return a.Before(b)
	}
	return g[i].path < g[j].path
}

// sorted is sort_events: by time, but the events of one path stay in their order.
var pathOrder = strings.NewReplacer("/", "\x00", rustpath.Host.Separator(), "\x00")

func sorted(events []Event, modern bool) []Event {
	byPath := map[string]*group{}
	var all groups
	for _, e := range events {
		path := ""
		if n := len(e.Paths); n > 0 {
			path = pathOrder.Replace(e.Paths[n-1])
		}
		g := byPath[path]
		if g == nil {
			g = &group{path: path}
			byPath[path] = g
			all = append(all, g)
		}
		g.events = append(g.events, e)
	}
	// A rename is delivered before any reuse of its source, even when
	// the new file was created earlier and then moved onto that path.
	var held map[string]*group
	if modern {
		for _, e := range events {
			if e.Kind == notify.RenameBoth {
				key := pathOrder.Replace(e.Paths[0])
				if g := byPath[key]; g != nil {
					if held == nil {
						held = make(map[string]*group)
					}
					held[key] = g
				}
			}
		}
		all = slices.DeleteFunc(all, func(g *group) bool { return held[g.path] != nil })
	}
	heap.Init(&all)
	out := make([]Event, 0, len(events))
	for len(all) > 0 || len(held) > 0 {
		if len(all) == 0 {
			// Circular moves cannot wait on one another indefinitely.
			for _, g := range held {
				heap.Push(&all, g)
			}
			clear(held)
		}
		g := heap.Pop(&all).(*group)
		first := g.events[0].Time
		for len(g.events) > 0 && !g.events[0].Time.After(first) {
			if len(held) > 0 && g.events[0].Kind == notify.RenameBoth {
				key := pathOrder.Replace(g.events[0].Paths[0])
				if next := held[key]; next != nil {
					heap.Push(&all, next)
					delete(held, key)
				}
			}
			out, g.events = append(out, g.events[0]), g.events[1:]
		}
		if len(g.events) > 0 {
			heap.Push(&all, g)
		}
	}
	return out
}

// Debouncer is Debouncer.
type Debouncer struct {
	watcher *notify.Watcher
	mu      sync.Mutex
	data    *data
	stop    chan struct{}
	once    sync.Once
}

// New is new_debouncer. The handler gets events or errors, one call at a time.
func New(timeout time.Duration, handler func([]Event, []error)) (*Debouncer, error) {
	return newDebouncer(timeout, handler, false)
}

// New08 follows the core event mask and rename semantics used by
// tauri-plugin-fs 2.8.0. Immediate watches bypass this debouncer.
func New08(timeout time.Duration, handler func([]Event, []error)) (*Debouncer, error) {
	return newDebouncer(timeout, handler, true)
}

func newDebouncer(timeout time.Duration, handler func([]Event, []error), modern bool) (*Debouncer, error) {
	d := &Debouncer{data: newData(recommendedCache(), timeout), stop: make(chan struct{})}
	if modern {
		d.data.pending = &pendingRenames{}
	}
	w, err := notify.New(func(e notify.Event, err error) {
		if modern && err == nil && e.Kind.Type == "access" {
			return
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		if err != nil {
			d.data.errors = append(d.data.errors, err)
		} else {
			d.data.add(e)
		}
	})
	if err != nil {
		return nil, err
	}
	d.watcher = w
	go func() {
		tick := time.NewTicker(max(timeout/4, time.Millisecond))
		defer tick.Stop()
		for {
			select {
			case <-d.stop:
				return
			case <-tick.C:
			}
			d.mu.Lock()
			events, errs := d.data.debounced(), d.data.errors
			d.data.errors = nil
			d.mu.Unlock()
			if len(events) > 0 {
				handler(events, nil)
			}
			if len(errs) > 0 {
				handler(nil, errs)
			}
		}
	}()
	return d, nil
}

func (d *Debouncer) Watch(path string, recursive bool) error {
	if err := d.watcher.Watch(path, recursive); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !slices.ContainsFunc(d.data.roots, func(r root) bool { return r.path == path }) {
		d.data.roots = append(d.data.roots, root{path, recursive})
		d.data.cache.add(path, recursive)
	}
	return nil
}

// Close ends the watching. What waits is not sent any more.
func (d *Debouncer) Close() {
	d.once.Do(func() {
		close(d.stop)
		d.watcher.Close()
	})
}
