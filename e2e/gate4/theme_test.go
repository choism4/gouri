//go:build gate4

package gate4

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
)

// TestThemeFollowsSetThemeAndReportsChanges reads theme() natively, forces
// the opposite theme with setTheme, and requires theme() to report it and
// onThemeChanged (tauri://theme-changed) to fire with it. Forcing the
// original theme back fires again; setTheme(null) returns to the system's.
func TestThemeFollowsSetThemeAndReportsChanges(t *testing.T) {
	guitest.Require(t)
	a := LaunchWithoutInput(t)
	invoke := func(cmd string, args any) json.RawMessage {
		t.Helper()
		var out struct {
			Value json.RawMessage `json:"value"`
			Error string          `json:"error"`
		}
		a.Page("main", "windowInvoke", map[string]any{"cmd": cmd, "args": args}, &out)
		if out.Error != "" {
			t.Fatalf("%s(%v) rejected: %s", cmd, args, out.Error)
		}
		return out.Value
	}
	theme := func() string {
		t.Helper()
		var s string
		if err := json.Unmarshal(invoke("theme", nil), &s); err != nil {
			t.Fatalf("theme(): %v", err)
		}
		return s
	}
	system := theme()
	if system != "light" && system != "dark" {
		t.Fatalf("theme() = %q, want light or dark", system)
	}
	other := map[string]string{"light": "dark", "dark": "light"}[system]

	for _, want := range []string{other, system} {
		since := a.Mark()
		invoke("set_theme", map[string]any{"value": want})
		if got := theme(); got != want {
			t.Fatalf("after set_theme(%q) theme() = %q", want, got)
		}
		a.WaitObsSince(since, "main", "theme-changed", func(m Msg) bool { return strField(m, "theme") == want }, 5*time.Second)
	}
	invoke("set_theme", map[string]any{"value": nil})
	if got := theme(); got != system {
		t.Fatalf("after set_theme(null) theme() = %q, want the system's %q", got, system)
	}
}
