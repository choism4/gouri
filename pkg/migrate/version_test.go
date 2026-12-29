package migrate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectVersionSources(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "app", "src-tauri")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("Cargo.toml", "[package]\nversion = '4.0.1'\n")
	write("../package.json", `{"version":"2.3.4-beta.1"}`)
	write("../../outside.json", `{"version":"9.9.9"}`)
	write("invalid.json", `{"version":"bad"}`)
	for _, tc := range []struct{ body, want string }{
		{`{}`, "4.0.1"}, {`{"version":"1.0.0"}`, "1.0.0"}, {`{"version":"../package.json"}`, "2.3.4-beta.1"},
		{`{"version":"../../outside.json"}`, ""}, {`{"version":"missing.json"}`, ""}, {`{"version":"invalid.json"}`, ""},
	} {
		write("tauri.conf.json", tc.body)
		cfg, _, err := TranslateConfig(dir)
		if (err != nil) != (tc.want == "") || cfg.Version != tc.want {
			t.Errorf("%s: version=%q err=%v", tc.body, cfg.Version, err)
		}
	}
}
