package ipc

import _ "embed"

//go:embed bridge.js
var bridgeScript string

// BridgeScript returns the self-contained Gouri WKWebView bootstrap script
// suitable for injection at WKUserScriptInjectionTimeAtDocumentStart.
func BridgeScript() string {
	return bridgeScript
}
