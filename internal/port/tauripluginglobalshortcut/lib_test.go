//go:build (darwin && !ios) || windows || (linux && !android)

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauripluginglobalshortcut

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/globalhotkey"
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// keyboard is a manager that takes nothing from the system.
type keyboard struct {
	taken  []string
	closed bool
	all    [][]string
}

func (k *keyboard) Register(s Shortcut) error {
	if slices.Contains(k.taken, s.String()) {
		return fmt.Errorf("HotKey already registered: %s", s)
	}
	k.taken = append(k.taken, s.String())
	return nil
}

func (k *keyboard) Unregister(s Shortcut) error { return k.UnregisterAll([]Shortcut{s}) }

func (k *keyboard) UnregisterAll(all []Shortcut) error {
	var names []string
	for _, s := range all {
		names = append(names, s.String())
	}
	slices.Sort(names)
	k.all = append(k.all, names)
	for _, name := range names {
		i := slices.Index(k.taken, name)
		if i < 0 {
			return errors.New("Failed to unregister hotkey: " + name) //nolint:staticcheck // the text of global-hotkey
		}
		k.taken = slices.Delete(k.taken, i, i+1)
	}
	return nil
}

func (k *keyboard) Close() { k.closed = true }

// page has the scripts that ran in it.
type page struct {
	ipc.Webview
	scripts *[]string
}

func (p page) Eval(script string) error                   { *p.scripts = append(*p.scripts, script); return nil }
func (page) ChannelInterceptor() ipc.ChannelInterceptorFn { return nil }

type client struct {
	t       *testing.T
	g       *GlobalShortcut
	k       *keyboard
	scripts []string
}

func newClient(t *testing.T) *client {
	k := &keyboard{}
	return &client{t: t, k: k, g: &GlobalShortcut{manager: k, onMain: func(work, _ func()) error { work(); return nil }, shortcuts: map[uint32]registered{}}}
}

// call returns the answer as JSON or the error.
func (c *client) call(command, args string) string {
	c.t.Helper()
	run := c.g.commands()[command]
	out, err := run.Respond(&plugincommand.Call{Invoke: ipc.Invoke{Message: ipc.NewInvokeMessage(page{scripts: &c.scripts}, command, ipc.NewInvokeBodyJSON([]byte(args)), nil)}})
	if err != nil {
		return "error " + err.Error()
	}
	return out.JSON
}

func (c *client) press(name string) {
	c.t.Helper()
	s, err := globalhotkey.Parse(name)
	if err != nil {
		c.t.Fatal(err)
	}
	c.scripts = nil
	c.g.dispatch(Event{ID: s.ID, Pressed: true})
	c.g.dispatch(Event{ID: s.ID})
}

func (c *client) want(command, args, want string) {
	c.t.Helper()
	if got := c.call(command, args); got != want {
		c.t.Errorf("%s %s = %s, want %s", command, args, got, want)
	}
}

func TestCommands(t *testing.T) {
	c := newClient(t)
	c.want("register", `{"shortcuts":["Ctrl+Alt+K","F9"],"handler":"__CHANNEL__:7"}`, "null")
	c.want("is_registered", `{"shortcut":"alt+control+KeyK"}`, "true")
	c.want("is_registered", `{"shortcut":"F8"}`, "false")
	c.want("is_registered", `{"shortcut":"F99"}`, `error Couldn't recognize "F99" as a valid key for hotkey, if you feel like it should be, please report this to https://github.com/tauri-apps/muda`)

	c.press("Ctrl+Alt+K")
	if len(c.scripts) != 2 || !strings.Contains(c.scripts[0], `"shortcut":"control+alt+KeyK"`) || !strings.Contains(c.scripts[0], `"state":"Pressed"`) || !strings.Contains(c.scripts[1], `"state":"Released"`) {
		t.Errorf("the page got %q", c.scripts)
	}
	c.press("F8")
	if len(c.scripts) != 0 {
		t.Errorf("the page got %q for a key that it does not have", c.scripts)
	}

	// The first one stays registered, and what comes after the error is not.
	c.want("register", `{"shortcuts":["F1","F9","F2"],"handler":"__CHANNEL__:8"}`, "error HotKey already registered: F9")
	c.want("is_registered", `{"shortcut":"F1"}`, "true")
	c.want("is_registered", `{"shortcut":"F2"}`, "false")
	// Nothing is registered if one of them is not a shortcut.
	c.want("register", `{"shortcuts":["F3","F4+F5"],"handler":"__CHANNEL__:9"}`, `error Invalid hotkey format: "F4+F5", an hotkey should have the modifiers first and only one main key, for example: "Shift + Alt + K"`)
	c.want("is_registered", `{"shortcut":"F3"}`, "false")
	c.want("register", `{"shortcuts":["F3"]}`, "error invalid args `handler` for command `register`: command register missing required key handler")

	c.want("unregister", `{"shortcuts":["F9"]}`, "null")
	c.want("is_registered", `{"shortcut":"F9"}`, "false")
	c.want("unregister", `{"shortcuts":["F9"]}`, "error Failed to unregister hotkey: F9")
	c.want("unregister_all", `{}`, "null")
	c.want("is_registered", `{"shortcut":"F1"}`, "false")
	if want := []string{"F1", "control+alt+KeyK"}; !reflect.DeepEqual(c.k.all[len(c.k.all)-1], want) {
		t.Errorf("unregister_all gave %q back, want %q", c.k.all, want)
	}
}

// The page forgets a function when the last shortcut that calls it is gone.
func TestChannelEnds(t *testing.T) {
	c := newClient(t)
	ended := func() bool {
		return slices.ContainsFunc(c.scripts, func(s string) bool { return strings.Contains(s, "end: true") || strings.Contains(s, `"end":true`) })
	}
	c.want("register", `{"shortcuts":["F1","F2"],"handler":"__CHANNEL__:7"}`, "null")
	c.want("unregister", `{"shortcuts":["F1"]}`, "null")
	if ended() {
		t.Fatalf("ended with F2 registered: %q", c.scripts)
	}
	c.want("unregister", `{"shortcuts":["F2"]}`, "null")
	if !ended() {
		t.Fatalf("did not end: %q", c.scripts)
	}
}

// handlers_run_without_holding_the_shortcuts_lock of lib.rs.
func TestHandlersRunWithoutLock(t *testing.T) {
	c := newClient(t)
	calls := 0
	c.g.handler = func(_ *tauri.AppHandle, s Shortcut, e Event) {
		if !c.g.mu.TryLock() {
			t.Fatal("the lock is held while a handler runs")
		}
		c.g.mu.Unlock()
		calls++
	}
	c.want("register", `{"shortcuts":["Alt+KeyW"],"handler":"__CHANNEL__:7"}`, "null")
	c.press("Alt+W")
	if calls != 2 {
		t.Errorf("%d calls of the handler, want 2", calls)
	}
}

func TestMainThreadIsGone(t *testing.T) {
	c := newClient(t)
	c.g.onMain = func(_, lost func()) error { lost(); return nil }
	c.want("unregister_all", `{}`, "error receiving on a closed channel")
	c.g.onMain = func(_, _ func()) error { return errors.New("gone") }
	c.want("unregister_all", `{}`, "error gone")
}

// Go code can register a shortcut with a function of its own, which is called before the one for all.
func TestRegisterWithHandler(t *testing.T) {
	c := newClient(t)
	var got []string
	note := func(name string) Handler {
		return func(_ *tauri.AppHandle, s Shortcut, e Event) {
			if !c.g.mu.TryLock() {
				t.Fatal("the lock is held while a handler runs")
			}
			c.g.mu.Unlock()
			got = append(got, fmt.Sprint(name, " ", s, " ", e.Pressed))
		}
	}
	c.g.handler = note("all")
	keys := make([]Shortcut, 3)
	for i, name := range []string{"F1", "F2", "F3"} {
		var err error
		if keys[i], err = globalhotkey.Parse(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(c.g.Register(keys[:2], note("own")), c.g.Register(keys[2:], nil)); err != nil {
		t.Fatal(err)
	}
	if err := c.g.Register(keys[:1], nil); err == nil {
		t.Error("F1 was registered twice")
	}
	c.want("is_registered", `{"shortcut":"F2"}`, "true")
	for _, s := range keys {
		c.g.dispatch(Event{ID: s.ID, Pressed: true})
	}
	if err := c.g.Unregister(keys[1:2]); err != nil {
		t.Fatal(err)
	}
	c.g.dispatch(Event{ID: keys[1].ID})
	c.g.dispatch(Event{ID: keys[0].ID})
	if want := []string{"own F1 true", "all F1 true", "own F2 true", "all F2 true", "all F3 true", "own F1 false", "all F1 false"}; !slices.Equal(got, want) {
		t.Errorf("%q\nwant %q", got, want)
	}
}

// The handler of the application gets the shortcuts of the pages too.
func TestHandler(t *testing.T) {
	c := newClient(t)
	var got []string
	c.g.handler = NewBuilder().WithHandler(func(_ *tauri.AppHandle, s Shortcut, e Event) { got = append(got, fmt.Sprint(s, e.Pressed)) }).handler
	c.want("register", `{"shortcuts":["Ctrl+A"],"handler":"__CHANNEL__:1"}`, "null")
	c.press("Ctrl+A")
	c.press("Ctrl+B")
	if want := []string{"control+KeyA true", "control+KeyA false"}; !slices.Equal(got, want) || len(c.scripts) != 0 {
		t.Errorf("%q, want %q; page %q", got, want, c.scripts)
	}
}

func TestBuilder(t *testing.T) {
	p := NewBuilder().WithShortcuts("F1", "nokey", "").Build()
	err := p.Initialize(nil, nil)
	if p.Name != "global-shortcut" || err == nil || strings.Count(err.Error(), "Couldn't recognize") != 2 {
		t.Errorf("%s: %v", p.Name, err)
	}
}

func TestHotkeyVersion(t *testing.T) {
	for plugin, want := range map[string]globalhotkey.Version{
		"2.0.0": globalhotkey.V06, "2.0.1": globalhotkey.V06, "2.2.0": globalhotkey.V06,
		"2.2.1": globalhotkey.V07, "2.3.0": globalhotkey.V07, "2.3.1": globalhotkey.V07,
		"2.3.2": globalhotkey.V08, "2.4.0": globalhotkey.V08, "2.4.1": globalhotkey.V08,
		"": globalhotkey.V08, "3.0.0": globalhotkey.V08,
	} {
		if got := hotkeyVersion(plugin); got != want {
			t.Errorf("%q: got %d, want %d", plugin, got, want)
		}
	}
}

func TestShortcutRegistryShared(t *testing.T) {
	c := newClient(t)
	parsed, err := ParseShortcuts([]string{"Ctrl+Alt+K", "F4"})
	if err != nil {
		t.Fatal(err)
	}
	c.want("register", `{"shortcuts":["alt+control+KeyK"],"handler":"__CHANNEL__:7"}`, "null")
	if !c.g.IsRegistered(parsed[0]) || c.g.IsRegistered(parsed[1]) {
		t.Fatal("page registration not visible from Go")
	}
	if err := c.g.Register(parsed[1:], nil); err != nil {
		t.Fatal(err)
	}
	c.want("is_registered", `{"shortcut":"F4"}`, "true")
	if err := c.g.UnregisterOne(parsed[0]); err != nil {
		t.Fatal(err)
	}
	c.want("is_registered", `{"shortcut":"Ctrl+Alt+K"}`, "false")
	if !c.g.IsRegistered(parsed[1]) {
		t.Fatal("unrelated key removed")
	}
	if err := c.g.UnregisterAll(); err != nil {
		t.Fatal(err)
	}
	c.want("is_registered", `{"shortcut":"F4"}`, "false")
	if keys, err := ParseShortcuts([]string{"F7", "Ctrl+NotAKey"}); err == nil || keys != nil {
		t.Fatalf("invalid group yielded %v, %v", keys, err)
	}
}

func TestShortcutRegistryFailureOrder(t *testing.T) {
	c := newClient(t)
	group, err := ParseShortcuts([]string{"F1", "F2", "F1", "F3"})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.g.Register(group, nil); err == nil || !c.g.IsRegistered(group[0]) || !c.g.IsRegistered(group[1]) || c.g.IsRegistered(group[3]) {
		t.Fatal("unexpected registration after OS error")
	}
	c.k.taken = nil
	if err = c.g.UnregisterOne(group[0]); err == nil || !c.g.IsRegistered(group[0]) {
		t.Fatal("failed single removal changed registry")
	}
	if err = c.g.Unregister(group[:2]); err == nil || !c.g.IsRegistered(group[1]) {
		t.Fatal("failed batch removal changed registry")
	}
	if err = c.g.UnregisterAll(); err == nil || c.g.IsRegistered(group[0]) || c.g.IsRegistered(group[1]) {
		t.Fatal("unregister_all must clear the registry before the OS call")
	}
}
