// Package tauripluginref lets pkg/runtime take the plugins of pkg/tauriplugin without importing them, so that an
// application without them does not contain them, and a system without them still compiles.
package tauripluginref

// Plugin is one plugin of Tauri.
type Plugin struct {
	Name string
	Port any // *tauri.Plugin, or nil on a system that has none
}
