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
	"testing/synctest"
	"time"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/serdejson"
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
	a.mu.Lock()
	defer a.mu.Unlock()
	if old, ok := payload.(webviewChange); ok {
		body, _ := json.Marshal(old)
		a.events = append(a.events, name+" "+string(body))
		return nil
	}
	p := payload.(changePayload)
	value, _ := serdejson.Marshal(p.Value)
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
	view  ipc.Webview
	table *resources.ResourceTable
	t     *testing.T
	s     *state
}

func newClient(t *testing.T, b *Builder) (*client, *fakeApp, *tauri.Plugin) {
	app := &fakeApp{dir: t.TempDir(), table: resources.NewTable()}
	p := b.Build()
	b.s.app = app
	return &client{t: t, s: &b.s}, app, p
}

func (c *client) call(command, args string) string {
	c.t.Helper()
	run, ok := c.s.commands()[command]
	if !ok {
		c.t.Fatal(command)
	}
	message := ipc.NewInvokeMessage(c.view, command, ipc.NewInvokeBodyJSON(json.RawMessage(args)), nil)
	body, err := run.Respond(&plugincommand.Call{Table: c.table, Invoke: ipc.Invoke{Message: message}})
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

func TestWebviewStoreResources(t *testing.T) {
	first, app, _ := newClient(t, NewBuilder())
	first.s.api = apiForVersion("2.0.1")
	first.table = resources.NewTable()
	second := &client{table: resources.NewTable(), t: t, s: first.s}
	for _, method := range []string{"get_store", "reload"} {
		if _, ok := first.s.commands()[method]; ok {
			t.Errorf("old store exposes %s", method)
		}
	}
	const create = `{"path":"nested/item.json"}`
	rid := first.call("create_store", create)
	other := first.call("create_store", create)
	if rid == other || len(first.table.Names()) != 2 || len(app.table.Names()) != 0 {
		t.Fatalf("webview handles %s, %s", rid, other)
	}
	key := func(id string) string { return `{"rid":` + id + `,"key":"k"}` }
	set := func(id string) string { return `{"rid":` + id + `,"key":"k","value":"한국어"}` }
	first.expect("null", "get", key(rid))
	first.expect("null", "set", set(rid))
	if got := app.got(); !slices.Equal(got, []string{`store://change {"path":"nested/item.json","key":"k","value":"한국어"}`}) {
		t.Fatalf("events: %v", got)
	}
	first.expect(`"한국어"`, "get", key(other))
	if got := second.call("get", key(rid)); !strings.Contains(got, "is invalid") {
		t.Fatalf("another webview used resource %s: %s", rid, got)
	}
	third := second.call("create_store", `{"path":"nested/./item.json","autoSave":0}`)
	second.expect(`"한국어"`, "get", key(third))
	if got := file(t, app, "nested/item.json"); got != "error" {
		t.Errorf("unexpected auto-save: %s", got)
	}
	first.table.CloseAll()
	second.expect("null", "set", set(third))
	if got := file(t, app, "nested/item.json"); got != `{"k":"한국어"}` {
		t.Errorf("compact save: %s", got)
	}
	second.expect("null", "load", key(third))
	second.table.CloseAll()
	if len(first.s.views) != 0 {
		t.Fatalf("retained %d closed stores", len(first.s.views))
	}
	again := first.call("create_store", create)
	first.expect(`"한국어"`, "get", key(again))
	first.expect("true", "delete", key(again))
	first.expect("false", "has", key(again))
	first.expect("null", "load", key(again))
	first.expect("true", "has", key(again))
	first.table.CloseAll()
}

func TestPendingWebviewStoreSave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, app, _ := newClient(t, NewBuilder())
		c.s.api = apiForVersion("2.0.0")
		c.table = resources.NewTable()
		pending := c.call("create_store", `{"path":"delayed.json","autoSave":450}`)
		for _, value := range []string{"1", "2"} {
			c.expect("null", "set", `{"rid":`+pending+`,"key":"k","value":`+value+`}`)
			time.Sleep(100 * time.Millisecond)
		}
		c.table.CloseAll()
		reopened := c.call("create_store", `{"path":"delayed.json"}`)
		c.expect("2", "get", `{"rid":`+reopened+`,"key":"k"}`)
		c.expect("null", "set", `{"rid":`+reopened+`,"key":"late","value":3}`)
		c.table.CloseAll()
		time.Sleep(300 * time.Millisecond)
		synctest.Wait()
		if body := file(t, app, "delayed.json"); body != "error" {
			t.Errorf("early save: %s", body)
		}
		time.Sleep(51 * time.Millisecond)
		synctest.Wait()
		if body := file(t, app, "delayed.json"); body != `{"k":2,"late":3}` {
			t.Errorf("delayed save: %s", body)
		}
		if len(c.s.views) != 0 {
			t.Fatal("timer retained the closed store")
		}

		pending = c.call("create_store", `{"path":"flush.json","autoSave":900}`)
		c.expect("null", "set", `{"rid":`+pending+`,"key":"k","value":4}`)
		c.expect("null", "save", `{"rid":`+pending+`}`)
		c.table.CloseAll()
		if len(c.s.views) != 0 || file(t, app, "flush.json") != `{"k":4}` {
			t.Fatal("save did not cancel the pending timer")
		}
	})
}

func TestSourceStoreArguments(t *testing.T) {
	for _, v := range []string{"2.0.0", "2.0.1", "2.1.0", "2.3.0", "2.4.0", "2.5.1", ""} {
		t.Run(v, func(t *testing.T) {
			c, _, _ := newClient(t, NewBuilder())
			c.s.api = apiForVersion(v)
			c.table = resources.NewTable()
			defer c.table.CloseAll()
			if v == "2.0.0" || v == "2.0.1" {
				if got := c.call("create_store", `{"path":"file","autoSave":false}`); !strings.Contains(got, "expected u64") {
					t.Errorf("delay: %s", got)
				}
				if got := c.call("load", `{"path":"file"}`); !strings.Contains(got, "missing required key rid") {
					t.Errorf("load: %s", got)
				}
				return
			}
			if got := c.call("get_store", `{"path":1}`); !strings.Contains(got, "expected path string") {
				t.Fatalf("path error: %s", got)
			}
			if _, ok := c.s.commands()["create_store"]; ok {
				t.Error("unexpected create_store")
			}
			flat := v == "2.1.0" || v == "2.3.0"
			args := `{"path":"file","serializeFnName":"flat","options":{"serializeFnName":"nested"}}`
			want := `error Serialize Function "nested" not found`
			if flat {
				want = `error Serialize Function "flat" not found`
			}
			c.expect(want, "load", args)
			rid := c.call("load", `{"path":"other","autoSave":false,"options":{"autoSave":false}}`)
			c.expect("null", "save", `{"rid":`+rid+`}`)
			c.expect("null", "set", `{"rid":`+rid+`,"key":"k","value":1}`)
			c.expect("null", "reload", `{"rid":`+rid+`,"ignoreDefaults":true}`)
			c.expect(map[bool]string{true: "[1,true]", false: "[null,false]"}[flat], "get", `{"rid":`+rid+`,"key":"k"}`)
		})
	}
}

func TestStorePathComponents(t *testing.T) {
	c, app, _ := newClient(t, NewBuilder())
	defer app.table.CloseAll()
	rid := c.call("load", `{"path":"x/./more.json","options":{"autoSave":false}}`)
	c.expect("null", "set", `{"rid":`+rid+`,"key":"k","value":234}`)
	for _, name := range []string{"x/more.json", "./x/more.json", "x//more.json"} {
		args := `{"path":"` + name + `"}`
		c.expect(rid, "load", args)
		c.expect(rid, "get_store", args)
	}
	c.expect("null", "get_store", `{"path":"x/sub/../more.json"}`)
	c.expect("null", "get_store", `{"path":"x/More.json"}`)
	c.expect("[234,true]", "get", `{"rid":`+rid+`,"key":"k"}`)
	newID := c.call("load", `{"path":"x/more.json","options":{"createNew":true,"autoSave":false}}`)
	if newID == rid || len(app.table.Names()) != 1 {
		t.Fatalf("created %s, previous %s, resources %+v", newID, rid, app.table.Names())
	}
	c.expect(newID, "get_store", `{"path":"x/./more.json"}`)
	c.expect("[null,false]", "get", `{"rid":`+newID+`,"key":"k"}`)
}

func TestLoadStoreOptions(t *testing.T) {
	c, app, _ := newClient(t, NewBuilder())
	defer app.table.CloseAll()
	for option, want := range map[string]string{
		`{"createNew":null}`:                  "invalid type: null, expected a boolean",
		`{"overrideDefaults":null}`:           "invalid type: null, expected a boolean",
		`false`:                               "expected struct LoadStoreOptions",
		`[]`:                                  "invalid length 0, expected struct LoadStoreOptions with 6 elements",
		`[null,false,null]`:                   "invalid length 3, expected struct LoadStoreOptions with 6 elements",
		`[false]`:                             "expected a map",
		`[null,false,null,null,false,true,1]`: "invalid length 7, expected fewer elements in array",
	} {
		got := c.call("load", `{"path":"t","options":`+option+`}`)
		if !strings.HasPrefix(got, "error ") || !strings.Contains(got, want) {
			t.Errorf("load %s: %q, want %s", option, got, want)
		}
	}
	if len(app.table.Names()) != 0 {
		t.Fatal("invalid options registered a store")
	}
	for i, option := range []string{`[null,false,null,null]`, `[null,false,null,null,true]`, `[null,false,null,null,true,true]`, `{"autoSave":false,"CreateNew":1}`} {
		rid := c.call("load", fmt.Sprintf(`{"path":"file%d","options":%s}`, i, option))
		if strings.HasPrefix(rid, "error ") {
			t.Errorf("valid %s returned %s", option, rid)
		}
	}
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

type storeView struct {
	ipc.Webview
	features serdejson.Features
}

func (v storeView) JSONFeatures() serdejson.Features { return v.features }

func TestStoreReloadMapErrors(t *testing.T) {
	c, app, _ := newClient(t, NewBuilder())
	rid := c.call("load", `{"path":"broken.json","options":{"autoSave":false,"defaults":{"k":1}}}`)
	id := `{"rid":` + rid + `}`
	p, err := resolveStorePath(app, "broken.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		input   string
		precise bool
		want    string
	}{
		{"\n\t  \n [1,", false, "sequence, expected a map at line 3 column 1"},
		{"null", false, "null, expected a map at line 1 column 4"},
		{"true,null", false, "boolean `true`, expected a map at line 1 column 4"},
		{`"한글" tail`, false, `string "한글", expected a map at line 1 column 8`},
		{`"\u0000😀\n"`, true, `string "\0😀\n", expected a map at line 1 column 14`},
		{"1.25", false, "floating point `1.25`, expected a map at line 1 column 4"},
		{"1.25", true, "number, expected a map at line 1 column 4"},
		{" -0", true, "number, expected a map at line 1 column 3"},
		{"-42", true, "integer `-42`, expected a map at line 1 column 3"},
		{"9223372036854775808", true, "integer `9223372036854775808`, expected a map at line 1 column 19"},
		{"18446744073709551616", true, "number, expected a map at line 1 column 20"},
		{"1e999", true, "number, expected a map at line 1 column 5"},
	} {
		c.s.jsonFeatures.ArbitraryPrecision = tt.precise
		if err := os.WriteFile(p, []byte(tt.input), 0o600); err != nil {
			t.Fatal(err)
		}
		c.expect("error Failed to deserialize store. invalid type: "+tt.want, "reload", id)
		c.expect("[1,true]", "get", `{"rid":`+rid+`,"key":"k"}`)
	}
}

func TestStoreJSONFeatures(t *testing.T) {
	for _, tt := range []struct {
		name                   string
		features               serdejson.Features
		event, saved, reopened string
	}{
		{"default", serdejson.Features{},
			`{"a":[1.0,9.999999999999999e-26],"z":1e+21}`,
			`{"item":{"a":[1.0,9.999999999999999e-26],"z":1e+21}}`,
			`{"item":{"a":[1.0,1e-25],"z":1e+21}}`},
		{"preserve", serdejson.Features{PreserveOrder: true, FloatRoundtrip: true, Ryu: true},
			`{"z":1e+21,"a":[0.9999999999999999,1e-25]}`,
			`{"item":{"z":1e21,"a":[0.9999999999999999,1e-25]}}`,
			`{"item":{"z":1e21,"a":[0.9999999999999999,1e-25]}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, app, _ := newClient(t, NewBuilder())
			c.view = storeView{features: tt.features}
			c.s.jsonFeatures = tt.features
			const value = `{"z":0,"a":[0.9999999999999999,1e-25],"z":1e21}`
			rid := c.call("load", `{"path":"numbers.json","options":{"autoSave":false,"defaults":{"item":`+value+`}}}`)
			id := `{"rid":` + rid + `}`
			save := func(want string) {
				t.Helper()
				c.expect("null", "save", id)
				got := strings.Join(strings.Fields(file(t, app, "numbers.json")), "")
				if got != want {
					t.Fatalf("file %s, want %s", got, want)
				}
			}
			save(tt.saved)
			app.got()
			c.expect("null", "set", `{"rid":`+rid+`,"key":"item","value":`+value+`}`)
			if events := app.got(); !slices.Equal(events, []string{"change item=" + tt.event + " true"}) {
				t.Fatal(events)
			}
			save(tt.saved)
			c.expect("null", "reload", id)
			save(tt.reopened)
		})
	}
}

func TestStoreGoValuesUseSourceFeatures(t *testing.T) {
	plugin := NewBuilder()
	// A codec can be registered before the running app supplies its flags.
	own := plugin.ValuesFromGo
	c, app, _ := newClient(t, plugin)
	c.s.jsonFeatures = serdejson.Features{PreserveOrder: true, ArbitraryPrecision: true}
	const initial = `{"z":1844674407370955161500000,"a":[{"d":3,"a":1.0e-6}]}`
	const reordered = `{"a":[{"a":1.0e-6,"d":3}],"z":1844674407370955161500000}`
	opts := map[string]any{"object": json.RawMessage(initial)}
	defaults, err := own(opts)
	if err != nil {
		t.Fatal(err)
	}
	s, err := newStoreBuilder(c.s, "values.json").Defaults(defaults).DisableAutoSave().Build()
	if err != nil {
		t.Fatal(err)
	}
	want := func(text string) {
		t.Helper()
		raw, ok, err := s.GetJSON("object")
		if err != nil || !ok || string(raw) != text {
			t.Fatalf("got %s, %v, %v, want %s", raw, ok, err, text)
		}
	}
	want(initial)
	if err := s.SetGo("object", json.RawMessage(reordered)); err != nil {
		t.Fatal(err)
	}
	if events := app.got(); len(events) != 1 {
		t.Fatalf("set events: %v", events)
	}
	want(reordered)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(strings.Fields(file(t, app, "values.json")), ""); got != `{"object":`+reordered+`}` {
		t.Fatalf("saved %s", got)
	}
	if err := s.Reload(true); err != nil {
		t.Fatal(err)
	}
	want(reordered)
	s.Reset()
	want(initial)
	if events := app.got(); len(events) != 0 {
		t.Fatalf("order alone changed the value: %v", events)
	}
	if err := s.SetGo("object", json.RawMessage(`{"z":1844674407370955161500001,"a":[{"d":3,"a":1.0e-6}]}`)); err != nil {
		t.Fatal(err)
	}
	app.got()
	s.Reset()
	if events := app.got(); len(events) != 1 {
		t.Fatalf("large integer change lost: %v", events)
	}
	if err := s.SetGo("object", json.RawMessage("{")); err == nil {
		t.Fatal("accepted an incomplete value")
	}
	want(initial)
}
