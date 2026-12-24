package desktopcontract_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/desktopcontract"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/runtime"
)

const lifecycleEnv = "GOURI_LIFECYCLE_SCENE"

// The desktop systems want the main thread, so each scene is a process of its own.
func TestMain(m *testing.M) {
	if os.Getenv(lifecycleEnv) != "" {
		result := "ok"
		if err := playLifecycle(os.Getenv(lifecycleEnv)); awaitingAdapter(err) {
			result = "awaiting the adapter"
		} else if err != nil {
			result = err.Error()
		}
		fmt.Println("\nlifecycle: " + result)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// browserScene is desktopcontract.Browser among the names of the scenes.
const browserScene = "a page"

func playBrowser() error {
	dir, err := os.MkdirTemp("", "gouri-contract")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	b, err := desktopcontract.NewBrowser(dir)
	if err != nil {
		return err
	}
	app, err := runtime.NewApp(runtime.WithOnWindowDestroyed(b.Destroyed), runtime.WithOnWindowCloseRequested(b.CloseRequested),
		runtime.WithOnNavigation(b.Navigation), runtime.WithOnPageLoad(b.PageLoad), runtime.WithOnDownload(b.Download))
	if err != nil {
		return err
	}
	return b.Play(desktopcontract.BrowserApp{
		Create: func(o core.WindowOptions) (func(string) error, error) {
			w, err := app.CreateWindow(o)
			if err != nil {
				return nil, err
			}
			return w.LoadURL, nil
		},
		Ask:  app.(plugin.WindowController).CloseWindow,
		Sync: app.(core.MainThreadDispatcher).DispatchMainSync,
		Quit: app.Quit,
		Run:  app.Run,
	})
}

func playLifecycle(name string) error {
	if name == browserScene {
		return playBrowser()
	}
	var l desktopcontract.Lifecycle
	app, err := runtime.NewApp(runtime.WithOnWindowDestroyed(l.Destroyed), runtime.WithOnExitRequested(l.ExitRequested),
		runtime.WithOnWindowCloseRequested(l.CloseRequested))
	if err != nil {
		return err
	}
	main := app.(core.MainThreadDispatcher)
	return l.Play(name, desktopcontract.LifecycleApp{
		Configure: app.Configure,
		Create: func(o core.WindowOptions) (func() error, error) {
			w, err := app.CreateWindow(o)
			if err != nil {
				return nil, err
			}
			return w.Close, nil
		},
		RequestClose: app.(interface{ CloseWindow(string) error }).CloseWindow,
		Async:        main.DispatchMainAsync,
		Sync:         main.DispatchMainSync,
		Quit:         app.Quit,
		Run:          app.Run,
	})
}

func TestLifecycle(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range append(desktopcontract.LifecycleScenes(), browserScene) {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, "-test.run=^$")
			cmd.Env = append(os.Environ(), lifecycleEnv+"="+name)
			out, err := cmd.CombinedOutput()
			if err != nil || !(strings.Contains(string(out), "\nlifecycle: ok") || strings.Contains(string(out), "\nlifecycle: awaiting the adapter")) {
				t.Fatalf("%v\n%s", err, out)
			}
		})
	}
}
