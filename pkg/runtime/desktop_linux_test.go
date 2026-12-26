//go:build !android

package runtime_test

import system "github.com/choism4/gouri/pkg/runtime/linux"

type desktopApp = system.App

var directConstructor = system.NewApp
