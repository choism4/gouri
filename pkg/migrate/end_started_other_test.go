//go:build !linux

package migrate

import (
	"os/exec"
	"time"
)

// trackStarted does nothing here, because what an application leaves running uses none of the
// directories that a test removes. On Windows, msedgewebview2.exe outlives it by up to three
// seconds, but has its data in the local application data. On macOS, launchd starts and ends the
// processes of WebKit, and their data is in the library of the user.
func trackStarted(*exec.Cmd) (end func(time.Duration) error) {
	return func(time.Duration) error { return nil }
}
