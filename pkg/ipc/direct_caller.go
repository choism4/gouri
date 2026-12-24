package ipc

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/choism4/gouri/internal/invokekey"
)

// HeaderIPCInvokeKey carries the invoke key of a request on a direct route.
const HeaderIPCInvokeKey = "X-Gouri-Invoke-Key"

// DirectIPCCaller is the page that sent a request on a direct route
// (/__ipc__/<cmd> or /__ipc_res__/<token>).
type DirectIPCCaller struct {
	Origin, PageURL string
}

// DirectIPCRefusal says why a request on a direct route is not a call.
type DirectIPCRefusal struct {
	Status int
	Err    error
	origin string
}

func (r *DirectIPCRefusal) Error() string { return ErrCodePermissionDenied + ": " + r.Err.Error() }

// Response formats the refusal. The bridge script reads the status and sends
// the call as a message instead; older copies of it report the text.
func (r *DirectIPCRefusal) Response(method string) (statusCode int, headers map[string]string, body []byte) {
	_, headers, body = FormatDirectIPCError(method, r.origin, r.Error())
	return r.Status, headers, body
}

// CheckDirectIPCCaller applies the rules every direct route has before anything
// runs: the request is a POST, it carries the invoke key, and it names its page
// in the Origin header, which the browser sets. The address of the window never
// stands in for a missing Origin: it says nothing about who sent a request.
// OPTIONS requests are answered before.
//
// WebKit (macOS and Linux) leaves the header out in one case: a page sends to
// its own origin and the scheme is not http or https. A request with the key and
// without an Origin to gouri://localhost therefore comes from a page of
// gouri://localhost. A page of another origin cannot send one: with the key,
// which is a header of its own, the request is a CORS request, and those always
// have an Origin. Tauri does not have this case, because its pages
// (tauri://localhost) send commands to a second scheme (ipc://localhost).
func CheckDirectIPCCaller(method, rawURL string, headers map[string]string, body []byte) (DirectIPCCaller, *DirectIPCRefusal) {
	raw := strings.TrimSpace(lookupHeaderCI(headers, "Origin"))
	refuse := func(status int, err error) (DirectIPCCaller, *DirectIPCRefusal) {
		return DirectIPCCaller{}, &DirectIPCRefusal{Status: status, Err: err, origin: raw}
	}
	if !strings.EqualFold(method, http.MethodPost) {
		return refuse(http.StatusMethodNotAllowed, fmt.Errorf("only POST and OPTIONS are allowed, not %s; "+
			"a page that sends it uses an outdated copy of the bridge script", method))
	}
	if err := invokekey.Check(strings.TrimSpace(lookupHeaderCI(headers, HeaderIPCInvokeKey))); err != nil {
		return refuse(http.StatusForbidden, err)
	}
	if raw == "" && isAppURL(rawURL) {
		if referer := lookupHeaderCI(headers, "Referer"); referer == "" || OriginFromURL(referer) == appOrigin {
			raw = appOrigin
		}
	}
	if raw == "" {
		return refuse(http.StatusForbidden, errors.New("the request has no Origin header"))
	}
	if len(bytes.TrimSpace(body)) == 0 && strings.HasPrefix(strings.ToLower(lookupHeaderCI(headers, "Content-Type")), "application/json") {
		// Older webviews do not hand over request bodies. Running the command
		// without its arguments would be wrong.
		return refuse(http.StatusForbidden, errors.New("the webview did not pass on the body of the request"))
	}
	if strings.EqualFold(raw, "null") {
		// No page with this origin may read a response, so the command must not
		// run. The script sends the call as a message instead.
		return refuse(http.StatusForbidden, errors.New("a page without an origin of its own cannot use direct requests"))
	}
	origin := OriginFromURL(raw)
	if origin == "" {
		return refuse(http.StatusForbidden, errors.New("the Origin header is not an address"))
	}
	caller := DirectIPCCaller{Origin: origin, PageURL: origin}
	if referer := strings.TrimSpace(lookupHeaderCI(headers, "Referer")); OriginFromURL(referer) == origin {
		caller.PageURL = referer
	}
	return caller, nil
}

const appOrigin = "gouri://localhost"

func isAppURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	return err == nil && strings.EqualFold(u.Scheme, "gouri") && strings.EqualFold(u.Host, "localhost")
}

func logDirectIPCRefusal(route string, refusal *DirectIPCRefusal, headers map[string]string) {
	slog.Default().Warn("ipc_request_refused", "route", route, "origin", lookupHeaderCI(headers, "Origin"), "error", refusal.Error())
}

// allowReader lets pages of origin read the response. Without a usable origin
// only pages of the response's own origin can read it.
func allowReader(origin string, headers map[string]string) map[string]string {
	headers["Vary"] = "Origin"
	if origin = OriginFromURL(origin); origin != "" {
		headers["Access-Control-Allow-Origin"] = origin
	}
	return headers
}
