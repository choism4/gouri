package transporttest

import (
	"net/http"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/invokekey"
)

// Request is a request for a direct route as a webview hands it over.
type Request struct {
	Method, URL string
	Headers     map[string]string
	Body        string
}

// Answer is what the runtime sent back.
type Answer struct {
	Status  int
	Headers map[string]string
	Body    string
}

// Routes connects CheckRequests to a runtime.
type Routes struct {
	// Send passes a request to the runtime's handler and waits for the answer.
	Send func(Request) Answer
	// Ran returns how often the command own_command ran since the last call.
	Ran func() int
	// Store puts a response in the response store and returns its token.
	Store func() string
	// Begin enters a running call own_command with the number 1 of the window
	// main in the list of running calls and returns a function that takes it out
	// and reports whether it was still there.
	Begin func() (claim func() bool)
}

// OwnPage is the origin of the application's page in CheckRequests.
const OwnPage = "gouri://localhost"

// CheckRequests sends requests that are not calls of the injected script over
// every direct route and checks that nothing runs, that the answer says why,
// and that the script's own request works.
func CheckRequests(t *testing.T, r Routes) {
	t.Helper()
	key := invokekey.Value()
	full := func(origin string) map[string]string {
		return map[string]string{"Origin": origin, "X-Gouri-Invoke-Key": key, "Content-Type": "application/json"}
	}
	without := func(name string) map[string]string {
		h := full(OwnPage)
		delete(h, name)
		return h
	}
	refused := map[string]struct {
		method  string
		headers map[string]string
		body    string
		why     string
	}{
		"a navigation or an image":           {http.MethodGet, nil, "", "outdated copy"},
		"a navigation with a Referer":        {http.MethodGet, map[string]string{"Referer": OwnPage + "/"}, "", "outdated copy"},
		"GET with everything else":           {http.MethodGet, full(OwnPage), "{}", "only POST"},
		"HEAD":                               {http.MethodHead, full(OwnPage), "", ""},
		"PUT":                                {http.MethodPut, full(OwnPage), "{}", "only POST"},
		"a form":                             {http.MethodPost, map[string]string{"Origin": OwnPage, "Content-Type": "application/x-www-form-urlencoded"}, "a=1", "no invoke key"},
		"no Origin, Referer of another site": {http.MethodPost, map[string]string{"Referer": "https://example.com/", "X-Gouri-Invoke-Key": key}, "{}", "no Origin"},
		"no Origin and no key":               {http.MethodPost, map[string]string{"Referer": OwnPage + "/"}, "{}", "no invoke key"},
		"POST without a key":                 {http.MethodPost, without("X-Gouri-Invoke-Key"), "{}", "no invoke key"},
		"a wrong key":                        {http.MethodPost, map[string]string{"Origin": OwnPage, "X-Gouri-Invoke-Key": strings.Repeat("0", len(key))}, "{}", "wrong invoke key"},
		"a part of the key":                  {http.MethodPost, map[string]string{"Origin": OwnPage, "X-Gouri-Invoke-Key": key[:8]}, "{}", "wrong invoke key"},
		"a frame of another site":            {http.MethodPost, map[string]string{"Origin": "https://example.com"}, "{}", "no invoke key"},
		"another site that knows the key":    {http.MethodPost, full("https://example.com"), "{}", "ERR_PERMISSION_DENIED"},
		"a sandboxed frame":                  {http.MethodPost, full("null"), "{}", "ERR_PERMISSION_DENIED"},
		"an Origin that is not an address":   {http.MethodPost, full("localhost"), "{}", "Origin"},
		"a webview that drops the arguments": {http.MethodPost, full(OwnPage), "", "body"},
	}
	claim := r.Begin()
	for _, base := range []string{"gouri://localhost/__ipc__/", "gouri://__ipc__/", "http://gouri.localhost/__ipc__/"} {
		for name, tc := range refused {
			for _, query := range []string{"", "?id=1&w=main&a=%7B%22path%22%3A%22x%22%7D"} {
				if name == "another site that knows the key" {
					// This is a call; the policy refuses it, not the route.
					query = strings.Replace(query, "id=1", "id=3", 1)
				}
				got := r.Send(Request{tc.method, base + "own_command" + query, tc.headers, tc.body})
				if n := r.Ran(); n != 0 {
					t.Errorf("%s%s: %s ran the command", base, query, name)
				}
				if allowed := got.Headers["Access-Control-Allow-Origin"]; allowed == "*" || allowed == "null" {
					t.Errorf("%s: %s: pages of other sites may read the answer", base, name)
				}
				if got.Headers["X-Gouri-IPC-Status"] != "err" || !strings.Contains(got.Body, tc.why) {
					t.Errorf("%s: %s: the answer does not say why: %+v", base, name, got)
				}
			}
		}
		// WebKit sends no Origin when the page calls its own origin, which only
		// the first address can be.
		for _, headers := range []map[string]string{without("Origin"), {"Referer": OwnPage + "/", "X-Gouri-Invoke-Key": key}} {
			got := r.Send(Request{http.MethodPost, base + "own_command?id=2&w=main", headers, "{}"})
			n := r.Ran()
			if own := strings.HasPrefix(base, OwnPage+"/"); own && (n != 1 || got.Status != http.StatusOK || got.Headers["X-Gouri-IPC-Status"] != "ok") {
				t.Errorf("%s: the own page's request without an Origin ran %d times: %+v", base, n, got)
			} else if !own && (n != 0 || got.Status != http.StatusForbidden || !strings.Contains(got.Body, "no Origin")) {
				t.Errorf("%s: a request without an Origin ran %d times: %+v", base, n, got)
			}
		}
		got := r.Send(Request{http.MethodPost, base + "own_command?id=2&w=main", full(OwnPage), "{}"})
		if n := r.Ran(); n != 1 || got.Status != http.StatusOK || got.Headers["X-Gouri-IPC-Status"] != "ok" || got.Headers["Access-Control-Allow-Origin"] != OwnPage {
			t.Errorf("%s: the script's own request ran %d times: %+v", base, n, got)
		}
		got = r.Send(Request{http.MethodOptions, base + "own_command", map[string]string{"Origin": "http://localhost:5173"}, ""})
		if r.Ran() != 0 || got.Status != http.StatusNoContent || !strings.Contains(got.Headers["Access-Control-Allow-Headers"], "X-Gouri-Invoke-Key") {
			t.Errorf("%s: OPTIONS: %+v", base, got)
		}
	}
	if !claim() {
		t.Error("a refused request took the place of a running call")
	}
	for _, base := range []string{"gouri://localhost/__ipc_res__/", "gouri://__ipc_res__/", "http://gouri.localhost/__ipc_res__/"} {
		token := r.Store()
		for name, tc := range refused {
			if tc.headers["Origin"] == "null" {
				tc.headers = full("file://")
			}
			if name == "a webview that drops the arguments" || name == "another site that knows the key" {
				// The route has no arguments, and its token is a secret that
				// only the page of the call received.
				continue
			}
			got := r.Send(Request{tc.method, base + token, tc.headers, tc.body})
			if strings.Contains(got.Body, "stored") || got.Headers["X-Gouri-IPC-Status"] != "err" {
				t.Errorf("%s: %s received the response: %+v", base, name, got)
			}
		}
		if got := r.Send(Request{http.MethodPost, base + token, without("Content-Type"), ""}); got.Status != http.StatusOK || !strings.Contains(got.Body, "stored") {
			t.Errorf("%s: the script did not receive the response: %+v", base, got)
		}
	}
}

// CheckMessages sends messages that do not come from the injected script. send
// passes a message to the runtime and returns the log written meanwhile.
func CheckMessages(t *testing.T, r Routes, send func(raw []byte) (log string)) {
	t.Helper()
	ran := r.Ran
	// The answer to a request went out, the page gave the request up and sends
	// the same call as a message. Send reports the end of a request as the
	// webview does.
	own := map[string]string{"Origin": OwnPage, "X-Gouri-Invoke-Key": invokekey.Value()}
	r.Send(Request{http.MethodPost, OwnPage + "/__ipc__/own_command?id=stopped&w=main", own, "{}"})
	send(invokekey.Message(`{"id":"stopped","cmd":"own_command"}`))
	if n := ran(); n != 1 {
		t.Errorf("a command whose request the page gave up ran %d times", n)
	}
	// A page that cannot fetch a stored response asks for it in a message.
	token := r.Store()
	stored := func() bool {
		got := r.Send(Request{http.MethodPost, OwnPage + "/__ipc_res__/" + token, map[string]string{"X-Gouri-Invoke-Key": invokekey.Value()}, ""})
		return got.Status == http.StatusOK
	}
	send([]byte(`{"id":"3","__GOURI_RESPONSE__":"` + token + `"}`))
	if !stored() {
		t.Error("a message without the key took the response")
	}
	token = r.Store()
	send(invokekey.Message(`{"id":"3","__GOURI_RESPONSE__":"` + token + `"}`))
	if stored() || ran() != 0 {
		t.Error("the response was not sent for a message")
	}
	for raw, why := range map[string]string{
		`{"id":"1","cmd":"own_command"}`:                                     "outdated copy",
		`{"id":"1","cmd":"own_command","__GOURI_INVOKE_KEY__":""}`:           "outdated copy",
		`{"id":"1","cmd":"own_command","__GOURI_INVOKE_KEY__":"0123456789"}`: "wrong invoke key",
		`{"id":"1","cmd":"own_command","__GOURI_INVOKE_KEY__":1}`:            "outdated copy",
	} {
		if log := send([]byte(raw)); ran() != 0 || !strings.Contains(log, why) {
			t.Errorf("%s: ran, or the log does not say %q: %s", raw, why, log)
		}
	}
	if log := send(invokekey.Message(`{"id":"1","cmd":"own_command"}`)); ran() != 1 {
		t.Errorf("the script's own message was refused: %s", log)
	}
}
