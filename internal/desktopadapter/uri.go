package desktopadapter

import (
	"fmt"
	"maps"
	stdhttp "net/http"
	"slices"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// URIRequest is an owned snapshot of the native request. URI retains its
// percent encoding, repeated parameters and custom scheme.
type URIRequest struct {
	Method  string
	URI     string
	Version string
	Headers stdhttp.Header
	Body    []byte
}

// URIResponse is a response to the webview. Status zero means 200. Version
// defaults to HTTP/1.1. Header values with the same name stay separate.
type URIResponse struct {
	Status  int
	Version string
	Headers stdhttp.Header
	Body    []byte
}

func uriHeaders(fields *http.HeaderMap) stdhttp.Header {
	h := make(stdhttp.Header)
	if fields != nil {
		for _, p := range fields.Iter() {
			h.Add(p.Name.String(), p.Value.RawString())
		}
	}
	return h
}

// NativeURIRequest preserves the request exactly as delivered by the engine.
func NativeURIRequest(r http.Request[[]byte]) URIRequest {
	return URIRequest{r.Method.String(), r.URI.String(), r.Version.String(), uriHeaders(r.Headers), slices.Clone(r.Body)}
}

// NativeURIResponse copies data before handing the response to the engine.
// A malformed response must still complete the outstanding webview task.
func NativeURIResponse(r URIResponse) (http.Response[[]byte], error) {
	b := http.NewResponseBuilder()
	if r.Status != 0 {
		if r.Status < 100 || r.Status > 999 {
			return failure(500), fmt.Errorf("invalid status %d", r.Status)
		}
		b.Status(uint16(r.Status))
	}
	if r.Version != "" {
		var v http.Version
		for v = http.HTTP09; v <= http.HTTP3; v++ {
			if v.String() == r.Version {
				break
			}
		}
		if v > http.HTTP3 {
			return failure(500), fmt.Errorf("invalid HTTP version %q", r.Version)
		}
		b.Version(v)
	}
	for _, name := range slices.Sorted(maps.Keys(r.Headers)) {
		for _, v := range r.Headers[name] {
			b.Header(name, v)
		}
	}
	out, err := http.BuildResponse(b, slices.Clone(r.Body))
	if err != nil {
		return failure(500), err
	}
	return out, nil
}

// WebResourceRequest adapts a webview-local hook on responses from Tauri's
// asset provider. It runs after the native response has been constructed.
func WebResourceRequest(fn func(URIRequest, *URIResponse)) rt.WebResourceRequestHandler {
	return func(r http.Request[[]byte], out *http.Response[[]byte]) {
		defer func() {
			if recover() != nil {
				*out = failure(500)
			}
		}()
		res := URIResponse{int(out.Status.Uint16()), out.Version.String(), uriHeaders(out.Headers), slices.Clone(out.Body)}
		fn(NativeURIRequest(r), &res)
		next, _ := NativeURIResponse(res)
		next.Extensions = out.Extensions
		*out = next
	}
}

// OnWebResourceRequest lets a webview window modify app asset responses.
func (b *WebviewWindowBuilder) OnWebResourceRequest(fn func(URIRequest, *URIResponse)) *WebviewWindowBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.OnWebResourceRequest(WebResourceRequest(fn))
	})
}
