package desktopadapter

import (
	"bytes"
	"errors"
	stdimage "image"
	"image/png"
	"log/slog"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/core"

	"github.com/choism4/gouri/internal/port/tauri/image"
)

func TestEmbeddedWindowIconAtStartup(t *testing.T) {
	pixels := []byte{20, 30, 40, 128, 50, 60, 70, 255}
	src := stdimage.NewNRGBA(stdimage.Rect(0, 0, 2, 1))
	copy(src.Pix, pixels)
	var b bytes.Buffer
	if err := png.Encode(&b, src); err != nil {
		t.Fatal(err)
	}
	for _, goos := range []string{"linux", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			stop := errors.New("observed icon before native window creation")
			app := &App{opts: Options{
				Settings: Settings{GOOS: goos},
				Logger:   slog.Default(),
				Thread:   func() (uint64, bool) { return 1, true },
				Builder:  func(rt.RuntimeType) *tauri.Builder { return nil },
				Connect: []func(*tauri.Builder, *tauri.Context, Application) (*tauri.Builder, error){
					func(_ *tauri.Builder, c *tauri.Context, _ Application) (*tauri.Builder, error) {
						icon := c.DefaultIcon
						if icon == nil || icon.Width != 2 || icon.Height != 1 || !bytes.Equal(icon.RGBA, pixels) {
							t.Errorf("icon: %+v", icon)
						}
						return nil, stop
					},
				},
			}}
			cfg := core.Config{Identifier: "app.example.icon", App: core.AppConfig{WindowIconData: b.Bytes()}}
			if err := app.Configure(cfg); err != nil {
				t.Fatal(err)
			}
			if err := app.build(); !errors.Is(err, stop) {
				t.Fatal(err)
			}
		})
	}
}

func TestLoadDefaultWindowIcon(t *testing.T) {
	prev := defaultWindowIconFromResource
	t.Cleanup(func() { defaultWindowIconFromResource = prev })

	calls := 0
	wantRGBA := []byte{1, 2, 3, 255}
	defaultWindowIconFromResource = func() (image.Image, bool) {
		calls++
		return image.NewOwned(wantRGBA, 1, 1), true
	}

	if got := loadDefaultWindowIcon("darwin"); got != nil || calls != 0 {
		t.Fatalf("darwin: got=%v calls=%d, want nil and 0", got, calls)
	}
	if got := loadDefaultWindowIcon("linux"); got != nil || calls != 0 {
		t.Fatalf("linux: got=%v calls=%d, want nil and 0", got, calls)
	}

	got := loadDefaultWindowIcon("windows")
	if got == nil || calls != 1 {
		t.Fatalf("windows: got=%v calls=%d, want non-nil and 1", got, calls)
	}
	if got.Width != 1 || got.Height != 1 || !bytes.Equal(got.RGBA, wantRGBA) {
		t.Fatalf("windows icon mismatch: %+v", got)
	}

	defaultWindowIconFromResource = func() (image.Image, bool) {
		calls++
		return image.Image{}, false
	}
	if got := loadDefaultWindowIcon("windows"); got != nil || calls != 2 {
		t.Fatalf("windows missing resource: got=%v calls=%d, want nil and 2", got, calls)
	}
}

func TestTauriDevelopmentDockIcon(t *testing.T) {
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, stdimage.NewNRGBA(stdimage.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	icns := []byte("icns\x00\x00\x00\x08")
	for _, tc := range []struct {
		name     string
		settings Settings
		separate bool
		want     []byte
	}{
		{"macOS dev", Settings{GOOS: "darwin", EnvDev: "1"}, true, icns},
		{"dev URL", Settings{GOOS: "darwin", EnvDevURL: "http://localhost:8000"}, true, icns},
		{"default window PNG", Settings{GOOS: "darwin", DevMode: true}, false, pngData.Bytes()},
		{"macOS release", Settings{GOOS: "darwin"}, true, nil},
		{"Linux", Settings{GOOS: "linux", DevMode: true}, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stop := errors.New("observed context")
			set := false
			app := &App{opts: Options{
				Settings: tc.settings, Logger: slog.Default(), Thread: func() (uint64, bool) { return 1, true },
				Builder: func(rt.RuntimeType) *tauri.Builder { return nil },
				Native: Native{SetDockIcon: func(data []byte) error {
					set = true
					if !bytes.Equal(data, tc.want) {
						t.Errorf("dock icon %x, want %x", data, tc.want)
					}
					return nil
				}},
				Connect: []func(*tauri.Builder, *tauri.Context, Application) (*tauri.Builder, error){
					func(_ *tauri.Builder, c *tauri.Context, _ Application) (*tauri.Builder, error) {
						if !bytes.Equal(c.AppIcon, tc.want) {
							t.Errorf("app icon %x, want %x", c.AppIcon, tc.want)
						}
						if c.AppIcon != nil {
							if c.SetAppIcon == nil || !c.Dev {
								t.Fatal("missing development hook")
							}
							if err := c.SetAppIcon(c.AppIcon); err != nil {
								t.Fatal(err)
							}
						}
						return nil, stop
					},
				},
			}}
			cfg := core.Config{Identifier: "org.example.dock", App: core.AppConfig{WindowIconData: pngData.Bytes(), TauriWindowDefaults: true}}
			if tc.separate {
				cfg.App.DevDockIconData = icns
			}
			if err := app.Configure(cfg); err != nil {
				t.Fatal(err)
			}
			if err := app.build(); !errors.Is(err, stop) {
				t.Fatal(err)
			}
			if set != (tc.want != nil) {
				t.Errorf("setter called: %t", set)
			}
		})
	}
}
