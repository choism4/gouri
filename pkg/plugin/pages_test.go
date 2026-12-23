package plugin_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/plugin/menu"
)

// pageApp runs real pages (the bridge, window.__TAURI__ and the page's own code in
// Node) against the real router, policy and plugins. Only the native windows are
// missing: creating one opens another page and announces it like the runtimes do.
type pageApp struct {
	plugin.WindowController
	t      *testing.T
	router *ipc.Router
	policy *ipc.IPCPolicy
	events ipc.EventListeners
	menu   *menu.Plugin

	mu      sync.Mutex
	stdin   io.Writer
	order   []string
	created []core.WindowOptions
	failure error
	nextID  int
	results map[int]chan pageResult
	posts   []string // "<page> <command>"
	tables  map[string]*ipc.ResourceTable
	veto    bool // the application refuses to close windows
}

type pageResult struct {
	ID    int             `json:"id"`
	OK    bool            `json:"ok"`
	Value json.RawMessage `json:"value"`
	Error string          `json:"error"`
}

const (
	pageMin  = "min"  // has only the permissions a test names
	pageNone = "none" // has a capability without the permission in question
	pageOff  = "off"  // has every permission, but IPC is disabled
)

// newPageApp opens the three pages. granted are the commands of pageMin.
func newPageApp(t *testing.T, granted ...string) *pageApp {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is required in CI")
		}
		t.Skip("node not found in PATH")
	}
	a := &pageApp{
		t:       t,
		router:  ipc.NewRouter(),
		results: map[int]chan pageResult{},
		tables:  map[string]*ipc.ResourceTable{},
		menu:    menu.NewPlugin(menu.WithBackend(noMenus{})),
		policy: &ipc.IPCPolicy{
			DefaultDeny:       true,
			DisableIPCWindows: []string{pageOff},
			Rules: []ipc.CapabilityRule{
				{Windows: []string{pageMin}, Local: true, AllowedCommands: granted},
				{Windows: []string{pageNone}, Local: true, AllowedCommands: []string{"plugin:app|version"}},
				{Windows: []string{pageOff}, Local: true, AllowedCommands: []string{"*"}},
			},
		},
	}
	a.router.SetPolicy(a.policy)
	for _, p := range []interface{ RegisterOnRouter(*ipc.Router) error }{
		plugin.NewEventPlugin(plugin.WithEventPluginEmitter(a)),
		plugin.NewWindowPlugin(plugin.WithWindowPluginController(a)),
		plugin.NewAppPlugin(),
		plugin.NewPathPlugin(),
		a.menu,
	} {
		if err := p.RegisterOnRouter(a.router); err != nil {
			t.Fatal(err)
		}
	}

	cmd := exec.Command(node, filepath.Join("testdata", "pages.mjs"))
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	a.stdin = stdin
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.serve(stdout)
	}()
	t.Cleanup(func() {
		_ = stdin.Close()
		<-done
		_ = cmd.Wait()
	})
	for _, label := range []string{pageMin, pageNone, pageOff} {
		a.open(label)
	}
	return a
}

func (a *pageApp) write(msg map[string]any) {
	line, err := json.Marshal(msg)
	if err != nil {
		a.t.Error(err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	_, _ = a.stdin.Write(append(line, '\n'))
}

func (a *pageApp) open(label string) {
	off := !a.policy.ShouldInjectBridge(label)
	global := ipc.GlobalTauriScript()
	bridge := []string{fmt.Sprintf("window.__GOURI_WINDOW_LABEL__ = %q;", label), ipc.BridgeScript(), global}
	a.write(map[string]any{
		"type": "open", "page": label, "ipc": !off,
		"scripts": ipc.DocumentStartScripts(a.policy, label, off, bridge, []string{global}),
	})
	a.mu.Lock()
	a.order = append(a.order, label)
	a.mu.Unlock()
}

func (a *pageApp) serve(out io.Reader) {
	in := bufio.NewScanner(out)
	in.Buffer(nil, 1<<24)
	for in.Scan() {
		var msg struct {
			Type string `json:"type"`
			Page string `json:"page"`
			Raw  string `json:"raw"`
			pageResult
		}
		if err := json.Unmarshal(in.Bytes(), &msg); err != nil {
			a.t.Errorf("page host: %v in %s", err, in.Bytes())
			return
		}
		if msg.Type == "result" {
			a.mu.Lock()
			ch := a.results[msg.ID]
			a.mu.Unlock()
			ch <- msg.pageResult
			continue
		}
		var req core.InvokeRequest
		_ = json.Unmarshal([]byte(msg.Raw), &req)
		a.mu.Lock()
		a.posts = append(a.posts, msg.Page+" "+req.Cmd)
		a.mu.Unlock()
		ctx := ipc.WithNativeWindowLabel(context.Background(), msg.Page)
		ctx = ipc.WithOrigin(ctx, "gouri://localhost")
		ctx = ipc.WithCallerWebview(ctx, a.webview(msg.Page))
		js, err := ipc.FormatResolveJS(a.router.HandleRaw(ctx, []byte(msg.Raw)))
		if err != nil {
			a.t.Error(err)
		}
		a.write(map[string]any{"type": "eval", "page": msg.Page, "js": js})
	}
}

func (a *pageApp) webview(label string) ipc.CallerWebview {
	return ipc.CallerWebview{Label: label, Events: &a.events, Resources: a.table(label), Eval: func(js string) error {
		a.write(map[string]any{"type": "eval", "page": label, "js": js})
		return nil
	}}
}

func (a *pageApp) table(label string) *ipc.ResourceTable {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.tables[label] == nil {
		a.tables[label] = &ipc.ResourceTable{}
	}
	return a.tables[label]
}

// run executes js in a page as the body of an async function, with T for
// window.__TAURI__, and decodes what it returns.
func (a *pageApp) run(page, js string) (any, error) {
	a.t.Helper()
	ch := make(chan pageResult, 1)
	a.mu.Lock()
	a.nextID++
	id := a.nextID
	a.results[id] = ch
	a.mu.Unlock()
	a.write(map[string]any{"type": "run", "page": page, "id": id, "js": "const T = window.__TAURI__;" + js})
	select {
	case res := <-ch:
		if !res.OK {
			return nil, errors.New(res.Error)
		}
		var v any
		if err := json.Unmarshal(res.Value, &v); err != nil {
			a.t.Fatal(err)
		}
		return v, nil
	case <-time.After(20 * time.Second):
		a.t.Fatalf("page %s did not finish: %s", page, js)
		return nil, nil
	}
}

func (a *pageApp) must(page, js string) any {
	a.t.Helper()
	v, err := a.run(page, js)
	if err != nil {
		a.t.Fatalf("page %s: %v\n%s", page, err, js)
	}
	return v
}

func (a *pageApp) refused(page, js string) {
	a.t.Helper()
	v, err := a.run(page, js)
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		a.t.Fatalf("page %s got %v, %v; want permission denied\n%s", page, v, err, js)
	}
}

// seen returns what the page collected in window.seen.
func (a *pageApp) seen(page string) []any {
	a.t.Helper()
	v, _ := a.must(page, "return window.seen;").([]any)
	return v
}

func (a *pageApp) want(page string, want ...any) {
	a.t.Helper()
	if got := a.seen(page); len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
		a.t.Fatalf("page %s saw %v, want %v", page, got, want)
	}
}

// commands returns what a page has sent so far.
func (a *pageApp) commands(page string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, p := range a.posts {
		if cmd, ok := strings.CutPrefix(p, page+" "); ok {
			out = append(out, cmd)
		}
	}
	return out
}

// The native side, with the calls the runtimes make.

func (a *pageApp) toListeners(event string, payload any, filter ipc.EventFilter) error {
	a.mu.Lock()
	labels := append([]string(nil), a.order...)
	a.mu.Unlock()
	webviews := make([]ipc.CallerWebview, len(labels))
	for i, l := range labels {
		webviews[i] = a.webview(l)
	}
	return ipc.EmitToListeners(&a.events, webviews, event, payload, filter)
}

func (a *pageApp) Emit(event string, payload any) error { return a.toListeners(event, payload, nil) }

func (a *pageApp) EmitTo(label, event string, payload any) error {
	return a.EmitToTarget(ipc.EventTarget{Kind: ipc.EventTargetAnyLabel, Label: label}, event, payload)
}

func (a *pageApp) EmitToTarget(target ipc.EventTarget, event string, payload any) error {
	return a.toListeners(event, payload, ipc.EventFilterForTarget(target))
}

func (a *pageApp) native(event, label string, payload any) {
	a.t.Helper()
	if err := a.toListeners(event, payload, ipc.EventFilterForNative(event, label)); err != nil {
		a.t.Fatal(err)
	}
}

func (a *pageApp) WindowExists(label string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, l := range a.order {
		if l == label {
			return true
		}
	}
	return false
}

// CloseWindow and DestroyWindow are what the runtimes do.
func (a *pageApp) CloseWindow(label string) error {
	if a.veto {
		return a.toListeners("tauri://close-requested", map[string]any{"blocked": true}, ipc.EventFilterForNative("tauri://close-requested", label))
	}
	intercepted := ipc.HasListenerForNative(&a.events, "tauri://close-requested", label)
	if err := a.toListeners("tauri://close-requested", nil, ipc.EventFilterForNative("tauri://close-requested", label)); err != nil || intercepted {
		return err
	}
	return a.DestroyWindow(label)
}

func (a *pageApp) DestroyWindow(label string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, l := range a.order {
		if l == label {
			a.order = append(a.order[:i:i], a.order[i+1:]...)
			a.events.RemoveWebview(label)
			return nil
		}
	}
	return errors.New("no window " + label)
}

func (a *pageApp) SetCloseRequestedListener(string, bool) error { return nil }

type pageWindow struct {
	core.Window
	label string
}

func (w pageWindow) ID() string { return w.label }

func (a *pageApp) CreateWindow(opts core.WindowOptions) (core.Window, error) {
	a.mu.Lock()
	a.created = append(a.created, opts)
	err := a.failure
	a.mu.Unlock()
	if err != nil {
		return nil, err
	}
	a.open(opts.Label)
	payload := map[string]any{"label": opts.Label}
	_ = a.toListeners("tauri://webview-created", payload, nil)
	_ = a.toListeners("tauri://window-created", payload, nil)
	return pageWindow{label: opts.Label}, nil
}

type noMenus struct{}

func (noMenus) SyncMenu(*menu.Menu) (uintptr, error)                { return 1, nil }
func (noMenus) SetAsAppMenu(*menu.Menu) error                       { return nil }
func (noMenus) SetAsWindowMenu(*menu.Menu, string) error            { return nil }
func (noMenus) Popup(*menu.Menu, string, *menu.PopupPosition) error { return nil }
func (noMenus) UpdateItem(menu.Item) error                          { return nil }
func (noMenus) DestroyMenu(uintptr) error                           { return nil }

const listenAll = `
  for (const name of ['tauri://webview-created', 'tauri://window-created', 'tauri://focus', 'tauri://destroyed', 'news'])
    await T.event.listen(name, (e) => window.seen.push([name, e.payload]));`

// What a page without the listen command can still try.
const listenByForce = `
  for (const name of ['tauri://webview-created', 'tauri://window-created'])
    window.addEventListener('gouri://' + name, (e) => window.seen.push([name, e.detail]));
  window.__internal_unstable_listeners_object_id__ = { 'tauri://window-created': { 0: { handlerId: 1 }, 1: { handlerId: 1 } } };
  window.__TAURI_INTERNALS__?.callbacks?.set(1, (e) => window.seen.push(['forged', e]));`

func TestPagesEventPermission(t *testing.T) {
	a := newPageApp(t, "plugin:event|listen", "plugin:event|unlisten", "plugin:webview|create_webview_window")
	a.must(pageMin, listenAll)
	a.refused(pageNone, `await T.event.listen('tauri://window-created', (e) => window.seen.push(e.payload));`)
	a.refused(pageNone, `await T.window.getCurrentWindow().listen('tauri://focus', (e) => window.seen.push(e.payload));`)
	a.refused(pageNone, `await window.__TAURI_INTERNALS__.invoke('plugin:event|listen', {event: 'news', target: {kind: 'Any'}, handler: 1});`)
	a.must(pageNone, listenByForce)
	a.must(pageOff, listenByForce)
	if got := a.must(pageOff, `return [typeof window.__TAURI_INTERNALS__, typeof window.__GOURI_INTERNALS__];`); !reflect.DeepEqual(got, []any{"undefined", "undefined"}) {
		t.Fatalf("page without IPC has a bridge: %v", got)
	}

	a.must(pageMin, `await new Promise((ok, no) => {
	  const w = new T.webviewWindow.WebviewWindow('second', { url: 'index.html' });
	  w.once('tauri://created', ok); w.once('tauri://error', (e) => no(e.payload)); });`)
	label := map[string]any{"label": "second"}
	a.want(pageMin, []any{"tauri://webview-created", label}, []any{"tauri://window-created", label})
	a.want(pageNone)
	a.want(pageOff)
}

// Payloads of the system are null, payloads of a page are what the page sent.
func TestPagesEventPayloads(t *testing.T) {
	a := newPageApp(t, "plugin:event|listen", "plugin:event|unlisten", "plugin:event|emit")
	a.must(pageMin, listenAll)
	a.native("tauri://focus", pageMin, nil)
	a.must(pageMin, `await T.event.emit('tauri://focus', { value: 7 }); await T.event.emit('tauri://focus', true);`)
	a.must(pageMin, `await T.event.emit('news');`)
	a.want(pageMin,
		[]any{"tauri://focus", nil},
		[]any{"tauri://focus", map[string]any{"value": 7.0}},
		[]any{"tauri://focus", true},
		[]any{"news", nil})
	a.refused(pageNone, `await T.event.emit('news', 1);`)
	a.want(pageOff)
}

// The target a listener names tells which child was destroyed, although the payload
// does not.
func TestPagesTellChildrenApart(t *testing.T) {
	a := newPageApp(t, "plugin:event|listen", "plugin:event|unlisten")
	a.must(pageMin, `
	  for (const label of ['a', 'b'])
	    await new T.window.Window(label).listen('tauri://destroyed', (e) => window.seen.push([label, e.payload]));
	  await T.event.listen('tauri://destroyed', () => window.seen.push('webview'), { target: { kind: 'Webview', label: 'a' } });
	  window.stop = await T.event.listen('tauri://destroyed', () => window.seen.push('label'), { target: 'a' });`)
	a.native("tauri://destroyed", "a", nil)
	a.want(pageMin, []any{"a", nil})
	a.native("tauri://destroyed", "b", nil)
	a.want(pageMin, []any{"a", nil}, []any{"b", nil})

	// emit_to reaches the kinds that carry the label.
	if err := a.EmitTo("a", "tauri://destroyed", 1); err != nil {
		t.Fatal(err)
	}
	a.want(pageMin, []any{"a", nil}, []any{"b", nil}, []any{"a", 1.0}, "webview", "label")
	a.must(pageMin, `await window.stop();`)
	if err := a.EmitTo("a", "tauri://destroyed", 2); err != nil {
		t.Fatal(err)
	}
	a.want(pageMin, []any{"a", nil}, []any{"b", nil}, []any{"a", 1.0}, "webview", "label", []any{"a", 2.0}, "webview")
}

func TestPagesOnceAndFocusChanged(t *testing.T) {
	a := newPageApp(t, "plugin:event|listen", "plugin:event|unlisten")
	a.must(pageMin, `
	  const w = T.window.getCurrentWindow();
	  await w.once('news', (e) => window.seen.push(e.payload));
	  await w.onFocusChanged((e) => window.seen.push(e.payload));`)
	for i := range 2 {
		if err := a.Emit("news", i); err != nil {
			t.Fatal(err)
		}
	}
	a.native("tauri://focus", pageMin, nil)
	a.native("tauri://blur", pageMin, nil)
	a.native("tauri://focus", pageNone, nil)
	a.want(pageMin, 0.0, true, false)
}

func TestPagesCreateWebviewWindow(t *testing.T) {
	const create = `return await window.__TAURI_INTERNALS__.invoke('plugin:webview|create_webview_window', { options: { label: 'child', x: 30, contentProtected: true, focus: false, closable: false } });`
	const legacy = `return await window.__TAURI_INTERNALS__.invoke('plugin:window|create', { label: 'legacy' });`

	t.Run("webview window grant", func(t *testing.T) {
		a := newPageApp(t, "plugin:webview|create_webview_window")
		if got := a.must(pageMin, create); got != nil {
			t.Fatalf("create_webview_window answered %v, want null", got)
		}
		opts := a.created[0]
		if opts.Label != "child" || !opts.ContentProtected || opts.IsFocused() || opts.IsClosable() || *opts.X != 30 {
			t.Fatalf("options did not reach the runtime: %+v", opts)
		}
		if _, ok := opts.Position(); ok {
			t.Fatal("x alone is a position")
		}
		if got := a.must(pageMin, legacy); !reflect.DeepEqual(got, map[string]any{"label": "legacy"}) {
			t.Fatalf("legacy route answered %v", got)
		}
		a.refused(pageNone, create)
		a.refused(pageNone, legacy)
		if len(a.created) != 2 {
			t.Fatalf("created %d windows", len(a.created))
		}
	})
	t.Run("window grant", func(t *testing.T) {
		a := newPageApp(t, "plugin:window|create")
		a.refused(pageMin, create)
		a.refused(pageMin, legacy)
		if len(a.created) != 0 {
			t.Fatal("a window was created")
		}
	})
	t.Run("a failed option fails the creation", func(t *testing.T) {
		a := newPageApp(t, "plugin:webview|create_webview_window", "plugin:event|listen")
		a.must(pageMin, listenAll)
		a.failure = errors.New("contentProtected: no")
		got := a.must(pageMin, `return await new Promise((done) => {
		  const w = new T.webviewWindow.WebviewWindow('child', { contentProtected: true });
		  w.once('tauri://created', () => done('created')); w.once('tauri://error', (e) => done(e.payload)); });`)
		if s, _ := got.(string); !strings.Contains(s, "contentProtected: no") {
			t.Fatalf("got %v", got)
		}
		a.want(pageMin)
		if a.WindowExists("child") {
			t.Fatal("the window exists")
		}
	})
}

func (a *pageApp) menuItems(id string) []menu.Item {
	a.t.Helper()
	m, ok := a.menu.MenuByID(id)
	if !ok {
		a.t.Fatalf("no menu %q", id)
	}
	return m.Items()
}

func (a *pageApp) click(menuID, itemID string) {
	a.t.Helper()
	m, ok := a.menu.MenuByID(menuID)
	if !ok {
		a.t.Fatalf("no menu %q", menuID)
	}
	m.DispatchClick(itemID)
}

func TestPagesMenuAppend(t *testing.T) {
	a := newPageApp(t, "plugin:menu|append")
	m := menu.New(menu.MenuOptions{ID: "app"})
	a.menu.RegisterMenu(m)
	a.table(pageMin).Set(m.RID(), m)
	rid := fmt.Sprint(m.RID())
	onMenu := `const m = new T.menu.Menu(` + rid + `, 'app');`

	// Items are made by the command that adds them; the page may do nothing else.
	a.must(pageMin, onMenu+`
	  await m.append([
	    { id: 'one', text: 'One', action: (id) => window.seen.push(['one', id]) },
	    { id: 'sub', text: 'Sub', items: [{ id: 'deep', text: 'Deep', action: (id) => window.seen.push(['deep', id]) }] },
	  ]);`)
	if got := a.commands(pageMin); !reflect.DeepEqual(got, []string{"plugin:menu|append"}) {
		t.Fatalf("commands = %v", got)
	}
	a.must(pageNone, `window.addEventListener('gouri://tauri://menu-event', (e) => window.seen.push(e.detail));`)
	a.click("app", "one")
	a.click("app", "deep")
	a.want(pageMin, []any{"one", "one"}, []any{"deep", "deep"})
	a.want(pageNone)
	a.refused(pageNone, onMenu+`await m.append({ id: 'x', text: 'X' });`)
	a.refused(pageMin, `await T.menu.MenuItem.new({ id: 'x', text: 'X' });`)

	// An id used again belongs to the item made last. The callback of the first is
	// dropped in the page as well.
	callbacks := a.must(pageMin, `return window.__TAURI_INTERNALS__.callbacks.size;`)
	a.must(pageMin, onMenu+`await m.append({ id: 'one', text: 'Again', action: () => window.seen.push('again') });`)
	a.click("app", "one")
	a.want(pageMin, []any{"one", "one"}, []any{"deep", "deep"}, "again")
	if got := a.must(pageMin, `return window.__TAURI_INTERNALS__.callbacks.size;`); got != callbacks {
		t.Fatalf("callbacks: %v before, %v after replacing one", callbacks, got)
	}
}

// A command that fails leaves no items behind and closes the channels it opened.
func TestPagesMenuFailure(t *testing.T) {
	a := newPageApp(t, "plugin:menu|append", "plugin:menu|new")
	m := menu.New(menu.MenuOptions{ID: "app"})
	a.menu.RegisterMenu(m)
	a.table(pageMin).Set(m.RID(), m)
	for _, js := range []string{
		`await T.menu.Menu.new({ id: 'half', items: [{ id: 'x', text: 'X', action: () => window.seen.push('x') }, new T.menu.MenuItem(987654, 'gone')] });`,
		`await new T.menu.Menu(` + fmt.Sprint(m.RID()) + `, 'app').append({ id: 's', text: 'S', items: [{ id: 'x', text: 'X', action: () => window.seen.push('x') }, new T.menu.MenuItem(987654, 'gone')] });`,
	} {
		if _, err := a.run(pageMin, js); err == nil {
			t.Fatalf("did not fail: %s", js)
		}
		if got := a.must(pageMin, `return window.__TAURI_INTERNALS__.callbacks.size;`); got != 0.0 {
			t.Fatalf("%v callbacks after %s", got, js)
		}
	}
	if _, ok := a.menu.MenuByID("half"); ok {
		t.Fatal("the menu of a failed command exists")
	}
	if got := len(a.menuItems("app")); got != 0 {
		t.Fatalf("%d items", got)
	}
	if _, err := a.run(pageMin, `await new T.menu.Menu(987654, 'gone').append({ id: 'x', text: 'X' });`); err == nil {
		t.Fatal("append to a missing menu did not fail")
	}
}

func TestPagesAppAndPath(t *testing.T) {
	a := newPageApp(t, "plugin:app|tauri_version", "plugin:path|join", "plugin:path|dirname")
	if got := a.must(pageMin, `return [await T.app.getTauriVersion(), await T.path.join('a', '..', 'b'), await T.path.dirname('file')];`); !reflect.DeepEqual(got, []any{"2.12.7", "b", ""}) {
		t.Fatalf("got %v", got)
	}
	for _, js := range []string{`await T.app.getTauriVersion();`, `await T.path.join('a', 'b');`, `await T.path.dirname('/a/b');`} {
		a.refused(pageNone, js)
		if _, err := a.run(pageOff, js); err == nil {
			t.Fatalf("a page without IPC got an answer to %s", js)
		}
	}
	a.refused(pageMin, `await T.path.basename('/a/b');`)
}
