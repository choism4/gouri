//go:build (darwin && !ios) || windows || (linux && !android)

package tauri_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

func TestApplicationPathsAndMetadata(t *testing.T) {
	guitest.Headless(t, "the application, window and webview use runtimetest.Fake")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, err := gourirt.PathFor(nil); err == nil {
		t.Error("resolver without application")
	}
	if _, err := tauricmd.ConfigFromHandle(nil); err == nil {
		t.Error("config without application")
	}
	name := "Notebook"
	dir := filepath.Join(t.TempDir(), "old data")
	cfg := tauriutils.DefaultConfig()
	cfg.ProductName = &name
	cfg.Identifier = "org.example.notebook"
	cfg.App.AppDirectoriesOverride = &tauriutils.AppDirectoriesOverride{IsDirectories: true, Directories: tauriutils.AppDirectoryOverrides{Data: &dir}}
	cfg.App.Windows = []tauriutils.WindowConfig{tauriutils.DefaultWindowConfig()}
	cfg.App.Windows[0].Create = false
	info := tauriutils.PackageInfo{Name: name, Version: "2.0.0", Authors: "One:Two", Description: "Notes", CrateName: "editor"}
	ctx := &tauri.Context{Config: cfg, PackageInfo: info, TauriCrateVersion: "2.13.1", HostCreatesWindows: true}
	native, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer native.Close()
	app, err := gourirt.AppHandleFor(native.Handle())
	if err != nil {
		t.Fatal(err)
	}
	w, err := gourirt.WindowBuilderFromConfig(app, 0).Build()
	if err != nil {
		t.Fatal(err)
	}
	v, err := gourirt.WebviewBuilderFromConfig(0).Build(w, gourirt.LogicalPosition{}, gourirt.LogicalSize{Width: 400, Height: 300})
	if err != nil {
		t.Fatal(err)
	}
	pair, ok := app.GetWebviewWindow("main")
	if !ok {
		t.Fatal("paired window")
	}
	for _, owner := range []any{app, w, v, pair} {
		paths, err := gourirt.PathFor(owner)
		if err != nil {
			t.Fatal(err)
		}
		if data, err := paths.AppDataDir(); err != nil || data != dir {
			t.Errorf("app data dir: %q %v", data, err)
		}
		want := filepath.Join(dir, "old.json")
		if path, err := paths.Resolve("old.json", gourirt.BaseDirectoryAppData); err != nil || path != want {
			t.Errorf("resolve: %q %v", path, err)
		}
		if path, err := paths.Parse("$APPDATA/old.json"); err != nil || path != want {
			t.Errorf("parse: %q %v", path, err)
		}
	}
	a, err := app.Config()
	if err != nil {
		t.Fatal(err)
	}
	originalTitle := a.App.Windows[0].Title
	a.Identifier = "another"
	*a.ProductName = "changed"
	a.App.Windows[0].Title = "changed"
	*a.App.AppDirectoriesOverride.Directories.Data = "changed"
	metadata := app.PackageInfo()
	if metadata != info {
		t.Fatalf("package %+v", metadata)
	}
	metadata.Name = "changed"
	b, err := app.Config()
	if err != nil || b.Identifier != "org.example.notebook" || *b.ProductName != name || b.App.Windows[0].Title != originalTitle || app.PackageInfo() != info {
		t.Fatalf("a config snapshot changed the app: %v", err)
	}
	if got, err := app.Path().AppDataDir(); err != nil || got != dir {
		t.Fatalf("a config edit changed the resolver: %q %v", got, err)
	}
}
