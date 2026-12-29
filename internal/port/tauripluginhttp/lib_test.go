// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauripluginhttp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	nethttp "net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/reqwest"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	porturl "github.com/choism4/gouri/internal/port/url"
)

func parse(t *testing.T, s string) *porturl.URL {
	t.Helper()
	u, err := porturl.Parse(s)
	if err != nil {
		t.Fatal(s, err)
	}
	return u
}

func newScope(t *testing.T, allow, deny []string) scope {
	t.Helper()
	read := func(list []string) (out []*entry) {
		for _, s := range list {
			e, err := decodeEntry(acl.StringValue(s))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, &e)
		}
		return out
	}
	return scope{read(allow), read(deny)}
}

// The cases are those of the Rust tests.
func TestScope(t *testing.T) {
	for _, c := range []struct {
		allow, deny string
		yes, no     []string
	}{
		{"http://localhost:8080/file.png", "http://localhost:8080/*", nil,
			[]string{"http://localhost:8080/file.png", "http://localhost:8080?framework=tauri"}},
		{"http://localhost:8080", "", []string{"http://localhost:8080", "http://localhost:8080/", "http://localhost:8080/file", "http://localhost:8080/path/to/asset.png", "http://localhost:8080/path/list?limit=50"},
			[]string{"https://localhost:8080", "http://localhost:8081", "http://local:8080"}},
		{"http://localhost:8080/file.png", "", []string{"http://localhost:8080/file.png", "http://localhost:8080/file.png?q=1"},
			[]string{"http://localhost:8080", "http://localhost:8080/file", "http://localhost:8080/file.png/other.jpg"}},
		{"http://localhost:8080/*.png", "", []string{"http://localhost:8080/file.png", "http://localhost:8080/file.png#head", "http://localhost:8080/assets/file.png", "http://localhost:8080/assets/file.png?width=100&height=200"},
			[]string{"http://localhost:8080/file.jpeg"}},
		{"http://*", "", []string{"http://something.else", "http://something.else#tauri", "http://something.else/path/to/file", "http://something.else?rel=tauri", "http://something.else/path/to/file.mp4?start=500"},
			[]string{"https://something.else"}},
		{"http://*/*", "", []string{"http://something.else", "http://something.else/path/to/file"}, nil},
		{"*://*", "", []string{"http://something.else", "http://something.else/path/to/file", "file://path", "file://path/to/file", "https://something.else", "https://something.else?x=1#frag"}, nil},
		{"*://*/*", "", []string{"http://something.else", "http://something.else/path/to/file", "file://path/to/file", "https://something.else"}, nil},
		{"https://tauri.app/path?x=*", "", []string{"https://tauri.app/path?x=5"}, []string{"https://tauri.app/path?y=5"}},
	} {
		s := newScope(t, []string{c.allow}, slices.DeleteFunc([]string{c.deny}, func(s string) bool { return s == "" }))
		for _, u := range c.yes {
			if !s.isAllowed(parse(t, u)) {
				t.Errorf("%s does not allow %s", c.allow, u)
			}
		}
		for _, u := range c.no {
			if s.isAllowed(parse(t, u)) {
				t.Errorf("%s allows %s", c.allow, u)
			}
		}
	}

	if e, err := decodeEntry(acl.MapValue(map[string]acl.Value{"url": acl.StringValue("http://a"), "more": acl.BoolValue(true)})); err != nil || !(scope{allowed: []*entry{&e}}).isAllowed(parse(t, "http://a/b")) {
		t.Error(err)
	}
	for raw, want := range map[string]string{
		`1`:              "data did not match any variant of untagged enum EntryRaw",
		`{"path": "a"}`:  "data did not match any variant of untagged enum EntryRaw",
		`"/no"`:          "`/no` is not a valid URL pattern: ",
		`"http://a/(b"`:  "`http://a/(b` is not a valid URL pattern: ",
		`{"url":"/no"}`:  "`/no` is not a valid URL pattern: ",
		`{"url": null}`:  "data did not match any variant of untagged enum EntryRaw",
		`["http://a/b"]`: "data did not match any variant of untagged enum EntryRaw",
	} {
		var v acl.Value
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatal(err)
		}
		if _, err := decodeEntry(v); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestReadConfig(t *testing.T) {
	for data, want := range map[string]string{
		"":                         "false <nil>",
		"null":                     "false <nil>",
		"{}":                       "false <nil>",
		`{"scopeRedirects": true}`: "true <nil>",
		`{"scopeRedirect": true}`:  "false unknown field `scopeRedirect`, expected `scopeRedirects`",
		`{"scopeRedirects": 1}`:    "false invalid type: integer `1`, expected a boolean",
		`[]`:                       "false invalid type: sequence, expected struct Config",
	} {
		on, err := readConfig([]byte(data))
		if got := fmt.Sprint(on, " ", err); got != want {
			t.Errorf("%s: %s, want %s", data, got, want)
		}
	}
}

// page calls the commands as the code of @tauri-apps/plugin-http does.
type page struct {
	t     *testing.T
	p     *plugin
	table *resources.ResourceTable
}

func newPage(t *testing.T, f Features, allow, deny []string) *page {
	t.Helper()
	s := newScope(t, allow, deny)
	c := &page{t, &plugin{Features: f, scopeOf: func(*plugincommand.Call) (scope, error) { return s, nil }}, resources.NewTable()}
	t.Cleanup(c.table.CloseAll)
	return c
}

// call gives the answer and the text of an error.
func (c *page) call(command string, body ipc.InvokeBody, headers nethttp.Header) (ipc.InvokeResponseBody, string) {
	c.t.Helper()
	out, err := plugincommand.Command(c.p.commands()[command]).Respond(&plugincommand.Call{Table: c.table, Invoke: ipc.Invoke{Message: ipc.NewInvokeMessage(nil, command, body, headers)}})
	if err != nil {
		var text string
		if json.Unmarshal(err.Value, &text) != nil {
			text = string(err.Value)
		}
		return out, text
	}
	return out, ""
}

func (c *page) ask(command string, rid string) (ipc.InvokeResponseBody, string) {
	c.t.Helper()
	return c.call(command, ipc.NewInvokeBodyJSON([]byte(`{"rid":`+rid+`}`)), nil)
}

func (c *page) prepare(config map[string]any, body ipc.InvokeBody) (rid, fail string) {
	c.t.Helper()
	if _, ok := config["headers"]; !ok {
		config["headers"] = [][2]string{}
	}
	data, err := json.Marshal(config)
	if err != nil {
		c.t.Fatal(err)
	}
	out, fail := c.call("fetch", body, nethttp.Header{"Client-Config": {url.PathEscape(string(data))}})
	return out.JSON, fail
}

// fetch gives the answer of fetch_send and the body, or an error.
func (c *page) fetch(config map[string]any, body ipc.InvokeBody) (answer fetchResponse, text, fail string) {
	c.t.Helper()
	rid, fail := c.prepare(config, body)
	if fail != "" {
		return answer, "", fail
	}
	out, fail := c.ask("fetch_send", rid)
	if fail != "" {
		return answer, "", fail
	}
	if err := json.Unmarshal([]byte(out.JSON), &answer); err != nil {
		c.t.Fatal(err)
	}
	for {
		out, fail := c.ask("fetch_read_body", fmt.Sprint(answer.RID))
		if fail != "" {
			return answer, text, fail
		}
		if last := len(out.Raw) - 1; out.Raw[last] == 1 {
			if last != 0 {
				c.t.Errorf("the end has %d bytes", last)
			}
			break
		} else {
			text += string(out.Raw[:last])
		}
	}
	if _, fail := c.ask("fetch_cancel_body", fmt.Sprint(answer.RID)); !strings.HasPrefix(fail, "The resource id ") {
		c.t.Errorf("the body is still there: %q", fail)
	}
	return answer, text, ""
}

func raws(s string) ipc.InvokeBody { return ipc.NewInvokeBodyRaw([]byte(s)) }

// shown says what a request had.
func shown(w nethttp.ResponseWriter, r *nethttp.Request) {
	body, _ := io.ReadAll(r.Body)
	names := []string{}
	for name := range r.Header {
		names = append(names, name)
	}
	slices.Sort(names)
	fmt.Fprintf(w, "%s %s length %d %s", r.Method, r.URL, r.ContentLength, body)
	for _, name := range names {
		fmt.Fprintf(w, "\n%s: %q", name, r.Header[name])
	}
}

func TestFetch(t *testing.T) {
	mux := nethttp.NewServeMux()
	mux.HandleFunc("/show", shown)
	mux.HandleFunc("/headers", func(w nethttp.ResponseWriter, _ *nethttp.Request) {
		w.Header().Add("X-Two", "1")
		w.Header().Add("X-Two", "2")
		w.Header().Set("X-Bytes", "\xe4\xb8\xad\xff")
		w.Header()["Date"] = nil
		w.WriteHeader(nethttp.StatusTeapot)
		_ = nethttp.NewResponseController(w).Flush()
	})
	s := httptest.NewServer(mux)
	defer s.Close()
	c := newPage(t, Features{}, []string{s.URL + "/*"}, []string{s.URL + "/denied"})

	for _, x := range []struct {
		name   string
		config map[string]any
		body   ipc.InvokeBody
		want   string
	}{
		{"a GET", map[string]any{"method": "GET", "url": s.URL + "/show?a=b#c"}, raws(""), "GET /show?a=b length 0 \nAccept: [\"*/*\"]\nUser-Agent: [\"tauri-plugin-http/2.9.0\"]"},
		{"a POST without a body", map[string]any{"method": "POST", "url": s.URL + "/show"}, raws(""), "POST /show length 0 \nAccept: [\"*/*\"]\nContent-Length: [\"0\"]\nUser-Agent: [\"tauri-plugin-http/2.9.0\"]"},
		{"a body of numbers", map[string]any{"method": "PUT", "url": s.URL + "/show", "headers": [][2]string{{"range", "bytes=0-"}, {"accept", "x"}, {"user-agent", "me"}}},
			ipc.NewInvokeBodyJSON([]byte("[104, 105]")), "PUT /show length 2 hi\nAccept: [\"x\"]\nAccept-Encoding: [\"identity\"]\nContent-Length: [\"2\"]\nRange: [\"bytes=0-\"]\nUser-Agent: [\"me\"]"},
		{"headers", map[string]any{"method": "GET", "url": s.URL + "/show", "headers": [][2]string{{"x-a", "1"}, {"X-A", "2"}, {"x-latin", "\u00e4\u00ff"}, {"cookie", "a"}, {"Sec-Fetch", "b"}, {"proxy-x", "c"}, {"origin", "d"}, {"host", "e"}}},
			raws(""), "GET /show length 0 \nAccept: [\"*/*\"]\nUser-Agent: [\"tauri-plugin-http/2.9.0\"]\nX-A: [\"1\" \"2\"]\nX-Latin: [\"\\xe4\\xff\"]"},
	} {
		answer, text, fail := c.fetch(x.config, x.body)
		if fail != "" || text != x.want || answer.Status != 200 || answer.StatusText != "OK" {
			t.Errorf("%s: %q %q, want %q", x.name, fail, text, x.want)
		}
		if u := x.config["url"].(string); answer.URL != strings.TrimSuffix(u, "#c") {
			t.Errorf("%s: the address is %s", x.name, answer.URL)
		}
	}

	answer, text, fail := c.fetch(map[string]any{"method": "GET", "url": s.URL + "/headers"}, raws(""))
	want := [][2]string{{"transfer-encoding", "chunked"}, {"x-bytes", "\u00e4\u00b8\u00ad\u00ff"}, {"x-two", "1"}, {"x-two", "2"}}
	if fail != "" || text != "" || answer.Status != 418 || answer.StatusText != "I'm a teapot" || !slices.Equal(answer.Headers, want) {
		t.Errorf("%q %q %+v", fail, text, answer)
	}

	answer, text, fail = c.fetch(map[string]any{"method": "GET", "url": "data:text/html;charset=x;base64,aGk="}, raws(""))
	if fail != "" || text != "hi" || answer.Status != 200 || answer.StatusText != "OK" || answer.URL != "http://no.url.provided.local/" || !slices.Equal(answer.Headers, [][2]string{{"content-type", "text/html;charset=x"}}) {
		t.Errorf("%q %q %+v", fail, text, answer)
	}

	for _, x := range []struct {
		change map[string]any
		want   string
	}{
		{map[string]any{"url": s.URL + "/denied"}, "url not allowed on the configured scope: " + s.URL + "/denied"},
		{map[string]any{"url": "http://other.invalid"}, "url not allowed on the configured scope: http://other.invalid/"},
		{map[string]any{"url": "ftp://a"}, "scheme ftp not supported"},
		{map[string]any{"url": "data:text/plain"}, "failed to process data url"},
		{map[string]any{"url": "data:;base64,a"}, "failed to decode data url into bytes"},
		{map[string]any{"url": "/show"}, `relative URL without a base: "/show" at line 1 column 42`},
		{map[string]any{"url": 1}, "invalid type: integer `1`, expected a string representing an URL at line 1 column 36"},
		{map[string]any{"method": "a b"}, "invalid HTTP method"},
		{map[string]any{"headers": [][2]string{{"a b", ""}}}, "invalid HTTP header name"},
		{map[string]any{"headers": [][2]string{{"a", "b\n"}}}, "failed to parse header value"},
		{map[string]any{"danger": map[string]bool{"acceptInvalidCerts": false, "acceptInvalidHostnames": false}}, "dangerous settings used but are not enabled"},
		{map[string]any{"danger": map[string]bool{"acceptInvalidCerts": false}}, "missing field `acceptInvalidHostnames` at line 1 column 38"},
		{map[string]any{"proxy": map[string]any{"all": 1}}, "data did not match any variant of untagged enum UrlOrConfig at line 1 column 46"},
		{map[string]any{"proxy": map[string]any{"all": "http://["}}, "builder error"},
		{map[string]any{"connectTimeout": 0}, "error sending request for url (" + s.URL + "/show)"},
	} {
		config := map[string]any{"method": "GET", "url": s.URL + "/show"}
		for k, v := range x.change {
			config[k] = v
		}
		if _, _, fail := c.fetch(config, raws("")); fail != x.want {
			t.Errorf("%v: %q, want %q", x.change, fail, x.want)
		}
	}
	if _, fail := c.call("fetch", raws(""), nil); fail != "missing client-config header" {
		t.Error(fail)
	}
	if names := c.table.Names(); len(names) != 0 {
		t.Errorf("left over: %v", names)
	}
}

// The first three are Rust tests.
func TestRedirects(t *testing.T) {
	var s *httptest.Server
	s = httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		var n int
		if _, err := fmt.Sscanf(r.URL.Path, "/redirect/%d", &n); err == nil {
			to := "/target"
			if n > 0 {
				to = fmt.Sprintf("/redirect/%d", n-1)
			}
			nethttp.Redirect(w, r, to, nethttp.StatusFound)
		} else if r.URL.Path == "/redirect-external" {
			nethttp.Redirect(w, r, strings.Replace(s.URL, "127.0.0.1", "localhost", 1)+"/secret", nethttp.StatusFound)
		} else {
			_, _ = io.WriteString(w, "secret")
		}
	}))
	defer s.Close()
	outside := strings.Replace(s.URL, "127.0.0.1", "localhost", 1) + "/secret"
	for _, c := range []struct {
		scoped bool
		path   string
		limit  any
		want   string
	}{
		{true, "/redirect-external", nil, "url not allowed on the configured scope: " + outside},
		{false, "/redirect-external", nil, "200 " + outside},
		{true, "/redirect/2", nil, "200 " + s.URL + "/target"},
		{true, "/redirect/0", 0, "302 " + s.URL + "/redirect/0"},
		{true, "/redirect/5", 2, "error following redirect for url (" + s.URL + "/redirect/3)"},
		{false, "/redirect/5", 2, "error following redirect for url (" + s.URL + "/redirect/3)"},
		{false, "/redirect/5", nil, "200 " + s.URL + "/target"},
		{true, "/denied", nil, "url not allowed on the configured scope: " + s.URL + "/denied"},
	} {
		p := newPage(t, Features{}, []string{s.URL + "/*"}, []string{s.URL + "/denied"})
		p.p.scopeRedirects = c.scoped
		config := map[string]any{"method": "GET", "url": s.URL + c.path}
		if c.limit != nil {
			config["maxRedirections"] = c.limit
		}
		answer, _, got := p.fetch(config, raws(""))
		if got == "" {
			got = fmt.Sprint(answer.Status, " ", answer.URL)
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.path, got, c.want)
		}
	}
}

func TestJSONFetchVersions(t *testing.T) {
	s := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		w.Header().Set("X-Guest", r.Header.Get("User-Agent"))
		w.Header().Set("X-Text", "caf\xc3\xa9")
		_, _ = io.Copy(w, r.Body)
	}))
	defer s.Close()
	for _, version := range []string{"2.0.0", "2.3.0", "2.5.5", "2.8.2", "2.8.3"} {
		t.Run(version, func(t *testing.T) {
			c := newPage(t, Features{}, []string{s.URL}, nil)
			c.p.api = apiForVersion(version)
			start, fail := c.call("fetch", ipc.NewInvokeBodyJSON([]byte(`{"clientConfig":{"method":"POST","url":"`+s.URL+`","headers":[],"data":[0,255,1]}}`)), nil)
			if fail != "" {
				t.Fatal(fail)
			}
			meta, fail := c.ask("fetch_send", start.JSON)
			if fail != "" {
				t.Fatal(fail)
			}
			var answer fetchResponse
			if err := json.Unmarshal([]byte(meta.JSON), &answer); err != nil {
				t.Fatal(err)
			}
			wantText := "café"
			if version == "2.8.3" {
				wantText = "cafÃ©"
			}
			if !slices.Contains(answer.Headers, [2]string{"x-guest", "tauri-plugin-http/" + version}) || !slices.Contains(answer.Headers, [2]string{"x-text", wantText}) {
				t.Fatal(answer)
			}
			body := fmt.Sprint(answer.RID)
			chunk, fail := c.ask("fetch_read_body", body)
			want := "\x00\xff\x01"
			whole := version == "2.0.0" || version == "2.3.0"
			if !whole {
				want += "\x00"
			}
			if fail != "" || string(chunk.Raw) != want {
				t.Fatalf("body %q: %s", chunk.Raw, fail)
			}
			if !whole {
				last, fail := c.ask("fetch_read_body", body)
				if fail != "" || string(last.Raw) != "\x01" {
					t.Fatalf("end %q: %s", last.Raw, fail)
				}
			}
			if c.table.Has(answer.RID) {
				t.Error("body not released")
			}
		})
	}
}

func TestResponseChannels(t *testing.T) {
	for _, tc := range []struct {
		version   string
		protocol  bodyProtocol
		data, end string
	}{
		{"2.4.0", channelDuringSend, "ok", ""},
		{"2.4.1", channelWithEmptyEnd, "ok", ""},
		{"2.4.2", channelWithEndFlag, "ok\x00", "\x01"},
		{"2.5.4", channelWithEndFlag, "ok\x00", "\x01"},
	} {
		t.Run(tc.version, func(t *testing.T) {
			api := apiForVersion(tc.version)
			if api.body != tc.protocol {
				t.Fatal(api)
			}
			r, err := fetchData(parse(t, "data:text/plain,ok"))
			if err != nil {
				t.Fatal(err)
			}
			defer r.Body.Close()
			var got []string
			stream := ipc.NewChannel(func(body ipc.InvokeResponseBody) error {
				if body.Kind != ipc.InvokeResponseBodyRaw {
					t.Errorf("non-binary response: %v", body)
				}
				got = append(got, string(body.Raw))
				return nil
			})
			defer stream.Close()
			res := response{Response: r}
			if err := res.sendBody(stream, api.body == channelWithEndFlag); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, []string{tc.data, tc.end}) {
				t.Errorf("%q", got)
			}
		})
	}
}

func TestFetchResourceTransition(t *testing.T) {
	c := newPage(t, Features{}, nil, nil)
	c.p.api = apiForVersion("2.10.0")
	prepare := func(method string) string {
		t.Helper()
		rid, fail := c.prepare(map[string]any{"method": method, "url": "data:text/plain,ok"}, raws(""))
		if fail != "" {
			t.Fatal(fail)
		}
		if n := len(c.table.Names()); n != 1 {
			t.Fatalf("got %d live resources", n)
		}
		return rid
	}
	send := func(method string) string {
		t.Helper()
		rid := prepare(method)
		out, fail := c.ask("fetch_send", rid)
		var r fetchResponse
		if fail != "" || json.Unmarshal([]byte(out.JSON), &r) != nil || fmt.Sprint(r.RID) != rid {
			t.Fatalf("expected same id %s, got %s %s", rid, out.JSON, fail)
		}
		return rid
	}
	bad := func(cmd, rid string) {
		t.Helper()
		if _, fail := c.ask(cmd, rid); fail != "The resource id "+rid+" is invalid." {
			t.Errorf("%s: %s", cmd, fail)
		}
	}
	rid := prepare("GET")
	bad("fetch_cancel_body", rid)
	if _, fail := c.ask("fetch_cancel", rid); fail != "" {
		t.Fatal(fail)
	}
	bad("fetch_send", rid)
	for _, cmd := range []string{"fetch_cancel", "fetch_cancel_body"} {
		rid = send("GET")
		if _, fail := c.ask(cmd, rid); fail != "" {
			t.Fatal(fail)
		}
		bad("fetch_read_body", rid)
	}
	rid = send("HEAD")
	bad("fetch_read_body", rid)
	rid = send("GET")
	for _, want := range []string{"ok\x00", "\x01"} {
		if out, fail := c.ask("fetch_read_body", rid); fail != "" || string(out.Raw) != want {
			t.Errorf("body: %q %s", out.Raw, fail)
		}
	}
	bad("fetch_read_body", rid)
	if n := len(c.table.Names()); n != 0 {
		t.Fatalf("%d live resources", n)
	}
}

type pendingBody struct {
	started   chan struct{}
	cancelled <-chan struct{}
}

func (b pendingBody) Read([]byte) (int, error) {
	close(b.started)
	<-b.cancelled
	return 0, context.Canceled
}

func TestCancelPendingResponse(t *testing.T) {
	// Block the transport inside its Read. The new protocol must wake it,
	// while the pre-2.10 behavior is exercised in TestCancel.
	started := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	answer, err := fetchData(parse(t, "data:text/plain,x"))
	if err != nil {
		t.Fatal(err)
	}
	answer.Body = io.NopCloser(pendingBody{started: started, cancelled: ctx.Done()})
	r := &response{Response: answer, abort: cancel}
	c := newPage(t, Features{}, nil, nil)
	c.p.api = apiForVersion("2.10.0")
	rid := fmt.Sprint(c.table.Add(r))
	done := make(chan string, 1)
	go func() { _, fail := c.ask("fetch_read_body", rid); done <- fail }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("read did not start")
	}
	if _, fail := c.ask("fetch_cancel", rid); fail != "" {
		t.Fatal(fail)
	}
	select {
	case fail := <-done:
		if fail != "Request canceled" {
			t.Fatalf("pending read returned %q", fail)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("read did not stop after cancellation")
	}
}

func TestCancel(t *testing.T) {
	arrived, release := make(chan struct{}, 9), make(chan struct{})
	s := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if r.URL.Path == "/body" {
			_, _ = io.WriteString(w, "a")
			_ = nethttp.NewResponseController(w).Flush()
		}
		arrived <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
		}
		_, _ = io.WriteString(w, "b")
	}))
	defer s.Close()
	c := newPage(t, Features{}, []string{s.URL}, nil)
	get := func(path string) string {
		rid, fail := c.prepare(map[string]any{"method": "GET", "url": s.URL + path}, raws(""))
		if fail != "" {
			t.Fatal(fail)
		}
		return rid
	}

	// while it is on its way
	rid, done := get("/"), make(chan string)
	go func() {
		_, fail := c.ask("fetch_send", rid)
		done <- fail
	}()
	<-arrived
	if _, fail := c.ask("fetch_send", rid); !strings.HasPrefix(fail, "The resource id ") {
		t.Errorf("sent twice: %q", fail)
	}
	if _, fail := c.ask("fetch_cancel", rid); fail != "" {
		t.Error(fail)
	}
	if fail := <-done; fail != "Request canceled" {
		t.Error(fail)
	}
	if _, fail := c.ask("fetch_cancel", rid); fail != "The resource id "+rid+" is invalid." {
		t.Error(fail)
	}

	// before it is sent
	rid = get("/")
	if _, fail := c.ask("fetch_cancel", rid); fail != "" {
		t.Error(fail)
	}
	if _, fail := c.ask("fetch_cancel", rid); !strings.HasPrefix(fail, "The resource id ") {
		t.Error(fail)
	}
	if _, fail := c.ask("fetch_send", rid); fail != "Request canceled" {
		t.Error(fail)
	}

	// the page goes away
	rid = get("/")
	go func() {
		_, fail := c.ask("fetch_send", rid)
		done <- fail
	}()
	<-arrived
	c.table.CloseAll()
	if fail := <-done; fail != "Request canceled" {
		t.Error(fail)
	}

	// A body that nobody wants any more. The command that is reading it gets its part.
	out, fail := c.ask("fetch_send", get("/body"))
	if fail != "" {
		t.Fatal(fail)
	}
	<-arrived
	var answer fetchResponse
	if err := json.Unmarshal([]byte(out.JSON), &answer); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprint(answer.RID)
	if out, fail := c.ask("fetch_read_body", body); fail != "" || string(out.Raw) != "a\x00" {
		t.Errorf("%q %q", out.Raw, fail)
	}
	go func() {
		out, fail := c.ask("fetch_read_body", body)
		done <- string(out.Raw) + fail
	}()
	time.Sleep(50 * time.Millisecond)
	if _, fail := c.ask("fetch_cancel_body", body); fail != "" {
		t.Error(fail)
	}
	close(release)
	if got := <-done; got != "b\x00" {
		t.Errorf("%q", got)
	}
	if _, fail := c.ask("fetch_read_body", body); fail != "The resource id "+body+" is invalid." {
		t.Error(fail)
	}
}

func TestProxy(t *testing.T) {
	proxy := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		fmt.Fprintf(w, "%s %s", r.URL, r.Header.Get("Proxy-Authorization"))
	}))
	defer proxy.Close()
	direct := httptest.NewServer(nethttp.HandlerFunc(shown))
	defer direct.Close()
	c := newPage(t, Features{}, []string{"http://*:*"}, nil)
	for _, x := range []struct {
		proxy any
		url   string
		want  string
	}{
		{map[string]any{"all": proxy.URL}, "http://a.invalid/x", "http://a.invalid/x "},
		{map[string]any{"https": "http://127.0.0.1:1", "http": map[string]any{"url": proxy.URL, "basicAuth": map[string]string{"username": "me", "password": "pw"}}}, "http://a.invalid/x", "http://a.invalid/x Basic bWU6cHc="},
		{map[string]any{"all": map[string]any{"url": proxy.URL, "noProxy": "127.0.0.1"}}, direct.URL + "/x", "GET /x length 0 "},
	} {
		if _, text, fail := c.fetch(map[string]any{"method": "GET", "url": x.url, "proxy": x.proxy}, raws("")); fail != "" || strings.Split(text, "\n")[0] != x.want {
			t.Errorf("%v: %q %q", x.proxy, text, fail)
		}
	}
}

func TestFeatures(t *testing.T) {
	s := httptest.NewUnstartedServer(nethttp.HandlerFunc(shown))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	defer s.Close()
	c := newPage(t, Features{DangerousSettings: true, UnsafeHeaders: true}, []string{s.URL}, nil)
	for danger, works := range map[[2]bool]bool{{true, false}: true, {false, true}: false, {false, false}: false} {
		_, _, fail := c.fetch(map[string]any{"method": "GET", "url": s.URL, "danger": map[string]bool{"acceptInvalidCerts": danger[0], "acceptInvalidHostnames": danger[1]}}, raws(""))
		if (fail == "") != works {
			t.Errorf("%v: %q", danger, fail)
		}
	}
	plain := httptest.NewServer(nethttp.HandlerFunc(shown))
	defer plain.Close()
	c = newPage(t, Features{UnsafeHeaders: true}, []string{plain.URL}, nil)
	for origin, want := range map[string]string{"x": "Origin: [\"x\"]\n", "": ""} {
		_, text, fail := c.fetch(map[string]any{"method": "GET", "url": plain.URL, "headers": [][2]string{{"origin", origin}, {"cookie", "a=b"}}}, raws(""))
		if want := "GET / length 0 \nAccept: [\"*/*\"]\nCookie: [\"a=b\"]\n" + want + "User-Agent: [\"tauri-plugin-http/2.9.0\"]"; fail != "" || text != want {
			t.Errorf("%q %q, want %q", fail, text, want)
		}
	}
}

func TestOrigin(t *testing.T) {
	s := httptest.NewServer(nethttp.HandlerFunc(shown))
	defer s.Close()
	c := newPage(t, Features{}, []string{s.URL}, nil)
	for address, want := range map[string]string{
		"tauri://localhost/a":     "tauri://localhost",
		"http://tauri.localhost/": "http://tauri.localhost",
		"http://localhost:1420/x": "http://localhost:1420",
		"about:blank":             "null",
	} {
		data, err := json.Marshal(map[string]any{"method": "GET", "url": s.URL, "headers": [][2]string{}})
		if err != nil {
			t.Fatal(err)
		}
		message := ipc.NewInvokeMessage(nil, "fetch", raws(""), nethttp.Header{"Client-Config": {url.PathEscape(string(data))}})
		request, err := ipc.RequestFromCommand(ipc.CommandItem{Name: "fetch", Key: "request", Message: &message})
		if err != nil {
			t.Fatal(err)
		}
		allowed, _ := c.p.scopeOf(nil)
		config, body, err := requestParts(request)
		if err != nil {
			t.Fatal(err)
		}
		send, err := c.p.prepare(config, body, allowed, parse(t, address))
		if err != nil {
			t.Fatal(err)
		}
		answer, err := send(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		text, _ := io.ReadAll(answer.Body)
		answer.Body.Close()
		if !strings.Contains(string(text), fmt.Sprintf("Origin: [%q]", want)) {
			t.Errorf("%s: %s", address, text)
		}
	}
}

func TestByteStrings(t *testing.T) {
	var p plugin
	for text, want := range map[string]string{
		"attachment; filename=\"\u00e4\u00b8\u00ad.pdf\"": "attachment; filename=\"\xe4\xb8\xad.pdf\"",
		"x\u00ff": "x\xff",
	} {
		v, err := p.byteStringToHeaderValue(text)
		if err != nil || string(v.Bytes()) != want || headerValueToByteString(want) != text {
			t.Errorf("%q: %q, %v", text, v.Bytes(), err)
		}
	}
	// The test of the plugin wants UTF-8 here, which is what crate http did before 1.6.0.
	if _, err := p.byteStringToHeaderValue("\u4e2d\u6587"); err == nil {
		t.Error("a text beyond Latin-1 is no header value")
	}
}

func TestCookies(t *testing.T) {
	s := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		w.Header().Add("Set-Cookie", "stays=1; Max-Age=1000")
		w.Header().Add("Set-Cookie", "ends=2")
		w.Header().Add("Set-Cookie", "bad=\xff")
		_, _ = io.WriteString(w, r.Header.Get("Cookie"))
	}))
	defer s.Close()
	folder := filepath.Join(t.TempDir(), "a", "b")
	file := filepath.Join(folder, cookiesFilename)
	for _, want := range [][]string{{"", "stays=1; ends=2"}, {"stays=1"}} { // the second application starts later
		jar, err := openCookieJar(folder)
		if err != nil {
			t.Fatal(err)
		}
		c := newPage(t, Features{}, []string{s.URL}, nil)
		c.p.cookies = jar
		for _, want := range want {
			if _, text, fail := c.fetch(map[string]any{"method": "GET", "url": s.URL}, raws("")); fail != "" || text != want {
				t.Errorf("%q %q, want %q", fail, text, want)
			}
		}
		jar.save()
		data, err := os.ReadFile(file)
		if err != nil || !strings.HasPrefix(string(data), `[{"raw_cookie":"stays=1; Max-Age=1000","path":["/",false],"domain":{"HostOnly":"127.0.0.1"},"expires":{"AtUtc":"`) || strings.Contains(string(data), "ends") {
			t.Errorf("%s %v", data, err)
		}
	}

	if err := os.WriteFile(file, []byte("no cookies"), 0o600); err != nil {
		t.Fatal(err)
	}
	if jar, err := openCookieJar(folder); err != nil || jar.Cookies(parse(t, s.URL)) != "" {
		t.Error(err)
	}
	if _, err := openCookieJar(file); err == nil {
		t.Error("a file is no folder")
	}
}

// TestInApplication starts the plugin as an application does, and ends it.
func TestInApplication(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not take the folder of the application from the environment: this would write to that of the user")
	}
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CACHE_HOME", "LOCALAPPDATA"} {
		t.Setenv(name, home)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	start := func(config any) (*tauri.Plugin, *tauri.App, error) {
		p := Init(Features{})
		b, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Plugin(p)
		if err != nil {
			t.Fatal(err)
		}
		c := &tauri.Context{PackageInfo: tauriutils.PackageInfo{Name: "App"}}
		c.Config.Identifier = "com.example.http"
		c.Config.Plugins = tauriutils.PluginConfig{"http": config}
		app, err := b.Build(c)
		return p, app, err
	}
	if _, _, err := start(json.RawMessage(`{"scopeRedirect": true}`)); err == nil || !strings.Contains(err.Error(), "unknown field `scopeRedirect`") {
		t.Error(err)
	}
	p, app, err := start(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	folder, err := app.Handle().Path().AppCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, cookiesFilename)
	if data, err := os.ReadFile(file); err != nil || len(data) != 0 || !strings.HasPrefix(folder, home) {
		t.Errorf("%s: %q, %v", file, data, err)
	}
	p.OnEvent(app.Handle(), tauri.RunEvent{Runtime: rt.RunEventExit{}})
	if data, err := os.ReadFile(file); err != nil || string(data) != "[]" {
		t.Errorf("%q, %v", data, err)
	}
}

func TestHTTP1BodyChunks(t *testing.T) {
	// All the bytes are ready when the headers have been parsed.
	// Reading one fixed 64 KiB block used to swallow three fetchReadBody calls.
	r := &response{Response: &reqwest.Response{Response: &nethttp.Response{
		ProtoMajor: 1, ProtoMinor: 1, Proto: "HTTP/1.1", Status: "200 OK",
		Body: io.NopCloser(strings.NewReader(strings.Repeat("a", 50000))),
	}}}
	defer r.Body.Close()
	for i, want := range []int{8192, 16384, 25424, 0} {
		b, err := r.chunk()
		if err != nil || len(b) != want || (b == nil) != (want == 0) {
			t.Fatalf("chunk %d: %d bytes, %v, want %d bytes", i, len(b), err, want)
		}
	}
}

func TestFetchTruncatedResponse(t *testing.T) {
	for _, version := range []string{"2.3.0", "2.6.0", "2.10.0"} {
		t.Run(version, func(t *testing.T) {
			c := newPage(t, Features{}, nil, nil)
			c.p.api = apiForVersion(version)
			body := io.MultiReader(strings.NewReader("abc"), iotest.ErrReader(io.ErrUnexpectedEOF))
			rid := fmt.Sprint(c.table.Add(&response{Response: &reqwest.Response{
				URL:      "http://localhost/incomplete",
				Response: &nethttp.Response{ProtoMajor: 1, Body: io.NopCloser(body)},
			}}))
			if version != "2.3.0" {
				part, fail := c.ask("fetch_read_body", rid)
				if fail != "" || string(part.Raw) != "abc\x00" {
					t.Fatalf("partial body %q: %s", part.Raw, fail)
				}
			}
			if _, fail := c.ask("fetch_read_body", rid); fail != "error decoding response body" {
				t.Fatalf("decode error: %q", fail)
			}
		})
	}
}

// These are the strings returned by fetch with percent-encoded client-config
// in the 2.9 and 2.10 plugins. Columns count bytes of the decoded header.
func TestClientConfigHeader(t *testing.T) {
	read := func(text string) (clientConfig, error) {
		h := make(nethttp.Header)
		h.Set("client-config", url.PathEscape(text))
		return readClientConfig(h)
	}
	for input, want := range map[string]string{
		`{} trailing`:                                "missing field `method` at line 1 column 2",
		`{"url":"bad","headers":false}`:              `relative URL without a base: "bad" at line 1 column 12`,
		`{"method":1,broken}`:                        "invalid type: integer `1`, expected a string at line 1 column 11",
		`{"method":"GET","method"  :1}`:              "duplicate field `method` at line 1 column 26",
		`{"url":"/path/한국"}`:                         `relative URL without a base: "/path/한국" at line 1 column 21`,
		"{\"method\":  \n[]}":                        "invalid type: sequence, expected a string at line 2 column 0",
		`{"headers":[["a",12]]}`:                     "invalid type: integer `12`, expected a string at line 1 column 19",
		`{"headers":[["a","b",   1]]}`:               "trailing characters at line 1 column 25",
		`{"headers":[["a","b",   ]]}`:                "trailing comma at line 1 column 25",
		`{"proxy":{"all":9 , "http":0}}`:             "data did not match any variant of untagged enum UrlOrConfig at line 1 column 18",
		`{"proxy":[true  , 5]}`:                      "data did not match any variant of untagged enum UrlOrConfig at line 1 column 18",
		`{"danger":{"acceptInvalidHostnames":null}}`: "invalid type: null, expected a boolean at line 1 column 40",
		`["GET"]`:                "invalid length 1, expected struct ClientConfig with 7 elements at line 1 column 7",
		`{"maxRedirections":-1}`: "invalid value: integer `-1`, expected usize at line 1 column 21",
	} {
		if _, err := read(input); err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %s", input, err, want)
		}
	}
	for _, text := range []string{
		`{"method":"POST","url":"https://example.com/a+b","headers":[["x","1"],["x","2"]],"connectTimeout":7,"maxRedirections":3,"proxy":{"http":{"url":"http://localhost","noProxy":"a"}},"danger":{"acceptInvalidCerts":false,"acceptInvalidHostnames":false},"ignored":1e400}`,
		`["POST","https://example.com/a+b",[["x","1"],["x","2"]],7,3,[null,["http://localhost",null,"a"],null],[false,false]]`,
	} {
		got, err := read(text)
		if err != nil {
			t.Fatal(err)
		}
		if got.method != "POST" || got.url.String() != "https://example.com/a+b" || !slices.Equal(got.headers, [][2]string{{"x", "1"}, {"x", "2"}}) ||
			got.connectTimeout == nil || *got.connectTimeout != 7 || got.maxRedirections == nil || *got.maxRedirections != 3 ||
			got.proxy == nil || got.proxy.http == nil || got.proxy.http.url != "http://localhost" || got.proxy.http.noProxy != "a" ||
			got.danger == nil || *got.danger != (dangerousSettings{}) {
			t.Errorf("bad config for %s: %+v", text, got)
		}
	}
	// The older clientConfig argument is already a Value with sorted keys.
	var old jsonConfig
	if err := old.UnmarshalJSON([]byte(`{"url":"bad","headers":false}`)); err == nil || err.Error() != "invalid type: boolean `false`, expected a sequence" {
		t.Errorf("buffered argument: %v", err)
	}
}

func TestPluginHeaderTextAndByteStrings(t *testing.T) {
	for _, tc := range []struct {
		plugin, version, label, want string
		reject                       bool
	}{
		{"2.8.2", "1.4.1", "café", "caf\xc3\xa9", false},
		{"2.8.2", "1.6.0", "café", "", true},
		{"2.8.3", "1.4.1", "café", "caf\xe9", false},
		{"2.8.3", "1.6.0", "café", "caf\xe9", false},
		{"2.10.0", "1.4.1", "가", "가", false},
		{"2.10.0", "1.6.0", "가", "", true},
		{"2.10.0", "1.4.1", "가\r", "", true},
	} {
		p := plugin{api: apiForVersion(tc.plugin), textHeaders: http.TextHeadersForVersion(tc.version)}
		h, err := p.headers([][2]string{{"X-Label", tc.label}})
		if (err != nil) != tc.reject || h.Get("X-Label") != tc.want {
			t.Errorf("%s with http %s on %q got %q err %v", tc.plugin, tc.version, tc.label, h.Get("X-Label"), err)
		}
	}
}
