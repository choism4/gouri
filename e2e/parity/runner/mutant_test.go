package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestTheBrokenBuildStillBreaksSomething makes the broken sources of build-mutant.sh for both systems. Without
// it, a line that has moved is only noticed on the runner.
func TestTheBrokenBuildStillBreaksSomething(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	for goos, files := range map[string][]string{
		"Darwin":  {"darwin/window_delegate.go", "darwin/window_native.go"},
		"Windows": {"windows/event_loop_windows.go", "windows/window_state.go"},
	} {
		cmd := exec.Command(bash, "../ci/build-mutant.sh", filepath.ToSlash(t.TempDir()), "--check")
		cmd.Env = append(os.Environ(), "PARITY_MUTANT_OS="+goos)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%s: %v\n%s", goos, err, out)
		}
		for _, file := range files {
			if !strings.Contains(string(out), file) {
				t.Errorf("%s: %s is not changed: %s", goos, file, out)
			}
		}
	}
}
