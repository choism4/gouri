//go:build windows && gouri_port

package runtime_test

import desktop "github.com/choism4/gouri/pkg/runtime/windows"

var directConstructor = desktop.NewApp
