// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build gouri_port && (windows || (darwin && !ios))

package main

import (
	"runtime"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/pkg/core"
)

func portWithoutKeys() bool { return runtime.GOOS == "windows" && !*menuKeys }

// newApplication runs on the main thread. The public constructor is not connected to the port yet.
func newApplication() (application, error) {
	system := tauriruntimewry.NativeSystem()
	mainThread := system.CurrentThread()
	app, err := desktopadapter.New(func() (desktopadapter.Options, error) {
		return desktopadapter.Options{
			Settings:         desktopadapter.Settings{GOOS: runtime.GOOS},
			Runtime:          tauriruntimewry.Type{System: system},
			Thread:           func() (uint64, bool) { id := system.CurrentThread(); return id, id == mainThread },
			Windows:          desktopadapter.Factory{}.Build,
			Menus:            &desktopadapter.Menus{},
			Trays:            &desktopadapter.Trays{},
			MenuKeysFromPage: *menuKeys,
		}, nil
	})
	if err != nil {
		return application{}, err
	}
	if err := app.Configure(core.Config{ProductName: "menu-adapter", Identifier: "org.example.menuadapter"}); err != nil {
		return application{}, err
	}
	return application{
		create: func(label, title, url string) (func() error, error) {
			w, err := app.CreateWindow(core.WindowOptions{Label: label, Title: title, URL: url, Width: 640, Height: 480, Resizable: true})
			if err != nil {
				return nil, err
			}
			return w.Close, nil
		},
		run: app.Run, quit: app.Quit, main: app.DispatchMainSync,
	}, nil
}
