//go:build gouri_port && ((darwin && !ios) || windows)

package main

import "github.com/choism4/gouri/internal/desktopadapter"

// The port has what bindNativeView asks an app for.
var _ = []nativeHost{desktopadapter.DarwinApp{}, desktopadapter.WindowsApp{}}
