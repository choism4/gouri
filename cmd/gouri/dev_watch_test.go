package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	w, err := newDevWatcher(appDir, io.Discard)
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
		if err := w.ignoreOutputs(staged); err != nil {
			t.Fatal(err)
		}
	}

	stage() // the first build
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
	w, err := newDevWatcher(appDir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.ignoreOutputs(staged); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(index, []byte("<html>edited</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := w.poll(); err != nil || !changed {
		t.Fatalf("edit in the in-place frontendDist not detected: changed=%v err=%v", changed, err)
	}
}

// newWatchFixture is an app with main.go and a ../web frontendDist, staged once as the
// first build does.
func newWatchFixture(t *testing.T) (appDir string, stage func() []string) {
	t.Helper()
	root := t.TempDir()
	appDir = filepath.Join(root, "app")
	for path, body := range map[string]string{
		filepath.Join(appDir, "main.go"):         "package main\n",
		filepath.Join(root, "web", "index.html"): "<html></html>",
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
	return appDir, func() []string {
		t.Helper()
		time.Sleep(20 * time.Millisecond)
		staged, err := devProject{dir: appDir, requireDist: true}.stageFrontend(cfg)
		if err != nil {
			t.Fatal(err)
		}
		return staged
	}
}

// Switching frontendDist from a staged copy to <app>/dist itself mid-session makes dist a
// source again: the ignore set follows the latest build instead of only growing.
func TestDevWatchIgnoreSetFollowsLatestBuild(t *testing.T) {
	appDir, stage := newWatchFixture(t)
	w, err := newDevWatcher(appDir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.ignoreOutputs(stage()); err != nil {
		t.Fatal(err)
	}
	// The next build stages nothing (frontendDist is now "dist", served in place).
	if err := w.ignoreOutputs(nil); err != nil {
		t.Fatal(err)
	}
	if changed, err := w.poll(); err != nil || changed {
		t.Fatalf("un-ignoring dist counted as a change: changed=%v err=%v", changed, err)
	}
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(appDir, "dist", "index.html"), []byte("<html>edited</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := w.poll(); err != nil || !changed {
		t.Fatalf("edit in the now-source dist hidden: changed=%v err=%v", changed, err)
	}
}

// An edit made while the first build runs is a change, not part of the baseline.
func TestDevWatchKeepsEditsDuringFirstBuild(t *testing.T) {
	appDir, stage := newWatchFixture(t)
	w, err := newDevWatcher(appDir, io.Discard) // gouri dev starts watching, then builds
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(appDir, "main.go"), []byte("package main\n\nfunc init() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.ignoreOutputs(stage()); err != nil { // the first build finishes
		t.Fatal(err)
	}
	if changed, err := w.poll(); err != nil || !changed {
		t.Fatalf("edit during the first build lost: changed=%v err=%v", changed, err)
	}
	if changed, err := w.poll(); err != nil || changed {
		t.Fatalf("the rebuild for it retriggered: changed=%v err=%v", changed, err)
	}
}

// An unreadable directory is logged once, not on every poll, and logged again only after
// it recovered and failed anew; the rest of the project is still watched.
func TestDevWatchLogsUnreadableDirectoryOnce(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions enforced for the test user")
	}
	appDir, stage := newWatchFixture(t)
	locked := filepath.Join(appDir, "locked")
	if err := os.Mkdir(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	var log bytes.Buffer
	w, err := newDevWatcher(appDir, &log)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.ignoreOutputs(stage()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if changed, err := w.poll(); err != nil || changed {
			t.Fatalf("poll %d: changed=%v err=%v", i, changed, err)
		}
	}
	if n := strings.Count(log.String(), "not watching"); n != 1 {
		t.Fatalf("logged %d times, want once:\n%s", n, log.String())
	}
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(appDir, "main.go"), []byte("package main\n\nfunc init() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := w.poll(); err != nil || !changed {
		t.Fatalf("edit next to an unreadable directory missed: changed=%v err=%v", changed, err)
	}
	if err := os.Chmod(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := w.poll(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := w.poll(); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(log.String(), "not watching"); n != 2 {
		t.Fatalf("logged %d times after recovering and failing again, want 2:\n%s", n, log.String())
	}

	// The project root itself failing is also logged once.
	var rootLog bytes.Buffer
	rw, err := newDevWatcher(appDir, &rootLog)
	if err != nil {
		t.Fatal(err)
	}
	rw.root = filepath.Join(appDir, "gone")
	for i := 0; i < 3; i++ {
		if _, err := rw.poll(); err == nil {
			t.Fatal("scan of a missing root succeeded")
		}
	}
	if n := strings.Count(rootLog.String(), "scan watch files"); n != 1 {
		t.Fatalf("root error logged %d times, want once:\n%s", n, rootLog.String())
	}
}
