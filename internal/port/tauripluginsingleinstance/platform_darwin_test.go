//go:build darwin && !ios

package tauripluginsingleinstance

import (
	"net"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
)

func TestMacOSSocketRoundtrip(t *testing.T) {
	if got := socketPath("io.github.choism4.gouri.parity-test"); got != "/tmp/io_github_choism4_gouri_parity_test_si.sock" {
		t.Fatalf("socketPath = %q", got)
	}
	for _, version := range []string{"2.2.3", "2.2.4", "2.5.5"} {
		t.Run(version, func(t *testing.T) { macOSRoundtrip(t, version) })
	}
}

func macOSRoundtrip(t *testing.T, version string) {
	legacy := before(version, 2, 4)
	var listenerDir *string
	wantDir := "/tmp/work"
	if legacy {
		wantDir = "/tmp/initial"
		listenerDir = &wantDir
	}
	dir := t.TempDir()
	sock := filepath.Join(dir, "si.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() {
		_ = ln.Close()
		_ = os.Remove(sock)
	}()
	done := make(chan struct{})
	var gotArgs []string
	var gotCwd string
	go func() {
		defer close(done)
		listenForOtherInstances(ln, nil, func(_ *tauri.AppHandle, args []string, cwd string) {
			gotArgs = args
			gotCwd = cwd
			_ = ln.Close()
		}, listenerDir)
	}()
	args := []string{"/bin/app", "--flag", "", "part|two", "한 글"}
	if err := notifySingletonWithData(sock, args, "/tmp/work", legacy); err != nil {
		t.Fatalf("notify: %v", err)
	}
	<-done
	if gotCwd != wantDir || !reflect.DeepEqual(gotArgs, args) {
		t.Fatalf("roundtrip mismatch: cwd=%q args=%v", gotCwd, gotArgs)
	}
}

func TestSocketCleanupLeavesDirectory(t *testing.T) {
	path := t.TempDir()
	socketCleanup(path)
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Fatal("a directory in place of the socket was removed", err)
	}
}
