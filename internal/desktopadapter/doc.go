// Package desktopadapter connects the public desktop API of Gouri to the translated Tauri
// runtime in internal/port. It has no counterpart upstream. internal/desktopapp makes the App of
// pkg/runtime from it.
//
// It never imports pkg/runtime or a desktop package, because all of them import it.
package desktopadapter
