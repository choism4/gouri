package linux

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const gouriMessageHandlerName = "gouri"

// defaultInternalsScript injects window.ipc.postMessage, window.__GOURI_INTERNALS__,
// and window.__TAURI_INTERNALS__ at WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_START,
// matching the macOS darwin runtime semantics and routing messages through
// window.webkit.messageHandlers.gouri.postMessage.
const defaultInternalsScript = `(function() {
  if (!window.ipc || typeof window.ipc.postMessage !== "function") {
    window.ipc = {
      postMessage: function(message) {
        var payload = typeof message === "string" ? message : JSON.stringify(message);
        if (window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.gouri && typeof window.webkit.messageHandlers.gouri.postMessage === "function") {
          window.webkit.messageHandlers.gouri.postMessage(payload);
          return;
        }
        throw new Error("ERR_IPC_UNAVAILABLE: window.webkit.messageHandlers.gouri is not available");
      }
    };
  }
  if (!window.__GOURI_INTERNALS__) {
    const pending = new Map();
    let nextId = 1;
    window.__GOURI_INTERNALS__ = {
      currentWindowLabel: function() {
        return typeof window.__GOURI_WINDOW_LABEL__ === "string" && window.__GOURI_WINDOW_LABEL__
          ? window.__GOURI_WINDOW_LABEL__
          : "main";
      },
      get windowLabel() {
        return window.__GOURI_INTERNALS__.currentWindowLabel();
      },
      invoke: function(cmd, args) {
        return new Promise(function(resolve, reject) {
          const id = "gouri_" + (nextId++);
          pending.set(id, { resolve: resolve, reject: reject });
          try {
            window.ipc.postMessage(JSON.stringify({
              id: id,
              cmd: cmd,
              windowLabel: window.__GOURI_INTERNALS__.currentWindowLabel(),
              args: args === undefined ? null : args
            }));
          } catch (err) {
            pending.delete(id);
            reject(err instanceof Error ? err : new Error(String(err)));
          }
        });
      },
      resolve: function(resp) {
        if (!resp || !resp.id) return;
        const entry = pending.get(resp.id);
        if (entry) {
          pending.delete(resp.id);
          if (resp.ok) {
            entry.resolve(resp.data === undefined ? null : resp.data);
          } else {
            entry.reject(new Error(resp.error || "unknown error"));
          }
        }
        if (typeof window.__GOURI_INTERNALS__.onResolve === "function") {
          window.__GOURI_INTERNALS__.onResolve(resp);
        }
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
  if (!window.__TAURI_INTERNALS__) {
    let cbSeq = 0;
    window.__TAURI_INTERNALS__ = {
      invoke: function(cmd, args) {
        return window.__GOURI_INTERNALS__.invoke(cmd, args);
      },
      transformCallback: function(callback, once) {
        do {
          cbSeq += 1;
        } while (Object.prototype.hasOwnProperty.call(window, "__gouri_cb_" + cbSeq));
        const id = cbSeq;
        const prop = "__gouri_cb_" + id;
        Object.defineProperty(window, prop, {
          value: function(response) {
            if (once) {
              delete window[prop];
            }
            if (typeof callback === "function") {
              return callback(response);
            }
            return undefined;
          },
          writable: true,
          configurable: true,
          enumerable: false
        });
        return id;
      },
      convertFileSrc: function(filePath, protocol) {
        const proto = protocol === undefined || protocol === null || protocol === "" ? "asset" : String(protocol);
        const encoded = encodeURIComponent(String(filePath));
        // WebKitGTK cannot play media from a custom scheme; the runtime serves
        // gouri:// and asset:// audio/video on a token-guarded loopback URL
        // instead (see mediaLoopback), under the same scheme handler.
        const mediaBase = window.__GOURI_MEDIA_BASE__;
        if ((proto === "asset" || proto === "gouri") && typeof mediaBase === "string" && /\.(mp4|m4v|mov|webm|mkv|ogv|ogg|oga|opus|mp3|m4a|aac|flac|wav)$/i.test(String(filePath))) {
          return mediaBase + proto + "/" + encoded;
        }
        return proto + "://localhost/" + encoded;
      },
      metadata: {
        get currentWindow() {
          return { label: window.__GOURI_INTERNALS__.currentWindowLabel() };
        },
        get currentWebview() {
          return { label: window.__GOURI_INTERNALS__.currentWindowLabel() };
        }
      }
    };
  }
})();`

// buildWindowInitScripts builds the ordered list of user scripts injected at
// document start for a window with label and optional extra init scripts.
func buildWindowInitScripts(label string, extra []string) []string {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		trimmed = core.DefaultWindowLabel
	}
	labelJSON, err := marshalSafeJSON(trimmed)
	if err != nil {
		labelJSON = `"main"`
	}
	scripts := make([]string, 0, 2+len(extra))
	scripts = append(scripts, fmt.Sprintf("window.__GOURI_WINDOW_LABEL__ = %s;", labelJSON))
	scripts = append(scripts, defaultInternalsScript)
	for _, s := range extra {
		if s != "" {
			scripts = append(scripts, s)
		}
	}
	return scripts
}

// buildEmitJS formats a CustomEvent dispatch snippet for event and payload,
// normalizing nil slices, replacing non-finite floats (NaN/±Inf) with JSON null,
// and escaping U+2028/U+2029 line terminators for safe JS evaluation.
func buildEmitJS(event string, payload any) (string, error) {
	eventNameJSON, err := marshalSafeJSON("gouri://" + event)
	if err != nil {
		return "", fmt.Errorf("emit: marshal event name: %w", err)
	}
	var detailJSON string
	if payload == nil {
		detailJSON = "null"
	} else {
		detailJSON, err = marshalSafeJSON(payload)
		if err != nil {
			return "", fmt.Errorf("emit: marshal payload: %w", err)
		}
	}
	return fmt.Sprintf("window.dispatchEvent(new CustomEvent(%s, { detail: %s }));",
		eventNameJSON, detailJSON), nil
}

// buildResolveJS formats a safe window.__GOURI_INTERNALS__.resolve(...) call
// for resp, preserving null vs undefined semantics and sanitizing NaN/Infinity.
func buildResolveJS(resp core.InvokeResponse) (string, error) {
	if resp.OK && resp.Data != nil {
		resp.Data = ipc.NormalizeNilSlices(resp.Data)
	}
	encoded, err := marshalSafeJSON(resp)
	if err != nil {
		return "", fmt.Errorf("resolve: marshal invoke response: %w", err)
	}
	return fmt.Sprintf("window.__GOURI_INTERNALS__.resolve(%s);", encoded), nil
}

// sanitizeJSONForEval escapes JS line/paragraph separators (U+2028, U+2029)
// so marshaled JSON bytes can be embedded directly inside evaluated JavaScript.
func sanitizeJSONForEval(b []byte) string {
	s := string(b)
	s = strings.ReplaceAll(s, "\u2028", `\u2028`)
	s = strings.ReplaceAll(s, "\u2029", `\u2029`)
	return s
}

// marshalSafeJSON marshals v to JS-eval-safe JSON, normalizing nil slices to []
// and replacing non-finite float32/float64 values (NaN, +Inf, -Inf) with JSON null
// (matching JavaScript JSON.stringify behavior without failing encoding/json).
func marshalSafeJSON(v any) (string, error) {
	normalized := ipc.NormalizeNilSlices(v)
	b, err := json.Marshal(normalized)
	if err != nil {
		var unsupported *json.UnsupportedValueError
		if errors.As(err, &unsupported) {
			sanitized := sanitizeNonFiniteJSON(normalized)
			b, err = json.Marshal(sanitized)
		}
		if err != nil {
			return "", err
		}
	}
	return sanitizeJSONForEval(b), nil
}

// sanitizeNonFiniteJSON recursively converts any NaN or ±Inf float32/float64
// (including fields inside structs, slices, arrays, maps, and pointers) to nil
// so encoding/json emits JSON null.
func sanitizeNonFiniteJSON(v any) any {
	if v == nil {
		return nil
	}
	return sanitizeNonFiniteValue(reflect.ValueOf(v))
}

var (
	jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
)

func sanitizeNonFiniteValue(rv reflect.Value) any {
	if !rv.IsValid() {
		return nil
	}
	switch rv.Kind() {
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
		return rv.Interface()

	case reflect.Interface:
		if rv.IsNil() {
			return nil
		}
		return sanitizeNonFiniteValue(rv.Elem())

	case reflect.Ptr:
		if rv.IsNil() {
			return nil
		}
		if rv.Type().Implements(jsonMarshalerType) {
			if _, err := json.Marshal(rv.Interface()); err == nil {
				return rv.Interface()
			}
		}
		return sanitizeNonFiniteValue(rv.Elem())

	case reflect.Slice:
		if rv.IsNil() {
			return nil
		}
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return rv.Interface()
		}
		n := rv.Len()
		out := make([]any, n)
		for i := 0; i < n; i++ {
			out[i] = sanitizeNonFiniteValue(rv.Index(i))
		}
		return out

	case reflect.Array:
		n := rv.Len()
		out := make([]any, n)
		for i := 0; i < n; i++ {
			out[i] = sanitizeNonFiniteValue(rv.Index(i))
		}
		return out

	case reflect.Map:
		if rv.IsNil() {
			return nil
		}
		out := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			k := fmt.Sprint(iter.Key().Interface())
			out[k] = sanitizeNonFiniteValue(iter.Value())
		}
		return out

	case reflect.Struct:
		if rv.Type().Implements(jsonMarshalerType) {
			if _, err := json.Marshal(rv.Interface()); err == nil {
				return rv.Interface()
			}
		}
		rt := rv.Type()
		out := make(map[string]any, rt.NumField())
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			if !f.IsExported() {
				continue
			}
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name, opts, _ := strings.Cut(tag, ",")
			if name == "" {
				name = f.Name
			}
			fv := rv.Field(i)
			if strings.Contains(opts, "omitempty") && fv.IsZero() {
				continue
			}
			out[name] = sanitizeNonFiniteValue(fv)
		}
		return out

	default:
		return rv.Interface()
	}
}

// validateScriptMessageJSON checks raw bytes extracted from a non-string JS
// postMessage value (object/array), rejecting top-level scalars or invalid JSON
// to match darwin's extractScriptMessageBodyValue behavior.
func validateScriptMessageJSON(raw []byte) []byte {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil
	}
	first := trimmed[0]
	if first != '{' && first != '[' {
		return nil
	}
	b := []byte(trimmed)
	if !json.Valid(b) {
		return nil
	}
	return b
}
