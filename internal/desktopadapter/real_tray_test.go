//go:build (darwin && !ios) || windows

package desktopadapter_test

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

// A configured tray is registered before the loop starts. Its app has no
// windows until the backend explicitly creates the deferred window.
func checkTrayStartup(app *desktopadapter.App, dir string) error {
	var icon bytes.Buffer
	pixels := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	// Keep a transparent pixel so the PNG encoder retains the alpha channel required by Tauri.
	for i := 7; i < len(pixels.Pix); i += 4 {
		pixels.Pix[i] = 255
	}
	if err := png.Encode(&icon, pixels); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "tray.png"), icon.Bytes(), 0600); err != nil {
		return err
	}
	const src = `{"identifier":"org.example.tray","productName":"App","app":{"trayIcon":{"id":"startup","iconPath":"tray.png"},"windows":[{"label":"later","url":"about:blank","create":false}]}}`
	if err := os.WriteFile(filepath.Join(dir, "tauri.conf.json"), []byte(src), 0600); err != nil {
		return err
	}
	_, out, _, err := migrate.TranslateConfigWithJSON(dir)
	if err != nil {
		return err
	}
	cfg, err := core.ParseConfig(out)
	if err != nil {
		return err
	}
	if err := app.Configure(cfg); err != nil {
		return err
	}
	checked := make(chan error, 1)
	go func() {
		checked <- inspectTray(app, cfg)
		app.Quit()
	}()
	if err := app.Run(); err != nil {
		return err
	}
	select {
	case err := <-checked:
		return err
	case <-time.After(5 * time.Second):
		return errors.New("app stopped before tray check")
	}
}

func inspectTray(app *desktopadapter.App, cfg core.Config) error {
	for until := time.Now().Add(15 * time.Second); time.Now().Before(until); time.Sleep(100 * time.Millisecond) {
		var result error
		var ready bool
		err := app.Call(func() {
			h, ok := app.TauriHandle().(*tauri.AppHandle)
			if !ok {
				result = errors.New("missing app handle")
				return
			}
			if n := len(h.Windows()); n != 0 {
				result = fmt.Errorf("%d windows before explicit creation", n)
				return
			}
			tray := h.TrayByID("startup")
			if tray == nil {
				result = errors.New("missing configured tray")
				return
			}
			defer tray.Close()
			r, err := tray.Rect()
			if err != nil {
				result = err
				return
			}
			if r == nil || r.Size == nil {
				return
			}
			size, err := r.Size.ToPhysicalU32(1)
			if err != nil {
				result = err
				return
			}
			if size.Width == 0 || size.Height == 0 {
				return
			}
			ready = true
			if _, err := app.CreateWindow(cfg.App.Windows[0]); err != nil {
				result = err
				return
			}
			if h.GetWindow("later") == nil || len(h.Windows()) != 1 {
				result = errors.New("deferred window was not created exactly once")
			}
		})
		if err != nil || result != nil || ready {
			return errors.Join(err, result)
		}
	}
	return errors.New("waiting for the configured tray to be laid out")
}
