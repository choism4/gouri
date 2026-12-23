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
		"POST without Origin":                {http.MethodPost, without("Origin"), "{}", "no Origin"},
		"POST with a Referer, no Origin":     {http.MethodPost, map[string]string{"Referer": OwnPage + "/", "X-Gouri-Invoke-Key": key}, "{}", "no Origin"},
		"POST without a key":                 {http.MethodPost, without("X-Gouri-Invoke-Key"), "{}", "no invoke key"},
		"a wrong key":                        {http.MethodPost, map[string]string{"Origin": OwnPage, "X-Gouri-Invoke-Key": strings.Repeat("0", len(key))}, "{}", "wrong invoke key"},
		"a part of the key":                  {http.MethodPost, map[string]string{"Origin": OwnPage, "X-Gouri-Invoke-Key": key[:8]}, "{}", "wrong invoke key"},
		"a frame of another site":            {http.MethodPost, map[string]string{"Origin": "https://example.com"}, "{}", "no invoke key"},
		"another site that knows the key":    {http.MethodPost, full("https://example.com"), "{}", "ERR_PERMISSION_DENIED"},
		"a sandboxed frame":                  {http.MethodPost, full("null"), "{}", "ERR_PERMISSION_DENIED"},
		"an Origin that is not an address":   {http.MethodPost, full("localhost"), "{}", "Origin"},
		"a webview that drops the arguments": {http.MethodPost, full(OwnPage), "", "body"},
	}
	for _, base := range []string{"gouri://localhost/__ipc__/", "gouri://__ipc__/", "http://gouri.localhost/__ipc__/"} {
		for name, tc := range refused {
			for _, query := range []string{"", "?id=1&w=main&a=%7B%22path%22%3A%22x%22%7D"} {
				got := r.Send(Request{tc.method, base + "own_command" + query, tc.headers, tc.body})
				if n := r.Ran(); n != 0 {
					t.Errorf("%s%s: %s ran the command", base, query, name)
				}
				if got.Headers["Access-Control-Allow-Origin"] == "*" {
					t.Errorf("%s: %s: every site may read the answer", base, name)
				}
				if got.Headers["X-Gouri-IPC-Status"] != "err" || !strings.Contains(got.Body, tc.why) {
					t.Errorf("%s: %s: the answer does not say why: %+v", base, name, got)
				}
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
	for _, base := range []string{"gouri://localhost/__ipc_res__/", "gouri://__ipc_res__/", "http://gouri.localhost/__ipc_res__/"} {
		token := r.Store()
		for name, tc := range refused {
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
func CheckMessages(t *testing.T, send func(raw []byte) (log string), ran func() int) {
	t.Helper()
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
