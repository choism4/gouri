//go:build !ios

package runtime_test

import system "github.com/choism4/gouri/pkg/runtime/darwin"

type desktopApp = system.App

var directConstructor = system.NewApp
