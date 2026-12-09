package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

func waitForEvent(t *testing.T, ch <-chan plugin.FSWatchEvent, timeout time.Duration, pred func(plugin.FSWatchEvent) bool) plugin.FSWatchEvent {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case ev := <-ch:
			if pred(ev) {
				return ev
			}
		case <-deadline:
			t.Fatalf("timed out waiting for matching FSWatchEvent after %s", timeout)
		}
	}
}

// drainUntilQuiet discards events until none has arrived for quiet, so the
// watcher's snapshot reflects every write made so far (a poll can land between
// a write's truncate and its data, and report the change twice).
func drainUntilQuiet(t *testing.T, ch <-chan plugin.FSWatchEvent, quiet, max time.Duration) {
	t.Helper()
	deadline := time.After(max)
	for {
		select {
		case <-ch:
		case <-time.After(quiet):
			return
		case <-deadline:
			t.Fatalf("watcher still emitting events after %s", max)
		}
	}
}

func watchEventKind(ev plugin.FSWatchEvent) string {
	b, _ := json.Marshal(ev.Type)
	return string(b)
}

func TestFSWatchImmediateLifecycleEvents(t *testing.T) {
	dir := t.TempDir()
	evCh := make(chan plugin.FSWatchEvent, 32)

	fsPlug := plugin.NewFSPlugin(
		plugin.WithFSAllowedDirs(dir),
		plugin.WithFSWatchPollInterval(15*time.Millisecond),
		plugin.WithFSEventEmitter(func(event string, payload any) error {
			if event == plugin.EventFSWatch {
				if ev, ok := payload.(plugin.FSWatchEvent); ok {
					evCh <- ev
				}
			}
			return nil
		}),
	)
	defer fsPlug.Close()

	r := ipc.NewRouter()
	if err := fsPlug.RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter: %v", err)
	}

	// Start immediate recursive watcher.
	raw, _ := json.Marshal(map[string]any{
		"paths":     []string{dir},
		"recursive": true,
	})
	resp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w1",
		Cmd:  plugin.CmdFSWatchImmediate,
		Args: raw,
	})
	if !resp.OK {
		t.Fatalf("watch_immediate failed: %+v", resp)
	}
	watchID, ok := resp.Data.(uint64)
	if !ok || watchID == 0 {
		t.Fatalf("expected positive uint64 watchID, got %T %v", resp.Data, resp.Data)
	}

	// 1. Create file in subdirectory (recursive).
	subDir := filepath.Join(dir, "sub")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	target := filepath.Join(subDir, "note.txt")
	if err := os.WriteFile(target, []byte("hello"), 0o644); err != nil {
		t.Fatalf("write create: %v", err)
	}
	created := waitForEvent(t, evCh, 5*time.Second, func(ev plugin.FSWatchEvent) bool {
		return strings.Contains(watchEventKind(ev), `"create"`) &&
			len(ev.Paths) == 1 && strings.HasSuffix(ev.Paths[0], "note.txt")
	})
	if created.ID != watchID {
		t.Fatalf("created.ID = %d, want %d", created.ID, watchID)
	}

	// 2. Modify file.
	time.Sleep(25 * time.Millisecond)
	if err := os.WriteFile(target, []byte("hello world updated"), 0o644); err != nil {
		t.Fatalf("write modify: %v", err)
	}
	waitForEvent(t, evCh, 5*time.Second, func(ev plugin.FSWatchEvent) bool {
		return watchEventKind(ev) == `{"modify":{"kind":"data","mode":"any"}}` &&
			len(ev.Paths) == 1 && strings.HasSuffix(ev.Paths[0], "note.txt")
	})
	drainUntilQuiet(t, evCh, 150*time.Millisecond, 5*time.Second)

	// 3. Rename file.
	renamed := filepath.Join(subDir, "note-renamed.txt")
	if err := os.Rename(target, renamed); err != nil {
		t.Fatalf("rename: %v", err)
	}
	waitForEvent(t, evCh, 5*time.Second, func(ev plugin.FSWatchEvent) bool {
		return watchEventKind(ev) == `{"modify":{"kind":"rename","mode":"both"}}` && len(ev.Paths) == 2 &&
			strings.HasSuffix(ev.Paths[0], "note.txt") && strings.HasSuffix(ev.Paths[1], "note-renamed.txt")
	})

	// 4. Remove file.
	if err := os.Remove(renamed); err != nil {
		t.Fatalf("remove: %v", err)
	}
	waitForEvent(t, evCh, 5*time.Second, func(ev plugin.FSWatchEvent) bool {
		return strings.Contains(watchEventKind(ev), `"remove"`) &&
			len(ev.Paths) == 1 && strings.HasSuffix(ev.Paths[0], "note-renamed.txt")
	})

	// 5. Unwatch stops the watcher.
	unwatchRaw, _ := json.Marshal(map[string]any{"id": watchID})
	unwatchResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "u1",
		Cmd:  plugin.CmdFSUnwatch,
		Args: unwatchRaw,
	})
	if !unwatchResp.OK {
		t.Fatalf("unwatch failed: %+v", unwatchResp)
	}

	// Second unwatch returns ERR_NOT_FOUND.
	unwatchAgain := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "u2",
		Cmd:  plugin.CmdFSUnwatch,
		Args: unwatchRaw,
	})
	if unwatchAgain.OK || !strings.Contains(unwatchAgain.Error, plugin.ErrCodeNotFound) {
		t.Fatalf("expected ERR_NOT_FOUND on second unwatch, got %+v", unwatchAgain)
	}
}

func TestFSWatchDebouncedChannelAndNonRecursiveScope(t *testing.T) {
	allowed := t.TempDir()
	outside := t.TempDir()

	var mu sync.Mutex
	var jsCalls []string
	gotCall := make(chan string, 16)

	fsPlug := plugin.NewFSPlugin(
		plugin.WithFSAllowedDirs(allowed),
		plugin.WithFSWatchPollInterval(15*time.Millisecond),
		plugin.WithFSChannelSender(ipc.ChannelSenderFunc(func(js string) error {
			mu.Lock()
			jsCalls = append(jsCalls, js)
			mu.Unlock()
			select {
			case gotCall <- js:
			default:
			}
			return nil
		})),
	)
	defer fsPlug.Close()

	r := ipc.NewRouter()
	if err := fsPlug.RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter: %v", err)
	}

	// Scope check: watching outside allowed dir must fail with ERR_PERMISSION_DENIED.
	deniedRaw, _ := json.Marshal(map[string]any{
		"paths":   []string{outside},
		"onEvent": "__CHANNEL__:9",
	})
	deniedResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "deny",
		Cmd:  plugin.CmdFSWatch,
		Args: deniedRaw,
	})
	if deniedResp.OK || !strings.Contains(deniedResp.Error, plugin.ErrCodePermissionDenied) {
		t.Fatalf("expected ERR_PERMISSION_DENIED for out-of-scope watch, got %+v", deniedResp)
	}

	// Non-recursive debounced watch via ipc.Channel.
	nested := filepath.Join(allowed, "nested")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}

	watchRaw, _ := json.Marshal(map[string]any{
		"paths": []string{allowed},
		"options": map[string]any{
			"recursive": false,
			"delayMs":   60,
		},
		"onEvent": "__CHANNEL__:42",
	})
	resp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w2",
		Cmd:  plugin.CmdFSWatch,
		Args: watchRaw,
	})
	if !resp.OK {
		t.Fatalf("watch failed: %+v", resp)
	}

	// Writing inside nested dir should NOT trigger non-recursive watcher.
	if err := os.WriteFile(filepath.Join(nested, "ignored.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write nested: %v", err)
	}
	select {
	case js := <-gotCall:
		if strings.Contains(js, "ignored.txt") {
			t.Fatalf("non-recursive watcher emitted nested file event: %s", js)
		}
	case <-time.After(120 * time.Millisecond):
	}

	// Writing a direct child SHOULD deliver over channel 42.
	if err := os.WriteFile(filepath.Join(allowed, "top.txt"), []byte("top"), 0o644); err != nil {
		t.Fatalf("write top: %v", err)
	}
	select {
	case js := <-gotCall:
		if !strings.Contains(js, `runCallback(42,{message:`) || !strings.Contains(js, "top.txt") {
			t.Fatalf("unexpected channel JS payload: %s", js)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for debounced ipc.Channel delivery")
	}
}
