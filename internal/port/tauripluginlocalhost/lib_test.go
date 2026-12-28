package tauripluginlocalhost

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func free(t *testing.T) uint16 {
	t.Helper()
	l, err := Builder{Host: "localhost"}.listen()
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return uint16(l.Addr().(*net.TCPAddr).Port) //nolint:gosec // it is a port
}

func start(t *testing.T, b Builder, files map[string][]byte) *tauri.Plugin {
	t.Helper()
	return startVersion(t, b, files, "")
}

func startVersion(t *testing.T, b Builder, files map[string][]byte, version string) *tauri.Plugin {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	config, err := tauriutils.UnmarshalConfigJSON(`{"identifier": "com.example.app", "app": {"security": {"csp": "default-src 'self'"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	p := b.Build()
	builder, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Plugin(p)
	if err != nil {
		t.Fatal(err)
	}
	app, err := builder.Build(&tauri.Context{Config: config, TauriPluginVersions: map[string]string{"localhost": version}, PackageInfo: tauriutils.PackageInfo{Name: "app"}, Assets: tauriutils.NewEmbeddedAssets(files, nil, nil)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	return p
}

// ask sends the request as it is written and returns the status, the headers but Date, and the body.
func ask(t *testing.T, port uint16, request string) (string, []byte) {
	t.Helper()
	c, err := net.DialTimeout("tcp", fmt.Sprintf("localhost:%d", port), 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := io.WriteString(c, strings.ReplaceAll(request, "\n", "\r\n")); err != nil {
		t.Fatal(err)
	}
	method, _, _ := strings.Cut(request, " ")
	r, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: method})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := http.ParseTime(r.Header.Get("Date")); err != nil {
		t.Error(err)
	}
	lines := []string{}
	for k, v := range r.Header {
		if k != "Date" {
			lines = append(lines, k+": "+strings.Join(v, "|"))
		}
	}
	slices.Sort(lines)
	return strings.Join(append(append([]string{r.Status}, r.TransferEncoding...), lines...), "\n"), body
}

func TestAnswers(t *testing.T) {
	var urls []string
	port := free(t)
	b := Builder{Port: port, OnRequest: func(url string, header map[string]string) {
		urls = append(urls, url)
		if strings.Contains(url, "own") {
			header["cache-control-2"], header["Server"], header["X-Not-ASCII"], header["Content-Length"] = "x", "mine", "한", "1"
			delete(header, "Cache-Control")
		}
	}}
	big := strings.Repeat("x", 32768)
	start(t, b, map[string][]byte{"/index.html": []byte("<p>home"), "/a b.js": []byte("1"), "/big.txt": []byte(big), "/small.txt": []byte(big[1:])})

	const server, cache, html = "\nServer: tiny-http (Rust)", "\nCache-Control: no-cache", "\nContent-Security-Policy: default-src 'self'\nContent-Type: text/html"
	for _, tc := range []struct{ request, want, body string }{
		{"GET / HTTP/1.1\nHost: x\n\n", "200 OK" + cache + "\nContent-Length: 7" + html + server, "<p>home"},
		{"GET /nobody?a=b HTTP/1.1\nHost: x\n\n", "200 OK" + cache + "\nContent-Length: 7" + html + server, "<p>home"},
		{"GET http://x/a%20b.js#c HTTP/1.1\nHost: x\n\n", "200 OK" + cache + "\nContent-Length: 1\nContent-Type: text/javascript" + server, "1"},
		{"HEAD / HTTP/1.1\nHost: x\n\n", "200 OK" + cache + "\nContent-Length: 7" + html + server, ""},
		{"PUT / HTTP/1.1\nHost: x\nContent-Length: 2\n\nab", "200 OK" + cache + "\nContent-Length: 7" + html + server, "<p>home"},
		{"GET /?own HTTP/1.1\nHost: x\n\n", "200 OK\nCache-Control-2: x\nContent-Length: 7" + html + "\nServer: mine", "<p>home"},
		{"GET /small.txt HTTP/1.1\nHost: x\n\n", "200 OK" + cache + "\nContent-Length: 32767\nContent-Type: text/plain" + server, big[1:]},
		{"GET /big.txt HTTP/1.1\nHost: x\n\n", "200 OK\nchunked" + cache + "\nContent-Type: text/plain" + server, big},
	} {
		if got, body := ask(t, port, tc.request); got != tc.want || string(body) != tc.body {
			t.Errorf("%q\n got %q, %d bytes\nwant %q, %d bytes", tc.request, got, len(body), tc.want, len(tc.body))
		}
	}
	if want := []string{"/", "/nobody?a=b", "http://x/a%20b.js#c", "/", "/", "/?own", "/small.txt", "/big.txt"}; !slices.Equal(urls, want) {
		t.Errorf("urls %q\nwant %q", urls, want)
	}
}

// 2.3.2 starts adding Cache-Control before calling the application's hook.
func TestCacheControlBySourceVersion(t *testing.T) {
	for _, tc := range []struct {
		version string
		noCache bool
	}{{"2.0.0", false}, {"2.3.1", false}, {"2.3.2-beta.1", false}, {"2.3.2", true}, {"2.4.0", true}, {"", true}} {
		t.Run(tc.version, func(t *testing.T) {
			port := free(t)
			b := Builder{Port: port, OnRequest: func(url string, header map[string]string) {
				if (header["Cache-Control"] == "no-cache") != tc.noCache {
					t.Errorf("unexpected cache policy in hook: %v", header)
				}
				if url == "/?own" {
					header["Cache-Control"] = "private"
				}
			}}
			startVersion(t, b, map[string][]byte{"/index.html": []byte("ok")}, tc.version)
			got, _ := ask(t, port, "GET / HTTP/1.1\nHost: x\n\n")
			if strings.Contains(got, "Cache-Control: no-cache") != tc.noCache {
				t.Error(got)
			}
			own, _ := ask(t, port, "GET /?own HTTP/1.1\nHost: x\n\n")
			if !strings.Contains(own, "Cache-Control: private") || strings.Contains(own, "no-cache") {
				t.Error(own)
			}
		})
	}
}

func TestNothingToAnswer(t *testing.T) {
	port := free(t)
	start(t, Builder{Port: port, OnRequest: func(string, map[string]string) { t.Error("called") }}, nil)
	for _, request := range []string{"GET / HTTP/1.1\nHost: x\n\n", "OPTIONS * HTTP/1.1\nHost: x\n\n"} {
		if got, _ := ask(t, port, request); got != "500 Internal Server Error\nContent-Length: 0\nServer: tiny-http (Rust)" {
			t.Errorf("%q: %q", request, got)
		}
	}
}

// TestPortIsTaken: Tauri panics in the thread of the server only, and the application goes on.
func TestPortIsTaken(t *testing.T) {
	l, err := Builder{Host: "localhost"}.listen()
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	address := l.Addr().(*net.TCPAddr)
	p := start(t, Builder{Port: uint16(address.Port), Host: address.IP.String()}, nil) //nolint:gosec // it is a port
	p.OnEvent(nil, tauri.RunEvent{Runtime: tauriruntime.RunEventExit{}})
}

func TestServerEndsWithTheApplication(t *testing.T) {
	port := free(t)
	p := start(t, Builder{Port: port, Host: "localhost"}, nil)
	ask(t, port, "GET / HTTP/1.1\nHost: x\n\n")
	p.OnEvent(nil, tauri.RunEvent{Runtime: tauriruntime.RunEventExit{}})
	if c, err := net.DialTimeout("tcp", fmt.Sprintf("localhost:%d", port), 5*time.Second); err == nil {
		c.Close()
		t.Error("the server is still there")
	}
}

func TestNoSuchHost(t *testing.T) {
	if err := (Builder{Host: "no such host"}).Build().Initialize(nil, json.RawMessage(nil)); err != nil {
		t.Error(err)
	}
}
