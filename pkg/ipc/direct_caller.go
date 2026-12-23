package ipc

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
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
// in the Origin header, which the browser sets. There is no substitute for a
// missing Origin: the address of the window says nothing about who sent a
// request. OPTIONS requests are answered before.
func CheckDirectIPCCaller(method string, headers map[string]string, body []byte) (DirectIPCCaller, *DirectIPCRefusal) {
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
	if raw == "" {
		return refuse(http.StatusForbidden, errors.New("the request has no Origin header"))
	}
	if len(bytes.TrimSpace(body)) == 0 && strings.HasPrefix(strings.ToLower(lookupHeaderCI(headers, "Content-Type")), "application/json") {
		// Older webviews do not hand over request bodies. Running the command
		// without its arguments would be wrong.
		return refuse(http.StatusForbidden, errors.New("the webview did not pass on the body of the request"))
	}
	if strings.EqualFold(raw, "null") {
		return DirectIPCCaller{Origin: "null", PageURL: "null"}, nil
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
