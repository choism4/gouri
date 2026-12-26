package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/scopedfile"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	defaultWatchPollInterval = 40 * time.Millisecond
	defaultWatchDelayMs      = 500
)

// WithFSEventEmitter overrides the event emitter used to deliver fs://watch-event payloads
// when an ipc.Channel sender is not configured.
func WithFSEventEmitter(fn func(event string, payload any) error) FSOption {
	return func(p *FSPlugin) {
		if fn != nil {
			p.eventEmitter = fn
		}
	}
}

// WithFSChannelSender sets the ipc.ChannelSender used to push FSWatchEvent messages directly
// to frontend "__CHANNEL__:<id>" callbacks.
func WithFSChannelSender(sender ipc.ChannelSender) FSOption {
	return func(p *FSPlugin) {
		if sender != nil {
			p.channelSender = sender
		}
	}
}

// WithFSWatchPollInterval configures the filesystem scan interval used by Zero-Cgo watchers.
func WithFSWatchPollInterval(interval time.Duration) FSOption {
	return func(p *FSPlugin) {
		if interval > 0 {
			p.watchPollInterval = interval
		}
	}
}

// FSWatchEvent represents a Tauri v2 compatible filesystem change event emitted by
// plugin:fs|watch and plugin:fs|watch_immediate.
type FSWatchEvent struct {
	ID    uint64         `json:"id,omitempty"`
	Type  any            `json:"type"`
	Paths []string       `json:"paths"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

type fsWatchOptions struct {
	BaseDir   *BaseDirectory `json:"baseDir,omitempty"`
	Recursive *bool          `json:"recursive,omitempty"`
	DelayMs   *int           `json:"delayMs,omitempty"`
}

type fsWatchArgs struct {
	Paths     []string                   `json:"paths"`
	Path      string                     `json:"path,omitempty"`
	Options   *fsWatchOptions            `json:"options,omitempty"`
	BaseDir   *BaseDirectory             `json:"baseDir,omitempty"`
	Recursive *bool                      `json:"recursive,omitempty"`
	DelayMs   *int                       `json:"delayMs,omitempty"`
	OnEvent   *ipc.Channel[FSWatchEvent] `json:"onEvent,omitempty"`
}

type fsUnwatchArgs struct {
	ID  uint64 `json:"id"`
	RID uint64 `json:"rid"`
}

// fileIdentity tells files apart, whatever their name and content. The number of a deleted
// file can be given to the next new one at once, so the creation time belongs to it, unless
// the file system never does that.
type fileIdentity struct {
	volume, file uint64
	born         int64 // 0 if it is not known or unique is set
	unique       bool  // the number is never given to another file
	failed       bool  // the system did not answer, so the rest is not all there may be
}

// known reports whether the system told enough to tell this file from all others.
func (id fileIdentity) known() bool { return id.file != 0 && (id.born != 0 || id.unique) }

type fsSnapshotEntry struct {
	isDir   bool
	size    int64
	modTime int64
	// Not set for folders.
	id   fileIdentity
	info os.FileInfo // what id was read for
}

func (e fsSnapshotEntry) sameContent(o fsSnapshotEntry) bool {
	return e.size == o.size && e.modTime == o.modTime
}

type fsWatcherHandle struct {
	id       uint64
	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}
}

func (h *fsWatcherHandle) stop() {
	h.stopOnce.Do(func() {
		close(h.stopCh)
	})
	<-h.doneCh
}

// Close stops all active filesystem watchers owned by this FSPlugin.
func (p *FSPlugin) Close() {
	if p == nil {
		return
	}
	p.watchMu.Lock()
	handles := make([]*fsWatcherHandle, 0, len(p.watchers))
	for id, h := range p.watchers {
		handles = append(handles, h)
		delete(p.watchers, id)
	}
	p.watchMu.Unlock()

	for _, h := range handles {
		h.stop()
	}
}

func (p *FSPlugin) handleWatch(ctx context.Context, payload json.RawMessage) (any, error) {
	return p.startWatch(ctx, payload, false)
}

func (p *FSPlugin) handleWatchImmediate(ctx context.Context, payload json.RawMessage) (any, error) {
	return p.startWatch(ctx, payload, true)
}

func (p *FSPlugin) handleUnwatch(_ context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "fs unwatch requires watcher \"id\"")
	}

	var id uint64
	if trimmed[0] >= '0' && trimmed[0] <= '9' {
		if err := json.Unmarshal(trimmed, &id); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "fs unwatch id: %v", err)
		}
	} else {
		var args fsUnwatchArgs
		if err := json.Unmarshal(trimmed, &args); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "fs unwatch payload: %v", err)
		}
		id = args.ID
		if id == 0 {
			id = args.RID
		}
	}
	if id == 0 {
		return nil, codedErr(ErrCodeInvalidArgs, "fs unwatch requires positive \"id\"")
	}

	p.watchMu.Lock()
	h, ok := p.watchers[id]
	if ok {
		delete(p.watchers, id)
	}
	p.watchMu.Unlock()

	if !ok {
		return nil, codedErrf(ErrCodeNotFound, "fs watcher %d not found", id)
	}
	h.stop()
	return nil, nil
}

func (p *FSPlugin) startWatch(ctx context.Context, payload json.RawMessage, immediate bool) (uint64, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, codedErr(ErrCodeInvalidArgs, "fs watch requires \"paths\"")
	}

	var args fsWatchArgs
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return 0, codedErrf(ErrCodeInvalidArgs, "fs watch payload: %v", err)
	}

	rawPaths := make([]string, 0, len(args.Paths)+1)
	for _, rp := range args.Paths {
		if strings.TrimSpace(rp) != "" {
			rawPaths = append(rawPaths, rp)
		}
	}
	if strings.TrimSpace(args.Path) != "" {
		rawPaths = append(rawPaths, args.Path)
	}
	if len(rawPaths) == 0 {
		return 0, codedErr(ErrCodeInvalidArgs, "fs watch requires at least one non-empty path")
	}

	baseDir := args.BaseDir
	recursive := false
	delayMs := defaultWatchDelayMs
	if immediate {
		delayMs = 0
	}
	if args.Options != nil {
		if args.Options.BaseDir != nil {
			baseDir = args.Options.BaseDir
		}
		if args.Options.Recursive != nil {
			recursive = *args.Options.Recursive
		}
		if !immediate && args.Options.DelayMs != nil {
			delayMs = *args.Options.DelayMs
		}
	}
	if args.Recursive != nil {
		recursive = *args.Recursive
	}
	if !immediate && args.DelayMs != nil {
		delayMs = *args.DelayMs
	}
	if delayMs < 0 {
		delayMs = 0
	}

	resolvedRoots := make([]string, 0, len(rawPaths))
	for _, rp := range rawPaths {
		resolved, err := p.resolveAndValidatePath(ctx, rp, baseDir)
		if err != nil {
			return 0, err
		}
		if _, statErr := scopedfile.Lstat(resolved); statErr != nil {
			return 0, mapFSError("watch", rp, statErr)
		}
		resolvedRoots = append(resolvedRoots, resolved)
	}

	// Capture initial baseline snapshot synchronously before returning watch ID
	// so mutations immediately after watch() returns are reliably observed.
	baseline := p.takeWatchSnapshot(resolvedRoots, recursive, nil)

	id := p.nextWatchID.Add(1)
	var ch *ipc.Channel[FSWatchEvent]
	if args.OnEvent != nil && args.OnEvent.ID() > 0 {
		ch = args.OnEvent
	}

	p.watchMu.Lock()
	if p.watchers == nil {
		p.watchers = make(map[uint64]*fsWatcherHandle)
	}
	pollInterval := p.watchPollInterval
	if pollInterval <= 0 {
		pollInterval = defaultWatchPollInterval
	}
	handle := &fsWatcherHandle{
		id:     id,
		stopCh: make(chan struct{}),
		doneCh: make(chan struct{}),
	}
	p.watchers[id] = handle
	p.watchMu.Unlock()

	debounce := time.Duration(delayMs) * time.Millisecond
	go p.runWatchLoop(handle, resolvedRoots, recursive, pollInterval, debounce, baseline, ch)

	return id, nil
}

func (p *FSPlugin) runWatchLoop(
	h *fsWatcherHandle,
	roots []string,
	recursive bool,
	pollInterval time.Duration,
	debounce time.Duration,
	prev map[string]fsSnapshotEntry,
	ch *ipc.Channel[FSWatchEvent],
) {
	defer close(h.doneCh)
	defer p.closeWatchChannel(ch)

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	var pending []FSWatchEvent
	var seen map[string]int
	var due map[string]time.Time
	var debounceCh <-chan time.Time

	for {
		select {
		case <-h.stopCh:
			return
		case <-debounceCh:
			now := time.Now()
			var next time.Time
			keep := pending[:0]
			for _, ev := range pending {
				deadline := due[ev.Paths[0]]
				// Keep a rename ahead of later events under either name.
				if len(ev.Paths) == 2 && due[ev.Paths[1]].After(deadline) {
					deadline = due[ev.Paths[1]]
				}
				if deadline.After(now) {
					for _, path := range ev.Paths {
						due[path] = deadline
					}
					if next.IsZero() || deadline.Before(next) {
						next = deadline
					}
					keep = append(keep, ev)
					continue
				}
				for _, path := range ev.Paths {
					delete(due, path)
				}
				ev.ID = h.id
				p.deliverWatchEvent(ch, ev)
			}
			if len(keep) == 0 {
				pending, seen, due, debounceCh = nil, nil, nil, nil
			} else {
				clear(pending[len(keep):])
				clear(seen)
				pending = coalesceWatchEvents(pending[:0], seen, keep)
				debounceCh = time.After(time.Until(next))
			}
		case <-ticker.C:
			curr := p.takeWatchSnapshot(roots, recursive, prev)
			events := diffWatchSnapshots(prev, curr)
			prev = curr
			if len(events) == 0 {
				continue
			}
			if debounce <= 0 {
				for _, ev := range events {
					ev.ID = h.id
					p.deliverWatchEvent(ch, ev)
				}
				continue
			}
			// New deadlines can only be later than the timer already set.
			deadline := time.Now().Add(debounce)
			if debounceCh == nil {
				debounceCh = time.After(debounce)
				seen = make(map[string]int)
				due = make(map[string]time.Time)
			}
			for _, ev := range events {
				for _, path := range ev.Paths {
					due[path] = deadline
				}
			}
			pending = coalesceWatchEvents(pending, seen, events)
		}
	}
}

// closeWatchChannel sends Tauri's end-of-channel message when a watcher stops,
// so the frontend Channel unregisters its callback.
func (p *FSPlugin) closeWatchChannel(ch *ipc.Channel[FSWatchEvent]) {
	if ch == nil {
		return
	}
	p.watchMu.Lock()
	sender := p.channelSender
	p.watchMu.Unlock()
	if sender == nil {
		return
	}
	ch.Bind(sender)
	if err := ch.Close(); err != nil {
		slog.Warn("fs_watch_channel_close_failed", "channel", ch.ID(), "error", err.Error())
	}
}

func (p *FSPlugin) deliverWatchEvent(ch *ipc.Channel[FSWatchEvent], ev FSWatchEvent) {
	p.watchMu.Lock()
	sender := p.channelSender
	emitter := p.eventEmitter
	p.watchMu.Unlock()

	if ch != nil && sender != nil {
		ch.Bind(sender)
		_ = ch.Send(ev)
		return
	}
	if emitter != nil {
		_ = emitter(EventFSWatch, ev)
	}
}

// takeWatchSnapshot scans roots. prev is the snapshot before it, if any.
//
// A file that is renamed after its folder was listed and before it is looked at is in the
// scan under neither name, and would be reported as removed now and created later. So a
// scan is repeated when something it listed is gone. In a folder where that keeps
// happening the last scan has to do.
func (p *FSPlugin) takeWatchSnapshot(roots []string, recursive bool, prev map[string]fsSnapshotEntry) map[string]fsSnapshotEntry {
	const attempts = 3
	var snap map[string]fsSnapshotEntry
	for i := 0; i < attempts; i++ {
		var complete bool
		if snap, complete = p.scanWatchRoots(roots, recursive, prev); complete {
			break
		}
	}
	return snap
}

// scanWatchRoots makes one scan. It is not complete if an entry was gone when its turn
// came. An atomic save can put another file under a name and keep its size and time, so
// equal ones never stand for an equal identity.
func (p *FSPlugin) scanWatchRoots(roots []string, recursive bool, prev map[string]fsSnapshotEntry) (snap map[string]fsSnapshotEntry, complete bool) {
	snap = make(map[string]fsSnapshotEntry)
	complete = true
	var ids fileIdentifier
	put := func(path string, fi os.FileInfo, isDir bool) {
		e := fsSnapshotEntry{isDir: isDir, size: fi.Size(), modTime: fi.ModTime().UnixNano()}
		if !e.isDir {
			if p.beforeWatchIdentify != nil {
				p.beforeWatchIdentify(path)
			}
			id, err := ids.identify(path, fi, prev[path])
			if err != nil {
				complete = false
				return
			}
			e.id, e.info = id, fi
		}
		snap[path] = e
	}
	for _, root := range roots {
		info, err := scopedfile.Lstat(root)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			put(root, info, false)
			continue
		}

		if !p.snapshotDirectory(root, recursive, put) {
			complete = false
		}
	}
	return snap, complete
}

func (p *FSPlugin) snapshotDirectory(dir string, recursive bool, put func(path string, fi os.FileInfo, isDir bool)) bool {
	complete := true
	entries, err := scopedfile.ReadDir(dir)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	for _, entry := range entries {
		child := filepath.Join(dir, entry.Name())
		if p.beforeWatchStat != nil {
			p.beforeWatchStat(child)
		}
		if !p.isWithinAllowedDirs(child) {
			if _, lerr := scopedfile.Lstat(child); errors.Is(lerr, fs.ErrNotExist) {
				complete = false
			}
			continue
		}
		info, err := watchEntryInfo(child, entry)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				complete = false
			}
			continue
		}
		mode, err := entryMode(child, info.Mode())
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				complete = false
			}
			continue
		}
		put(child, info, mode.IsDir())
		if recursive && mode.IsDir() {
			if !p.snapshotDirectory(child, true, put) {
				complete = false
			}
		}
	}
	return complete
}

func (p *FSPlugin) isWithinAllowedDirs(absPath string) bool {
	if len(p.rawAllowedDirs) == 0 {
		return true
	}
	resolvedTarget, err := resolvePathWithSymlinks(absPath)
	if err != nil {
		return false
	}
	for _, root := range p.rawAllowedDirs {
		absRoot, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		resolvedRoot, err := resolvePathWithSymlinks(absRoot)
		if err != nil {
			continue
		}
		if isPathWithinRoot(resolvedTarget, resolvedRoot) {
			return true
		}
	}
	return false
}

func diffWatchSnapshots(prev, curr map[string]fsSnapshotEntry) []FSWatchEvent {
	var added []string
	var removed []string
	var modified []string

	for p, currMeta := range curr {
		prevMeta, existed := prev[p]
		if !existed {
			added = append(added, p)
			continue
		}
		replaced := currMeta.id.known() && prevMeta.id.known() && currMeta.id != prevMeta.id
		if !currMeta.isDir && (prevMeta.isDir || replaced || !currMeta.sameContent(prevMeta)) {
			modified = append(modified, p)
		}
	}
	for p := range prev {
		if _, still := curr[p]; !still {
			removed = append(removed, p)
		}
	}

	sort.Strings(added)
	sort.Strings(removed)

	// A removed and an added file are a rename if they are the same file, even if its
	// content changed in the same interval. Known identities decide that alone. If neither is
	// known, or one could not be read this time, equal size and time have to do, as long as no
	// other file fits as well.
	matchedRemoved := make(map[string]bool)
	matchedAdded := make(map[string]bool)
	var events []FSWatchEvent

	candidates := func(paths []string, matched map[string]bool, snap map[string]fsSnapshotEntry, fits func(fsSnapshotEntry) bool) (out []string) {
		for _, path := range paths {
			if e := snap[path]; !e.isDir && !matched[path] && fits(e) {
				out = append(out, path)
			}
		}
		return out
	}
	pairRenames := func(same func(a, b fsSnapshotEntry) bool) {
		for _, oldPath := range removed {
			before := prev[oldPath]
			if before.isDir {
				continue
			}
			fit := candidates(added, matchedAdded, curr, func(e fsSnapshotEntry) bool { return same(before, e) })
			if len(fit) != 1 {
				continue
			}
			newPath := fit[0]
			after := curr[newPath]
			if len(candidates(removed, matchedRemoved, prev, func(e fsSnapshotEntry) bool { return same(e, after) })) != 1 {
				continue
			}
			matchedRemoved[oldPath] = true
			matchedAdded[newPath] = true
			events = append(events, FSWatchEvent{
				Type:  map[string]any{"modify": map[string]any{"kind": "name"}},
				Paths: []string{oldPath, newPath},
			})
			if !before.sameContent(after) {
				// As upstream: the rename first, then the change under the new name.
				modified = append(modified, newPath)
			}
		}
	}
	pairRenames(func(a, b fsSnapshotEntry) bool { return a.id.known() && a.id == b.id })
	pairRenames(func(a, b fsSnapshotEntry) bool {
		if a.id.known() && b.id.known() || !a.sameContent(b) {
			return false
		}
		// A file number without a creation time still says that two files differ.
		sameNumber := a.id.volume == b.id.volume && a.id.file == b.id.file
		if a.id.failed || b.id.failed {
			return sameNumber || a.id.file == 0 || b.id.file == 0
		}
		return !a.id.known() && !b.id.known() && sameNumber
	})
	sort.Strings(modified)

	for _, p := range added {
		if matchedAdded[p] {
			continue
		}
		kind := "file"
		if curr[p].isDir {
			kind = "folder"
		}
		events = append(events, FSWatchEvent{
			Type:  map[string]any{"create": map[string]any{"kind": kind}},
			Paths: []string{p},
		})
	}

	for _, p := range modified {
		events = append(events, FSWatchEvent{
			Type:  map[string]any{"modify": map[string]any{"kind": "data"}},
			Paths: []string{p},
		})
	}

	for _, p := range removed {
		if matchedRemoved[p] {
			continue
		}
		kind := "file"
		if prev[p].isDir {
			kind = "folder"
		}
		events = append(events, FSWatchEvent{
			Type:  map[string]any{"remove": map[string]any{"kind": kind}},
			Paths: []string{p},
		})
	}

	return events
}

func coalesceWatchEvents(out []FSWatchEvent, seen map[string]int, events []FSWatchEvent) []FSWatchEvent {
	for _, ev := range events {
		typeBytes, _ := json.Marshal(ev.Type)
		key := string(typeBytes) + "|" + strings.Join(ev.Paths, "\x00")
		if idx, exists := seen[key]; exists {
			out[idx] = ev
			continue
		}
		seen[key] = len(out)
		out = append(out, ev)
	}
	return out
}
