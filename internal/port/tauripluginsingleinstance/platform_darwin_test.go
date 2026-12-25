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
		})
	}()
	if err := notifySingletonWithData(sock, []string{"/bin/app", "--flag", "val"}, "/tmp/work"); err != nil {
		t.Fatalf("notify: %v", err)
	}
	<-done
	if gotCwd != "/tmp/work" || !reflect.DeepEqual(gotArgs, []string{"/bin/app", "--flag", "val"}) {
		t.Fatalf("roundtrip mismatch: cwd=%q args=%v", gotCwd, gotArgs)
	}
}
