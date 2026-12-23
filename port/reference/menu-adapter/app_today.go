// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build !gouri_port && (windows || (darwin && !ios))

package main

import (
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime"
)

func portWithoutKeys() bool { return false }

func newApplication() (application, error) {
	app, err := runtime.NewApp()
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
		run: app.Run, quit: app.Quit,
		main: app.(interface{ DispatchMainSync(func()) }).DispatchMainSync,
	}, nil
}
