package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// As the processes of WebKitGTK do, these outlive the application, and one goes on writing to HOME.
func TestRunOutputFilesEndsWhatWasStarted(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	cmd := exec.Command("sh", "-c", `
		sleep 60 & echo $!
		setsid sleep 60 & echo $!
		(while :; do mkdir -p "$HOME/cache/a/b"; done) & echo $!
		until [ -d "$HOME/cache" ]; do sleep 0.01; done`)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, stderr, err := runOutputFiles(t, cmd)
	pids := strings.Fields(string(out))
	t.Cleanup(func() {
		for _, pid := range pids {
			if n, err := strconv.Atoi(pid); err == nil && running(pid) {
				_ = syscall.Kill(n, syscall.SIGKILL)
			}
		}
	})
	if err != nil || len(pids) != 3 {
		t.Fatalf("%v, output %q, %s", err, out, stderr)
	}
	for i, what := range []string{"child", "child that left the process group", "child that writes to HOME"} {
		if running(pids[i]) {
			t.Errorf("the %s is still running", what)
		}
	}
}

// running says no about a process that has ended and waits for its parent to ask.
func running(pid string) bool {
	stat, err := os.ReadFile("/proc/" + pid + "/stat")
	return err == nil && !strings.Contains(string(stat), ") Z ")
}
