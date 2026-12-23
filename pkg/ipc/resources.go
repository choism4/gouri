package ipc

import (
	"context"
	"sync"
)

// ResourceTable is what tauri::ResourceTable is to a web view: the things its page
// refers to by number. A runtime has one per web view, so a page cannot name what
// belongs to another, and it goes with the web view. The zero value is ready to use.
type ResourceTable struct {
	mu    sync.Mutex
	index map[uint64]any
}

// Set stores a resource under rid. The caller picks numbers that are not in use.
func (t *ResourceTable) Set(rid uint64, resource any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.index == nil {
		t.index = make(map[uint64]any)
	}
	t.index[rid] = resource
}

// Get returns the resource with this number, or nil.
func (t *ResourceTable) Get(rid uint64) any {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.index[rid]
}

// CallerResources returns the table of the web view a command came from, or nil when
// there is none, as with a Router used on its own.
func CallerResources(ctx context.Context) *ResourceTable {
	w, _ := CallerWebviewFromContext(ctx)
	return w.Resources
}
