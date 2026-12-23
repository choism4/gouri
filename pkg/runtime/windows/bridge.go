package windows

import (
	"bytes"
	"context"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"reflect"
	"strings"
	"unicode"

	"github.com/choism4/gouri/internal/invokekey"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	defaultGouriBaseURL  = "gouri://localhost/"
	defaultGouriEntryURL = "gouri://localhost/"
)

const defaultWindowsInternalsScript = "(function() {\n" + ipc.TransportCodecJS + `
  function postToHost(msg) {
    if (!window.chrome || !window.chrome.webview || typeof window.chrome.webview.postMessage !== "function") {
      throw new Error("ERR_IPC_UNAVAILABLE: window.chrome.webview.postMessage is not available");
    }
    if (typeof msg === "string") {
      window.chrome.webview.postMessage(msg);
      return;
    }
    if (msg === undefined) {
      window.chrome.webview.postMessage("null");
      return;
    }
    window.chrome.webview.postMessage(JSON.stringify(msg));
  }

  if (!window.ipc || typeof window.ipc.postMessage !== "function") {
    window.ipc = {
      postMessage: postToHost
    };
  }

  if (!window.webkit) {
    window.webkit = {};
  }
  if (!window.webkit.messageHandlers) {
    window.webkit.messageHandlers = {};
  }
  if (!window.webkit.messageHandlers.gouri) {
    window.webkit.messageHandlers.gouri = {
      postMessage: function(msg) {
        window.ipc.postMessage(msg);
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
      decodeBinary: gouriDecodeBinary,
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
              window.ipc.postMessage(JSON.stringify(msg));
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
        gouriFetchIPCResponse(pending, id, token, function(raw) { window.ipc.postMessage(raw); });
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

// DefaultInternalsScript returns the WebView2 bootstrap script injected via
// AddScriptToExecuteOnDocumentCreated before user init scripts.
func DefaultInternalsScript() string {
	return invokekey.Script(defaultWindowsInternalsScript) + "\n" + ipc.TauriInternalsScript()
}

// BuildWindowLabelScript returns the JS statement assigning window.__GOURI_WINDOW_LABEL__.
func BuildWindowLabelScript(label string) string {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		trimmed = core.DefaultWindowLabel
	}
	labelJSON, err := json.Marshal(trimmed)
	if err != nil {
		labelJSON = []byte(`"main"`)
	}
	return fmt.Sprintf("window.__GOURI_WINDOW_LABEL__ = %s;", sanitizeJSONForEval(labelJSON))
}

// BuildInitScripts returns the ordered list of scripts to register with
// AddScriptToExecuteOnDocumentCreated for a window.
func BuildInitScripts(label string, extra []string) []string {
	scripts := make([]string, 0, 2+len(extra))
	scripts = append(scripts, BuildWindowLabelScript(label))
	scripts = append(scripts, DefaultInternalsScript())
	for _, s := range extra {
		if s != "" {
			scripts = append(scripts, s)
		}
	}
	return scripts
}

// BuildEmitJS formats a CustomEvent dispatch call for WebView2 ExecuteScript,
// with nil-slice normalization, NaN/Infinity JSON safety, and U+2028/U+2029 escaping.
func BuildEmitJS(event string, payload any) (string, error) {
	eventNameJSON, err := json.Marshal("gouri://" + event)
	if err != nil {
		return "", fmt.Errorf("emit: marshal event name: %w", err)
	}
	var detailBytes []byte
	if payload == nil {
		detailBytes = []byte("null")
	} else {
		detailBytes, err = SafeMarshalJSON(payload)
		if err != nil {
			return "", fmt.Errorf("emit: marshal payload: %w", err)
		}
	}
	return fmt.Sprintf("window.dispatchEvent(new CustomEvent(%s, { detail: %s }));",
		string(eventNameJSON), sanitizeJSONForEval(detailBytes)), nil
}

// BuildResolveJS formats an InvokeResponse resolution snippet for WebView2 ExecuteScript,
// matching darwin's exact null/undefined, nil-slice, and NaN/Infinity JSON safety semantics.
func BuildResolveJS(resp core.InvokeResponse) (string, error) {
	return BuildResolveJSWithStore(resp, nil)
}

// BuildResolveJSWithStore formats an InvokeResponse for WebView2 ExecuteScript,
// offloading large or binary responses to store when provided and sanitizing
// non-finite IEEE-754 floats to JSON null.
func BuildResolveJSWithStore(resp core.InvokeResponse, store *ipc.ResponseStore) (string, error) {
	js, err := ipc.FormatResolveJSWithStore(resp, store)
	if err == nil {
		return js, nil
	}
	var unsupported *json.UnsupportedValueError
	if resp.OK && resp.Data != nil && errors.As(err, &unsupported) {
		norm := SanitizeJSONValue(resp.Data)
		resp.Data = replaceNonFiniteToJSONTree(reflect.ValueOf(norm), make(map[uintptr]bool))
		js, err = ipc.FormatResolveJSWithStore(resp, store)
		if err == nil {
			return js, nil
		}
	}
	return "", fmt.Errorf("resolve: marshal response: %w", err)
}

var (
	jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
	textMarshalerType = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
	contextType       = reflect.TypeFor[context.Context]()
	errorType         = reflect.TypeFor[error]()
	rawMessageType    = reflect.TypeFor[json.RawMessage]()
)

// SafeMarshalJSON marshals v to JSON after normalizing nil slices and converting
// non-finite floating point numbers (NaN, +Inf, -Inf) to JSON null so ExecuteScript
// never fails on IEEE-754 non-finite floats.
func SafeMarshalJSON(v any) ([]byte, error) {
	norm := SanitizeJSONValue(v)
	b, err := json.Marshal(norm)
	if err == nil {
		return b, nil
	}
	var unsupported *json.UnsupportedValueError
	if errors.As(err, &unsupported) {
		fallback := replaceNonFiniteToJSONTree(reflect.ValueOf(norm), make(map[uintptr]bool))
		return json.Marshal(fallback)
	}
	return nil, err
}

// SanitizeJSONValue normalizes nil slices to empty slices and replaces non-finite
// float32/float64 values inside interfaces, maps, and slices with nil.
func SanitizeJSONValue(v any) any {
	if v == nil {
		return nil
	}
	norm := ipc.NormalizeNilSlices(v)
	return sanitizeNonFiniteFloats(norm)
}

func sanitizeNonFiniteFloats(v any) any {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil
		}
		return x
	case float32:
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return nil
		}
		return x
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = sanitizeNonFiniteFloats(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = sanitizeNonFiniteFloats(val)
		}
		return out
	default:
		return v
	}
}

func replaceNonFiniteToJSONTree(rv reflect.Value, seen map[uintptr]bool) any {
	if !rv.IsValid() {
		return nil
	}
	switch rv.Kind() {
	case reflect.Interface:
		if rv.IsNil() {
			return nil
		}
		return replaceNonFiniteToJSONTree(rv.Elem(), seen)
	case reflect.Ptr:
		if rv.IsNil() {
			return nil
		}
		if hasCustomJSONMarshaler(rv) {
			return rv.Interface()
		}
		ptr := rv.Pointer()
		if seen[ptr] {
			return nil
		}
		seen[ptr] = true
		defer delete(seen, ptr)
		return replaceNonFiniteToJSONTree(rv.Elem(), seen)
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
		return f
	case reflect.Slice:
		if rv.IsNil() {
			return []any{}
		}
		if rv.Type().Elem().Kind() == reflect.Uint8 || hasCustomJSONMarshaler(rv) {
			return rv.Interface()
		}
		out := make([]any, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			out[i] = replaceNonFiniteToJSONTree(rv.Index(i), seen)
		}
		return out
	case reflect.Array:
		out := make([]any, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			out[i] = replaceNonFiniteToJSONTree(rv.Index(i), seen)
		}
		return out
	case reflect.Map:
		if rv.IsNil() {
			return nil
		}
		out := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			out[fmt.Sprint(iter.Key().Interface())] = replaceNonFiniteToJSONTree(iter.Value(), seen)
		}
		return out
	case reflect.Struct:
		if hasCustomJSONMarshaler(rv) {
			return rv.Interface()
		}
		rt := rv.Type()
		out := make(map[string]any, rt.NumField())
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			if !f.IsExported() {
				continue
			}
			name, omitEmpty, skip := parseJSONStructTag(f)
			if skip {
				continue
			}
			fv := rv.Field(i)
			if omitEmpty && fv.IsZero() {
				continue
			}
			out[name] = replaceNonFiniteToJSONTree(fv, seen)
		}
		return out
	default:
		return rv.Interface()
	}
}

func hasCustomJSONMarshaler(rv reflect.Value) bool {
	t := rv.Type()
	if t.Implements(jsonMarshalerType) || t.Implements(textMarshalerType) {
		return true
	}
	if rv.Kind() != reflect.Ptr {
		pt := reflect.PointerTo(t)
		if pt.Implements(jsonMarshalerType) || pt.Implements(textMarshalerType) {
			return true
		}
	}
	return false
}

func parseJSONStructTag(f reflect.StructField) (name string, omitEmpty bool, skip bool) {
	tag := f.Tag.Get("json")
	if tag == "-" {
		return "", false, true
	}
	parts := strings.Split(tag, ",")
	name = parts[0]
	if name == "" {
		name = f.Name
	}
	for _, opt := range parts[1:] {
		if opt == "omitempty" {
			omitEmpty = true
		}
	}
	return name, omitEmpty, false
}

// NormalizeWebMessagePayload validates and extracts a JSON object payload received
// from WebView2's TryGetWebMessageAsString (isJSON=false) or GetWebMessageAsJson (isJSON=true).
// Returns (nil, false) for empty, non-JSON, or non-object payloads (such as top-level null/scalars).
func NormalizeWebMessagePayload(raw string, isJSON bool) ([]byte, bool) {
	trimmed := bytes.TrimSpace([]byte(raw))
	if len(trimmed) == 0 {
		return nil, false
	}

	// When fetched via GetWebMessageAsJson, a JS string posted with postMessage(JSON.stringify(obj))
	// arrives double-encoded as a JSON string literal `"{\"id\":...}"`. Unwrap once if so.
	if isJSON && trimmed[0] == '"' {
		var inner string
		if err := json.Unmarshal(trimmed, &inner); err != nil {
			return nil, false
		}
		trimmed = bytes.TrimSpace([]byte(inner))
		if len(trimmed) == 0 {
			return nil, false
		}
	}

	if trimmed[0] != '{' || !json.Valid(trimmed) {
		return nil, false
	}
	out := make([]byte, len(trimmed))
	copy(out, trimmed)
	return out, true
}

// ExtractIPCWindowLabel extracts the originating windowLabel from a raw IPC envelope,
// falling back to fallbackLabel and then core.DefaultWindowLabel.
func ExtractIPCWindowLabel(raw []byte, fallbackLabel string) string {
	var envelope struct {
		WindowLabel string `json:"windowLabel"`
	}
	if json.Unmarshal(raw, &envelope) == nil {
		if trimmed := strings.TrimSpace(envelope.WindowLabel); trimmed != "" {
			return trimmed
		}
	}
	if trimmed := strings.TrimSpace(fallbackLabel); trimmed != "" {
		return trimmed
	}
	return core.DefaultWindowLabel
}

// ResolveInitialURL computes the initial URL to load for a newly created window,
// matching darwin's exact priority rules.
func ResolveInitialURL(opts core.WindowOptions, cfg core.Config, hasCfg, smokeTest, devMode, hasGouriScheme bool, envDevURL, envDev string) string {
	baseURL, hasBase := resolveBaseURL(cfg, hasCfg, smokeTest, devMode, hasGouriScheme, envDevURL, envDev)

	if explicit := strings.TrimSpace(opts.URL); explicit != "" {
		lower := strings.ToLower(explicit)
		if strings.Contains(explicit, "://") || strings.HasPrefix(lower, "about:") {
			return explicit
		}
		if baseURL == "" {
			baseURL = defaultGouriBaseURL
		}
		return resolveRelativeURL(baseURL, explicit)
	}

	if baseURL != "" {
		if strings.EqualFold(baseURL, defaultGouriBaseURL) {
			return defaultGouriEntryURL
		}
		return baseURL
	}
	if hasBase {
		return defaultGouriEntryURL
	}
	return ""
}

func resolveBaseURL(cfg core.Config, hasCfg, smokeTest, devMode, hasGouriScheme bool, envDevURL, envDev string) (string, bool) {
	if trimmed := strings.TrimSpace(envDevURL); trimmed != "" {
		return trimmed, true
	}
	if !smokeTest && (devMode || isTruthy(envDev)) && hasCfg {
		if devURL := strings.TrimSpace(cfg.Build.DevURL); devURL != "" {
			return devURL, true
		}
	}
	if hasGouriScheme || hasCfg {
		return defaultGouriBaseURL, true
	}
	return "", false
}

func resolveRelativeURL(baseURL, rel string) string {
	baseParsed, baseErr := url.Parse(baseURL)
	relParsed, relErr := url.Parse(rel)
	if baseErr == nil && relErr == nil {
		if baseParsed.Path == "" {
			baseParsed.Path = "/"
		}
		return baseParsed.ResolveReference(relParsed).String()
	}
	if strings.HasPrefix(rel, "?") || strings.HasPrefix(rel, "#") {
		return strings.TrimRight(baseURL, "/") + "/" + rel
	}
	return strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(rel, "/")
}

// BindStructMethods reflects exported methods on receiver and binds them as lowerCamelCase IPC commands,
// matching darwin's bindStructMethods semantics.
func BindStructMethods(receiver any, bind func(command string, handler core.InvokeHandler)) error {
	if receiver == nil {
		return errors.New("bindStruct: receiver must not be nil")
	}

	rv := reflect.ValueOf(receiver)
	rt := rv.Type()
	switch rt.Kind() {
	case reflect.Ptr:
		if rv.IsNil() {
			return errors.New("bindStruct: receiver pointer must not be nil")
		}
		if rt.Elem().Kind() != reflect.Struct {
			return fmt.Errorf("bindStruct: receiver must be a struct or pointer to struct, got %s", rt)
		}
	case reflect.Struct:
	default:
		return fmt.Errorf("bindStruct: receiver must be a struct or pointer to struct, got %s", rt)
	}

	for i := 0; i < rt.NumMethod(); i++ {
		m := rt.Method(i)
		if !m.IsExported() {
			continue
		}
		handler, err := makeMethodHandler(m.Name, rv.Method(i))
		if err != nil {
			return err
		}
		bind(lowerCamel(m.Name), handler)
	}
	return nil
}

func makeMethodHandler(name string, mv reflect.Value) (core.InvokeHandler, error) {
	mt := mv.Type()
	numIn := mt.NumIn()
	numOut := mt.NumOut()

	hasCtx := false
	argIdx := 0
	if numIn > 0 && mt.In(0).Implements(contextType) && contextType.Implements(mt.In(0)) {
		hasCtx = true
		argIdx = 1
	}

	var argType reflect.Type
	switch numIn - argIdx {
	case 0:
	case 1:
		argType = mt.In(argIdx)
	default:
		return nil, fmt.Errorf("bindStruct: method %s has unsupported parameter count %d", name, numIn)
	}

	hasErr := false
	hasResult := false
	switch numOut {
	case 0:
	case 1:
		if mt.Out(0).Implements(errorType) {
			hasErr = true
		} else {
			hasResult = true
		}
	case 2:
		if !mt.Out(1).Implements(errorType) {
			return nil, fmt.Errorf("bindStruct: method %s second return value must be error, got %s", name, mt.Out(1))
		}
		hasResult = true
		hasErr = true
	default:
		return nil, fmt.Errorf("bindStruct: method %s has unsupported return count %d", name, numOut)
	}

	return func(ctx context.Context, payload json.RawMessage) (any, error) {
		args := make([]reflect.Value, 0, numIn)
		if hasCtx {
			args = append(args, reflect.ValueOf(ctx))
		}
		if argType != nil {
			argVal := reflect.New(argType)
			trimmed := bytes.TrimSpace(payload)
			if argType == rawMessageType {
				rawCopy := append(json.RawMessage(nil), payload...)
				argVal.Elem().Set(reflect.ValueOf(rawCopy))
			} else if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
				if err := json.Unmarshal(trimmed, argVal.Interface()); err != nil {
					return nil, fmt.Errorf("decode args for %s: %w", name, err)
				}
			}
			args = append(args, argVal.Elem())
		}

		out := mv.Call(args)
		var res any
		var err error
		if hasResult {
			res = out[0].Interface()
		}
		if hasErr {
			errIdx := 0
			if hasResult {
				errIdx = 1
			}
			if !out[errIdx].IsNil() {
				err = out[errIdx].Interface().(error)
			}
		}
		return res, err
	}, nil
}

func lowerCamel(s string) string {
	if s == "" {
		return ""
	}
	runes := []rune(s)
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

func sanitizeJSONForEval(b []byte) string {
	s := string(b)
	s = strings.ReplaceAll(s, "\u2028", `\u2028`)
	s = strings.ReplaceAll(s, "\u2029", `\u2029`)
	return s
}

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// isHTMLStringURL reports whether a navigation can be the load of an HTML
// string: WebView2 announces NavigateToString with a data: address.
func isHTMLStringURL(rawURL string) bool {
	lower := strings.ToLower(rawURL)
	return strings.HasPrefix(lower, "data:text/html") || lower == "about:blank"
}
