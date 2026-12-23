//go:build darwin && !ios && gouri_port

package runtime_test

import desktop "github.com/choism4/gouri/pkg/runtime/darwin"

var directConstructor = desktop.NewApp
