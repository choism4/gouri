package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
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

// What cannot be ended within the limit is an error with its name.
func TestEndStartedNamesWhatIsLeft(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	want := "sleep (" + strconv.Itoa(cmd.Process.Pid) + ")"
	const noSignal = syscall.Signal(0)
	if err := endStarted(cmd.Process.Pid, "GOURI_TEST_APP=none", noSignal, 50*time.Millisecond); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error %v, want it to name %s", err, want)
	}
}

// running says no about a process that has ended and waits for its parent to ask.
func running(pid string) bool {
	stat, err := os.ReadFile("/proc/" + pid + "/stat")
	return err == nil && !strings.Contains(string(stat), ") Z ")
}
