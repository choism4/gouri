// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
)

func TestStaleWindowAdoption(t *testing.T) {
	guitest.Headless(t, "in-memory window")
	n, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	w, err := tauri.NewWindowBuilder(n.Handle(), "child").Build()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	var callbacks Callbacks
	callbacks.OnDestroyed = func(string) { count++ }
	a := &App{native: n, phase: running, opts: Options{Hooks: NewHooks(callbacks)}}
	a.adopt(w)
	stale := n.Windows()["child"]
	tauri.AdapterManagerForTest(n).OnWindowClose("child")
	a.destroyed(w)
	a.adopt(stale)
	if count != 1 {
		t.Fatalf("got %d destruction callbacks for one window", count)
	}
}
