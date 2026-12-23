//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package tray

import (
	"errors"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/desktopowner"
)

// portTrays is the backend of an application that shows nothing.
type portTrays struct {
	nativeTrays
	events func(Event)
	calls  []string
}

func (p *portTrays) Create(_ *TrayIcon, events func(Event)) (uintptr, error) {
	p.events = events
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
