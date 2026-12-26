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
	startupTestEnv   = "GOURI_STARTUP_TEST"
	startupTestGone  = "GOURI_STARTUP_GONE"
	startupTestAdded = "GOURI_STARTUP_ADDED"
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
	exe, out := startWithConstructor(t, `unsetenv("`+startupTestGone+`");`)
	if !strings.Contains(out, "path="+exe+"\n") {
		t.Errorf("want path=%s in\n%s", exe, out)
	}
}

// setenv moves the environment, and then the Go runtime does not see what a library changes.
func TestEnvironmentAfterSetenvInAConstructor(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which prints variables")
	if os.Getenv(startupTestEnv) != "" {
		// Without SIP, as on the hosted runners, env would load the library too, and dyld ends an arm64e program for one
		// that is arm64.
		_ = os.Unsetenv("DYLD_INSERT_LIBRARIES")
		out, err := exec.Command("/usr/bin/env").Output()
		if err != nil {
			t.Fatal(err)
		}
		for name, entries := range map[string][]string{"own": os.Environ(), "child": strings.Split(string(out), "\n")} {
			for _, entry := range entries {
				if strings.HasPrefix(entry, "GOURI_STARTUP_") {
					_, _ = os.Stdout.WriteString(name + " " + entry + "\n")
				}
			}
		}
		return
	}
	_, out := startWithConstructor(t, `setenv("`+startupTestAdded+`", "a=b", 1); unsetenv("`+startupTestGone+`");`)
	for _, name := range []string{"own", "child"} {
		if !strings.Contains(out, name+" "+startupTestAdded+"=a=b\n") || strings.Contains(out, name+" "+startupTestGone) {
			t.Errorf("%s: want %s and not %s in\n%s", name, startupTestAdded, startupTestGone, out)
		}
	}
}

// startWithConstructor runs the calling test again in a process of its own, with a library whose constructor
// runs code first. It returns the path of the program and what it wrote.
func startWithConstructor(t *testing.T, code string) (exe, output string) {
	t.Helper()
	cc, err := exec.LookPath("cc")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal(err)
		}
		t.Skip("no C compiler:", err)
	}
	dir := t.TempDir()
	source, library := filepath.Join(dir, "start.c"), filepath.Join(dir, "start.dylib")
	if err := os.WriteFile(source, []byte("#include <stdlib.h>\n__attribute__((constructor)) static void start(void) { "+code+" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(cc, "-dynamiclib", "-o", library, source).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if exe, err = os.Executable(); err != nil {
		t.Fatal(err)
	}
	// A link on the way is an error on macOS, and temporary folders have one.
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^"+t.Name()+"$", "-test.v")
	cmd.Env = append(os.Environ(), startupTestEnv+"=1", startupTestGone+"=1", "DYLD_INSERT_LIBRARIES="+library)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return exe, string(out)
}
