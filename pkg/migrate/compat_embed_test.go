package migrate

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isCompatTestFile(name string) bool {
	return name == "test.mjs" ||
		strings.HasSuffix(name, ".test.js") ||
		strings.HasSuffix(name, ".test.mjs") ||
		strings.HasSuffix(name, "_test.js")
}

func TestEmbeddedCompatMatchesCanonical(t *testing.T) {
	canonicalDir := filepath.Join("..", "..", "js", "@gouri-apps", "tauri-compat")
	embeddedDiskDir := "compat_assets"

	canonicalEntries, err := os.ReadDir(canonicalDir)
	if err != nil {
		t.Fatalf("read canonical compat dir %q: %v", canonicalDir, err)
	}

	canonicalFiles := make(map[string][]byte)
	for _, entry := range canonicalEntries {
		if entry.IsDir() || isCompatTestFile(entry.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(canonicalDir, entry.Name()))
		if err != nil {
			t.Fatalf("read canonical file %q: %v", entry.Name(), err)
		}
		canonicalFiles[entry.Name()] = data
	}
	if len(canonicalFiles) == 0 {
		t.Fatalf("expected non-empty canonical compat files in %q", canonicalDir)
	}

	// Verify on-disk compat_assets/ matches canonical 1:1.
	diskEntries, err := os.ReadDir(embeddedDiskDir)
	if err != nil {
		t.Fatalf("read compat_assets dir: %v", err)
	}
	diskSet := make(map[string]bool, len(diskEntries))
	for _, entry := range diskEntries {
		if entry.IsDir() {
			t.Fatalf("unexpected directory %q in compat_assets", entry.Name())
		}
		if strings.HasSuffix(entry.Name(), ".go") {
			continue // the compatassets package that embeds the files
		}
		diskSet[entry.Name()] = true
		want, ok := canonicalFiles[entry.Name()]
		if !ok {
			t.Fatalf("unexpected extra file %q in compat_assets not present in canonical %q", entry.Name(), canonicalDir)
		}
		got, err := os.ReadFile(filepath.Join(embeddedDiskDir, entry.Name()))
		if err != nil {
			t.Fatalf("read compat_assets/%s: %v", entry.Name(), err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("compat_assets/%s drifted from canonical %s/%s", entry.Name(), canonicalDir, entry.Name())
		}
	}
	for name := range canonicalFiles {
		if !diskSet[name] {
			t.Errorf("canonical file %q is missing from compat_assets/", name)
		}
	}

	// Verify embedded FS and ExtractCompatShim match canonical 1:1.
	fsEntries, err := fs.ReadDir(compatAssetsFS, ".")
	if err != nil {
		t.Fatalf("fs.ReadDir(compatAssetsFS): %v", err)
	}
	if len(fsEntries) != len(canonicalFiles) {
		t.Fatalf("embedded FS file count = %d, want %d", len(fsEntries), len(canonicalFiles))
	}

	destDir := filepath.Join(t.TempDir(), ".gouri", "tauri-compat")
	written, err := ExtractCompatShim(destDir)
	if err != nil {
		t.Fatalf("ExtractCompatShim failed: %v", err)
	}
	if len(written) != len(canonicalFiles) {
		t.Fatalf("ExtractCompatShim wrote %d files, want %d", len(written), len(canonicalFiles))
	}

	for name, want := range canonicalFiles {
		got, err := os.ReadFile(filepath.Join(destDir, name))
		if err != nil {
			t.Fatalf("read extracted %q: %v", name, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("extracted %q is not byte-identical to canonical", name)
		}
	}
}

func TestTauriCompatAliasesMatchEmbeddedAssetsAndExports(t *testing.T) {
	pkgBytes, err := fs.ReadFile(compatAssetsFS, "package.json")
	if err != nil {
		t.Fatalf("read embedded package.json: %v", err)
	}
	var pkg struct {
		Exports map[string]struct {
			Types  string `json:"types"`
			Import string `json:"import"`
		} `json:"exports"`
	}
	if err := json.Unmarshal(pkgBytes, &pkg); err != nil {
		t.Fatalf("parse package.json: %v", err)
	}

	aliases := TauriCompatAliases()
	required := map[string]bool{
		"@tauri-apps/api/tray":               false,
		"@tauri-apps/api/menu":               false,
		"@tauri-apps/plugin-global-shortcut": false,
		"@tauri-apps/plugin-autostart":       false,
		"@tauri-apps/plugin-window-state":    false,
		"@tauri-apps/plugin-deep-link":       false,
		"@tauri-apps/plugin-sql":             false,
	}

	rootAPIIndex := -1
	for i, alias := range aliases {
		if alias.Module == "@tauri-apps/api" {
			rootAPIIndex = i
		} else if strings.HasPrefix(alias.Module, "@tauri-apps/api/") && rootAPIIndex >= 0 {
			t.Errorf("subpath alias %q appears after root @tauri-apps/api", alias.Module)
		}
		if _, ok := required[alias.Module]; ok {
			required[alias.Module] = true
		}
		if _, err := fs.Stat(compatAssetsFS, alias.JSFile); err != nil {
			t.Errorf("alias %q JS file %q missing from embedded compat_assets: %v", alias.Module, alias.JSFile, err)
		}
		if _, err := fs.Stat(compatAssetsFS, alias.TypesFile); err != nil {
			t.Errorf("alias %q types file %q missing from embedded compat_assets: %v", alias.Module, alias.TypesFile, err)
		}
		exp, ok := pkg.Exports[alias.SubpathKey]
		if !ok {
			t.Errorf("alias %q subpath %q missing from package.json exports", alias.Module, alias.SubpathKey)
			continue
		}
		if exp.Import != "./"+alias.JSFile {
			t.Errorf("package.json exports[%q].import = %q, want ./%s", alias.SubpathKey, exp.Import, alias.JSFile)
		}
		if exp.Types != "./"+alias.TypesFile {
			t.Errorf("package.json exports[%q].types = %q, want ./%s", alias.SubpathKey, exp.Types, alias.TypesFile)
		}
	}

	for mod, seen := range required {
		if !seen {
			t.Errorf("required Wave 1 alias %q missing from TauriCompatAliases()", mod)
		}
	}
}
