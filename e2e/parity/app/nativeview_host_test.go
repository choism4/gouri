//go:build (darwin && !ios) || windows

package main

import "github.com/choism4/gouri/internal/desktopadapter"

// Both systems have what bindNativeView asks an app for.
var _ = []nativeHost{desktopadapter.DarwinApp{}, desktopadapter.WindowsApp{}}
