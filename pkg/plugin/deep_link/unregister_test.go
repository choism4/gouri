package deep_link

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

type unregisteringBackend struct {
	*mockBackend
	unregistered []string
}

func (b *unregisteringBackend) Unregister(scheme string, _ RegistrationConfig) error {
	b.mu.Lock()
	delete(b.schemes, scheme)
	b.unregistered = append(b.unregistered, scheme)
	b.mu.Unlock()
	return nil
}

func invokeDeepLink(t *testing.T, r *ipc.Router, cmd string, args any) (any, string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"id": "1", "cmd": cmd, "args": args})
	resp := r.HandleRaw(context.Background(), raw)
	if !resp.OK {
		return nil, resp.Error
	}
	return resp.Data, ""
}

// upstream plugins/deep-link guest-js unregister(protocol) invokes
// plugin:deep-link|unregister {protocol}.
func TestUnregisterCommand(t *testing.T) {
	b := &unregisteringBackend{mockBackend: newMockBackend()}
	p := New(WithBackend(b), WithIdentifier("com.example.app"), WithExecutablePath("/opt/app"))
	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	if _, errMsg := invokeDeepLink(t, r, CmdRegister, map[string]any{"protocol": "MyApp"}); errMsg != "" {
		t.Fatal(errMsg)
	}
	if _, errMsg := invokeDeepLink(t, r, CmdUnregister, map[string]any{"protocol": "MyApp"}); errMsg != "" {
		t.Fatal(errMsg)
	}
	if len(b.unregistered) != 1 || b.unregistered[0] != "myapp" {
		t.Fatalf("backend unregistered %v, want the normalized scheme", b.unregistered)
	}
	if got, _ := invokeDeepLink(t, r, CmdIsRegistered, map[string]any{"protocol": "myapp"}); got != false {
		t.Fatalf("is_registered after unregister = %v", got)
	}
	if _, errMsg := invokeDeepLink(t, r, CmdUnregister, map[string]any{"protocol": "bad scheme!"}); errMsg == "" {
		t.Fatal("an invalid scheme was accepted")
	}
}

// Like upstream on macOS (and on any backend that cannot do it), unregister
// fails with "unsupported platform" instead of pretending to succeed.
func TestUnregisterUnsupportedBackend(t *testing.T) {
	p := New(WithBackend(newMockBackend()), WithIdentifier("com.example.app"), WithExecutablePath("/opt/app"))
	err := p.UnregisterScheme("myapp")
	if err == nil || !strings.Contains(err.Error(), "unsupported platform") {
		t.Fatalf("err = %v, want unsupported platform", err)
	}
}

// removeMimeappsAssociation is upstream's remove_mimeapps_association: it
// edits mimeapps.list line by line so comments and formatting survive.
func TestRemoveMimeappsAssociation(t *testing.T) {
	const file = "app-myapp-handler.desktop"
	const mime = "x-scheme-handler/myapp"
	cases := []struct {
		name, in, want string
		changed        bool
	}{
		{
			name: "sole default is dropped with its line",
			in:   "# keep me\n[Default Applications]\nx-scheme-handler/myapp=app-myapp-handler.desktop\ntext/plain=editor.desktop\n",
			want: "# keep me\n[Default Applications]\ntext/plain=editor.desktop\n", changed: true,
		},
		{
			name: "other handlers in the list survive",
			in:   "[Added Associations]\nx-scheme-handler/myapp=other.desktop;app-myapp-handler.desktop;\n",
			want: "[Added Associations]\nx-scheme-handler/myapp=other.desktop;\n", changed: true,
		},
		{
			name: "both groups",
			in:   "[Default Applications]\nx-scheme-handler/myapp=app-myapp-handler.desktop\n\n[Added Associations]\nx-scheme-handler/myapp = app-myapp-handler.desktop;x.desktop;",
			// upstream writes "{key}={remaining}": the key keeps its
			// trailing space, the value its trimmed start.
			want: "[Default Applications]\n\n[Added Associations]\nx-scheme-handler/myapp =x.desktop;", changed: true,
		},
		{
			name: "Removed Associations is left alone",
			in:   "[Removed Associations]\nx-scheme-handler/myapp=app-myapp-handler.desktop\n",
		},
		{
			name: "another scheme with a common prefix is left alone",
			in:   "[Default Applications]\nx-scheme-handler/myapp2=app-myapp-handler.desktop\n",
		},
		{
			name: "a handler whose name only contains ours is left alone",
			in:   "[Default Applications]\nx-scheme-handler/myapp=xapp-myapp-handler.desktop\n",
		},
	}
	for _, c := range cases {
		got, changed := removeMimeappsAssociation(c.in, mime, file)
		if changed != c.changed {
			t.Errorf("%s: changed = %v, want %v", c.name, changed, c.changed)
		}
		if c.changed && got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}
