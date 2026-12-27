package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/migrate"
)

// Tauri CLI 2.12.6 starts watching the configured folders, or the CLI
// selection when specified, including file types outside the source list.
func TestDevAdditionalWatchFolders(t *testing.T) {
	base := t.TempDir()
	app := filepath.Join(base, "backend")
	writeTestFile(t, filepath.Join(app, "main.go"), "package main\n")
	shared := filepath.Join(base, "shared")
	writeTestFile(t, filepath.Join(shared, ".taurignore"), "*.ignored\n!important.ignored\n")
	writeTestFile(t, filepath.Join(shared, "nested/.extra-ignore"), "skip.data\n")
	t.Setenv("TAURI_CLI_WATCHER_IGNORE_FILENAME", ".extra-ignore")
	for _, file := range []string{"nested/details.txt", "ignore.ignored", "top.bin", "important.ignored", "nested/skip.data"} {
		writeTestFile(t, filepath.Join(shared, file), "old")
	}
	var warnings bytes.Buffer
	folders := resolveWatchFolders(app, []string{"../shared", "../missing", shared}, &warnings)
	if len(folders) != 1 || !strings.Contains(warnings.String(), "missing") {
		t.Fatalf("watch roots %v, warnings %q", folders, warnings.String())
	}
	w, err := newDevWatcher(app, folders...)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		file string
		want bool
	}{
		{"shared/nested/details.txt", true},
		{"shared/ignore.ignored", false},
		{"shared/top.bin", true},
		{"override/first.x", false},
		{"shared/important.ignored", true},
		{"shared/nested/skip.data", false},
		{"shared/gen/build.js", false},
		{"shared/node_modules/module/index.js", false},
		{"shared/Cargo.lock", false},
		{"backend/main.go", true},
	} {
		writeTestFile(t, filepath.Join(base, c.file), "replacement")
		if changed, err := w.poll(); err != nil || changed != c.want {
			t.Errorf("%s changed = %t, %v, want %t", c.file, changed, err, c.want)
		}
		if changed, err := w.poll(); err != nil || changed {
			t.Fatalf("idle poll after %s changed = %t, %v", c.file, changed, err)
		}
	}
	if err := os.Remove(filepath.Join(shared, "top.bin")); err != nil {
		t.Fatal(err)
	}
	if changed, err := w.poll(); err != nil || !changed {
		t.Errorf("removed file changed = %t, %v", changed, err)
	}
}

func TestAdditionalWatchFolderTranslation(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "src-tauri")
	writeTestFile(t, filepath.Join(src, "src/main.rs"), "fn main() {}\n")
	for _, key := range []string{"additionalWatchFolders", "additional-watch-folders", "additional-watch-directories"} {
		writeTestFile(t, filepath.Join(src, "tauri.conf.json"), `{"identifier":"org.example.notes","build":{"`+key+`":["../shared","data"]}}`)
		result, err := migrate.TranslateProjectConfig(migrate.ProjectConfigOptions{
			SrcTauriDir: src, OutputDir: filepath.Join(base, "go", "backend"), ProjectRoot: base,
		})
		if err != nil {
			t.Fatal(err)
		}
		folders := result.Config.Build.AdditionalWatchFolders
		if strings.Join(folders, ",") != "../../shared,../../src-tauri/data" {
			t.Errorf("%s resolved to %v", key, folders)
		}
	}
	for _, invalid := range []string{"null", `"dir"`, "[null]", "[123]"} {
		_, _, err := migrate.TranslateConfigBytes([]byte(`{"identifier":"org.example.notes","build":{"additionalWatchFolders":`+invalid+`}}`), "notes")
		if err == nil || !strings.Contains(err.Error(), "additionalWatchFolders") {
			t.Errorf("invalid %s returned %v", invalid, err)
		}
	}
}

func TestDevNoWatchRunsOnce(t *testing.T) {
	app := t.TempDir()
	writeTestFile(t, filepath.Join(app, "main.go"), "package main\nfunc main(){ println(\"started\") }\n")
	writeTestFile(t, filepath.Join(app, "go.mod"), "module example.org/notes\n\ngo 1.25.0\n")
	var output, errors bytes.Buffer
	if err := RunDev([]string{"--dir", app, "--additional-watch-folders", "../missing", "--no-watch"}, &output, &errors); err != nil {
		t.Fatalf("dev --no-watch: %v\n%s", err, errors.String())
	}
	if strings.Contains(output.String(), "watching") || strings.Contains(errors.String(), "missing") || strings.Count(errors.String(), "started") != 1 {
		t.Fatalf("dev --no-watch output %q, stderr %q", output.String(), errors.String())
	}
}
