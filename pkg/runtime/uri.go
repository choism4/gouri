//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	"strings"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
)

// URIRequest contains the method, URI, HTTP version, headers and body
// delivered by the engine. Its contents may be retained by a goroutine.
type URIRequest = desktopadapter.URIRequest

// URIResponse contains status, version, headers and body. By default the
// status is 200. Use Headers.Add for multiple values with the same name.
type URIResponse = desktopadapter.URIResponse

// URISchemeContext identifies the requesting webview, including a child
// webview whose label can differ from its parent window.
type URISchemeContext struct{ owner tauri.URISchemeContext }

func (c URISchemeContext) AppHandle() AppHandle { return appHandle{c.owner.AppHandle()} }
func (c URISchemeContext) WebviewLabel() string { return c.owner.WebviewLabel() }

// URISchemeResponder answers one request, immediately or from a goroutine.
// Copies share the same response slot.
type URISchemeResponder struct{ reply *tauri.URISchemeResponder }

// Respond copies the body and headers. Invalid responses complete the
// request with status 500 and return an error. Only one call succeeds.
func (r URISchemeResponder) Respond(response URIResponse) error {
	if r.reply == nil {
		return errors.New("URI scheme: missing responder")
	}
	out, err := desktopadapter.NativeURIResponse(response)
	if sendErr := r.reply.Respond(out); sendErr != nil {
		return sendErr
	}
	return err
}

// AsyncURIHandler corresponds to a Tauri asynchronous URI scheme callback.
type AsyncURIHandler func(URISchemeContext, URIRequest, URISchemeResponder)

// WithURISchemeProtocol registers a custom protocol without changing the
// primary scheme or the URL of the application.
func WithURISchemeProtocol(scheme string, fn func(URISchemeContext, URIRequest) URIResponse) AppOption {
	if fn == nil {
		return func(*AppOptions) {}
	}
	return WithAsynchronousURISchemeProtocol(scheme, func(owner URISchemeContext, request URIRequest, reply URISchemeResponder) {
		_ = reply.Respond(fn(owner, request))
	})
}

// WithAsynchronousURISchemeProtocol lets the handler return before answering.
// The last registration for the same scheme replaces the earlier one.
func WithAsynchronousURISchemeProtocol(scheme string, fn AsyncURIHandler) AppOption {
	return func(o *AppOptions) {
		if fn == nil {
			return
		}
		if o.URISchemes == nil {
			o.URISchemes = make(map[string]AsyncURIHandler)
		}
		o.URISchemes[strings.ToLower(strings.TrimSpace(scheme))] = fn
	}
}

func nativeURIScheme(fn AsyncURIHandler) tauri.AsyncProtocol {
	return func(owner tauri.URISchemeContext, request http.Request[[]byte], reply tauri.URISchemeResponder) {
		responder := URISchemeResponder{&reply}
		defer func() {
			if recover() != nil {
				_ = responder.Respond(URIResponse{Status: 500})
			}
		}()
		fn(URISchemeContext{owner}, desktopadapter.NativeURIRequest(request), responder)
	}
}

// OnWebResourceRequest lets a child webview modify app asset responses.
func (b *WebviewBuilder) OnWebResourceRequest(fn func(URIRequest, *URIResponse)) *WebviewBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewBuilder) *tauri.WebviewBuilder {
		return w.OnWebResourceRequest(desktopadapter.WebResourceRequest(fn))
	})
}
