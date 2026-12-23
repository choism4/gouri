package plugin_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/plugin/menu"
)

func (a *pageApp) fails(page, js, want string) {
	a.t.Helper()
	v, err := a.run(page, js)
	if err == nil || !strings.Contains(err.Error(), want) {
		a.t.Errorf("page %s got %v, %v; want %q\n%s", page, v, err, want, js)
	}
}

const createCommand = `window.__TAURI_INTERNALS__.invoke('plugin:webview|create_webview_window', `

// Whatever WindowConfig refuses makes no window. Above all a window that was to be
// protected is never opened without protection because of how that was written.
func TestPagesCreateRefusesWhatWindowConfigRefuses(t *testing.T) {
	a := newPageApp(t, "plugin:webview|create_webview_window")
	for options, want := range map[string]string{
		`{ label: 'x', imaginary: true }`:                                    "unknown field `imaginary`",
		`{ label: 'x', content_protected: true }`:                            "unknown field `content_protected`",
		`{ label: 'x', contentprotected: true }`:                             "unknown field",
		`{ label: 'x', contentProtected: 'true' }`:                           "contentProtected",
		`{ label: 'x', contentProtected: null }`:                             "contentProtected",
		`{ label: 'x', contentProtected: false, 'content-protected': true }`: "duplicate field `contentProtected`",
		`{ label: 'x', disableIpc: true }`:                                   "unknown field `disableIpc`",
		`{ label: 'x', backgroundThrottling: 'purple' }`:                     "unknown variant `purple`",
		`{ label: 'x', backgroundColor: 'purple' }`:                          "Invalid hex color",
		`{ label: 'x', maxWidth: -1 }`:                                       "non-negative",
		`{ label: 'not valid' }`:                                             "Window labels must only include",
		`{ label: '' }`:                                                      "Window labels must only include",
		`{ label: 'min' }`:                                                   "a window with label `min` already exists",
		`{ label: 'x', parent: 'gone' }`:                                     "window not found",
		`{ label: 'x', parent: '' }`:                                         "window not found",
		`null`:                                                               "options",
		`undefined`:                                                          "missing required key options",
	} {
		a.fails(pageMin, `await `+createCommand+`{ options: `+options+` });`, want)
	}
	a.fails(pageMin, `await window.__TAURI_INTERNALS__.invoke('plugin:window|create', { label: 'x', 'content-protected': 'yes' });`, "content-protected")
	if len(a.created) != 0 {
		t.Fatalf("created %+v", a.created)
	}

	for _, js := range []string{
		`await ` + createCommand + `{ options: { label: 'kebab', 'content-protected': true, 'skip-taskbar': true } });`,
		`await window.__TAURI_INTERNALS__.invoke('plugin:window|create', { label: 'flat', 'content-protected': true, 'skip-taskbar': true, disableIpc: true });`,
	} {
		a.must(pageMin, js)
		if o := a.created[len(a.created)-1]; !o.ContentProtected || !o.SkipTaskbar || o.DisableIPC != (o.Label == "flat") {
			t.Errorf("%s: %+v", js, o)
		}
		a.refused(pageNone, js)
	}
	if _, err := a.run(pageOff, `await `+createCommand+`{ options: { label: 'off' } });`); err == nil || len(a.created) != 2 {
		t.Fatalf("a page without IPC: %v, %d windows", err, len(a.created))
	}
}

func TestPagesCreateDefaultsLimitsAndParent(t *testing.T) {
	a := newPageApp(t, "plugin:webview|create_webview_window")
	create := func(js string) {
		t.Helper()
		a.must(pageMin, `await new Promise((ok, no) => {
		  const w = `+js+`;
		  w.once('tauri://created', ok); w.once('tauri://error', (e) => no(new Error(e.payload))); });`)
	}
	create(`new T.webviewWindow.WebviewWindow('plain')`)
	o := a.created[0]
	if o.Width != 800 || o.Height != 600 || o.Title != "Tauri App" || o.MaxWidth != nil || o.MaxHeight != nil || o.Parent != "" ||
		!o.Resizable || !o.IsVisible() || !o.HasDecorations() || !o.HasShadow() || !o.IsMaximizable() || !o.IsMinimizable() ||
		!o.IsClosable() || !o.IsFocusable() || !o.IsFocused() || !o.IsDragDropEnabled() || o.ContentProtected {
		t.Errorf("defaults: %+v", o)
	}
	create(`new T.webviewWindow.WebviewWindow('limited', { width: 500, maxWidth: 400.5, 'max-height': 300, minWidth: 10 })`)
	if o = a.created[1]; o.MaxWidth == nil || *o.MaxWidth != 400.5 || o.MaxHeight == nil || *o.MaxHeight != 300 || o.MinWidth != 10 {
		t.Errorf("limits: %+v", o)
	}
	// The label of the parent goes to the backend, whatever else the object has.
	create(`new T.webviewWindow.WebviewWindow('by-object', { parent: Object.assign(new T.window.Window('none'), { id: 'off' }) })`)
	create(`new T.webviewWindow.WebviewWindow('by-label', { parent: 'none' })`)
	if a.created[2].Parent != "none" || a.created[3].Parent != "none" {
		t.Errorf("parents = %q, %q", a.created[2].Parent, a.created[3].Parent)
	}
	got := a.must(pageMin, `return await new Promise((done) => {
	  const w = new T.webviewWindow.WebviewWindow('orphan', { parent: new T.window.Window('gone') });
	  w.once('tauri://created', () => done('created')); w.once('tauri://error', (e) => done(e.payload)); });`)
	if got != "window not found" || len(a.created) != 4 {
		t.Errorf("a missing parent: %v, %d windows", got, len(a.created))
	}
}

// Upstream's onCloseRequested, word for word but for the class of its event. It uses
// nothing of Gouri's.
const upstreamCloseRequested = `
  const invoke = window.__TAURI_INTERNALS__.invoke;
  const onCloseRequested = (label, kind, handler) => invoke('plugin:event|listen', {
    event: 'tauri://close-requested', target: { kind, label },
    handler: window.__TAURI_INTERNALS__.transformCallback(async () => {
      let prevented = false;
      await handler({ preventDefault: () => { prevented = true; } });
      if (!prevented) await invoke('plugin:window|destroy', { label });
    }) });`

func TestPagesCloseRequested(t *testing.T) {
	all := []string{"plugin:event|listen", "plugin:event|unlisten", "plugin:window|destroy", "plugin:window|close"}
	t.Run("refused", func(t *testing.T) {
		a := newPageApp(t, all...)
		// One after the other and at the same time: nobody is told that it worked.
		got := a.must(pageNone, `
		  const w = T.window.getCurrentWindow(), handler = (e) => e.preventDefault();
		  const out = [];
		  for (let i = 0; i < 2; i++) out.push(await w.onCloseRequested(handler).then(() => 'armed', () => 'refused'));
		  for (const r of await Promise.allSettled([w.onCloseRequested(handler), w.onCloseRequested(handler)])) out.push(r.status);
		  return out;`)
		if want := []any{"refused", "refused", "rejected", "rejected"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		if got := a.commands(pageNone); len(got) != 4 {
			t.Fatalf("commands = %v", got)
		}
		if err := a.CloseWindow(pageNone); err != nil || a.WindowExists(pageNone) {
			t.Fatalf("a window nobody watches stays open (%v)", err)
		}
	})
	t.Run("compat", func(t *testing.T) {
		a := newPageApp(t, all...)
		a.must(pageMin, `
		  window.keep = true;
		  window.stop = await T.window.getCurrentWindow().onCloseRequested((e) => { window.seen.push('asked'); if (window.keep) e.preventDefault(); });`)
		if got := a.commands(pageMin); !reflect.DeepEqual(got, []string{"plugin:event|listen"}) {
			t.Fatalf("commands = %v", got)
		}
		_ = a.CloseWindow(pageMin)
		a.must(pageMin, `await T.window.getCurrentWindow().close();`)
		a.want(pageMin, "asked", "asked")
		if !a.WindowExists(pageMin) {
			t.Fatal("closed although the page prevented it")
		}
		// The application's refusal holds, although the handler would allow it.
		a.veto = true
		a.must(pageMin, `window.keep = false; await T.window.getCurrentWindow().close();`)
		if a.must(pageMin, `await new Promise((r) => setTimeout(r, 20));`); !a.WindowExists(pageMin) {
			t.Fatal("closed although the application refused")
		}
		a.veto = false
		a.must(pageMin, `await T.window.getCurrentWindow().close(); await new Promise((r) => setTimeout(r, 20));`)
		if a.WindowExists(pageMin) {
			t.Fatal("still open")
		}
	})
	t.Run("upstream", func(t *testing.T) {
		for _, kind := range []string{"Window", "WebviewWindow"} {
			a := newPageApp(t, all...)
			a.must(pageMin, upstreamCloseRequested+`
			  await onCloseRequested('min', '`+kind+`', async (e) => { window.seen.push('asked'); if (window.seen.length < 2) e.preventDefault(); });
			  window.stop = await T.window.getCurrentWindow().onCloseRequested((e) => e.preventDefault());
			  await window.stop();`)
			_ = a.CloseWindow(pageMin)
			a.want(pageMin, "asked")
			if !a.WindowExists(pageMin) {
				t.Fatalf("%s: closed although the page prevented it", kind)
			}
			_ = a.CloseWindow(pageMin)
			if a.must(pageMin, `await new Promise((r) => setTimeout(r, 20));`); a.WindowExists(pageMin) {
				t.Fatalf("%s: still open", kind)
			}
		}
	})
	t.Run("others", func(t *testing.T) {
		a := newPageApp(t, all...)
		a.must(pageMin, `
		  await T.event.listen('tauri://close-requested', () => {});
		  await T.event.listen('tauri://close-requested', () => {}, { target: 'none' });
		  await T.event.listen('tauri://close-requested', () => {}, { target: { kind: 'Webview', label: 'none' } });
		  await new T.window.Window('other').onCloseRequested((e) => e.preventDefault());`)
		if _ = a.CloseWindow(pageNone); a.WindowExists(pageNone) {
			t.Fatal("a listener that is not for the window keeps it open")
		}
	})
}

func TestPagesMenuResources(t *testing.T) {
	menuCommands := []string{"new", "append", "insert", "remove", "remove_at", "items", "get", "text", "set_text", "is_enabled", "set_enabled", "is_checked", "popup", "set_as_app_menu"}
	granted := make([]string, len(menuCommands))
	for i, c := range menuCommands {
		granted[i] = "plugin:menu|" + c
	}
	a := newPageApp(t, append(granted, "plugin:webview|create_webview_window")...)
	a.policy.Rules[0].Windows = append(a.policy.Rules[0].Windows, "second")
	a.router.SetPolicy(a.policy)
	a.must(pageMin, `await `+createCommand+`{ options: { label: 'second' } });`)

	rids, _ := a.must(pageMin, `
	  window.item = await T.menu.MenuItem.new({ id: 'i', text: 'I', action: (id) => window.seen.push(id) });
	  window.check = await T.menu.CheckMenuItem.new({ id: 'c', text: 'C' });
	  window.sub = await T.menu.Submenu.new({ id: 's', text: 'S' });
	  window.menu = await T.menu.Menu.new({ id: 'm', items: [window.item, window.check, window.sub] });
	  return [window.menu.rid, window.item.rid, window.check.rid, window.sub.rid];`).([]any)
	js := fmt.Sprintf(`const [menu, item, check, sub] = [%v, %v, %v, %v]; const cmd = (c, a) => window.__TAURI_INTERNALS__.invoke('plugin:menu|' + c, a);`, rids...)

	calls := map[string]string{
		"append":          `{ rid: menu, kind: 'Menu', items: [] }`,
		"insert":          `{ rid: menu, kind: 'Menu', items: [], position: 0 }`,
		"remove":          `{ rid: menu, kind: 'Menu', item: [item, 'MenuItem'] }`,
		"remove_at":       `{ rid: menu, kind: 'Menu', position: 0 }`,
		"items":           `{ rid: menu, kind: 'Menu' }`,
		"get":             `{ rid: menu, kind: 'Menu', id: 'i' }`,
		"text":            `{ rid: item, kind: 'MenuItem' }`,
		"set_text":        `{ rid: item, kind: 'MenuItem', text: 'stolen' }`,
		"is_enabled":      `{ rid: item, kind: 'MenuItem' }`,
		"set_enabled":     `{ rid: item, kind: 'MenuItem', enabled: false }`,
		"is_checked":      `{ rid: check }`,
		"popup":           `{ rid: menu, kind: 'Menu' }`,
		"set_as_app_menu": `{ rid: menu }`,
		"new":             `{ kind: 'Menu', options: { items: [[item, 'MenuItem']] }, handler: '__CHANNEL__:1' }`,
	}
	for cmd, args := range calls {
		a.fails("second", js+`await cmd('`+cmd+`', `+args+`);`, "is invalid")
		a.refused(pageNone, js+`await cmd('`+cmd+`', `+args+`);`)
	}
	for args, want := range map[string]string{
		`'remove_at', { rid: menu, kind: 'Submenu', position: 0 }`:        "is invalid",
		`'remove_at', { rid: sub, kind: 'Menu', position: 0 }`:            "is invalid",
		`'remove_at', { rid: menu, kind: 'MenuItem', position: 0 }`:       "Unexpected menu kind",
		`'remove_at', { rid: menu, position: 0 }`:                         "Unexpected menu kind",
		`'remove_at', { rid: menu, kind: 'menu', position: 0 }`:           "unknown variant",
		`'remove_at', { id: 'm', kind: 'Menu', position: 0 }`:             "is invalid",
		`'remove_at', { rid: menu, kind: 'Menu', position: -1 }`:          "-1",
		`'insert', { rid: menu, kind: 'Menu', items: [], position: -1 }`:  "-1",
		`'items', { rid: item, kind: 'Menu' }`:                            "is invalid",
		`'text', { rid: item, kind: 'Check' }`:                            "is invalid",
		`'text', { id: 'i', kind: 'MenuItem' }`:                           "is invalid",
		`'text', { rid: menu, kind: 'Menu' }`:                             "Unexpected menu kind",
		`'is_enabled', { rid: item, kind: 'Predefined' }`:                 "Unexpected menu kind",
		`'is_checked', { rid: item }`:                                     "is invalid",
		`'set_as_app_menu', { rid: sub }`:                                 "is invalid",
		`'remove', { rid: menu, kind: 'Menu', item: [item, 'Check'] }`:    "is invalid",
		`'append', { rid: menu, kind: 'Menu', items: [[item, 'Check']] }`: "is invalid",
		`'append', { rid: menu, kind: 'Menu', items: [[item]] }`:          "length 1",
	} {
		a.fails(pageMin, js+`await cmd(`+args+`);`, want)
	}
	if got := a.menuItems("m"); len(got) != 3 || got[0].Text() != "I" || !got[0].IsEnabled() {
		t.Fatalf("the menu was changed: %d items", len(got))
	}

	// What a command returns is a new resource for the same item, and the action
	// channel of the item stays, whichever page it belongs to.
	got := a.must(pageMin, `
	  const removed = await window.menu.removeAt(0);
	  const found = await window.menu.get('c');
	  const [first] = await window.menu.items();
	  await removed.setText('again');
	  const old = await window.item.text();
	  await window.menu.append(removed);
	  return [removed.rid !== window.item.rid, removed.id, removed.kind, old, found.rid !== window.check.rid, first.rid !== found.rid, await first.isChecked(), await window.menu.removeAt(9)];`)
	if want := []any{true, "i", "MenuItem", "again", true, true, false, nil}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	a.click("m", "i")
	a.want(pageMin, "i")
	a.must("second", `await T.menu.Menu.new({ id: 'other', items: [{ id: 'i', text: 'I', action: (id) => window.seen.push(id) }] });`)
	a.click("m", "i")
	a.want(pageMin, "i")
	a.want("second", "i")
	if m, ok := a.menu.MenuByID("other"); !ok || len(m.Items()) != 1 {
		t.Fatal("Go code does not find the menu")
	}
}

func TestPagesMenuImages(t *testing.T) {
	a := newPageApp(t, "plugin:menu|new")
	got := a.must(pageMin, `
	  const sent = [];
	  window.__GOURI_INTERNALS__.invoke = async (cmd, args) => { sent.push(JSON.parse(JSON.stringify(args))); return [1, 'x']; };
	  const image = { get rid() { return 7; }, other: 1 }, raw = { rgba: [0], width: 1, height: 1 };
	  const about = { item: { About: { name: 'N', icon: image } } };
	  await T.menu.IconMenuItem.new({ text: 'a', icon: image });
	  await T.menu.PredefinedMenuItem.new(about);
	  await new T.menu.Menu(1, 'm').append([
	    { text: 'b', icon: image }, { text: 'c', icon: 'Add' }, { text: 'd', icon: raw },
	    { text: 'e', items: [about, { item: 'Quit' }, { text: 'f', icon: image }] } ]);
	  const strip = (o) => { delete o.handler; return o; };
	  return [strip(sent[0].options), strip(sent[1].options), sent[2].items, about.item.About.icon === image];`)
	b, _ := json.Marshal(got)
	aboutJSON := `{"item":{"About":{"icon":7,"name":"N"}}}`
	if want := `[{"icon":7,"text":"a"},` + aboutJSON + `,[{"icon":7,"text":"b"},{"icon":"Add","text":"c"},` +
		`{"icon":{"height":1,"rgba":[0],"width":1},"text":"d"},{"items":[` + aboutJSON + `,{"item":"Quit"},{"icon":7,"text":"f"}],"text":"e"}],true]`; string(b) != want {
		t.Fatalf("got  %s\nwant %s", b, want)
	}
}

func TestPagesEventNamesAndTargets(t *testing.T) {
	a := newPageApp(t, "plugin:event|listen", "plugin:event|emit", "plugin:event|emit_to")
	a.must(pageMin, `await T.event.listen('x', (e) => window.seen.push(e.payload));`)
	const cmd = `const cmd = (c, a) => window.__TAURI_INTERNALS__.invoke('plugin:event|' + c, a);`
	for _, name := range []string{`' x '`, `'x '`, `''`, `' '`, `'x y'`} {
		a.fails(pageMin, cmd+`await cmd('emit', { event: `+name+` });`, "vent")
		a.fails(pageMin, cmd+`await cmd('emit_to', { event: `+name+`, target: { kind: 'Any' } });`, "vent")
		a.fails(pageMin, cmd+`await cmd('listen', { event: `+name+`, target: { kind: 'Any' }, handler: 1 });`, "vent")
	}
	for _, target := range []string{`undefined`, `null`, `1`, `true`, `[]`, `['min']`, `{}`, `{ label: 'min' }`, `{ kind: 'Nowhere', label: 'min' }`, `{ kind: 'Window' }`, `{ kind: 'Window', label: 1 }`} {
		a.fails(pageMin, cmd+`await cmd('emit_to', { event: 'x', payload: 'lost', target: `+target+` });`, "target")
	}
	a.want(pageMin)
	// The forms earlier versions sent.
	a.must(pageMin, cmd+`
	  await cmd('emit_to', { event: 'x', payload: 1, target: '', label: '' });
	  await cmd('emit_to', { event: 'x', payload: 2, target: '*' });
	  await cmd('emit_to', { event: 'x', payload: 3, target: 'min', label: 'min' });
	  await cmd('emit_to', { event: 'x', payload: 4, label: 'min' });
	  await cmd('emit_to', { event: 'x', payload: 5, target: { kind: 'Any' } });`)
	a.want(pageMin, 1.0, 2.0, 3.0, 4.0, 5.0)
	a.refused(pageNone, cmd+`await cmd('emit_to', { event: 'x', payload: 6, target: { kind: 'Any' } });`)
}

func TestPagesPathErrors(t *testing.T) {
	a := newPageApp(t, "plugin:path|normalize", "plugin:path|dirname", "plugin:path|basename", "plugin:path|extname", "plugin:path|join", "plugin:path|resolve", "plugin:path|is_absolute")
	for js, want := range map[string]string{
		`T.path.dirname('/')`:    "path does not have a parent",
		`T.path.basename('/')`:   "path does not have a basename",
		`T.path.extname('name')`: "path does not have an extension",
	} {
		if _, err := a.run(pageMin, `await `+js+`;`); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %q", js, err, want)
		}
	}
	for _, c := range []string{"normalize", "dirname", "basename", "extname", "is_absolute"} {
		a.fails(pageMin, `await window.__TAURI_INTERNALS__.invoke('plugin:path|`+c+`', {});`, "missing required key path")
	}
	for _, c := range []string{"join", "resolve"} {
		a.fails(pageMin, `await window.__TAURI_INTERNALS__.invoke('plugin:path|`+c+`', {});`, "missing required key paths")
	}
}

// A menu of the application is not a resource of any page.
func TestPagesDoNotReachMenusOfTheApplication(t *testing.T) {
	a := newPageApp(t, "plugin:menu|items")
	m := menu.New(menu.MenuOptions{ID: "app"})
	a.menu.RegisterMenu(m)
	a.fails(pageMin, fmt.Sprintf(`await new T.menu.Menu(%d, 'app').items();`, m.RID()), "is invalid")
}
