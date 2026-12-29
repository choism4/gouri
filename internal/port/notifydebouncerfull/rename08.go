// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from notify-debouncer-full 0.8.0, src/lib.rs.
// Rename matching and delivery for tauri-plugin-fs 2.8. The watcher uses
// the default core event mask and does not set custom user data.

package notifydebouncerfull

import (
	"slices"

	"github.com/choism4/gouri/internal/port/notify"
	"github.com/choism4/gouri/internal/port/rustpath"
)

// A system notification can reach several roots with the same tracker.
// Pair within the same watched root first, then across roots at the end
// of that tracker or when its events are old enough to deliver.
type pendingRenames struct {
	from []renamed
	to   []Event
}

func sameTracker(a, b notify.Event) bool {
	return a.Tracker != nil && b.Tracker != nil && *a.Tracker == *b.Tracker
}

func (d *data) closestRoot(path string) string {
	var best string
	for _, r := range d.roots {
		if len(r.path) > len(best) && rustpath.Host.StartsWith(path, r.path) {
			best = r.path
		}
	}
	return best
}

func (d *data) rememberSource(src renamed) {
	q := d.pending
	if len(q.from) > 0 && !sameTracker(q.from[0].event.Event, src.event.Event) {
		q.from = nil
	}
	q.from = append(q.from, src)
}

func (d *data) matchDestination(e notify.Event) {
	q := d.pending
	root := d.closestRoot(e.Paths[0])
	index := -1
	for i, src := range q.from {
		if sameTracker(src.event.Event, e) && d.closestRoot(src.event.Paths[0]) == root {
			index = i
			break
		}
	}
	match := len(q.from) > 0 && sameTracker(q.from[0].event.Event, e)
	if index < 0 && match {
		q.to = append(q.to, Event{e, d.now()})
		return
	}
	if index < 0 {
		if id := d.cache.id(e.Paths[0]); id != nil {
			for i, src := range q.from {
				if (e.Tracker == nil || src.event.Tracker == nil) && src.id == id {
					index = i
					break
				}
			}
		}
	}
	if index >= 0 {
		src := q.from[index].event
		q.from = slices.Delete(q.from, index, index+1)
		d.pushRename(src.Paths[0], e, src.Time)
	} else {
		d.push(e, d.now())
	}
	if !match {
		q.from = nil
	}
}

func (d *data) finishRenames() {
	q := d.pending
	for _, dst := range q.to {
		if len(q.from) > 0 && sameTracker(q.from[0].event.Event, dst.Event) {
			src := q.from[0].event
			q.from = q.from[1:]
			d.pushRename(src.Paths[0], dst.Event, src.Time)
		} else {
			d.push(dst.Event, dst.Time)
		}
	}
	q.to = nil
}

func (d *data) renameDue(expired func(Event) bool) bool {
	if len(d.pending.to) == 0 {
		return false
	}
	due := func(e Event) bool {
		events := d.queues[e.Paths[0]]
		return expired(e) || len(events) > 0 && expired(events[0])
	}
	for _, src := range d.pending.from {
		if due(src.event) {
			return true
		}
	}
	return slices.ContainsFunc(d.pending.to, due)
}

// A discarded rename removes its old name. Preserve a later create at
// that path. Removing an entire directory already covers its children.
func (d *data) discardRename(q queue, removed string) {
	for _, e := range q[:min(2, len(q))] {
		if e.Kind != notify.RenameBoth {
			continue
		}
		source := e.Paths[0]
		if rustpath.Host.StartsWith(source, removed) || d.queues[source].removed() {
			return
		}
		gone := notify.Event{Kind: notify.RemoveAny, Paths: []string{source}}
		d.queues[source] = append(queue{{gone, e.Time}}, d.queues[source]...)
		return
	}
}

// A source path can be reused before the rename has reached the page.
// Hold any such queue until its rename expires, including chains. Derive
// dependencies from the queues so removing a queue cannot leave stale state.
func (d *data) waiting(expired func(Event) bool) map[string]bool {
	next := map[string]string{}
	var blocked []string
	for path, q := range d.queues {
		for _, e := range q[:min(2, len(q))] {
			if e.Kind != notify.RenameBoth {
				continue
			}
			src := e.Paths[0]
			if _, ok := d.queues[src]; ok {
				next[path] = src
				if !expired(e) || !expired(q[0]) {
					blocked = append(blocked, src)
				}
			}
			break
		}
	}
	if len(blocked) == 0 {
		return nil
	}
	held := map[string]bool{}
	for _, src := range blocked {
		for !held[src] {
			held[src] = true
			n, ok := next[src]
			if !ok {
				break
			}
			src = n
		}
	}
	return held
}
