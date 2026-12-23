// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package muda

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
)

// fakeBackend records every native call and fails the test for a call on a closed native object. At
// the end of the test everything it made has to be closed, once.
type fakeBackend struct {
	t       testing.TB
	appName string

	mu     sync.Mutex
	log    []string
	made   int
	open   map[string]bool
	queue  []func()
	queued bool // DispatchOnMainThread waits for run

	attachErr, accelErr, iconErr, newErr error
	during                               func(call string) // runs inside each native call
}

func newFakeBackend(t testing.TB) *fakeBackend {
	b := &fakeBackend{t: t, open: map[string]bool{}}
	t.Cleanup(func() {
		b.run()
		for name := range b.open {
			t.Errorf("%s was not closed", name)
		}
	})
	return b
}

func (b *fakeBackend) add(kind string, action MenuItemAction) *fakeNative {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.made++
	name := fmt.Sprintf("%s%d", kind, b.made)
	b.open[name] = true
	return &fakeNative{b: b, name: name, action: action}
}

func (b *fakeBackend) NewMenu() (PlatformMenu, error) {
	if b.newErr != nil {
		return nil, b.newErr
	}
	return b.add("menu", MenuItemAction{}), nil
}
func (b *fakeBackend) NewMenuItem(a MenuItemAction) PlatformMenuItem {
	return b.add("item", a)
}
func (b *fakeBackend) NewSubmenu(a MenuItemAction) (PlatformMenuItem, error) {
	if b.newErr != nil {
		return nil, b.newErr
	}
	return b.add("submenu", a), nil
}

// made is for constructors that do not fail in a test.
func made[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
func (b *fakeBackend) AppName() (string, bool) { return b.appName, b.appName != "" }
func (b *fakeBackend) DispatchOnMainThread(fn func()) {
	b.mu.Lock()
	if b.queued {
		b.queue = append(b.queue, fn)
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()
	fn()
}

// run is a turn of the owner thread, until nothing is queued.
func (b *fakeBackend) run() {
	for {
		b.mu.Lock()
		queue := b.queue
		b.queue = nil
		b.mu.Unlock()
		if len(queue) == 0 {
			return
		}
		for _, fn := range queue {
			fn()
		}
	}
}

// icon returns an owner of a new platform icon with one pixel.
func (b *fakeBackend) icon() Icon {
	return NewIcon(b.add("icon", MenuItemAction{}), &RgbaIcon{RGBA: []byte{1, 2, 3, 4}, Width: 1, Height: 1})
}

// take returns the calls since the last take.
func (b *fakeBackend) take() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	log := b.log
	b.log = nil
	return strings.Join(log, "; ")
}

func (b *fakeBackend) expect(want ...string) {
	b.t.Helper()
	if got := b.take(); got != strings.Join(want, "; ") {
		b.t.Errorf("native calls:\n got %s\nwant %s", got, strings.Join(want, "; "))
	}
}

// fakeNative is a native menu, item, submenu or icon.
type fakeNative struct {
	b      *fakeBackend
	name   string
	action MenuItemAction

	text             *string
	enabled, checked *bool
}

func (n *fakeNative) call(format string, args ...any) {
	n.b.t.Helper()
	call := n.name + " " + fmt.Sprintf(format, args...)
	n.b.mu.Lock()
	if !n.b.open[n.name] {
		n.b.t.Errorf("call on a closed object: %s", call)
	}
	if strings.HasSuffix(call, " close") {
		delete(n.b.open, n.name)
	}
	n.b.log = append(n.b.log, call)
	during := n.b.during
	n.b.mu.Unlock()
	if during != nil {
		during(call)
	}
}

func accString(a *MenuAccelerator) string {
	switch {
	case a == nil:
		return "-"
	case a.Physical != nil:
		return fmt.Sprintf("%d+%s", a.Physical.Modifiers(), a.Physical.Key())
	default:
		return fmt.Sprintf("%d+logical %s", a.Logical.Modifiers(), a.Logical.Key())
	}
}

func iconString(i *IconType) string {
	switch {
	case i == nil:
		return "-"
	case i.Custom != nil:
		return i.Custom.String()
	default:
		return i.Native.FreedesktopName(false)
	}
}

func opString(op AddOp) string {
	if op.Kind == AddOpAppend {
		return "end"
	}
	return fmt.Sprint(op.Position)
}

func names(children []MenuItemKind) []string {
	out := []string{}
	for _, c := range children {
		out = append(out, nativeName(c))
	}
	return out
}

func nativeName(k MenuItemKind) string {
	ref := k.Platform()
	defer ref.Close()
	return ref.Item().(*fakeNative).name
}

func (n *fakeNative) String() string { return n.name }
func (n *fakeNative) Text() (string, bool) {
	if n.text == nil {
		return "native text that does not count", false
	}
	return *n.text, true
}
func (n *fakeNative) SetText(text string, a *MenuAccelerator) {
	n.call("text %q %s", text, accString(a))
}
func (n *fakeNative) SetStyledText(text string, parts []StyledTextPart, a *MenuAccelerator) {
	n.call("styled %q %v %s", text, parts, accString(a))
}
func (n *fakeNative) IsEnabled() (bool, bool) {
	if n.enabled == nil {
		return true, false
	}
	return *n.enabled, true
}
func (n *fakeNative) SetEnabled(enabled bool) { n.call("enabled %t", enabled) }
func (n *fakeNative) SetAccelerator(text string, a *MenuAccelerator) error {
	n.call("accelerator %q %s", text, accString(a))
	return n.b.accelErr
}
func (n *fakeNative) IsChecked() (bool, bool) {
	if n.checked == nil {
		return true, false
	}
	return *n.checked, true
}
func (n *fakeNative) SetChecked(checked bool) { n.call("checked %t", checked) }
func (n *fakeNative) SetIcon(icon *IconType) error {
	n.call("icon %s", iconString(icon))
	return n.b.iconErr
}
func (n *fakeNative) Attach(k MenuItemKind, op AddOp) error {
	n.call("attach %s %s", nativeName(k), opString(op))
	return n.b.attachErr
}
func (n *fakeNative) RemoveAt(position int, k MenuItemKind) {
	n.call("remove %d %s", position, nativeName(k))
}
func (n *fakeNative) Destroy(children []MenuItemKind) { n.call("destroy %v", names(children)) }
func (n *fakeNative) Close()                          { n.call("close") }

// native returns the fake behind an item, without owning it.
func native(item IsMenuItem) *fakeNative {
	kind := item.Kind()
	defer kind.Close()
	ref := kind.Platform()
	defer ref.Close()
	return ref.Item().(*fakeNative)
}

func ptr[T any](v T) *T { return &v }

func ids(items []MenuItemKind) string {
	out := []string{}
	for _, item := range items {
		out = append(out, item.ID().Value)
		item.Close()
	}
	return strings.Join(out, " ")
}

func newNormal(b PlatformBackend, id string) *MenuItem {
	return NewMenuItemWithID(b, NewMenuId(id), id, true, nil)
}

// resetEvents gives the test a process in which no event was sent and no handler set.
func resetEvents(t *testing.T) {
	menuChannel, menuEventInit, menuEventHandler = newEventReceiver(), false, nil
	changed()
	t.Cleanup(func() { menuChannel, menuEventInit, menuEventHandler = newEventReceiver(), false, nil })
}

// changed reports whether there was a change event, and takes it.
func changed() bool {
	select {
	case <-MenuChangeEventReceiver():
		return true
	default:
		return false
	}
}

func receivedIDs() []string {
	out := []string{}
	for {
		event, ok := MenuEventReceiver().TryRecv()
		if !ok {
			return out
		}
		out = append(out, event.ID().Value)
	}
}

func equal[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func equalSlices[T comparable](t *testing.T, what string, got, want []T) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
