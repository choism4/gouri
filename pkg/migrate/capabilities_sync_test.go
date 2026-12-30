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
		`ipc.LoadProjectCapabilities(embeddedCapabilities, "capabilities", cfg)`,
		"router.SetPolicy(ipcPolicy)",
		"gourirt.WithCapabilityRouter(router)",
		"gourirt.WithIPCPolicy(ipcPolicy)",
	} {
		if !strings.Contains(string(mainSrc), want) {
			t.Errorf("generated main.go missing %q", want)
		}
	}
}

// Regression (review of #12, finding 5): re-running migrate only copied and
// overwrote, so a capability deleted (revoked) from src-tauri/capabilities was
// still embedded and enforced by the migrated binary.
func TestSyncCapabilitiesRemovesRevokedCapabilities(t *testing.T) {
	src := t.TempDir()
	out := t.TempDir()
	capDir := filepath.Join(src, "capabilities")
	if err := os.MkdirAll(capDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(capDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("default.json", `{"identifier":"default","windows":["main"],"permissions":["core:default"]}`)
	write("admin.json", `{"identifier":"admin","windows":["main"],"permissions":["fs:allow-write-file"]}`)
	if _, _, err := SyncCapabilities(src, out); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(capDir, "admin.json")); err != nil {
		t.Fatal(err)
	}
	_, warnings, err := SyncCapabilities(src, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "admin.json") {
		t.Fatalf("revocation must be reported: %v", warnings)
	}
	if _, err := os.Stat(filepath.Join(out, "capabilities", "admin.json")); !os.IsNotExist(err) {
		t.Fatalf("revoked capability still present: %v", err)
	}
	pol, err := ipc.ParseTauriCapabilitiesFS(os.DirFS(out), "capabilities")
	if err != nil {
		t.Fatal(err)
	}
	if err := pol.Authorize("main", "gouri://localhost", "", "plugin:fs|write_file"); err == nil {
		t.Fatal("revoked fs:allow-write-file is still granted")
	}

	// Removing the whole directory revokes everything that was synced.
	if err := os.RemoveAll(capDir); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SyncCapabilities(src, out); err != nil {
		t.Fatal(err)
	}
	if left, _, _ := capabilityFileNames(filepath.Join(out, "capabilities")); len(left) != 0 {
		t.Fatalf("capabilities left after the source directory was removed: %v", left)
	}
}

func TestSyncCapabilitiesUsesLockedTauriVersion(t *testing.T) {
	const permission = "core:tray:allow-show-menu"
	for _, version := range []string{"2.12.7", "2.13.1"} {
		t.Run(version, func(t *testing.T) {
			root, out := t.TempDir(), t.TempDir()
			dir := filepath.Join(root, "src-tauri")
			writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"identifier":"org.example.viewer","version":"2.13.1"}`)
			writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='viewer'\nversion='1.0.0'\n[dependencies]\ntauri='2'\n")
			writeFile(t, filepath.Join(dir, "Cargo.lock"), `version = 4
[[package]]
name = "viewer"
version = "1.0.0"
dependencies = ["tauri"]
[[package]]
name = "tauri"
version = "`+version+`"
`)
			writeFile(t, filepath.Join(dir, "capabilities", "tray.json"), `{"identifier":"tray","windows":["main"],"permissions":["`+permission+`"]}`)
			result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, ProjectRoot: root})
			if err != nil {
				t.Fatal(err)
			}
			configs, err := configByPlatform(result)
			if err != nil {
				t.Fatal(err)
			}
			_, warnings, err := syncCapabilities(dir, out, configs)
			if err != nil {
				t.Fatal(err)
			}
			_, err = ipc.LoadProjectCapabilities(os.DirFS(out), "capabilities", result.Config)
			if version == "2.13.1" {
				if len(warnings) != 0 || err != nil {
					t.Fatalf("unexpected warnings %v or error %v", warnings, err)
				}
			} else if len(warnings) != 1 || !strings.Contains(warnings[0], permission) || err == nil || !strings.Contains(err.Error(), permission) {
				t.Fatalf("want %s rejected at migration and startup, got %v and %v", permission, warnings, err)
			}
		})
	}
}
