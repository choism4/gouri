package tauri_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

func TestAdapterProcessAndDialogServices(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")

	t.Run("exit_code_skips_veto", func(t *testing.T) {
		var vetoed bool
		var gotErr error
		onGlass(t, func(d *desk, _ *desktopadapter.Options) {
			d.hooks.OnExitRequested = func() bool { vetoed = true; return false }
		}, func(d *desk, _ *glass) {
			svc := desktopowner.ProcessService()
			if svc == nil {
				t.Fatal("desktopowner.ProcessService() is nil after desktopadapter.New")
			}
			if err := svc.Exit(42); !errors.Is(err, desktopadapter.ErrNoApplication) {
				t.Fatalf("Exit before Run = %v, want ErrNoApplication", err)
			}
			d.create("main")
			r := ipc.NewRouter()
			r.SetPolicy(&ipc.IPCPolicy{Rules: []ipc.CapabilityRule{{ID: "proc", Windows: []string{"main"}, AllowedOrigins: []string{"gouri://localhost"}, AllowedCommands: []string{plugin.CmdProcessExit, plugin.CmdProcessRelaunch}}}})
			if err := plugin.NewProcessPlugin().RegisterOnRouter(r); err != nil {
				t.Fatal(err)
			}
			go func() {
				d.running()
				resp := r.HandleWithOrigin(context.Background(), "main", "gouri://localhost", core.InvokeRequest{
					ID:   "p1",
					Cmd:  plugin.CmdProcessExit,
					Args: json.RawMessage(`{"code":42}`),
				})
				if !resp.OK {
					t.Errorf("plugin:process|exit failed: %v", resp.Error)
				}
			}()
			gotErr = d.Run()
			var exitErr desktopadapter.ExitError
			if !errors.As(gotErr, &exitErr) || exitErr.Code != 42 {
				t.Fatalf("Run() = %v, want ExitError{42}", gotErr)
			}
			if vetoed {
				t.Fatal("OnExitRequested vetoed explicit plugin:process|exit")
			}
			if err := svc.Exit(1); !errors.Is(err, desktopadapter.ErrStopped) {
				t.Fatalf("Exit after Run = %v, want ErrStopped", err)
			}
			svc.Cleanup() // safe after end
		})
	})

	t.Run("restart_via_process_plugin", func(t *testing.T) {
		var restarted bool
		onGlass(t, func(d *desk, o *desktopadapter.Options) {
			restarted = false // for every system
			o.Restart = func(tauriutils.Env) error {
				if restarted || d.system.closed {
					t.Error("not once in the last event")
				}
				restarted = true
				return nil
			}
		}, func(d *desk, _ *glass) {
			svc := desktopowner.ProcessService()
			if err := svc.Restart(); !errors.Is(err, desktopadapter.ErrNoApplication) {
				t.Fatalf("Restart before Run = %v, want ErrNoApplication", err)
			}
			d.create("main")
			r := ipc.NewRouter()
			r.SetPolicy(&ipc.IPCPolicy{Rules: []ipc.CapabilityRule{{ID: "proc", Windows: []string{"main"}, AllowedOrigins: []string{"gouri://localhost"}, AllowedCommands: []string{plugin.CmdProcessExit, plugin.CmdProcessRelaunch}}}})
			if err := plugin.NewProcessPlugin().RegisterOnRouter(r); err != nil {
				t.Fatal(err)
			}
			go func() {
				d.running()
				resp := r.HandleWithOrigin(context.Background(), "main", "gouri://localhost", core.InvokeRequest{
					ID:  "p2",
					Cmd: plugin.CmdProcessRelaunch,
				})
				if !resp.OK {
					t.Errorf("plugin:process|relaunch failed: %v", resp.Error)
				}
			}()
			if err := d.Run(); err != nil {
				t.Fatalf("Run() = %v", err)
			}
			if !restarted {
				t.Fatal("Options.Restart was not called")
			}
			if err := svc.Restart(); !errors.Is(err, desktopadapter.ErrStopped) {
				t.Fatalf("Restart after Run = %v, want ErrStopped", err)
			}
		})
	})

	t.Run("dialog_call_and_parent", func(t *testing.T) {
		onGlass(t, func(d *desk, o *desktopadapter.Options) {
			o.Settings.GOOS = map[string]string{"macOS": "darwin", "Windows": "windows", "Linux": "linux"}[d.t.Name()[len(d.t.Name())-len("macOS"):]]
			if o.Settings.GOOS == "" {
				for k, v := range map[string]string{"macOS": "darwin", "Windows": "windows", "Linux": "linux"} {
					if len(d.t.Name()) >= len(k) && d.t.Name()[len(d.t.Name())-len(k):] == k {
						o.Settings.GOOS = v
					}
				}
			}
		}, func(d *desk, _ *glass) {
			svc := desktopowner.DialogService()
			if svc == nil {
				t.Errorf("desktopowner.DialogService() is nil after desktopadapter.New")
				return
			}
			d.create("main")
			var onOwner bool
			var parent, missing, empty uintptr
			go func() {
				d.running()
				if err := svc.Call(func() {
					onOwner = goroutine() == d.system.owner
					parent = svc.Parent("main")
					missing = svc.Parent("gone")
					empty = svc.Parent("")
				}); err != nil {
					t.Errorf("Dialog.Call: %v", err)
				}
				d.Quit()
			}()
			if err := d.Run(); err != nil {
				t.Errorf("Run() = %v", err)
				return
			}
			if !onOwner {
				t.Errorf("Dialog.Call did not run on owner thread")
			}
			if parent == 0 {
				t.Errorf("Dialog.Parent(main) = 0, want non-zero borrowed handle")
			}
			if missing != 0 || empty != 0 {
				t.Errorf("unexpected non-zero parent for missing=%#x empty=%#x", missing, empty)
			}
			if err := svc.Call(func() { t.Error("called after stop") }); !errors.Is(err, desktopadapter.ErrStopped) {
				t.Errorf("Call after Run = %v, want ErrStopped", err)
			}
		})
	})
}
