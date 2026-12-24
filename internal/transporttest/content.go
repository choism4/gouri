package transporttest

import (
	"net/http"
	"testing"
)

// Content is a route of the application's own protocol that is no command.
type Content struct {
	Name, URL, Body string
	// Open is set for bundled files. Other pages may show them, as they may show
	// any picture, but not read them.
	Open bool
	// Send passes a request to the handler. page is the address of the page the
	// window shows, empty before the first one. noIPC stands for a window
	// created with DisableIPC.
	Send func(r Request, page string, noIPC bool) Answer
	// Ran returns how often a handler ran since the last call. It is nil for
	// routes without one.
	Ran func() int
	// Binary is set for binary handlers.
	Binary bool
}

// DevPage is the development server in CheckContent; the runtime names it.
const DevPage = "http://localhost:5173"

// CheckContent checks who may ask for the content and who may read it.
func CheckContent(t *testing.T, c Content) {
	t.Helper()
	header := func(name, value string) map[string]string { return map[string]string{name: value} }
	for name, tc := range map[string]struct {
		headers map[string]string
		page    string
		noIPC   bool
		served  bool
		reader  string
	}{
		"own page":                            {header("Origin", OwnPage), OwnPage + "/", false, true, OwnPage},
		"development server":                  {header("oRiGin", DevPage), DevPage + "/", false, true, DevPage},
		"own page, a picture":                 {header("Referer", OwnPage+"/"), OwnPage + "/", false, true, ""},
		"own page, no caller":                 {header("Accept", "*/*"), OwnPage + "/", false, true, ""},
		"own page, a webview without headers": {nil, OwnPage + "/", false, true, OwnPage},
		"the first page of a window":          {header("Accept", "*/*"), "", false, true, ""},
		"another site":                        {header("Origin", "https://example.com"), "https://example.com/", false, c.Open, ""},
		"a frame of another site":             {header("Origin", "https://example.com"), OwnPage + "/", false, c.Open, ""},
		"a sandboxed frame":                   {header("Origin", "null"), OwnPage + "/", false, c.Open, ""},
		"a server on this computer":           {header("Origin", "http://localhost:8080"), OwnPage + "/", false, c.Open, ""},
		"a picture in another site's frame":   {header("Referer", "https://example.com/"), OwnPage + "/", false, c.Open, ""},
		"a picture in another site":           {header("Accept", "*/*"), "https://example.com/", false, c.Open, ""},
		"another site without headers":        {nil, "https://example.com/", false, c.Open, ""},
		"a window without IPC":                {header("Origin", OwnPage), OwnPage + "/", true, !c.Binary, OwnPage},
	} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			got := c.Send(Request{method, c.URL, tc.headers, ""}, tc.page, tc.noIPC)
			if ok := got.Status == http.StatusOK; ok != tc.served || (!ok && got.Status != http.StatusForbidden) {
				t.Errorf("%s: %s %s: status %d, served should be %v", c.Name, method, name, got.Status, tc.served)
			}
			if c.Ran != nil {
				if n := c.Ran(); (n > 0) != tc.served {
					t.Errorf("%s: %s %s: the handler ran %d times", c.Name, method, name, n)
				}
			}
			if reader := got.Headers["Access-Control-Allow-Origin"]; tc.served && reader != tc.reader || reader == "*" {
				t.Errorf("%s: %s %s: readable by %q, want %q", c.Name, method, name, reader, tc.reader)
			}
			if got.Headers["Vary"] != "Origin" {
				t.Errorf("%s: %s %s: Vary is %q", c.Name, method, name, got.Headers["Vary"])
			}
			if c.Binary && tc.served && got.Headers["X-Content-Type-Options"] != "nosniff" {
				t.Errorf("%s: %s %s: a frame could load the answer as a script", c.Name, method, name)
			}
			if method == http.MethodGet && (got.Body == c.Body) != tc.served {
				t.Errorf("%s: %s: body %q", c.Name, name, got.Body)
			}
		}
	}
}
