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

const defaultInternalsScript = "(function() {\n" + ipc.TransportCodecJS + `
  if (!window.__GOURI_INTERNALS__) {
    const pending = new Map();
    let nextId = 1;
    window.__GOURI_INTERNALS__ = {
      decodeBinary: gouriDecodeBinary,
      currentWindowLabel: function() {
        return typeof window.__GOURI_WINDOW_LABEL__ === "string" && window.__GOURI_WINDOW_LABEL__
          ? window.__GOURI_WINDOW_LABEL__
          : "main";
      },
      get windowLabel() {
        return window.__GOURI_INTERNALS__.currentWindowLabel();
      },
      invoke: function(cmd, args, options) {
        if (typeof cmd !== "string" || cmd.length === 0) {
          return Promise.reject(new Error("ERR_INVALID_ARGS: command must be a non-empty string"));
        }
        const id = gouriPageID + (nextId++);
        const windowLabel = window.__GOURI_INTERNALS__.currentWindowLabel();
        const postFallback = function() {
          return new Promise(function(resolve, reject) {
            pending.set(id, { resolve: resolve, reject: reject });
            try {
              const msg = {
                id: id,
                cmd: cmd,
                windowLabel: windowLabel,
                __GOURI_INVOKE_KEY__: gouriInvokeKey,
                args: gouriEncodeArgs(args)
              };
              if (options && typeof options === "object" && options.headers) {
                const hdrs = gouriNormalizeHeaders(options.headers);
                if (hdrs) msg.headers = hdrs;
              }
              window.webkit.messageHandlers.gouri.postMessage(JSON.stringify(msg));
            } catch (err) {
              pending.delete(id);
              reject(err instanceof Error ? err : new Error(String(err)));
            }
          });
        };
        return gouriDirectInvoke(cmd, args, options, id, windowLabel, postFallback);
      },
      resolve: function(resp) {
        if (!resp || !resp.id) return;
        const entry = pending.get(resp.id);
        if (entry) {
          pending.delete(resp.id);
          if (resp.ok) {
            entry.resolve(gouriDecodeResult(resp.data));
          } else {
            entry.reject(new Error(resp.error || "unknown error"));
          }
        }
        if (typeof window.__GOURI_INTERNALS__.onResolve === "function") {
          window.__GOURI_INTERNALS__.onResolve(resp);
        }
      },
      fetchResponse: function(id, token) {
        gouriFetchIPCResponse(pending, id, token, function(raw) { window.webkit.messageHandlers.gouri.postMessage(raw); });
      },
      emit: function(event, payload) {
        if (typeof event !== "string" || event.length === 0) {
          return Promise.reject(new Error("ERR_INVALID_ARGS: event name must be a non-empty string"));
        }
        return window.__GOURI_INTERNALS__.invoke("plugin:event|emit", {
          event: event,
          payload: payload === undefined ? null : payload
        });
      },
      emitTo: function(target, event, payload) {
        if (typeof event !== "string" || event.length === 0) {
          return Promise.reject(new Error("ERR_INVALID_ARGS: event name must be a non-empty string"));
        }
        const targetLabel = typeof target === "string"
          ? target.trim()
          : (target && typeof target.label === "string" ? target.label.trim() : "");
        return window.__GOURI_INTERNALS__.invoke("plugin:event|emit_to", {
          target: targetLabel,
          label: targetLabel,
          event: event,
          payload: payload === undefined ? null : payload
        });
      }
    };
  }
  if (typeof window.__gouri_ipc_fetch !== "function") {
    window.__gouri_ipc_fetch = function(id, token) {
      const t = window.__GOURI_INTERNALS__;
      if (t && typeof t.fetchResponse === "function") {
        return t.fetchResponse(id, token);
      }
    };
  }
})();`
