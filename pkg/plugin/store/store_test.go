package store_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin/store"
)

type recordingEmitter struct {
	mu     sync.Mutex
	events []map[string]any
}

func (e *recordingEmitter) Emit(event string, payload any) error {
	if event != store.EventChange {
		return nil
	}
	b, _ := json.Marshal(payload)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	e.mu.Lock()
	e.events = append(e.events, m)
	e.mu.Unlock()
	return nil
}

func (e *recordingEmitter) take() []map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := e.events
	e.events = nil
	return out
}

func newRouter(t *testing.T, p *store.Plugin, capability string) *ipc.Router {
	t.Helper()
	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	if capability != "" {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "default.json"), []byte(capability), 0o644); err != nil {
			t.Fatal(err)
		}
		pol, err := ipc.ParseTauriCapabilitiesDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		r.SetPolicy(pol)
	}
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	// Flush pending auto-saves before the test's app data dir is removed; a
	// debounce firing during that removal recreates the store file (seen as
	// "The directory is not empty" on Windows).
	t.Cleanup(func() { _ = p.SaveAll() })
	return r
}

func call(t *testing.T, r *ipc.Router, cmd string, args any) core.InvokeResponse {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	ctx := ipc.WithOrigin(ipc.WithNativeWindowLabel(context.Background(), "main"), "gouri://localhost")
	return r.Handle(ctx, core.InvokeRequest{ID: "1", Cmd: cmd, Args: raw})
}

func mustCall(t *testing.T, r *ipc.Router, cmd string, args any) any {
	t.Helper()
	resp := call(t, r, cmd, args)
	if !resp.OK {
		t.Fatalf("%s(%v) failed: %s", cmd, args, resp.Error)
	}
	b, _ := json.Marshal(resp.Data)
	var v any
	_ = json.Unmarshal(b, &v)
	return v
}

func rid(t *testing.T, v any) float64 {
	t.Helper()
	f, ok := v.(float64)
	if !ok || f <= 0 {
		t.Fatalf("resource id = %#v, want a positive number", v)
	}
	return f
}

// The guest-js Store API end to end: load returns a resource id, get returns
// [value, exists], save writes pretty JSON into the app data directory and a
// second plugin instance loads it back.
func TestStoreCommandsRoundTripThroughAppData(t *testing.T) {
	dir := t.TempDir()
	r := newRouter(t, store.New(store.WithAppDataDir(dir)), "")

	id := rid(t, mustCall(t, r, store.CmdLoad, map[string]any{"path": "settings.json", "options": map[string]any{"autoSave": false}}))
	mustCall(t, r, store.CmdSet, map[string]any{"rid": id, "key": "theme", "value": "dark"})
	mustCall(t, r, store.CmdSet, map[string]any{"rid": id, "key": "big", "value": json.RawMessage("12345678901234567890")})
	mustCall(t, r, store.CmdSet, map[string]any{"rid": id, "key": "nothing", "value": nil})

	if got := mustCall(t, r, store.CmdGet, map[string]any{"rid": id, "key": "theme"}); !jsonEq(got, []any{"dark", true}) {
		t.Fatalf("get(theme) = %#v, want [dark true]", got)
	}
	if got := mustCall(t, r, store.CmdGet, map[string]any{"rid": id, "key": "nothing"}); !jsonEq(got, []any{nil, true}) {
		t.Fatalf("get(nothing) = %#v, want [null true]", got)
	}
	if got := mustCall(t, r, store.CmdGet, map[string]any{"rid": id, "key": "missing"}); !jsonEq(got, []any{nil, false}) {
		t.Fatalf("get(missing) = %#v, want [null false]", got)
	}
	if got := mustCall(t, r, store.CmdHas, map[string]any{"rid": id, "key": "theme"}); got != true {
		t.Fatalf("has(theme) = %#v", got)
	}
	if got := mustCall(t, r, store.CmdLength, map[string]any{"rid": id}); got != 3.0 {
		t.Fatalf("length = %#v, want 3", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("autoSave:false wrote the file before save(): %v", err)
	}
	mustCall(t, r, store.CmdSave, map[string]any{"rid": id})

	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "\n  \"big\": 12345678901234567890") {
		t.Fatalf("saved file is not pretty JSON with exact numbers:\n%s", data)
	}

	r2 := newRouter(t, store.New(store.WithAppDataDir(dir)), "")
	id2 := rid(t, mustCall(t, r2, store.CmdLoad, map[string]any{"path": "settings.json"}))
	if got := mustCall(t, r2, store.CmdGet, map[string]any{"rid": id2, "key": "theme"}); !jsonEq(got, []any{"dark", true}) {
		t.Fatalf("reloaded get(theme) = %#v", got)
	}
	if got := mustCall(t, r2, store.CmdDelete, map[string]any{"rid": id2, "key": "theme"}); got != true {
		t.Fatalf("delete(theme) = %#v, want true", got)
	}
	if got := mustCall(t, r2, store.CmdDelete, map[string]any{"rid": id2, "key": "theme"}); got != false {
		t.Fatalf("second delete(theme) = %#v, want false", got)
	}
}

// Store paths resolve against the app data directory and must stay inside it.
func TestStorePathsStayInsideAppData(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "appdata")
	r := newRouter(t, store.New(store.WithAppDataDir(dir)), "")

	outside := filepath.Join(root, "outside.json")
	bad := []string{"../outside.json", "a/../../outside.json", outside, filepath.ToSlash(outside), "", "."}
	if runtime.GOOS == "windows" {
		bad = append(bad, `C:\Windows\x.json`, `\\server\share\x.json`, `C:x.json`, `\x.json`)
	} else {
		bad = append(bad, "/etc/passwd")
	}
	for _, p := range bad {
		if resp := call(t, r, store.CmdLoad, map[string]any{"path": p}); resp.OK {
			t.Errorf("load(%q) succeeded; it must stay inside the app data directory", p)
		}
		if resp := call(t, r, store.CmdGetStore, map[string]any{"path": p}); resp.OK {
			t.Errorf("get_store(%q) succeeded", p)
		}
	}
	id := rid(t, mustCall(t, r, store.CmdLoad, map[string]any{"path": "nested/dir/../a.json", "options": map[string]any{"autoSave": 0}}))
	mustCall(t, r, store.CmdSet, map[string]any{"rid": id, "key": "k", "value": 1})
	if _, err := os.Stat(filepath.Join(dir, "nested", "a.json")); err != nil {
		t.Fatalf("autoSave:0 did not save into the app data dir: %v", err)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("a file was written outside the app data dir")
	}
}

// load returns the same resource for the same path; get_store finds it;
// createNew replaces it; close releases it.
func TestStoreResourceLifecycle(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "s.json"), []byte(`{"a":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := newRouter(t, store.New(store.WithAppDataDir(dir)), "")

	if got := mustCall(t, r, store.CmdGetStore, map[string]any{"path": "s.json"}); got != nil {
		t.Fatalf("get_store before load = %#v, want null", got)
	}
	a := rid(t, mustCall(t, r, store.CmdLoad, map[string]any{"path": "s.json"}))
	b := rid(t, mustCall(t, r, store.CmdLoad, map[string]any{"path": "./s.json"}))
	if a != b {
		t.Fatalf("second load returned rid %v, want %v", b, a)
	}
	if got := mustCall(t, r, store.CmdGetStore, map[string]any{"path": "s.json"}); got != a {
		t.Fatalf("get_store = %#v, want %v", got, a)
	}
	c := rid(t, mustCall(t, r, store.CmdLoad, map[string]any{"path": "s.json", "options": map[string]any{"createNew": true, "autoSave": false}}))
	if c == a {
		t.Fatal("createNew returned the existing resource")
	}
	if got := mustCall(t, r, store.CmdLength, map[string]any{"rid": c}); got != 0.0 {
		t.Fatalf("createNew store length = %#v, want 0 (file ignored)", got)
	}
	if resp := call(t, r, store.CmdKeys, map[string]any{"rid": a}); resp.OK {
		t.Fatal("the replaced resource id still works")
	}
	mustCall(t, r, store.CmdClose, map[string]any{"rid": c})
	if resp := call(t, r, store.CmdKeys, map[string]any{"rid": c}); resp.OK || !strings.Contains(resp.Error, "resource id") {
		t.Fatalf("closed rid: %+v", resp)
	}
	if got := mustCall(t, r, store.CmdGetStore, map[string]any{"path": "s.json"}); got != nil {
		t.Fatalf("get_store after close = %#v, want null", got)
	}
}

// Defaults are merged under the file (or replaced by it with
// overrideDefaults); reset restores them and emits store://change for every
// key that changes, like upstream StoreInner::reset.
func TestStoreDefaultsResetReloadAndChangeEvents(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "d.json"), []byte(`{"a":10,"extra":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	em := &recordingEmitter{}
	r := newRouter(t, store.New(store.WithAppDataDir(dir), store.WithEmitter(em)), "")

	defaults := map[string]any{"a": 1, "b": 2}
	id := rid(t, mustCall(t, r, store.CmdLoad, map[string]any{"path": "d.json", "options": map[string]any{"defaults": defaults, "autoSave": false}}))
	if got := mustCall(t, r, store.CmdLength, map[string]any{"rid": id}); got != 3.0 {
		t.Fatalf("merged length = %#v, want 3 (a, b, extra)", got)
	}
	over := rid(t, mustCall(t, r, store.CmdLoad, map[string]any{"path": "o.json", "options": map[string]any{"defaults": defaults, "autoSave": false}}))
	if got := mustCall(t, r, store.CmdGet, map[string]any{"rid": over, "key": "b"}); !jsonEq(got, []any{2.0, true}) {
		t.Fatalf("defaults without a file: get(b) = %#v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.json"), []byte(`{"a":10}`), 0o644); err != nil {
		t.Fatal(err)
	}
	x := rid(t, mustCall(t, r, store.CmdLoad, map[string]any{"path": "x.json", "options": map[string]any{"defaults": defaults, "overrideDefaults": true}}))
	if got := mustCall(t, r, store.CmdHas, map[string]any{"rid": x, "key": "b"}); got != false {
		t.Fatalf("overrideDefaults kept default b")
	}
	em.take()

	mustCall(t, r, store.CmdSet, map[string]any{"rid": id, "key": "c", "value": "new"})
	ev := em.take()
	if len(ev) != 1 || ev[0]["key"] != "c" || ev[0]["value"] != "new" || ev[0]["exists"] != true || ev[0]["resourceId"] != id || ev[0]["path"] != filepath.Join(dir, "d.json") {
		t.Fatalf("set event = %#v", ev)
	}

	mustCall(t, r, store.CmdReset, map[string]any{"rid": id})
	got := map[string]map[string]any{}
	for _, e := range em.take() {
		got[e["key"].(string)] = e
	}
	if len(got) != 3 || got["a"]["value"] != 1.0 || got["extra"]["exists"] != false || got["c"]["exists"] != false || got["extra"]["value"] != nil {
		t.Fatalf("reset events = %#v, want a->1, extra and c removed", got)
	}
	if v := mustCall(t, r, store.CmdEntries, map[string]any{"rid": id}); len(v.([]any)) != 2 {
		t.Fatalf("entries after reset = %#v", v)
	}

	mustCall(t, r, store.CmdReload, map[string]any{"rid": id})
	if got := mustCall(t, r, store.CmdGet, map[string]any{"rid": id, "key": "a"}); !jsonEq(got, []any{10.0, true}) {
		t.Fatalf("reload: get(a) = %#v, want 10 from the file", got)
	}
	mustCall(t, r, store.CmdReload, map[string]any{"rid": id, "ignoreDefaults": true})
	if got := mustCall(t, r, store.CmdHas, map[string]any{"rid": id, "key": "b"}); got != false {
		t.Fatal("reload ignoreDefaults kept default b")
	}
	if resp := call(t, r, store.CmdReload, map[string]any{"rid": over}); resp.OK {
		t.Fatal("reload of a store without a file succeeded; upstream returns the io error")
	}

	mustCall(t, r, store.CmdClear, map[string]any{"rid": id})
	if ev := em.take(); len(ev) != 2 {
		t.Fatalf("clear events = %#v, want one per key", ev)
	}
}

// Auto save is debounced (default 100 ms): a burst of changes writes once,
// after the last change.
func TestStoreAutoSaveDebounce(t *testing.T) {
	dir := t.TempDir()
	r := newRouter(t, store.New(store.WithAppDataDir(dir)), "")
	id := rid(t, mustCall(t, r, store.CmdLoad, map[string]any{"path": "auto.json", "options": map[string]any{"autoSave": 150}}))
	file := filepath.Join(dir, "auto.json")
	for i := 0; i < 3; i++ {
		mustCall(t, r, store.CmdSet, map[string]any{"rid": id, "key": "n", "value": i})
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("saved before the debounce elapsed")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		data, err := os.ReadFile(file)
		if err == nil && strings.Contains(string(data), `"n": 2`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("auto save never wrote the last value: %q %v", data, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// close flushes a pending auto save, like dropping the upstream Store.
	mustCall(t, r, store.CmdSet, map[string]any{"rid": id, "key": "n", "value": 3})
	mustCall(t, r, store.CmdClose, map[string]any{"rid": id})
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), `"n": 3`) {
		t.Fatalf("close did not flush the pending save: %s", data)
	}
}

// Named serialize functions are selected with serializeFnName; unknown names
// fail like upstream.
func TestStoreNamedSerializers(t *testing.T) {
	dir := t.TempDir()
	compact := func(m map[string]any) ([]byte, error) { return json.Marshal(m) }
	r := newRouter(t, store.New(store.WithAppDataDir(dir), store.WithSerializeFn("compact", compact)), "")
	if resp := call(t, r, store.CmdLoad, map[string]any{"path": "a.json", "options": map[string]any{"serializeFnName": "nope"}}); resp.OK || !strings.Contains(resp.Error, `Serialize Function "nope" not found`) {
		t.Fatalf("unknown serializer: %+v", resp)
	}
	id := rid(t, mustCall(t, r, store.CmdLoad, map[string]any{"path": "a.json", "options": map[string]any{"serializeFnName": "compact", "autoSave": false}}))
	mustCall(t, r, store.CmdSet, map[string]any{"rid": id, "key": "k", "value": "v"})
	mustCall(t, r, store.CmdSave, map[string]any{"rid": id})
	if data, _ := os.ReadFile(filepath.Join(dir, "a.json")); string(data) != `{"k":"v"}` {
		t.Fatalf("compact serializer output = %s", data)
	}
}

// Upstream capabilities grant the commands: store:default allows them all,
// close is gated as core:resources:allow-close, and store:deny-* wins.
func TestStoreCommandsFollowUpstreamCapabilities(t *testing.T) {
	dir := t.TempDir()
	r := newRouter(t, store.New(store.WithAppDataDir(dir)), `{
	  "identifier": "default",
	  "windows": ["main"],
	  "permissions": ["store:default", "store:deny-delete"]
	}`)
	id := rid(t, mustCall(t, r, store.CmdLoad, map[string]any{"path": "c.json"}))
	mustCall(t, r, store.CmdSet, map[string]any{"rid": id, "key": "k", "value": 1})
	if resp := call(t, r, store.CmdDelete, map[string]any{"rid": id, "key": "k"}); resp.OK {
		t.Fatal("store:deny-delete did not deny delete")
	}
	if resp := call(t, r, store.CmdClose, map[string]any{"rid": id}); resp.OK {
		t.Fatal("close was allowed without core:resources:allow-close")
	}

	r2 := newRouter(t, store.New(store.WithAppDataDir(dir)), `{
	  "identifier": "default",
	  "windows": ["main"],
	  "permissions": ["store:allow-load", "core:resources:allow-close"]
	}`)
	id2 := rid(t, mustCall(t, r2, store.CmdLoad, map[string]any{"path": "c.json"}))
	if resp := call(t, r2, store.CmdGet, map[string]any{"rid": id2, "key": "k"}); resp.OK {
		t.Fatal("get allowed without store:allow-get")
	}
	mustCall(t, r2, store.CmdClose, map[string]any{"rid": id2})
}

func jsonEq(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
