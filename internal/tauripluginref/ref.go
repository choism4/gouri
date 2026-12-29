// Package tauripluginref lets pkg/runtime take the plugins of pkg/tauriplugin without importing them, so that an
// application without them does not contain them, and a system without them still compiles.
package tauripluginref

// Plugin is one plugin of Tauri.
type Plugin struct {
	Name string
	Port any // *tauri.Plugin, Guest, or nil on a system that has none
}

// Guest keeps only the compiled frontend of a plugin. The desktop adapter
// reads its global script without adding it to the runtime plugin store.
type Guest struct{ Port any }
