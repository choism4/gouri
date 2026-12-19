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

type fsSnapshotEntry struct {
	isDir   bool
	size    int64
	modTime int64
	// file is the device and inode from lstat where the platform reports
	// them (zero otherwise). A file replaced by another of the same size
	// within one timestamp tick changes only this.
	file fsFileIno
}

type fsFileIno struct{ dev, ino uint64 }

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
		if _, statErr := os.Stat(resolved); statErr != nil {
			return 0, mapFSError("watch", rp, statErr)
		}
		resolvedRoots = append(resolvedRoots, resolved)
	}

	// Capture initial baseline snapshot synchronously before returning watch ID
	// so mutations immediately after watch() returns are reliably observed.
	baseline := p.takeConsistentWatchSnapshot(resolvedRoots, recursive)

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

	var (
		pending     []FSWatchEvent
		debounceTmr *time.Timer
		debounceCh  <-chan time.Time
	)

	stopDebounce := func() {
		if debounceTmr != nil {
			if !debounceTmr.Stop() {
				select {
				case <-debounceTmr.C:
				default:
				}
			}
			debounceTmr = nil
			debounceCh = nil
		}
	}
	defer stopDebounce()

	flushPending := func() {
		if len(pending) == 0 {
			return
		}
		coalesced := coalesceWatchEvents(pending)
		pending = nil
		for _, ev := range coalesced {
			ev.ID = h.id
			p.deliverWatchEvent(ch, ev)
		}
	}

	for {
		select {
		case <-h.stopCh:
			return
		case <-debounceCh:
			debounceTmr = nil
			debounceCh = nil
			flushPending()
		case <-ticker.C:
			curr := p.takeConsistentWatchSnapshot(roots, recursive)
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
			pending = append(pending, events...)
			if debounceTmr == nil {
				debounceTmr = time.NewTimer(debounce)
				debounceCh = debounceTmr.C
			} else {
				if !debounceTmr.Stop() {
					select {
					case <-debounceTmr.C:
					default:
					}
				}
				debounceTmr.Reset(debounce)
			}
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

// takeConsistentWatchSnapshot retakes a snapshot that a concurrent rename or
// removal tore (an entry listed by its directory vanished before it could be
// stat'ed), so a rename is not split into a remove in one scan and a create
// in the next. After maxTornSnapshotRetakes it uses the last snapshot.
func (p *FSPlugin) takeConsistentWatchSnapshot(roots []string, recursive bool) map[string]fsSnapshotEntry {
	return retakeTornSnapshot(func() (map[string]fsSnapshotEntry, bool) {
		return p.takeWatchSnapshot(roots, recursive)
	})
}

const maxTornSnapshotRetakes = 3

// lstatListedEntry stats a path its directory listing returned. It asks the
// file system rather than DirEntry.Info: on Windows Info returns the
// metadata the listing cached, so an entry renamed since the listing would
// still look present and the scan would not know it was torn.
func lstatListedEntry(path string) (fs.FileInfo, error) {
	return os.Lstat(path)
}

// watchSnapshotBeforeStat runs between a directory listing and the stat of
// each listed entry; tests use it to rename an entry in that gap.
var watchSnapshotBeforeStat = func(string) {}

func retakeTornSnapshot(take func() (map[string]fsSnapshotEntry, bool)) map[string]fsSnapshotEntry {
	for attempt := 0; ; attempt++ {
		snap, torn := take()
		if !torn || attempt == maxTornSnapshotRetakes {
			return snap
		}
	}
}

// takeWatchSnapshot lists roots and reports whether an entry vanished between
// its directory listing and its stat.
func (p *FSPlugin) takeWatchSnapshot(roots []string, recursive bool) (snap map[string]fsSnapshotEntry, torn bool) {
	snap = make(map[string]fsSnapshotEntry)
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			snap[root] = fsSnapshotEntry{
				isDir:   false,
				size:    info.Size(),
				modTime: info.ModTime().UnixNano(),
				file:    fileInoOf(info),
			}
			continue
		}

		if !recursive {
			entries, err := os.ReadDir(root)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				child := filepath.Join(root, entry.Name())
				if !p.isWithinAllowedDirs(child) {
					continue
				}
				watchSnapshotBeforeStat(child)
				fi, err := lstatListedEntry(child)
				if err != nil {
					torn = torn || errors.Is(err, fs.ErrNotExist)
					continue
				}
				snap[child] = fsSnapshotEntry{
					isDir:   fi.IsDir(),
					size:    fi.Size(),
					modTime: fi.ModTime().UnixNano(),
					file:    fileInoOf(fi),
				}
			}
			continue
		}

		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				torn = torn || (path != root && errors.Is(walkErr, fs.ErrNotExist))
				return nil
			}
			if path == root {
				return nil
			}
			if !p.isWithinAllowedDirs(path) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			watchSnapshotBeforeStat(path)
			fi, err := lstatListedEntry(path)
			if err != nil {
				torn = torn || errors.Is(err, fs.ErrNotExist)
				return nil
			}
			snap[path] = fsSnapshotEntry{
				isDir:   fi.IsDir(),
				size:    fi.Size(),
				modTime: fi.ModTime().UnixNano(),
				file:    fileInoOf(fi),
			}
			return nil
		})
	}
	return snap, torn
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
		replaced := currMeta.file != (fsFileIno{}) && prevMeta.file != (fsFileIno{}) && currMeta.file != prevMeta.file
		if replaced || currMeta.isDir != prevMeta.isDir || currMeta.size != prevMeta.size || currMeta.modTime != prevMeta.modTime {
			if !currMeta.isDir {
				modified = append(modified, p)
			}
		}
	}
	for p := range prev {
		if _, still := curr[p]; !still {
			removed = append(removed, p)
		}
	}

	sort.Strings(added)
	sort.Strings(removed)
	sort.Strings(modified)

	// Pair single-scan renames: removed + added entry with matching type, size, and modTime.
	matchedRemoved := make(map[string]bool)
	matchedAdded := make(map[string]bool)
	var events []FSWatchEvent

	for _, oldPath := range removed {
		oldMeta := prev[oldPath]
		if oldMeta.isDir {
			continue
		}
		for _, newPath := range added {
			if matchedAdded[newPath] {
				continue
			}
			newMeta := curr[newPath]
			if newMeta.isDir {
				continue
			}
			if oldMeta.size == newMeta.size && oldMeta.modTime == newMeta.modTime {
				matchedRemoved[oldPath] = true
				matchedAdded[newPath] = true
				events = append(events, FSWatchEvent{
					Type:  map[string]any{"modify": map[string]any{"kind": "rename", "mode": "both"}},
					Paths: []string{oldPath, newPath},
				})
				break
			}
		}
	}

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
			Type:  map[string]any{"modify": map[string]any{"kind": "data", "mode": "any"}},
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

func coalesceWatchEvents(events []FSWatchEvent) []FSWatchEvent {
	if len(events) <= 1 {
		return events
	}
	seen := make(map[string]int, len(events))
	out := make([]FSWatchEvent, 0, len(events))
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
