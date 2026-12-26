//go:build public_plugins

package main

// publicPlugins leaves the plugins to pkg/plugin, as every application has them. Build with -tags=public_plugins.
const publicPlugins = true
