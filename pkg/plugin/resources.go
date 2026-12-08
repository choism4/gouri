package plugin

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"strings"
	"sync"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// ResourcesPluginName is the identifier of the built-in resources plugin.
	ResourcesPluginName = "resources"
	// CmdResourcesClose is plugin:resources|close {rid}: it drops a resource
	// from the calling webview's resource table, as in Tauri.
	CmdResourcesClose = "plugin:resources|close"
)

// ResourceID identifies a resource in a webview's resource table. Like
// Tauri's ResourceId it is a random u32.
type ResourceID = uint32

// Closer is implemented by resources that release something when they are
// closed or when their webview goes away.
type Closer interface {
	Close() error
}

// ResourceTable holds the resources (such as Image values) that commands hand
// to JavaScript by resource id. As in Tauri, each webview has its own table:
// a page can only reach the resources its own webview created, and a
// webview's resources are dropped with it. Gouri has one webview per window,
// so tables are keyed by window label.
type ResourceTable struct {
	mu     sync.Mutex
	tables map[string]map[ResourceID]any
	// windowExists, when set, reports whether a window still exists; tables of
	// windows that are gone are dropped on the next table access.
	windowExists func(label string) bool
}

// NewResourceTable returns an empty resource table.
func NewResourceTable() *ResourceTable {
	return &ResourceTable{tables: make(map[string]map[ResourceID]any)}
}

// setWindowExists installs the liveness check used to drop the tables of
// closed windows. It keeps the first check it is given.
func (t *ResourceTable) setWindowExists(fn func(label string) bool) {
	if fn == nil {
		return
	}
	t.mu.Lock()
	if t.windowExists == nil {
		t.windowExists = fn
	}
	t.mu.Unlock()
}

// Add stores res in label's table and returns its new resource id.
func (t *ResourceTable) Add(label string, res any) ResourceID {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pruneLocked(label)
	table := t.tables[label]
	if table == nil {
		table = make(map[ResourceID]any)
		t.tables[label] = table
	}
	for {
		rid := randomResourceID()
		if _, taken := table[rid]; !taken {
			table[rid] = res
			return rid
		}
	}
}

// Get returns the resource rid in label's table.
func (t *ResourceTable) Get(label string, rid ResourceID) (any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pruneLocked(label)
	res, ok := t.tables[label][rid]
	if !ok {
		return nil, badResourceID(rid)
	}
	return res, nil
}

// Close removes rid from label's table and closes it when it is a Closer.
func (t *ResourceTable) Close(label string, rid ResourceID) error {
	t.mu.Lock()
	t.pruneLocked(label)
	res, ok := t.tables[label][rid]
	if ok {
		delete(t.tables[label], rid)
	}
	t.mu.Unlock()
	if !ok {
		return badResourceID(rid)
	}
	if c, isCloser := res.(Closer); isCloser {
		if err := c.Close(); err != nil {
			return codedErrf(ErrCodeInternal, "close resource %d: %v", rid, err)
		}
	}
	return nil
}

// pruneLocked drops the tables of windows that no longer exist, except
// keep's (the caller's webview, which exists while it is calling).
func (t *ResourceTable) pruneLocked(keep string) {
	if t.windowExists == nil {
		return
	}
	for label, table := range t.tables {
		if label == keep || t.windowExists(label) {
			continue
		}
		delete(t.tables, label)
		for _, res := range table {
			if c, ok := res.(Closer); ok {
				_ = c.Close() // the webview is gone; nobody is left to report to
			}
		}
	}
}

func randomResourceID() ResourceID {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("plugin: crypto/rand failed: " + err.Error()) // as Tauri's getrandom expect
	}
	return binary.NativeEndian.Uint32(b[:])
}

func badResourceID(rid ResourceID) error {
	return codedErrf(ErrCodeNotFound, "The resource id %d is invalid.", rid)
}

// callerWebviewLabel is the label of the webview that sent the command: the
// runtime-verified label when there is one, so a page cannot name another
// webview's table.
func callerWebviewLabel(ctx context.Context) string {
	if label := ipc.NativeWindowLabelFromContext(ctx); label != "" {
		return label
	}
	if label := strings.TrimSpace(ipc.WindowLabelFromContext(ctx)); label != "" {
		return label
	}
	return core.DefaultWindowLabel
}

// ResourcesPlugin serves plugin:resources|close.
type ResourcesPlugin struct {
	table *ResourceTable
}

// NewResourcesPlugin returns the resources plugin over table.
func NewResourcesPlugin(table *ResourceTable) *ResourcesPlugin {
	if table == nil {
		table = NewResourceTable()
	}
	return &ResourcesPlugin{table: table}
}

// Name returns "resources".
func (p *ResourcesPlugin) Name() string { return ResourcesPluginName }

// Register binds plugin:resources|close onto app.
func (p *ResourcesPlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	if wc, ok := app.(interface{ WindowExists(string) bool }); ok {
		p.table.setWindowExists(wc.WindowExists)
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds plugin:resources|close onto r.
func (p *ResourcesPlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	return p.registerOn(r)
}

func (p *ResourcesPlugin) registerOn(b CommandBinder) error {
	b.Bind(CmdResourcesClose, p.handleClose)
	return nil
}

func (p *ResourcesPlugin) handleClose(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID *ResourceID `json:"rid"`
	}
	if err := json.Unmarshal(payload, &args); err != nil || args.RID == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "resources close requires a numeric \"rid\"")
	}
	return nil, p.table.Close(callerWebviewLabel(ctx), *args.RID)
}
