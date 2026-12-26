//go:build public_plugins

package main

// publicPlugins leaves the plugins to pkg/plugin, as in an application without pkg/tauriplugin. Build with
// -tags=public_plugins.
const publicPlugins = true
