// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build windows || (darwin && !ios)

// Command menu-adapter takes the public menu package through real windows and real keys. Without a
// build tag it uses the backend of today, with gouri_port the menus of the port. README.md says more.
package main

import (
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/plugin/menu"
)

// application is what the scenario needs of either backend.
type application struct {
	create func(label, title, url string) (closeWindow func() error, err error)
	run    func() error
	quit   func()
	main   func(func()) // runs on the main thread and waits
}

var withTray = flag.Bool("tray", true, "also use a tray icon, which the mouse has to reach")

var menuKeys = flag.Bool("menu-keys", true, "report the item whose key is pressed in the page (only with the port)")

// These two find out who keeps the foreground after a program has ended.
var (
	onlyFront   = flag.Bool("front", false, "only say which window is in front")
	alwaysPress = flag.Bool("escape", false, "press Escape at the end also if the context menu has closed by itself")
)

func init() { runtime.LockOSThread() }

const page = `<!doctype html><title>p</title><body tabindex=0>menu<script>
const tell = p => fetch(p, {method: 'POST'});
addEventListener('keydown', e => { if (e.key.toLowerCase() === 'k') tell('/key') });
document.body.focus();
tell('/ready');
</script>`

// log has what happened since the last look at it.
type log struct {
	sync.Mutex
	lines []string
	ready int
	bad   bool
}

func (l *log) add(line string) { l.Lock(); defer l.Unlock(); l.lines = append(l.lines, line) }

// settle waits until nothing new has come for a while.
func (l *log) settle() []string {
	last, since := -1, time.Now()
	for time.Since(since) < 700*time.Millisecond {
		time.Sleep(20 * time.Millisecond)
		l.Lock()
		if n := len(l.lines); n != last {
			last, since = n, time.Now()
		}
		l.Unlock()
	}
	l.Lock()
	defer l.Unlock()
	lines := l.lines
	l.lines = nil
	return lines
}

func (l *log) expect(step string, want ...string) {
	got := l.settle()
	result := "ok"
	if !slices.Equal(got, want) {
		result, l.bad = fmt.Sprintf("WRONG, want [%s]", strings.Join(want, ", ")), true
	}
	fmt.Printf("%s: [%s] %s\n", step, strings.Join(got, ", "), result)
}

func (l *log) check(step string, err error) {
	if err != nil {
		l.bad = true
		fmt.Printf("%s: %v\n", step, err)
	}
}

func until(what string, ready func() bool) error {
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ready() {
			return nil
		}
	}
	return fmt.Errorf("gave up waiting for %s", what)
}

func main() {
	flag.Parse()
	if !guitest.Enabled() {
		fmt.Fprintln(os.Stderr, guitest.SkipReason("this program"))
		os.Exit(2)
	}
	if *onlyFront {
		fmt.Println("in front:", front())
		return
	}
	time.AfterFunc(2*time.Minute, func() { fmt.Println("the run took too long"); os.Exit(3) })

	l := &log{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/key":
			l.add("the page got K")
		case "/ready":
			l.Lock()
			l.ready++
			l.Unlock()
		case "/":
			fmt.Fprint(w, page)
		}
	}))
	app, err := newApplication()
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	item := func(id, key string) *menu.MenuItem {
		return menu.NewMenuItem(menu.MenuItemOptions{ID: id, Text: id, Accelerator: key})
	}
	bar := func(name string, items ...menu.Item) *menu.Menu {
		m := menu.New(menu.MenuOptions{ID: name, Items: []menu.Item{
			menu.NewSubmenu(menu.SubmenuOptions{Text: name, Items: items}),
		}})
		m.OnEvent(func(e menu.Event) { l.add(name + " " + e.ID) })
		return m
	}
	check := menu.NewCheckMenuItem(menu.CheckMenuItemOptions{ID: "check", Text: "check"})
	first := bar("first", item("open", "CmdOrCtrl+Shift+K"), check)
	l.check("app menu before the windows", first.SetAsAppMenu())
	if _, err = app.create("main", "gouri menu main", server.URL); err != nil {
		fmt.Println("main:", err)
		os.Exit(1)
	}
	closeOther, err := app.create("other", "gouri menu other", server.URL)
	if err != nil {
		fmt.Println("other:", err)
		os.Exit(1)
	}
	go func() {
		script(l, app, first, check, bar, item, closeOther)
	}()
	err = app.run()
	l.check("run", err)
	l.expect("after the end")
	fmt.Println("the run has ended")
	if l.bad {
		os.Exit(1)
	}
}

// keyInPage is what the key of an item does while the page has the focus. WebKit gives it to the page first and
// to the bar when the page has left it alone; e2e/parity records the same of a real Tauri application
// (menu-fullscreen, menu-minimize). On Windows the page or the bar gets it.
func keyInPage() []string {
	switch {
	case !perWindow:
		return []string{"the page got K", "first open"}
	case portWithoutKeys():
		return []string{"the page got K"}
	default:
		return []string{"first open"}
	}
}

func script(l *log, app application, first *menu.Menu, check *menu.CheckMenuItem,
	bar func(string, ...menu.Item) *menu.Menu, item func(string, string) *menu.MenuItem, closeOther func() error) {
	in, err := osinput.New()
	if err != nil {
		fmt.Println("input:", err)
		os.Exit(1)
	}
	l.check("pages", until("two pages", func() bool { l.Lock(); defer l.Unlock(); return l.ready == 2 }))
	n := native{app}
	click := func(title string, position int) { l.check("click", n.click(title, position)) }
	press := func() { l.check("keys", in.Chord('k', osinput.Primary()|osinput.Shift)) }
	const mainTitle, otherTitle = "gouri menu main", "gouri menu other"

	l.check("to the front", n.toFront(mainTitle, in))

	click(mainTitle, 0)
	l.expect("click", "first open")
	click(mainTitle, 1)
	l.expect("check item", "first check")
	if !check.IsChecked() || !n.checked(mainTitle, 1) {
		l.check("check item", fmt.Errorf("public %v, native %v", check.IsChecked(), n.checked(mainTitle, 1)))
	}

	l.check("focus", n.focusPage(mainTitle, in))
	press()
	inPage := keyInPage()
	l.expect("key in the page", inPage...)
	if n.focusFrame(mainTitle) {
		press()
		// wry gives the focus of the frame to the web view (parent_subclass_proc and the WM_SETFOCUS of its
		// container, src/webview2/mod.rs), so for Tauri this is the page again.
		if portWithoutKeys() {
			l.expect("key after the frame got the focus", inPage...)
		} else {
			l.expect("key after the frame got the focus", "first open")
		}
	}

	if perWindow {
		l.check("menu of a window", bar("own", item("mine", "")).SetAsWindowMenu("other"))
		click(otherTitle, 0)
		click(mainTitle, 0)
		got := l.settle()
		slices.Sort(got) // each click has a goroutine of its own
		l.add(strings.Join(got, ", "))
		l.expect("menu of a window", "first open, own mine")
	}
	l.check("close", closeOther())
	time.Sleep(500 * time.Millisecond)
	click(mainTitle, 0)
	l.expect("click after the other window is closed", "first open")

	// A context menu is chosen from with real keys, and the bar is replaced while one is open.
	context := menu.New(menu.MenuOptions{ID: "context", Items: []menu.Item{item("a", ""), item("b", "")}})
	context.OnEvent(func(e menu.Event) { l.add("context " + e.ID) })
	popup := func() chan error {
		done := make(chan error, 1)
		l.check("focus", n.focusPage(mainTitle, in))
		go func() { done <- context.PopupAt("main", &menu.PopupPosition{X: 60, Y: 60}) }()
		l.check("popup", until("the popup", n.popupOpen))
		time.Sleep(300 * time.Millisecond)
		return done
	}
	wait := func(step string, done chan error) {
		select {
		case err := <-done:
			l.check(step, err)
		case <-time.After(20 * time.Second):
			l.check(step, fmt.Errorf("it did not return"))
		}
	}
	done := popup()
	l.check("down", in.Press(osinput.KeyDown, 0))
	l.check("down", in.Press(osinput.KeyDown, 0))
	l.check("return", in.Press(osinput.KeyReturn, 0))
	wait("choose", done)
	l.expect("choose in a context menu", "context b")

	done = popup()
	second := bar("second", item("next", "CmdOrCtrl+Shift+K"))
	replaced := make(chan error, 1)
	go func() { replaced <- second.SetAsAppMenu() }()
	time.Sleep(300 * time.Millisecond)
	l.check("escape", in.Press(osinput.KeyEscape, 0))
	wait("replace", done)
	wait("replace", replaced)
	click(mainTitle, 0)
	l.expect("bar replaced while a context menu is open", "second next")

	if *withTray {
		trayScript(l, n, in, item)
	}

	done = popup()
	app.quit()
	select {
	case err := <-done:
		fmt.Println("the context menu open at the end returned:", err)
		if *alwaysPress {
			_ = in.Press(osinput.KeyEscape, 0)
		}
	case <-time.After(5 * time.Second):
		fmt.Println("the end waits for the open context menu")
		_ = in.Press(osinput.KeyEscape, 0)
	}
}
