package tauripluginstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

type fakeApp struct {
	dir    string
	table  *resources.ResourceTable
	mu     sync.Mutex
	events []string
}

func (a *fakeApp) Path() *path.PathResolver {
	r := path.NewPathResolver("com.example.store", "store")
	r.Override = &path.AppDirectoriesOverride{Root: &a.dir}
	return r
}
func (a *fakeApp) ResourcesTable() *resources.ResourceTable { return a.table }
func (a *fakeApp) Emit(name string, payload any) error {
	p := payload.(changePayload)
	a.mu.Lock()
	defer a.mu.Unlock()
	value, _ := json.Marshal(p.Value)
	a.events = append(a.events, fmt.Sprintf("%s %s=%s %v", strings.TrimPrefix(name, "store://"), p.Key, value, p.Exists))
	return nil
}

// got returns the events since the last time.
func (a *fakeApp) got() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	all := a.events
	a.events = nil
	return all
}

type client struct {
	t *testing.T
	s *state
}

func newClient(t *testing.T, b *Builder) (*client, *fakeApp, *tauri.Plugin) {
	app := &fakeApp{dir: t.TempDir(), table: resources.NewTable()}
	p := b.Build()
	b.s.app = app
	return &client{t, &b.s}, app, p
}

func (c *client) call(command, args string) string {
	c.t.Helper()
	run, ok := c.s.commands()[command]
	if !ok {
		c.t.Fatal(command)
	}
	message := ipc.NewInvokeMessage(nil, command, ipc.NewInvokeBodyJSON(json.RawMessage(args)), nil)
	body, err := run.Respond(&plugincommand.Call{Invoke: ipc.Invoke{Message: message}})
	if err != nil {
		return "error " + err.Error()
	}
	var v any
	if e := body.DeserializeInto(&v); e != nil {
		c.t.Fatal(e)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func (c *client) expect(want, command, args string) {
	c.t.Helper()
	if got := c.call(command, args); got != want {
		c.t.Errorf("%s %s: %s, want %s", command, args, got, want)
	}
}

func file(t *testing.T, app *fakeApp, name string) string {
	t.Helper()
	p, err := resolveStorePath(app, name)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "error"
	}
	return string(b)
}

func TestStore(t *testing.T) {
	c, app, _ := newClient(t, NewBuilder())
	c.expect("null", "get_store", `{"path":"s.json"}`)
	rid := c.call("load", `{"path":"s.json","options":{"autoSave":false,"defaults":{"d":1}}}`)
	c.expect(rid, "load", `{"path":"s.json"}`)
	c.expect(rid, "get_store", `{"path":"s.json"}`)
	on := func(rest string) string { return `{"rid":` + rid + rest + `}` }
	c.expect("null", "set", on(`,"key":"k","value":{"b":[1,null,"x"],"a":2.5}`))
	c.expect(`[{"a":2.5,"b":[1,null,"x"]},true]`, "get", on(`,"key":"k"`))
	c.expect(`[null,false]`, "get", on(`,"key":"none"`))
	c.expect("null", "set", on(`,"key":"null","value":null`))
	c.expect(`[null,true]`, "get", on(`,"key":"null"`))
	c.expect("true", "has", on(`,"key":"null"`))
	c.expect("3", "length", on(``))
	c.expect(`["d","k","null"]`, "keys", on(``))
	c.expect(`[1,{"a":2.5,"b":[1,null,"x"]},null]`, "values", on(``))
	c.expect(`[["d",1],["k",{"a":2.5,"b":[1,null,"x"]}],["null",null]]`, "entries", on(``))
	if got := file(t, app, "s.json"); got != "error" {
		t.Errorf("saved without a request: %s", got)
	}
	c.expect("null", "save", on(``))
	if got, want := file(t, app, "s.json"), "{\n  \"d\": 1,\n  \"k\": {\n    \"a\": 2.5,\n    \"b\": [\n      1,\n      null,\n      \"x\"\n    ]\n  },\n  \"null\": null\n}"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	app.got()
	c.expect("true", "delete", on(`,"key":"k"`))
	c.expect("false", "delete", on(`,"key":"k"`))
	c.expect("null", "set", on(`,"key":"d","value":2`))
	c.expect("null", "reset", on(``))
	if got, want := app.got(), []string{"change k=null false", "change d=2 true", "change d=1 true", "change null=null false"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	c.expect("null", "reload", on(``))
	c.expect("3", "length", on(``))
	c.expect("null", "clear", on(``))
	c.expect("[]", "keys", on(``))
	c.expect("[]", "values", on(``))
	c.expect("[]", "entries", on(``))
	app.got()
	c.expect("null", "reset", on(``))
	if got, want := app.got(), []string{"change d=1 true"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	for _, bad := range [][3]string{
		{"error invalid args `rid` for command `length`: command length missing required key rid", "length", `{}`},
		{"error invalid args `key` for command `get`: command get missing required key key", "get", on(``)},
		{"error The resource id 7 is invalid.", "get", `{"rid":7,"key":"a"}`},
		{"error The resource id 7 is invalid.", "set", `{"rid":7,"key":"a","value":1}`},
		{"error The resource id 7 is invalid.", "save", `{"rid":7}`},
		{"error The resource id 7 is invalid.", "reload", `{"rid":7}`},
		{`error Serialize Function "x" not found`, "load", `{"path":"t.json","options":{"serializeFnName":"x"}}`},
		{`error Deserialize Function "x" not found`, "load", `{"path":"t.json","options":{"deserializeFnName":"x"}}`},
	} {
		c.expect(bad[0], bad[1], bad[2])
	}
	if got := c.call("load", `{"path":"t.json","options":{"autoSave":"soon"}}`); !strings.Contains(got, "data did not match any variant of untagged enum AutoSave") {
		t.Error(got)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not in time: " + what)
		}
	}
}

func TestAutoSave(t *testing.T) {
	c, app, p := newClient(t, NewBuilder())
	rid := c.call("load", `{"path":"auto.json"}`)
	c.call("set", `{"rid":`+rid+`,"key":"a","value":1}`)
	waitFor(t, "saved after 100 ms", func() bool { return strings.Contains(file(t, app, "auto.json"), `"a": 1`) })

	at := c.call("load", `{"path":"at-once.json","options":{"autoSave":0}}`)
	c.call("set", `{"rid":`+at+`,"key":"a","value":1}`)
	if got := file(t, app, "at-once.json"); !strings.Contains(got, `"a": 1`) {
		t.Error(got)
	}

	// What waits is saved when a page closes the store, and then the store can be loaded again.
	slow := c.call("load", `{"path":"slow.json","options":{"autoSave":3600000}}`)
	c.call("set", `{"rid":`+slow+`,"key":"a","value":1}`)
	if got := file(t, app, "slow.json"); got != "error" {
		t.Errorf("saved too early: %s", got)
	}
	var id resources.ResourceId
	_ = json.Unmarshal([]byte(slow), &id)
	if err := app.table.Close(id); err != nil {
		t.Fatal(err)
	}
	if got := file(t, app, "slow.json"); !strings.Contains(got, `"a": 1`) {
		t.Error(got)
	}
	c.expect("null", "get_store", `{"path":"slow.json"}`)
	again := c.call("load", `{"path":"slow.json","options":{"autoSave":false}}`)
	c.expect("[1,true]", "get", `{"rid":`+again+`,"key":"a"}`)

	// A new store in place of the old one starts empty, and the end of the application saves all.
	fresh := c.call("load", `{"path":"slow.json","options":{"autoSave":false,"createNew":true}}`)
	c.expect("0", "length", `{"rid":`+fresh+`}`)
	c.expect("error The resource id "+again+" is invalid.", "length", `{"rid":`+again+`}`)
	c.call("set", `{"rid":`+fresh+`,"key":"b","value":2}`)
	p.OnEvent(nil, tauri.RunEvent{Runtime: rt.RunEventReady{}})
	if got := file(t, app, "slow.json"); strings.Contains(got, "b") {
		t.Error(got)
	}
	p.OnEvent(nil, tauri.RunEvent{Runtime: rt.RunEventExit{}})
	if got := file(t, app, "slow.json"); got != "{\n  \"b\": 2\n}" {
		t.Error(got)
	}
}

func TestDefaultsAndFile(t *testing.T) {
	c, app, _ := newClient(t, NewBuilder())
	p, _ := resolveStorePath(app, "x.json")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(`{"a":"file"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rid := c.call("load", `{"path":"x.json","options":{"autoSave":false,"defaults":{"a":"default","b":1}}}`)
	c.expect(`[["a","file"],["b",1]]`, "entries", `{"rid":`+rid+`}`)
	c.expect("null", "reload", `{"rid":`+rid+`,"ignoreDefaults":true}`)
	c.expect(`[["a","file"]]`, "entries", `{"rid":`+rid+`}`)
	over := c.call("load", `{"path":"./sub/../x2.json","options":{"overrideDefaults":true,"defaults":{"b":1}}}`)
	if strings.HasPrefix(over, "error") {
		over = c.call("load", `{"path":"x2.json","options":{"overrideDefaults":true,"defaults":{"b":1}}}`)
	}
	c.expect(`[["b",1]]`, "entries", `{"rid":`+over+`}`) // no file, so the defaults stay
	if err := os.WriteFile(p, []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := c.call("reload", `{"rid":`+rid+`}`); !strings.HasPrefix(got, "error Failed to deserialize store. EOF while parsing") {
		t.Error(got)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if got := c.call("reload", `{"rid":`+rid+`}`); !strings.HasSuffix(got, "(os error 2)") {
		t.Error(got)
	}
}

func TestOwnFormat(t *testing.T) {
	b := NewBuilder().DefaultSerializeFn(func(map[string]any) ([]byte, error) { return []byte("own"), nil }).
		DefaultDeserializeFn(func([]byte) (map[string]any, error) { return map[string]any{"own": true}, nil }).
		RegisterSerializeFn("s", func(map[string]any) ([]byte, error) { return nil, fmt.Errorf("no") }).
		RegisterDeserializeFn("d", func([]byte) (map[string]any, error) { return map[string]any{"d": true}, nil })
	c, app, _ := newClient(t, b)
	rid := c.call("load", `{"path":"o","options":{"autoSave":false}}`)
	c.expect("null", "save", `{"rid":`+rid+`}`)
	if got := file(t, app, "o"); got != "own" {
		t.Error(got)
	}
	c.expect("null", "reload", `{"rid":`+rid+`}`)
	c.expect(`["own"]`, "keys", `{"rid":`+rid+`}`)
	named := c.call("load", `{"path":"o","options":{"createNew":true,"autoSave":true,"serializeFnName":"s","deserializeFnName":"d"}}`)
	c.expect("null", "reload", `{"rid":`+named+`}`)
	c.expect(`["d"]`, "keys", `{"rid":`+named+`}`)
	c.expect("error Failed to serialize store. no", "save", `{"rid":`+named+`}`)
}

func TestLookupPageStore(t *testing.T) {
	c, app, _ := newClient(t, NewBuilder())
	stores := &Stores{c.s}
	if stores.GetStore("page.json") != nil {
		t.Fatal("lookup created a store")
	}
	id := c.call("load", `{"path":"page.json","options":{"autoSave":false}}`)
	c.expect("null", "set", `{"rid":`+id+`,"key":"title","value":"unsaved"}`)
	store := stores.GetStore("page.json")
	if store == nil {
		t.Fatal("page store not found")
	}
	if value, ok := store.Get("title"); !ok || value != "unsaved" {
		t.Fatal(value, ok)
	}
	store.Set("title", "backend")
	c.expect(`["backend",true]`, "get", `{"rid":`+id+`,"key":"title"}`)
	// Application cleanup can clear the resource table while the path is still recorded.
	rid := c.s.rid(store.path)
	if rid == nil {
		t.Fatal("missing resource")
	}
	if _, err := resources.Take[*Store](app.table, *rid); err != nil {
		t.Fatal(err)
	}
	if stores.GetStore("page.json") != nil {
		t.Fatal("returned a stale resource")
	}
	store.Close()
}

// Go code and a page that open the same path have the same store.
func TestStoreOfGoCode(t *testing.T) {
	c, app, _ := newClient(t, NewBuilder())
	stores := &Stores{c.s}
	s, err := stores.Builder("a.json").Defaults(map[string]any{"d": "x"}).DisableAutoSave().Build()
	if err != nil {
		t.Fatal(err)
	}
	s.Set("k", true)
	rid := c.call("load", `{"path":"a.json"}`)
	c.expect(`[["d","x"],["k",true]]`, "entries", `{"rid":`+rid+`}`)
	if other, err := stores.Builder("a.json").Build(); err != nil || other != s {
		t.Error("not the store that is open", err)
	}
	if want := []string{"change k=true true"}; !slices.Equal(app.got(), want) {
		t.Error("the page did not hear of it")
	}
	s.CloseResource()
	s.CloseResource()
	if got := c.call("entries", `{"rid":`+rid+`}`); !strings.HasPrefix(got, "error") {
		t.Error("the store is still open:", got)
	}
	if got := file(t, app, "a.json"); got != "error" {
		t.Error("it was saved:", got)
	}
}

func TestStoreBuilderFileFormat(t *testing.T) {
	c, app, _ := newClient(t, NewBuilder())
	s, err := (&Stores{c.s}).Builder("own").DisableAutoSave().
		Serialize(func(cache map[string]any) ([]byte, error) { return []byte("custom"), nil }).
		Deserialize(func(data []byte) (map[string]any, error) { return map[string]any{"read": string(data)}, nil }).Build()
	if err != nil {
		t.Fatal(err)
	}
	rid := c.call("load", `{"path":"own"}`)
	c.expect("null", "save", `{"rid":`+rid+`}`)
	if got := file(t, app, "own"); got != "custom" {
		t.Errorf("saved %s", got)
	}
	c.expect("null", "reload", `{"rid":`+rid+`}`)
	c.expect(`["custom",true]`, "get", `{"rid":`+rid+`,"key":"read"}`)
	s.CloseResource()
}
