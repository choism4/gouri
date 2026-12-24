//go:build darwin && !ios

// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriutils

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
)

const (
	startupTestEnv  = "GOURI_STARTUP_TEST"
	startupTestGone = "GOURI_STARTUP_GONE"
)

// A library that is loaded with the program can take a variable out of the environment before the Go
// runtime looks behind it for the path of the program, where os.Executable then finds nothing.
func TestStartingBinaryAfterUnsetenvInAConstructor(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which prints a path")
	if os.Getenv(startupTestEnv) != "" {
		if _, there := os.LookupEnv(startupTestGone); there {
			t.Fatal("the constructor did not run")
		}
		path, err := CurrentExe()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = os.Stdout.WriteString("path=" + path + "\n")
		return
	}
	cc, err := exec.LookPath("cc")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal(err)
		}
		t.Skip("no C compiler:", err)
	}
	dir := t.TempDir()
	source, library := filepath.Join(dir, "gone.c"), filepath.Join(dir, "gone.dylib")
	if err := os.WriteFile(source, []byte("#include <stdlib.h>\n__attribute__((constructor)) static void start(void) { unsetenv(\""+startupTestGone+"\"); }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(cc, "-dynamiclib", "-o", library, source).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// A link on the way is an error on macOS, and temporary folders have one.
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestStartingBinaryAfterUnsetenvInAConstructor$", "-test.v")
	cmd.Env = append(os.Environ(), startupTestEnv+"=1", startupTestGone+"=1", "DYLD_INSERT_LIBRARIES="+library)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "path="+exe+"\n") {
		t.Errorf("%v, want path=%s in\n%s", err, exe, out)
	}
}
