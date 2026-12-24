//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package runtime

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/pkg/core"
)

const portExitEnv = "GOURI_PORT_EXIT_TEST"

// The port owns the process, so its Run ends it with the code that plugin:process|exit has asked for. The
// main of an application knows no such error and would end with 1. CI selects this test by its name.
func TestPortOwner(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, with a runtime in memory")
	if code := os.Getenv(portExitEnv); code != "" {
		runAndExit(t, code)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for ask, want := range map[string]struct {
		code int
		out  string
	}{
		"42": {42, "cleaned up\n"}, // and nothing after Run
		"0":  {0, "cleaned up\nreturned <nil>\n"},
	} {
		cmd := exec.Command(exe, "-test.run=^TestPortOwner$")
		cmd.Env = append(os.Environ(), portExitEnv+"="+ask)
		out, err := cmd.Output()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		if code := cmd.ProcessState.ExitCode(); code != want.code || string(out) != want.out {
			t.Errorf("exit(%s): code %d with %q, want %d with %q\n%s", ask, code, out, want.code, want.out, stderrOf(exit))
		}
	}
}

func stderrOf(e *exec.ExitError) []byte {
	if e == nil {
		return nil
	}
	return e.Stderr
}

type printed struct{}

func (printed) Close() error { fmt.Println("cleaned up"); return nil }

func runAndExit(t *testing.T, ask string) {
	fake := &runtimetest.Fake{}
	inner, err := desktopadapter.New(func() (desktopadapter.Options, error) {
		return desktopadapter.Options{
			Runtime: fake,
			Builder: func(tauriruntime.RuntimeType) *tauri.Builder { return tauri.AdapterBuilderForTest(fake) },
			Thread:  func() (uint64, bool) { return 1, true },
			Windows: desktopadapter.Factory{}.Build,
			Hooks:   desktopadapter.NewHooks(desktopadapter.Callbacks{}),
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	desktopowner.OnCleanup(printed{})
	var app core.App = &portApp{platformApp: wrapPlatformApp(inner)}
	inner.SetRunEventObserver(func(e tauri.RunEvent) {
		if _, ok := e.Runtime.(tauriruntime.RunEventReady); ok {
			code := 0
			_, _ = fmt.Sscan(ask, &code)
			if err := desktopowner.ProcessService().Exit(code); err != nil {
				panic(err)
			}
		}
	})
	err = app.Run()
	fmt.Println("returned", err)
	os.Exit(0) // without the lines of the testing package
}
