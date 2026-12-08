package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

// Regression: migrated apps never enforced src-tauri/capabilities; the
// generated main.go ran with no IPC policy at all.
func TestSyncCapabilitiesAndMainEnforcesThem(t *testing.T) {
	src := t.TempDir()
	out := t.TempDir()
	capDir := filepath.Join(src, "capabilities")
	if err := os.MkdirAll(capDir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"default.json": `{"identifier":"default","windows":["main"],"permissions":["core:default","fs:allow-appdata-read-recursive"]}`,
		"extra.toml":   "identifier = \"extra\"\nwindows = [\"main\"]\npermissions = [\"dialog:allow-open\"]\n",
		"notes.md":     "ignored",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(capDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	written, warnings, err := SyncCapabilities(src, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if len(written) != 3 { // .gitkeep + 2 capabilities
		t.Fatalf("written = %v", written)
	}
	pol, err := ipc.ParseTauriCapabilitiesFS(os.DirFS(out), "capabilities")
	if err != nil || pol == nil || len(pol.Rules) != 2 {
		t.Fatalf("embedded capabilities: pol=%+v err=%v", pol, err)
	}

	src2 := t.TempDir()
	out2 := t.TempDir()
	if _, warnings, err := SyncCapabilities(src2, out2); err != nil || len(warnings) != 1 {
		t.Fatalf("missing capabilities: warnings=%v err=%v", warnings, err)
	}
	if _, err := os.Stat(filepath.Join(out2, "capabilities", capabilitiesKeepFile)); err != nil {
		t.Fatalf("capabilities dir must stay embeddable: %v", err)
	}

	if err := os.WriteFile(filepath.Join(capDir, "bad.json"), []byte(`{"identifier":"bad","windows":["main"],"permissions":["fs:read-everything"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, warnings, err := SyncCapabilities(src, out); err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "fs:read-everything") {
		t.Fatalf("invalid capability must be reported: warnings=%v err=%v", warnings, err)
	}

	mainSrc, err := GenerateMainGo()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"//go:embed all:capabilities",
		`ipc.ParseTauriCapabilitiesFS(embeddedCapabilities, "capabilities")`,
		"router.SetPolicy(ipcPolicy)",
		"gourirt.WithIPCPolicy(ipcPolicy)",
	} {
		if !strings.Contains(string(mainSrc), want) {
			t.Errorf("generated main.go missing %q", want)
		}
	}
}
