package ipc

import "strings"

// The build-time selection is the union of allow lists in selected
// capabilities. It is separate from authorization, which also checks
// deny entries, platforms, origins and webview labels for each request.
type commandSelection struct {
	appACL   bool
	commands map[string]struct{}
}

// RetainsCommand reports whether generate_handler! keeps the Rust command
// definition. It is not an authorization check and never grants access.
func (p *IPCPolicy) RetainsCommand(name string) bool {
	if p == nil || p.selection == nil || strings.HasPrefix(name, "plugin:__TAURI_CHANNEL__|") {
		return true
	}
	if !strings.HasPrefix(name, "plugin:") && !p.selection.appACL {
		return true
	}
	_, ok := p.selection.commands[name]
	return ok
}

// Plugin bindings are installed after loading the project policy. Retain
// aliases of the selected wire command as well. Generated app handlers are
// selected by the build before Go compiles their registration functions.
func (p *IPCPolicy) registerPlugin(name string) bool {
	if p == nil || p.selection == nil || !strings.HasPrefix(name, "plugin:") {
		return true
	}
	if p.RetainsCommand(name) || p.RetainsCommand(CanonicalCommand(name)) {
		return true
	}
	gate, ok := compatCommandGates[name]
	return ok && p.RetainsCommand(gate)
}
