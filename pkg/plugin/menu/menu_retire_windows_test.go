//go:build windows && !gouri_port

package menu

import (
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
)

var procTestIsMenu = user32DLL.NewProc("IsMenu")

func isMenu(h uintptr) bool {
	r, _, _ := procTestIsMenu.Call(h)
	return r != 0
}

// A popup menu rebuilt while TrackPopupMenu shows it must stay alive, and the
// chosen command must still dispatch; it is destroyed once tracking ends.
func TestWindowsPopupRebuiltDuringTrackingKeepsHandleAndClick(t *testing.T) {
	guitest.Require(t)
	b := sharedWindowsBackend()
	item := NewMenuItem(MenuItemOptions{ID: "recent-1", Text: "Recent"})
	m := New(MenuOptions{Items: []Item{item}})
	fired := make(chan string, 1)
	m.OnEvent(func(ev Event) { fired <- ev.ID })

	h, err := b.SyncMenu(m)
	if err != nil {
		t.Fatalf("SyncMenu: %v", err)
	}
	b.mu.RLock()
	cmd := b.byH[h].ridToCmd[item.RID()]
	b.mu.RUnlock()

	b.trackPopup(h, func() uintptr {
		// A concurrent edit rebuilds the popup while the user has it open.
		h2, err := b.SyncMenu(m)
		if err != nil {
			t.Errorf("SyncMenu during tracking: %v", err)
		}
		if h2 == h {
			t.Errorf("rebuild returned the tracked handle")
		}
		if !isMenu(h) {
			t.Errorf("tracked HMENU %#x was destroyed during tracking", h)
		}
		return cmd
	})

	select {
	case id := <-fired:
		if id != "recent-1" {
			t.Fatalf("dispatched %q, want recent-1", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("click on the tracked menu was dropped after a rebuild")
	}
	if isMenu(h) {
		t.Fatalf("retired HMENU %#x still alive after tracking ended", h)
	}
	b.mu.RLock()
	_, stillIndexed := b.byH[h]
	b.mu.RUnlock()
	if stillIndexed {
		t.Fatal("retired menu state still indexed")
	}
}
