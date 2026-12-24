//go:build linux && gouri_port

package runtime_test

import desktop "github.com/choism4/gouri/pkg/runtime/linux"

var directConstructor = desktop.NewApp
