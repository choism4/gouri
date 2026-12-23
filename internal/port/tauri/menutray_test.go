// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/trayicon"
)

func goroutineID() string {
	var b [64]byte
	fields := bytes.Fields(b[:runtime.Stack(b[:], false)])
	return string(fields[1])
}

// mainThread is a main thread that keeps the contract of the runtime: at once for a caller that is there,
// else queued; an error after the end, and of what is queued at the end only the releases run. The rest of
// the handle is that of the shared fake.
type mainThread struct {
	rt.RuntimeHandle
	id string

	mu    sync.Mutex
	wake  *sync.Cond
	queue []queued
	held  bool
	ended bool
	gone  chan struct{}
}

type queued struct {
	f       func()
	release bool // runs at the end too
}

func newMainThread(t testing.TB) *mainThread {
	m := &mainThread{gone: make(chan struct{})}
	m.wake = sync.NewCond(&m.mu)
	id := make(chan string)
	go func() {
		runtime.LockOSThread() // native menus belong to a thread
		id <- goroutineID()
		defer close(m.gone)
		m.mu.Lock()
		defer m.mu.Unlock()
		for {
			for !m.ended && (m.held || len(m.queue) == 0) {
				m.wake.Wait()
			}
			if len(m.queue) == 0 {
				return
			}
			next, ended := m.queue[0], m.ended
			m.queue = m.queue[1:]
			m.mu.Unlock()
			if next.release || !ended {
				next.f()
			}
			m.mu.Lock()
		}
	}()
	m.id = <-id
	t.Cleanup(m.end)
	return m
}

func (m *mainThread) here() bool { return goroutineID() == m.id }

func (m *mainThread) RunOnMainThread(f func()) error {
	if m.here() {
		m.mu.Lock()
		ended := m.ended
		m.mu.Unlock()
		if ended {
			return rt.FailedToSendMessageError{}
		}
		f()
		return nil
	}
	return m.post(queued{f: f})
}

func (m *mainThread) ReleaseOnMainThread(release func()) error {
	if m.here() {
		release()
		return nil
	}
	return m.post(queued{release, true})
}

func (m *mainThread) post(q queued) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ended {
		return rt.FailedToSendMessageError{}
	}
	m.queue = append(m.queue, q)
	m.wake.Broadcast()
	return nil
}

func (m *mainThread) CursorPosition() (p dpi.PhysicalPositionF64, err error) {
	answered := make(chan struct{})
	if err := m.RunOnMainThread(func() { close(answered) }); err != nil {
		return p, err
	}
	select {
	case <-answered:
		return p, nil
	case <-m.gone:
	}
	select {
	case <-answered:
		return p, nil
	default:
		return p, rt.FailedToReceiveMessageError{}
	}
}

// settle waits until what is queued has run, also at the end.
func (m *mainThread) settle() {
	if m.RunOnMainThread(func() {}) == nil {
		m.do(func() {})
	} else {
		<-m.gone
	}
}

// do runs f there and waits.
func (m *mainThread) do(f func()) {
	if m.here() {
		f()
		return
	}
	done := make(chan struct{})
	if err := m.RunOnMainThread(func() { defer close(done); f() }); err != nil {
		panic(err)
	}
	<-done
}

// hold stops the queue, or lets it go on.
func (m *mainThread) hold(held bool) {
	m.mu.Lock()
	m.held = held
	m.wake.Broadcast()
	m.mu.Unlock()
}

func (m *mainThread) end() {
	m.mu.Lock()
	m.ended = true
	m.wake.Broadcast()
	m.mu.Unlock()
	if !m.here() {
		<-m.gone
	}
}

// menuLoop is the shared fake with main as its main thread. Its own loop does not run.
type menuLoop struct {
	rt.Runtime
	main *mainThread
}

func (l menuLoop) Handle() rt.RuntimeHandle { return l.main }

type menuFactory struct {
	runtimetest.Fake
	main *mainThread
}

func (f *menuFactory) New(args rt.RuntimeInitArgs) (rt.Runtime, error) {
	loop, err := f.Fake.New(args)
	if err == nil {
		f.main.RuntimeHandle = loop.Handle()
	}
	return menuLoop{loop, f.main}, err
}

// buildOn builds an application with these plugins on main.
func buildOn(t testing.TB, main *mainThread, window string, plugins ...func() (*Plugin, error)) *App {
	t.Helper()
	b := fakeBuilder()
	o := b.owner.Load()
	o.factory, o.core = &menuFactory{main: main}, plugins
	var app *App
	var err error
	main.do(func() {
		app, err = b.Build(&Context{PackageInfo: tauriutils.PackageInfo{Name: "test", Version: "0.1.0"}})
		if err == nil && window != "" {
			_, err = configuredMock(app, &tauriutils.WindowConfig{Label: window})
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return app
}

// evals records the scripts of a webview.
type evals struct {
	rt.WebviewDispatch
	mu      sync.Mutex
	scripts []string
}

func (e *evals) EvalScript(script string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.scripts = append(e.scripts, script)
	return nil
}

func (e *evals) take() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.scripts
	e.scripts = nil
	return s
}

// menuApp is an application with the plugins menu and tray, a window "main", a main thread and headless
// menus and tray icons.
type menuApp struct {
	t     testing.TB
	app   *App
	view  *Webview
	main  *mainThread
	menus *headless
	evals *evals
	rids  []resources.ResourceId
}

func newMenuApp(t testing.TB, os muda.TargetOS) *menuApp {
	t.Helper()
	s := &menuApp{t: t, main: newMainThread(t), evals: &evals{}}
	app := buildOn(t, s.main, "main", menuPlugin, trayPlugin)
	s.app, s.view = app, app.GetWebview("main")
	s.evals.WebviewDispatch = s.view.detached.Dispatcher
	s.view.detached.Dispatcher = s.evals
	s.menus = &headless{t: t, os: os, onMain: s.main.here}
	var system menuSystem = s.menus
	if os == muda.TargetOSMacOS {
		system = headlessMacos{s.menus}
	}
	Manage(app, menuSystemState{system})
	Manage(app, traySystemState{headlessTrays{s.menus}})
	return s
}

// end releases what the application and its tables own. No native object may be left.
func (s *menuApp) end() {
	s.t.Helper()
	s.app.CleanupBeforeExit()
	s.main.settle()
	s.menus.mu.Lock()
	defer s.menus.mu.Unlock()
	if len(s.menus.open) != 0 {
		s.t.Errorf("not released: %v", s.menus.open)
	}
}

// invoke runs a command, at once where the caller is if it is not an async one, and returns the answer.
func (s *menuApp) invoke(line, arguments string) (ipc.InvokeResponse, bool) {
	plugin, name, _ := strings.Cut(line, "|")
	commands := map[string]map[string]command{"menu": menuCommands, "tray": trayCommands}[plugin]
	answer := make(chan ipc.InvokeResponse, 1)
	responder := func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) { answer <- r }
	known := commandHandler(commands)(ipc.Invoke{
		Message:  ipc.NewInvokeMessage(s.view, name, ipc.NewInvokeBodyJSON(json.RawMessage(arguments)), nil),
		Resolver: ipc.NewInvokeResolver(s.view, responder, name, 0, 1),
	})
	if !known {
		return ipc.InvokeResponse{}, false
	}
	return <-answer, true
}

// replay prints what the recorder in testdata/menutray prints.
type replay struct {
	*menuApp
	out strings.Builder
	// missing is true if the last command needs what is not translated yet.
	missing bool
}

// flush waits until the main thread has done what is queued and takes over the native calls.
func (r *replay) flush() {
	r.main.do(func() {})
	r.out.WriteString(r.menus.take())
}

func (r *replay) println(format string, args ...any) {
	r.flush()
	fmt.Fprintf(&r.out, format+"\n", args...)
}

func (r *replay) result(what string, err error) {
	if err != nil {
		r.println("  %s error %q", what, err.Error())
	} else {
		r.println("  %s ok", what)
	}
}

func (r *replay) must(err error) {
	if err != nil {
		r.t.Helper()
		r.t.Error(err)
	}
}

func (r *replay) arguments(v any) any {
	switch v := v.(type) {
	case string:
		if n, ok := strings.CutPrefix(v, "$"); ok {
			i, err := strconv.Atoi(n)
			if err != nil || i > len(r.rids) {
				r.t.Fatalf("there is no %s yet", v)
			}
			return r.rids[i-1]
		}
	case []any:
		for i := range v {
			v[i] = r.arguments(v[i])
		}
	case map[string]any:
		for k := range v {
			v[k] = r.arguments(v[k])
		}
	}
	return v
}

func (r *replay) answer(v any) any {
	switch v := v.(type) {
	case json.Number:
		n, err := strconv.ParseUint(v.String(), 10, 32)
		if err != nil {
			r.t.Fatal(err)
		}
		i := slices.Index(r.rids, resources.ResourceId(n))
		if i < 0 {
			i = len(r.rids)
			r.rids = append(r.rids, resources.ResourceId(n))
		}
		return fmt.Sprint("$", i+1)
	case []any:
		for i := range v {
			v[i] = r.answer(v[i])
		}
	}
	return v
}

func decodeNumbers(t testing.TB, text string) (v any) {
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		t.Fatal(err, text)
	}
	return v
}

func encode(t testing.TB, v any) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(b.String())
}

func (r *replay) command(command, arguments string) {
	args := r.arguments(decodeNumbers(r.t, arguments)).(map[string]any)
	var response ipc.InvokeResponse
	switch command {
	case "resources|close":
		scopes := resources.ScopeTables{
			Webview: r.view.ResourcesTable(), Window: r.view.Window().ResourcesTable(), App: r.app.ResourcesTable(),
		}
		if err := resources.Close(scopes, args["rid"].(resources.ResourceId)); err != nil {
			response = ipc.InvokeResponse{IsErr: true, Err: ipc.InvokeErrorFromError(err)}
		}
	case "image|new":
		var img struct {
			RGBA          []uint16
			Width, Height uint32
		}
		if err := json.Unmarshal([]byte(arguments), &img); err != nil {
			r.t.Fatal(err)
		}
		rgba := make([]byte, len(img.RGBA))
		for i, v := range img.RGBA {
			rgba[i] = byte(v)
		}
		i := image.NewOwned(rgba, img.Width, img.Height)
		response.Ok = ipc.NewInvokeResponseBodyJSON(fmt.Sprint(r.view.ResourcesTable().Add(&i)))
	default:
		var ok bool
		if response, ok = r.invoke(command, encode(r.t, args)); !ok {
			r.t.Fatalf("%s: there is no such command", command)
		}
	}
	if response.IsErr {
		text := string(response.Err.Value)
		if strings.Contains(text, MissingSliceError{"window/mod.rs set_menu"}.Error()) {
			r.missing = true
			return
		}
		for i, rid := range r.rids {
			text = strings.ReplaceAll(text, fmt.Sprintf("resource id %d ", rid), fmt.Sprintf("resource id $%d ", i+1))
		}
		r.println("  error %s", text)
		return
	}
	text := response.Ok.JSON
	if text == "" {
		text = "null"
	}
	r.println("  ok %s", encode(r.t, r.answer(decodeNumbers(r.t, text))))
}

func seed(n byte) image.Image { return image.NewOwned([]byte{n, 0, 0, 255}, 1, 1) }

func ref[T any](v T) *T { return &v }

func kindText(item MenuItemKind) string {
	kind := "?"
	switch item.item.(type) {
	case *MenuItem:
		kind = "MenuItem"
	case *Submenu:
		kind = "Submenu"
	case *PredefinedMenuItem:
		kind = "Predefined"
	case *CheckMenuItem:
		kind = "Check"
	case *IconMenuItem:
		kind = "Icon"
	}
	return fmt.Sprintf("%s %q", kind, item.ID())
}

func (r *replay) kinds(items []MenuItemKind, err error) {
	r.must(err)
	var texts []string
	for _, item := range items {
		texts = append(texts, kindText(item))
	}
	r.println("  items %s", strings.Join(texts, ", "))
	for _, item := range items {
		item.Close()
	}
}

func (r *replay) found(what string, item MenuItemKind, ok bool, err error) {
	r.must(err)
	var text *string
	if ok {
		text = ref(kindText(item))
	}
	r.println("  %s %s", what, optionText(text))
	item.Close()
}

type predefinedBuilder[B any] interface {
	Separator() B
	Copy() B
	Cut() B
	Paste() B
	SelectAll() B
	Undo() B
	Redo() B
	Minimize() B
	Maximize() B
	Fullscreen() B
	Hide() B
	HideOthers() B
	ShowAll() B
	CloseWindow() B
	Quit() B
	About(*AboutMetadata) B
	Services() B
	BringAllToFront() B
}

func allPredefined[B predefinedBuilder[B]](b B) B {
	return b.Separator().Copy().Cut().Paste().SelectAll().Undo().Redo().Minimize().Maximize().Fullscreen().Hide().HideOthers().
		ShowAll().CloseWindow().Quit().About(nil).Services().BringAllToFront()
}

func fullAbout() *AboutMetadata {
	return &AboutMetadata{
		Name: ref("n"), Version: ref("1"), ShortVersion: ref("s"), Authors: []string{"a", "b"}, Comments: ref("c"),
		Copyright: ref("(c)"), License: ref("l"), Website: ref("w"), WebsiteLabel: ref("wl"), Credits: ref("cr"), Icon: ref(seed(9)),
	}
}

type closer interface{ Close() }

// built prints the result and closes what was built.
func built[T interface {
	comparable
	closer
}](r *replay, what string, item T, err error) {
	r.result(what, err)
	var none T
	if item != none {
		item.Close()
	}
}

// made fails if there is an error.
func made[T any](r *replay) func(T, error) T {
	return func(v T, err error) T {
		r.t.Helper()
		r.must(err)
		return v
	}
}

// api is the function of the same name in the recorder, with a Close where Rust drops.
func (r *replay) api(name string) {
	app := r.app
	menuOption := func(m *Menu) string {
		if m == nil {
			return "None"
		}
		r.flush() // what is queued for the main thread can own it as well
		defer m.Close()
		return optionText(ref(m.ID()))
	}
	switch name {
	case "menu builder":
		extra := made[*MenuItem](r)(NewMenuItemBuilder("extra").ID("x").Enabled(false).Accelerator("CmdOrCtrl+Shift+X").Build(app))
		menu, err := allPredefined(NewMenuBuilder(app).ID("m").Text("t", "T").Check("c", "C")).Icon("i", "I", seed(1)).
			NativeIcon("n", "N", NativeIconFolder).Item(extra).Items(extra).Build()
		r.result("build", err)
		r.println("  id %q", menu.ID())
		r.kinds(menu.Items())
		menu.Close()
		extra.Close()
	case "submenu builder":
		menu, err := NewSubmenuBuilderWithID(app, "s", "S").Enabled(false).SubmenuIcon(seed(2)).CopyWithText("copy").CutWithText("cut").
			PasteWithText("paste").SelectAllWithText("select all").UndoWithText("undo").RedoWithText("redo").MinimizeWithText("minimize").
			MaximizeWithText("maximize").FullscreenWithText("fullscreen").HideWithText("hide").HideOthersWithText("hide others").
			ShowAllWithText("show all").CloseWindowWithText("close window").QuitWithText("quit").AboutWithText("about", fullAbout()).
			ServicesWithText("services").BringAllToFrontWithText("front").Build()
		r.result("build", err)
		r.kinds(menu.Items())
		menu.Close()
		menu, err = NewSubmenuBuilder(app, "S").ID("s2").SubmenuNativeIcon(NativeIconAdd).Build()
		built(r, "native", menu, err)
		menu, err = NewSubmenuBuilderWithID(app, "s3", "S").SubmenuIcon(image.NewOwned([]byte{1}, 1, 1)).Build()
		built(r, "bad icon", menu, err)
	case "item builders":
		a, err := NewMenuItemBuilderWithID("a", "A").Build(app)
		r.result("item", err)
		c, err := NewCheckMenuItemBuilderWithID("c", "C").Checked(false).Enabled(false).Accelerator("Alt+F4").Build(app)
		r.result("check", err)
		c2, err := NewCheckMenuItemBuilder("C").ID("c2").Build(app)
		r.result("check default", err)
		i, err := NewIconMenuItemBuilderWithID("i", "I").Icon(seed(3)).Accelerator("nonsense").Build(app)
		r.result("icon", err)
		i2, err := NewIconMenuItemBuilder("I").ID("i2").Icon(seed(3)).NativeIcon(NativeIconRemove).Accelerator("F5").Build(app)
		r.result("icon then native", err)
		i3, err := NewIconMenuItemBuilderWithID("i3", "I").NativeIcon(NativeIconRemove).Icon(seed(3)).Enabled(false).Build(app)
		r.result("native then icon", err)
		i4, err := NewIconMenuItemBuilderWithID("i4", "I").Build(app)
		r.result("no icon", err)
		off, err := NewSubmenuBuilderWithID(app, "s", "S").Enabled(false).Build()
		r.result("submenu off", err)
		on, err := NewSubmenuBuilderWithID(app, "s2", "S").Build()
		r.result("submenu", err)
		items := []IsMenuItem{a, c, c2, i, i2, i3, i4, off, on}
		menu, err := NewMenuWithIDAndItems(app, "m", items...)
		built(r, "menu", menu, err)
		r.println("  end")
		for _, item := range slices.Backward(items) {
			item.Close()
		}
	case "menu methods":
		r.menuMethods()
	case "clones":
		a := made[*MenuItem](r)(NewMenuItemWithID(app, "a", "A", true, nil))
		menu := made[*Menu](r)(NewMenuWithIDAndItems(app, "m", a))
		clone := menu.Clone()
		a.Close()
		r.println("  item dropped")
		menu.Close()
		r.println("  menu dropped")
		clone.Close()
		r.println("  clone dropped")
	case "application menu":
		first := made[*Menu](r)(NewMenuWithID(app, "first"))
		second := made[*Menu](r)(NewMenuWithID(app, "second"))
		r.println("  before %s", menuOption(app.Menu()))
		old, err := app.SetMenu(first)
		first.Close()
		r.must(err)
		r.println("  set %s", menuOption(old))
		r.println("  now %s", menuOption(app.Menu()))
		old, err = app.SetMenu(second)
		second.Close()
		r.must(err)
		r.println("  set %s", menuOption(old))
		r.result("hide", app.HideMenu())
		r.result("show", app.ShowMenu())
		for range 2 {
			old, err = app.RemoveMenu()
			r.must(err)
			r.println("  remove %s", menuOption(old))
		}
	case "default menu":
		menu := made[*Menu](r)(DefaultMenu(app.AppHandle()))
		items, err := menu.Items()
		r.must(err)
		for _, item := range items {
			submenu, ok := item.AsSubmenu()
			if !ok {
				r.t.Fatal(kindText(item))
			}
			text, err := submenu.Text()
			r.must(err)
			r.println("  %s %q", kindText(item), text)
			r.kinds(submenu.Items())
			item.Close()
		}
		old, err := app.SetMenu(menu)
		r.must(err)
		if old != nil {
			r.t.Error("there was a menu")
		}
		menu.Close()
		old, err = app.RemoveMenu()
		r.must(err)
		old.Close()
	case "tray":
		r.trays()
	case "events":
		position := dpi.PhysicalPositionF64{X: 1.5, Y: -2}
		rect := trayicon.Rect{Position: dpi.PhysicalPositionF64{X: 3.7, Y: -4.7}, Size: dpi.PhysicalSize{Width: 5, Height: 6}}
		for _, e := range []trayicon.TrayIconEvent{
			{Kind: trayicon.TrayIconEventClick, Button: MouseButtonLeft, ButtonState: MouseButtonStateUp},
			{Kind: trayicon.TrayIconEventClick, Button: MouseButtonRight, ButtonState: MouseButtonStateDown},
			{Kind: trayicon.TrayIconEventDoubleClick, Button: MouseButtonMiddle},
			{Kind: trayicon.TrayIconEventEnter}, {Kind: trayicon.TrayIconEventMove}, {Kind: trayicon.TrayIconEventLeave},
		} {
			e.Id, e.Position, e.Rect = trayicon.NewTrayIconId("t"), position, rect
			text, err := json.Marshal(TrayIconEvent{}.fromNative(e))
			r.must(err)
			r.println("  %s", text)
		}
	default:
		r.t.Fatal("api ", name)
	}
	r.flush()
}

func (r *replay) menuMethods() {
	app := r.app
	a := made[*MenuItem](r)(NewMenuItemWithID(app, "a", "A", true, nil))
	b := made[*CheckMenuItem](r)(NewCheckMenuItemWithID(app, "b", "B", true, true, ref("Ctrl+B")))
	c := made[*IconMenuItem](r)(NewIconMenuItemWithIDAndNativeIcon(app, "c", "C", true, ref(NativeIconHome), nil))
	d := made[*PredefinedMenuItem](r)(NewSeparator(app))
	menu := made[*Menu](r)(NewMenuWithIDAndItems(app, "m", a))
	r.result("append", menu.AppendItems(b, c))
	r.result("prepend", menu.PrependItems(c, d))
	r.result("insert", menu.InsertItems([]IsMenuItem{a, b}, 1))
	r.kinds(menu.Items())
	item, ok := menu.Get("b")
	r.found("get", item, ok, nil)
	item, ok = menu.Get("z")
	r.found("get nothing", item, ok, nil)
	item, ok, err := menu.RemoveAt(0)
	r.found("remove_at", item, ok, err)
	item, ok, err = menu.RemoveAt(99)
	r.found("remove_at nothing", item, ok, err)
	r.result("remove", menu.Remove(a))
	r.result("remove", menu.Remove(a))
	r.result("remove again", menu.Remove(a))
	sub := made[*Submenu](r)(NewSubmenuWithID(app, "s", "S", true))
	err = sub.Append(sub)
	sub.Close()
	r.result("into itself", err)
	text := made[string](r)
	r.println("  text %q %q %q %q", text(a.Text()), text(b.Text()), text(c.Text()), text(d.Text()))
	r.println("  enabled %v checked %v", made[bool](r)(a.IsEnabled()), made[bool](r)(b.IsChecked()))
	r.result("icon", c.SetIcon(ref(seed(4))))
	r.result("bad icon", c.SetIcon(ref(image.NewOwned([]byte{1, 2, 3}, 1, 1))))
	r.result("no native icon", c.SetNativeIcon(nil))
	r.println("  end")
	for _, x := range []closer{menu, d, c, b, a} {
		x.Close()
	}
}

func (r *replay) trays() {
	app := r.app
	found := func(id string) bool {
		t := app.TrayByID(id)
		t.Close()
		return t != nil
	}
	remove := func(id string) {
		t := app.RemoveTrayByID(id)
		r.println("  removed %v", t != nil)
		t.Close()
	}
	menu := made[*Menu](r)(NewMenuWithID(app, "m"))
	tray := made[*TrayIcon](r)(NewTrayIconBuilderWithID("t").Menu(menu).Icon(seed(5)).Tooltip("tip").Title("title").TempDirPath("dir").
		IconAsTemplate(true).ShowMenuOnLeftClick(false).OnMenuEvent(func(*AppHandle, MenuEvent) {}).
		OnTrayIconEvent(func(*TrayIcon, TrayIconEvent) {}).Build(app))
	menu.Close()
	r.println("  id %q found %v %v", tray.ID(), found("t"), found("u"))
	rect, err := json.Marshal(made[*rt.Rect](r)(tray.Rect()))
	r.must(err)
	r.println("  rect %s", rect)
	r.result("menu", tray.SetMenu(nil))
	r.result("tooltip", tray.SetTooltip(nil))
	r.result("bad icon", tray.SetIcon(ref(image.NewOwned([]byte{1, 2, 3}, 1, 1))))
	r.result("icon", tray.SetIcon(nil))
	tray.Close()
	r.println("  dropped")
	remove("t")
	remove("t")
	tray, err = NewTrayIconBuilderWithID("v").Icon(image.NewOwned([]byte{1, 2, 3, 4}, 1, 2)).Build(app)
	built(r, "bad icon", tray, err)
	made[*TrayIcon](r)(NewTrayIconBuilderWithID("w").MenuOnLeftClick(false).Build(app)).Close()
	r.println("  dropped")
	r.println("  there %v", found("w"))
}

// The numbers of native menus and the ids that muda makes up count on through the recording.
var countedName = regexp.MustCompile(`#\d+|"\d+(-\d+)?"`)

func normalised(text string) string {
	seen := map[string]string{}
	return countedName.ReplaceAllStringFunc(text, func(name string) string {
		if _, ok := seen[name]; !ok {
			seen[name] = fmt.Sprintf("%c<%d>", name[0], len(seen))
		}
		return seen[name]
	})
}

// noSuchFile is the text of std::io::Error on this system.
func noSuchFile(t testing.TB) string {
	var errno syscall.Errno
	if _, err := os.Stat("no such file"); !errors.As(err, &errno) {
		t.Fatal(err)
	}
	text := errno.Error()
	return fmt.Sprintf("%s%s (os error %d)", strings.ToUpper(text[:1]), text[1:], int(errno))
}

// setsAppMenu says if the scenario needs the macOS branch of src/app.rs, which is chosen when compiling.
func setsAppMenu(text string) bool {
	return strings.Contains(text, "set_as_") || strings.Contains(text, "api application menu") || strings.Contains(text, "api default menu")
}

// TestMenuTrayRecording compares every command and the functions without a command with the recording of
// the published crate; see testdata/menutray/README.md.
func TestMenuTrayRecording(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	recording, err := os.ReadFile("testdata/menutray/recording.txt")
	if err != nil {
		t.Fatal(err)
	}
	scenarios := strings.Split("\n"+string(recording), "\nscenario ")[1:]
	if len(scenarios) != 29 {
		t.Fatal(len(scenarios), " scenarios")
	}
	for _, where := range []string{"main thread", "other thread"} {
		lines, skipped, missing := 0, 0, 0
		for _, text := range scenarios {
			name, want, _ := strings.Cut(strings.TrimSuffix(text, "\n"), "\n")
			if setsAppMenu(want) && runtime.GOOS != "darwin" {
				skipped++
				continue
			}
			t.Run(where+"/"+name, func(t *testing.T) {
				want = strings.ReplaceAll(want, "No such file or directory (os error 2)", noSuchFile(t))
				r := &replay{menuApp: newMenuApp(t, muda.TargetOSMacOS)}
				for _, line := range strings.Split(want, "\n") {
					if strings.HasPrefix(line, " ") {
						if r.missing {
							r.println("%s", line)
							missing++
						}
						continue
					}
					r.missing = false
					r.println("%s", line)
					step := func() { r.api(strings.TrimPrefix(line, "api ")) }
					if !strings.HasPrefix(line, "api ") {
						command, arguments, _ := strings.Cut(line, " ")
						step = func() { r.command(command, arguments) }
					}
					_, name, _ := strings.Cut(strings.Fields(line)[0], "|")
					if where == "main thread" && !menuCommands[name].async { // that one never runs there
						r.main.do(step)
					} else {
						step()
					}
				}
				r.flush()
				got, want := strings.Split(normalised(strings.TrimSuffix(r.out.String(), "\n")), "\n"), strings.Split(normalised(want), "\n")
				for i := range max(len(got), len(want)) {
					var g, w string
					if i < len(got) {
						g = got[i]
					}
					if i < len(want) {
						w = want[i]
					}
					if g != w {
						t.Fatalf("line %d of %d\n got %s\nwant %s\nafter\n%s", i, len(want), g, w, strings.Join(want[max(0, i-3):i], "\n"))
					}
				}
				lines += len(want)
				r.end()
			})
		}
		// The missing ones are answers of set_as_window_menu, which needs src/window/mod.rs.
		if missing > 3 {
			t.Errorf("%s: %d lines need a slice that is missing", where, missing)
		}
		t.Logf("%s: %d lines are the same, %d not compared, %d scenarios left out", where, lines-missing, missing, skipped)
	}
}
