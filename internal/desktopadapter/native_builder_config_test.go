//go:build (darwin && !ios) || windows || (linux && !android)

package desktopadapter

import (
	"errors"
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/pkg/core"
)

func TestNativeBuilderConfig(t *testing.T) {
	var app App
	app.opts.Settings = Settings{GOOS: "linux", UserAgent: "default-agent"}
	app.config.App.UseTauriOrigin = true
	app.config.App.TauriWindowDefaults = true
	app.config.Identifier = "org.example.docs"
	opts := core.WindowOptions{Title: "Notes", Label: "notes", URL: "notes.html", Width: 412, Height: 236}
	app.config.App.Windows = []core.WindowOptions{opts}
	opts.Label = "editor"
	opts.Title = "Copied"
	width := 420.5
	opts.SetLogicalSize(core.WindowDimensions{Width: &width})
	got, err := app.nativeBuilderConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	want, err := ConvertWindow(&app.config, opts, app.opts.Settings)
	if err != nil || !reflect.DeepEqual(*got, want.Config) || got.Label != "editor" || got.Title != "Copied" || got.Width != width || got.UserAgent == nil || *got.UserAgent != "default-agent" {
		t.Fatalf("conversion: %+v, %v", got, err)
	}
	if p := app.config.App.Windows[0]; p.Title != "Notes" || p.Width != 412 || p.Label != "notes" {
		t.Fatalf("modified declaration: %+v", p)
	}
	if _, err := NativeBuilderConfig(nil, opts); !errors.Is(err, desktopowner.ErrUnavailable) {
		t.Fatal(err)
	}
	opts.DisableIPC = true
	if _, err := app.nativeBuilderConfig(opts); err == nil {
		t.Error("dropped IPC setting")
	}
	opts.DisableIPC = false
	opts.Label = "invalid label"
	if _, err := app.nativeBuilderConfig(opts); err == nil {
		t.Error("accepted bad label")
	}
}
