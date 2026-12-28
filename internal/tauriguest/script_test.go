package tauriguest

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The two hashes are from the Cargo index and the api-iife.js inside that
// exact crate. The archive does not contain versions identical to the port.
func TestPublishedGuestScripts(t *testing.T) {
	data, err := os.ReadFile("testdata/releases.tsv")
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	current := make(map[string]string)
	for _, row := range strings.Split(strings.TrimSpace(string(data)), "\n")[1:] {
		fields := strings.Split(row, "\t")
		if len(fields) != 4 || len(fields[2]) != 64 {
			t.Fatalf("invalid release row %q", row)
		}
		plugin, version, digest := fields[0], fields[1], fields[3]
		key := plugin + "/" + version
		if seen[key] {
			t.Fatal("duplicate release", key)
		}
		seen[key] = true
		if _, ok := current[plugin]; !ok {
			name := "tauriplugin" + strings.ReplaceAll(plugin, "-", "")
			script, err := os.ReadFile(filepath.Join("..", "port", name, "api-iife.js"))
			if err != nil {
				t.Fatal(err)
			}
			current[plugin] = string(script)
		}
		script := Script(plugin, version, current[plugin])
		if got := fmt.Sprintf("%x", sha256.Sum256([]byte(script))); got != digest {
			t.Errorf("%s script digest %s, want %s", key, got, digest)
		}
	}
	if len(seen) < 346 || len(current) != 21 {
		t.Fatalf("tested %d versions of %d plugins", len(seen), len(current))
	}
	files, err := scripts.ReadDir("scripts")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(file.Name(), ".json.gz")
		b, err := scripts.ReadFile("scripts/" + file.Name())
		if err != nil {
			t.Fatal(err)
		}
		for v, body := range readScripts(b) {
			if !seen[name+"/"+v] || body == current[name] {
				t.Errorf("unreferenced script %s/%s", name, v)
			}
		}
	}
}

func TestGuestFallback(t *testing.T) {
	for _, tc := range [][2]string{{"os", ""}, {"os", "9.1.2"}, {"other", "2.0.0"}, {"../scripts/fs", "2.4.5"}, {"", "2.0.0"}} {
		if Script(tc[0], tc[1], "default") != "default" {
			t.Errorf("missing fallback for %q", tc)
		}
	}
}
