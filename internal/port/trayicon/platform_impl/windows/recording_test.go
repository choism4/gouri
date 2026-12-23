// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/trayicon"
)

// TestMatchesRecording runs the scenarios on the fake Windows, on every system, and compares them with
// what the unmodified crate did on a real one. Left out are those for which one needs its image loader.
func TestMatchesRecording(t *testing.T) {
	var out bytes.Buffer
	s, r := newFakeSys(t, &out)
	r.base = trayicon.NextInternalID()
	skip := func(title string) bool { return strings.HasSuffix(title, "(needs Windows)") }
	r.scenarioFile("scenarios.txt", skip)
	if path := os.Getenv("TRAY_GO_OUTPUT"); path != "" {
		if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/upstream.txt")
	if err != nil {
		t.Fatal(err)
	}
	compareLogs(t, 34, string(want), out.String(), skip)
	s.checkNothingLeft()
}
