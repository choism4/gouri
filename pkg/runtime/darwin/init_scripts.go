//go:build darwin

package darwin

import (
	"encoding/json"
	"fmt"

	"github.com/choism4/gouri/internal/invokekey"
	"github.com/choism4/gouri/pkg/ipc"
)

// buildWindowInitScripts returns the document-start user scripts of a window,
// in injection order: the window label, the WKWebView transport
// (__GOURI_INTERNALS__), the shared __TAURI_INTERNALS__ script, then the
// caller's init scripts (normally ipc.BridgeScript()).
func buildWindowInitScripts(label string, initScripts []string) []string {
	labelJSON, err := json.Marshal(label)
	if err != nil {
		labelJSON = []byte(`"main"`)
	}
	scripts := make([]string, 0, 3+len(initScripts))
	scripts = append(scripts,
		fmt.Sprintf("window.__GOURI_WINDOW_LABEL__ = %s;", sanitizeJSONForEval(labelJSON)),
		invokekey.Script(defaultInternalsScript),
		ipc.TauriInternalsScript(),
	)
	return append(scripts, initScripts...)
}

// resolveEvalJS returns the script that delivers an encoded invoke response to
// the page's __GOURI_INTERNALS__ transport.
func resolveEvalJS(respBytes []byte) string {
	return fmt.Sprintf("window.__GOURI_INTERNALS__.resolve(%s);", sanitizeJSONForEval(respBytes))
}
