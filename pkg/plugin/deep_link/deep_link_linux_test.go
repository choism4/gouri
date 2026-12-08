//go:build linux

package deep_link

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeXDG struct {
	bin  string
	log  string
	data string
}

// newFakeXDG puts scripted xdg-mime / update-desktop-database on a PATH that
// holds nothing else, and points XDG_DATA_HOME at a temp dir.
func newFakeXDG(t *testing.T, scripts map[string]string) fakeXDG {
	t.Helper()
	root := t.TempDir()
	f := fakeXDG{bin: filepath.Join(root, "bin"), log: filepath.Join(root, "calls.log"), data: filepath.Join(root, "data")}
	if err := os.MkdirAll(f.bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range scripts {
		script := "#!/bin/sh\necho \"" + name + " $*\" >> \"" + f.log + "\"\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(f.bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", f.bin+":/usr/bin:/bin")
	t.Setenv("XDG_DATA_HOME", f.data)
	return f
}

func (f fakeXDG) calls(t *testing.T) string {
	raw, err := os.ReadFile(f.log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(raw)
}

var testCfg = RegistrationConfig{Identifier: "com.example.app", AppName: "App", ExecutablePath: "/opt/app/bin"}

const handlerFile = "com.example.app-myapp-handler.desktop"

func TestLinuxRegisterSetsDefaultAndRefreshesDatabase(t *testing.T) {
	f := newFakeXDG(t, map[string]string{"xdg-mime": "exit 0", "update-desktop-database": "exit 0"})
	if err := defaultBackend().Register("myapp", testCfg); err != nil {
		t.Fatalf("Register: %v", err)
	}
	apps := filepath.Join(f.data, "applications")
	if _, err := os.Stat(filepath.Join(apps, handlerFile)); err != nil {
		t.Fatalf("handler file not written: %v", err)
	}
	calls := f.calls(t)
	if !strings.Contains(calls, "update-desktop-database "+apps+"\n") {
		t.Errorf("update-desktop-database not run on %s; calls:\n%s", apps, calls)
	}
	if !strings.Contains(calls, "xdg-mime default "+handlerFile+" x-scheme-handler/myapp\n") {
		t.Errorf("xdg-mime default not run; calls:\n%s", calls)
	}
}

func TestLinuxRegisterReportsXDGMimeFailure(t *testing.T) {
	newFakeXDG(t, map[string]string{"xdg-mime": "echo 'mimeapps.list is read-only' >&2; exit 1"})
	err := defaultBackend().Register("myapp", testCfg)
	if err == nil || !strings.Contains(err.Error(), "mimeapps.list is read-only") {
		t.Fatalf("Register error = %v, want the xdg-mime failure", err)
	}
}

func TestLinuxRegisterRequiresXDGMime(t *testing.T) {
	f := newFakeXDG(t, map[string]string{"update-desktop-database": "exit 0"})
	// Only the fake tools: a system xdg-mime must not be found.
	t.Setenv("PATH", f.bin)
	if err := defaultBackend().Register("myapp", testCfg); err == nil || !strings.Contains(err.Error(), "xdg-mime") {
		t.Fatalf("Register error = %v, want a missing xdg-mime error", err)
	}
}

func TestLinuxRegisterReportsDatabaseUpdateFailure(t *testing.T) {
	newFakeXDG(t, map[string]string{"xdg-mime": "exit 0", "update-desktop-database": "echo 'cannot write cache' >&2; exit 1"})
	err := defaultBackend().Register("myapp", testCfg)
	if err == nil || !strings.Contains(err.Error(), "cannot write cache") {
		t.Fatalf("Register error = %v, want the update-desktop-database failure", err)
	}
}

func TestLinuxRegisterWithoutDatabaseTool(t *testing.T) {
	f := newFakeXDG(t, map[string]string{"xdg-mime": "exit 0"})
	if err := defaultBackend().Register("myapp", testCfg); err != nil {
		t.Fatalf("Register without update-desktop-database: %v", err)
	}
	if !strings.Contains(f.calls(t), "xdg-mime default") {
		t.Fatal("xdg-mime default not run")
	}
}

func TestLinuxIsRegisteredFollowsXDGMime(t *testing.T) {
	cases := []struct {
		name, script string
		want         bool
	}{
		{"ours", "echo " + handlerFile, true},
		{"other app is default", "echo other-browser.desktop", false},
		{"no default", "exit 4", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeXDG(t, map[string]string{
				"xdg-mime": `if [ "$1" = query ]; then ` + c.script + `; fi`,
			})
			apps := filepath.Join(f.data, "applications")
			if err := os.MkdirAll(apps, 0o755); err != nil {
				t.Fatal(err)
			}
			// Our handler file exists in every case; only xdg-mime decides.
			if err := os.WriteFile(filepath.Join(apps, handlerFile), []byte("[Desktop Entry]\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := defaultBackend().IsRegistered("myapp", testCfg)
			if err != nil {
				t.Fatalf("IsRegistered: %v", err)
			}
			if got != c.want {
				t.Fatalf("IsRegistered = %v, want %v", got, c.want)
			}
		})
	}
}

func TestLinuxIsRegisteredReportsXDGMimeError(t *testing.T) {
	newFakeXDG(t, map[string]string{"xdg-mime": "echo 'broken' >&2; exit 2"})
	if _, err := defaultBackend().IsRegistered("myapp", testCfg); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("IsRegistered error = %v, want the xdg-mime failure", err)
	}
}
