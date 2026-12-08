package ipc

import (
	"reflect"
	"strings"
	"testing"
)

func TestDocumentStartScriptsKeepsUserScriptsWithoutIPC(t *testing.T) {
	bridge := []string{"label", "internals"}
	user := []string{"window.a = 1", "", "window.b = 2"}
	withBridge := append(append([]string(nil), bridge...), user...)

	got := DocumentStartScripts(nil, "main", true, withBridge, user)
	want := []string{"window.a = 1", "window.b = 2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("IPC disabled: scripts = %q, want the user scripts in order %q", got, want)
	}

	if got := DocumentStartScripts(nil, "main", false, withBridge, user); !reflect.DeepEqual(got, withBridge) {
		t.Fatalf("IPC enabled: scripts = %q, want %q", got, withBridge)
	}

	policy := &IPCPolicy{Rules: []CapabilityRule{{Windows: []string{"main"}, AllowedCommands: []string{"x"}, AllowedOrigins: []string{"https://example.com"}}}}
	got = DocumentStartScripts(policy, "main", false, withBridge, user)
	if len(got) != 1 || !strings.Contains(got[0], "https://example.com") || !strings.Contains(got[0], "window.b = 2") {
		t.Fatalf("origin-restricted: scripts = %q, want one origin-checked bootstrap", got)
	}
	if got := DocumentStartScripts(policy, "main", true, withBridge, user); !reflect.DeepEqual(got, want) {
		t.Fatalf("origin-restricted, IPC disabled: scripts = %q, want %q", got, want)
	}
}

// Real apps install the bridge as a user init script. Without IPC it must stay out, or
// the window would get __GOURI__, __GOURI_INTERNALS__, __TAURI_INTERNALS__ and isTauri.
func TestDocumentStartScriptsDropsBridgeWithoutIPC(t *testing.T) {
	user := []string{BridgeScript(), "window.initRan = true", TauriInternalsScript()}
	withBridge := append([]string{"label", "internals"}, user...)

	got := DocumentStartScripts(nil, "main", true, withBridge, user)
	if want := []string{"window.initRan = true"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("IPC disabled: %d scripts, want only the plain user script", len(got))
	}
	if got := DocumentStartScripts(nil, "main", false, withBridge, user); !reflect.DeepEqual(got, withBridge) {
		t.Fatal("IPC enabled: the bridge installed as a user script must still run")
	}
}
