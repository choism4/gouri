//go:build (darwin && !ios) || windows || (linux && !android)

package tray

import (
	"errors"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/pkg/plugin/menu"
)

// portTrays is the backend of an application that shows nothing.
type portTrays struct {
	nativeTrays
	events   func(Event)
	attached func(*menu.Menu)
	calls    []string
}

type delayedTrays struct {
	portTrays
	visible           *menu.Menu
	installed, resume chan struct{}
}

func (p *delayedTrays) SetMenu(_ uintptr, m *menu.Menu) error {
	first := p.visible == nil
	p.visible = m
	p.attached(m)
	if first {
		close(p.installed)
		<-p.resume // the owner can service the next call before this worker wakes
	}
	return nil
}

func TestTrayMenuInstallOrder(t *testing.T) {
	p := &delayedTrays{installed: make(chan struct{}), resume: make(chan struct{})}
	desktopowner.SetTrays(p)
	defer desktopowner.SetTrays(nil)
	icon, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer icon.Remove()
	a, b := menu.New(menu.MenuOptions{}), menu.New(menu.MenuOptions{})
	done := make(chan error)
	go func() { done <- icon.SetMenu(a) }()
	<-p.installed
	err = icon.SetMenu(b)
	close(p.resume)
	if err := errors.Join(err, <-done); err != nil {
		t.Fatal(err)
	}
	if p.visible != b || icon.Menu() != p.visible {
		t.Error("Menu does not match the last installed menu")
	}
	var clicks []string
	icon.OnMenuItemClick(func(e menu.Event) { clicks = append(clicks, e.ID) })
	b.DispatchClick("visible")
	a.DispatchClick("detached")
	if !slices.Equal(clicks, []string{"visible"}) {
		t.Errorf("forwarded %v, want [visible]", clicks)
	}
}

func (p *portTrays) Create(_ *TrayIcon, events func(Event), installed func(*menu.Menu)) (uintptr, error) {
	p.events = events
	p.attached = installed
	p.calls = append(p.calls, "create")
	return 7, nil
}
func (p *portTrays) SetShowMenuOnLeftClick(handle uintptr, enable bool) error {
	if handle == 7 && !enable {
		p.calls = append(p.calls, "left")
	}
	return nil
}
func (p *portTrays) Remove(handle uintptr) error {
	if handle == 7 {
		p.calls = append(p.calls, "remove")
	}
	return nil
}

func TestPortTray(t *testing.T) {
	desktopowner.SetTrays(nil)
	if _, err := New(Options{}); !errors.Is(err, errNoApplication) {
		t.Error("without an application:", err)
	}
	p := &portTrays{}
	desktopowner.SetTrays(p)
	defer desktopowner.SetTrays(nil)
	icon, err := New(Options{ID: "x"})
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan EventType)
	icon.OnEvent(func(e Event) { got <- e.Type })
	order := []EventType{EventEnter, EventMove, EventMove, EventClick, EventClick, EventDoubleClick, EventLeave}
	for _, kind := range order {
		p.events(Event{ID: "x", Type: kind}) // does not wait for the handler
	}
	for i, want := range order {
		if kind := <-got; kind != want {
			t.Errorf("event %d is %s, want %s", i, kind, want)
		}
	}
	if err := errors.Join(icon.SetShowMenuOnLeftClick(false), icon.Remove(), icon.Remove()); err != nil {
		t.Error(err)
	}
	if want := []string{"create", "left", "remove"}; !slices.Equal(p.calls, want) {
		t.Errorf("%q, want %q", p.calls, want)
	}
}
