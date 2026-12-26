//go:build linux

package deep_link

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func unregisterer(t *testing.T) Unregisterer {
	t.Helper()
	u, ok := defaultBackend().(Unregisterer)
	if !ok {
		t.Fatal("the Linux backend cannot unregister")
	}
	return u
}

// Unregister undoes Register: the handler file goes, the scheme's default
// and added associations in mimeapps.list lose our entry (the user's other
// lines stay), and the MIME cache is refreshed.
func TestLinuxUnregisterUndoesRegister(t *testing.T) {
	f := newFakeXDG(t, map[string]string{"xdg-mime": "exit 0", "update-desktop-database": "exit 0"})
	config := filepath.Join(filepath.Dir(f.data), "config")
	t.Setenv("XDG_CONFIG_HOME", config)
	if err := defaultBackend().Register("myapp", testCfg); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(config, 0o755); err != nil {
		t.Fatal(err)
	}
	mimeapps := "# user comment\n[Default Applications]\nx-scheme-handler/myapp=" + handlerFile + "\ntext/plain=editor.desktop\n[Added Associations]\nx-scheme-handler/myapp=" + handlerFile + ";other.desktop;\n"
	if err := os.WriteFile(filepath.Join(config, "mimeapps.list"), []byte(mimeapps), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(f.log)

	if err := unregisterer(t).Unregister("myapp", testCfg); err != nil {
		t.Fatalf("Unregister: %v", err)
	}
	apps := filepath.Join(f.data, "applications")
	if _, err := os.Stat(filepath.Join(apps, handlerFile)); !os.IsNotExist(err) {
		t.Fatalf("handler file still there: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(config, "mimeapps.list"))
	if want := "# user comment\n[Default Applications]\ntext/plain=editor.desktop\n[Added Associations]\nx-scheme-handler/myapp=other.desktop;\n"; string(got) != want {
		t.Fatalf("mimeapps.list =\n%s\nwant\n%s", got, want)
	}
	if calls := f.calls(t); !strings.Contains(calls, "update-desktop-database "+apps+"\n") {
		t.Fatalf("MIME cache not refreshed; calls:\n%s", calls)
	}
}

// Unregistering a scheme that was never registered changes nothing and
// runs no tool; a stale mimeinfo.cache entry for our file still triggers a
// refresh, as upstream does.
func TestLinuxUnregisterNothingToDo(t *testing.T) {
	f := newFakeXDG(t, map[string]string{"update-desktop-database": "exit 0"})
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(filepath.Dir(f.data), "config"))
	if err := unregisterer(t).Unregister("myapp", testCfg); err != nil {
		t.Fatalf("Unregister of an unknown scheme: %v", err)
	}
	if calls := f.calls(t); calls != "" {
		t.Fatalf("tools ran for nothing:\n%s", calls)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(f.data), "config", "mimeapps.list")); !os.IsNotExist(err) {
		t.Fatal("mimeapps.list was created")
	}

	apps := filepath.Join(f.data, "applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	cache := "[MIME Cache]\nx-scheme-handler/myapp=" + handlerFile + ";\n"
	if err := os.WriteFile(filepath.Join(apps, "mimeinfo.cache"), []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := unregisterer(t).Unregister("myapp", testCfg); err != nil {
		t.Fatal(err)
	}
	if calls := f.calls(t); !strings.Contains(calls, "update-desktop-database "+apps) {
		t.Fatalf("stale cache entry not refreshed; calls:\n%s", calls)
	}
}

// An explicit applications dir is a sandbox, as in Register: only the
// handler file there is removed; the user's mimeapps.list and tools are
// not touched.
func TestLinuxUnregisterSandbox(t *testing.T) {
	f := newFakeXDG(t, map[string]string{"xdg-mime": "exit 0", "update-desktop-database": "exit 0"})
	config := filepath.Join(filepath.Dir(f.data), "config")
	t.Setenv("XDG_CONFIG_HOME", config)
	cfg := testCfg
	cfg.ApplicationsDir = t.TempDir()
	if err := defaultBackend().Register("myapp", cfg); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(config, 0o755)
	mimeapps := "[Default Applications]\nx-scheme-handler/myapp=" + handlerFile + "\n"
	_ = os.WriteFile(filepath.Join(config, "mimeapps.list"), []byte(mimeapps), 0o644)
	if err := unregisterer(t).Unregister("myapp", cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cfg.ApplicationsDir, handlerFile)); !os.IsNotExist(err) {
		t.Fatal("sandboxed handler file not removed")
	}
	if got, _ := os.ReadFile(filepath.Join(config, "mimeapps.list")); string(got) != mimeapps {
		t.Fatalf("sandboxed unregister edited mimeapps.list: %q", got)
	}
	if calls := f.calls(t); calls != "" {
		t.Fatalf("sandboxed unregister ran tools:\n%s", calls)
	}
}

// End to end with the real xdg-mime and update-desktop-database, in a
// throwaway HOME: register makes us the default handler, unregister leaves
// no default, no handler file and no mimeapps.list entry behind.
func TestLinuxDeepLinkRealXDGRoundTrip(t *testing.T) {
	for _, tool := range []string{"xdg-mime", "update-desktop-database"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_DATA_DIRS", filepath.Join(home, "data"))
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(home, "config"))
	t.Setenv("XDG_CURRENT_DESKTOP", "")
	t.Setenv("KDE_SESSION_VERSION", "")
	t.Setenv("DE", "generic")

	b := defaultBackend()
	if err := b.Register("myapp", testCfg); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if ok, err := b.IsRegistered("myapp", testCfg); err != nil || !ok {
		t.Fatalf("IsRegistered after Register = %v, %v", ok, err)
	}
	if err := b.(Unregisterer).Unregister("myapp", testCfg); err != nil {
		t.Fatalf("Unregister: %v", err)
	}
	if ok, err := b.IsRegistered("myapp", testCfg); err != nil || ok {
		t.Fatalf("IsRegistered after Unregister = %v, %v", ok, err)
	}
	if _, err := os.Stat(filepath.Join(home, "data", "applications", handlerFile)); !os.IsNotExist(err) {
		t.Fatalf("handler file left behind: %v", err)
	}
	if raw, err := os.ReadFile(filepath.Join(home, "config", "mimeapps.list")); err == nil && strings.Contains(string(raw), handlerFile) {
		t.Fatalf("mimeapps.list still names the handler:\n%s", raw)
	}
}
