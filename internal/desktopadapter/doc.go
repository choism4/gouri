// Package desktopadapter connects the public desktop API of Gouri to the translated Tauri
// runtime in internal/port. It has no counterpart upstream, and nothing public calls it yet.
//
// It never imports pkg/runtime or a desktop package, so all of them can import it.
package desktopadapter
