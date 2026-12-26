package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

// A rebuild re-stages frontendDist into <app>/dist. The watcher must not see that copy as
// a source change, or every rebuild triggers the next one forever.
func TestDevWatchIgnoresStagedFrontendDist(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "app")
	webDir := filepath.Join(root, "web")
	for path, body := range map[string]string{
		filepath.Join(appDir, "main.go"):       "package main\n",
		filepath.Join(webDir, "index.html"):    "<html></html>",
		filepath.Join(webDir, "assets/app.js"): "console.log(1)",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := core.ParseConfig([]byte(`{"productName":"Watch","identifier":"com.example.watch","version":"1.0.0","build":{"frontendDist":"../web"}}`))
	if err != nil {
		t.Fatal(err)
	}
	proj := devProject{dir: appDir, requireDist: true}
	w, err := newDevWatcher(appDir)
	if err != nil {
		t.Fatal(err)
	}
	stage := func() {
		t.Helper()
		// The copy gets new modification times, as on a real rebuild.
		time.Sleep(20 * time.Millisecond)
		staged, err := proj.stageFrontend(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if len(staged) != 1 || staged[0] != filepath.Join(appDir, "dist") {
			t.Fatalf("staged = %v", staged)
		}
		w.ignoreOutputs(staged)
	}

	// A change during the first build is not missed, and it rebuilds once.
	if err := os.WriteFile(filepath.Join(appDir, "main.go"), []byte("package main\n\nvar edited int\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stage() // the first build
	if changed, err := w.poll(); err != nil || !changed {
		t.Fatalf("change during the first build not detected: changed=%v err=%v", changed, err)
	}
	stage()
	for i := 0; i < 3; i++ {
		if changed, err := w.poll(); err != nil || changed {
			t.Fatalf("poll %d after staging: changed=%v err=%v (the rebuild loop)", i, changed, err)
		}
		stage() // what a rebuild would do if one were triggered
	}

	// A real source edit still rebuilds, once.
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(appDir, "main.go"), []byte("package main\n\nfunc init() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := w.poll(); err != nil || !changed {
		t.Fatalf("source edit not detected: changed=%v err=%v", changed, err)
	}
	stage()
	if changed, err := w.poll(); err != nil || changed {
		t.Fatalf("rebuild after an edit retriggered: changed=%v err=%v", changed, err)
	}
}

// When frontendDist is <app>/dist itself nothing is staged, and edits there still rebuild.
func TestDevWatchKeepsInPlaceFrontendDist(t *testing.T) {
	appDir := t.TempDir()
	index := filepath.Join(appDir, "dist", "index.html")
	if err := os.MkdirAll(filepath.Dir(index), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(index, []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig([]byte(`{"productName":"Watch","identifier":"com.example.watch","version":"1.0.0","build":{"frontendDist":"dist"}}`))
	if err != nil {
		t.Fatal(err)
	}
	staged, err := devProject{dir: appDir, requireDist: true}.stageFrontend(cfg)
	if err != nil || len(staged) != 0 {
		t.Fatalf("staged = %v, %v; want nothing", staged, err)
	}
	w, err := newDevWatcher(appDir)
	if err != nil {
		t.Fatal(err)
	}
	w.ignoreOutputs(staged)
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(index, []byte("<html>edited</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := w.poll(); err != nil || !changed {
		t.Fatalf("edit in the in-place frontendDist not detected: changed=%v err=%v", changed, err)
	}
}
