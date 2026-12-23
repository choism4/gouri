// Package guitest gates tests that open native windows or send OS input.
//
// Such tests take over the desktop of whoever runs them: windows appear and
// steal focus, the system clipboard is overwritten, and injected clicks and
// keystrokes land wherever the pointer is. They run only when the
// GOURI_GUI_TESTS environment variable is exactly "1". The CI workflows set it;
// nothing else should.
package guitest

import (
	"fmt"
	"os"
	"testing"
)

// Env is the environment variable that opts in to GUI tests.
const Env = "GOURI_GUI_TESTS"

// Enabled reports whether GUI tests may run in this process.
func Enabled() bool { return os.Getenv(Env) == "1" }

// SkipReason is the message printed when a GUI test or script is skipped.
func SkipReason(what string) string {
	return fmt.Sprintf("%s opens native windows or sends OS input; set %s=1 to run it (CI sets it; do not run it on a desktop someone is using)", what, Env)
}

// Require skips the calling test unless GUI tests are enabled. On Windows it then waits for
// its turn: see LockDesktop. Call it before anything that needs a cleanup, so that the
// windows of the test are closed when the next one starts.
func Require(t testing.TB) {
	t.Helper()
	refuseHeadless(t, "guitest.Require")
	if !Enabled() {
		t.Skip("skipping GUI test: " + SkipReason("this test"))
	}
	LockDesktop(t)
}
