package reqwest

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	nethttp "net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/url"
)

// server notes what comes, as it comes, and answers with what the test says for the path.
type server struct {
	address string
	seen    chan string
}

func newServer(t *testing.T, answer func(path string) string) *server {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	s := &server{l.Addr().String(), make(chan string, 100)}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					text, length := line, 0
					for {
						h, err := r.ReadString('\n')
						if err != nil || h == "\r\n" {
							break
						}
						text += h
						_, _ = fmt.Sscanf(strings.ToLower(h), "content-length: %d", &length)
					}
					content := make([]byte, length)
					_, _ = io.ReadFull(r, content)
					s.seen <- strings.ReplaceAll(text+string(content), "\r\n", "\n")
					response := answer(strings.Fields(line)[1])
					if strings.HasPrefix(line, "HEAD ") {
						response = strings.TrimSuffix(response, "ok")
					}
					_, _ = io.WriteString(c, response)
				}
			}()
		}
	}()
	return s
}

func (s *server) next(t *testing.T) string {
	t.Helper()
	select {
	case got := <-s.seen:
		return got
	case <-time.After(10 * time.Second):
		t.Fatal("no request")
		return ""
	}
}

const ok = "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok"

func redirect(status int, to string) string {
	return fmt.Sprintf("HTTP/1.1 %d X\r\nLocation: %s\r\nContent-Length: 0\r\n\r\n", status, to)
}

func do(t *testing.T, c *Client, r Request, address string) (string, error) {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(address, err)
	}
	r.URL = u
	response, err := c.Do(t.Context(), r)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(response.StatusCode, " ", response.URL, " ", string(content)), nil
}

// TestWhatIsSent has addresses that net/url refuses or changes.
func TestWhatIsSent(t *testing.T) {
	s := newServer(t, func(string) string { return ok })
	for path, want := range map[string]string{
		"":                    "/",
		"/a%20b?c=d#e":        "/a%20b?c=d",
		"/100%.zip":           "/100%.zip",
		"/a|b?x=%":            "/a|b?x=%",
		"/a?":                 "/a?",
		"?x":                  "/?x",
		"//b/c?x":             "//b/c?x",
		"/%zz/../y":           "/y",
		"/\u00e9?\u00e9='{}'": "/%C3%A9?%C3%A9=%27{}%27",
	} {
		if _, err := do(t, &Client{NoProxy: true}, Request{Method: "GET"}, "http://"+s.address+path); err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if got, want := s.next(t), "GET "+want+" HTTP/1.1\nHost: "+s.address+"\nAccept: */*\n"; got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}

	// a name and a password, and headers that take the place of others
	for _, c := range []struct {
		r          Request
		user, want string
	}{
		{Request{Method: "GET"}, "me:p%40ss@", "GET / HTTP/1.1\nHost: @\nAccept: */*\nAuthorization: Basic bWU6cEBzcw==\n"},
		{Request{Method: "GET"}, "me@", "GET / HTTP/1.1\nHost: @\nAccept: */*\nAuthorization: Basic bWU6\n"},
		{Request{Method: "GET", Header: nethttp.Header{"Authorization": {"own"}, "User-Agent": {"me"}, "Host": {"other"}, "Accept": {"x"}}}, "me@",
			"GET / HTTP/1.1\nHost: other\nUser-Agent: me\nAccept: x\nAuthorization: own\n"},
		{Request{Method: "POST"}, "", "POST / HTTP/1.1\nHost: @\nContent-Length: 0\nAccept: */*\n"},
		{Request{Method: "DELETE"}, "", "DELETE / HTTP/1.1\nHost: @\nAccept: */*\n"},
		{Request{Method: "PUT", Body: []byte("text")}, "", "PUT / HTTP/1.1\nHost: @\nContent-Length: 4\nAccept: */*\ntext"},
		{Request{Method: "POST", Stream: strings.NewReader("text"), Length: 4}, "", "POST / HTTP/1.1\nHost: @\nContent-Length: 4\nAccept: */*\ntext"},
	} {
		if _, err := do(t, &Client{NoProxy: true}, c.r, "http://"+c.user+s.address); err != nil {
			t.Error(err)
			continue
		}
		if got, want := s.next(t), strings.ReplaceAll(c.want, ": @", ": "+s.address); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestRedirects(t *testing.T) {
	other := newServer(t, func(path string) string {
		if path == "/again" {
			return redirect(302, "/end")
		}
		return ok
	})
	var s *server
	s = newServer(t, func(path string) string {
		switch path {
		case "/loop":
			return redirect(302, "/loop")
		case "/away":
			return redirect(302, "http://"+other.address+"/again")
		case "/login":
			return redirect(302, "http://me:secret@"+s.address+"/end")
		case "/percent":
			return redirect(302, "/100%.zip")
		case "/ftp":
			return redirect(302, "ftp://a/")
		case "/broken":
			return redirect(302, "http://[")
		case "/none":
			return "HTTP/1.1 302 X\r\nContent-Length: 0\r\n\r\n"
		case "/301", "/302", "/303", "/307", "/308":
			var status int
			_, _ = fmt.Sscanf(path, "/%d", &status)
			return redirect(status, "/end")
		}
		return ok
	})
	at := "http://" + s.address
	client := &Client{NoProxy: true}

	// the answers and errors
	for path, want := range map[string]string{
		"/end#x":   "200 " + at + "/end ok",
		"/302":     "200 " + at + "/end ok",
		"/percent": "200 " + at + "/100%.zip ok",
		"/broken":  "302 " + at + "/broken ",
		"/none":    "302 " + at + "/none ",
		"/loop":    "error following redirect for url (" + at + "/loop)",
		"/ftp":     "builder error for url (ftp://a/)",
	} {
		got, err := do(t, client, Request{Method: "GET"}, at+path)
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
		sent := len(s.seen)
		if path == "/loop" && sent != maxRedirects+1 {
			t.Errorf("a loop took %d requests", sent)
		}
		for range sent {
			<-s.seen
		}
	}

	// the method and the content
	for _, c := range []struct{ method, path, want string }{
		{"POST", "/301", "GET /end"},
		{"POST", "/302", "GET /end"},
		{"PUT", "/302", "PUT /end text"},
		{"PUT", "/303", "GET /end"},
		{"HEAD", "/303", "HEAD /end"},
		{"POST", "/307", "POST /end text"},
		{"DELETE", "/308", "DELETE /end text"},
	} {
		body := []byte("text")
		if c.method == "HEAD" {
			body = nil
		}
		_, err := do(t, client, Request{Method: c.method, Body: body, Header: nethttp.Header{"Content-Type": {"x"}}}, at+c.path)
		if err != nil {
			t.Error(err)
			continue
		}
		<-s.seen
		got := s.next(t)
		lines := strings.Split(got, "\n")
		short := strings.TrimSpace(strings.TrimSuffix(lines[0], " HTTP/1.1") + " " + lines[len(lines)-1])
		if short != c.want || strings.Contains(got, "Content-Type") != strings.HasSuffix(c.want, "text") {
			t.Errorf("%s %s: %q", c.method, c.path, got)
		}
	}
	// a stream is gone after the first request
	got, err := do(t, client, Request{Method: "PUT", Stream: strings.NewReader("text"), Length: 4}, at+"/307")
	if err != nil || got != "307 "+at+"/307 " {
		t.Errorf("a stream: %q, %v", got, err)
	}
	<-s.seen

	// Secrets stay with the server that they are for, also on a second request to another one. A name and a password in
	// Location are not used.
	if _, err := do(t, client, Request{Method: "GET", Header: nethttp.Header{"Authorization": {"a"}, "Cookie": {"b"}, "X-Own": {"c"}}}, at+"/away"); err != nil {
		t.Fatal(err)
	}
	<-s.seen
	for range 2 {
		if got := other.next(t); strings.Contains(got, "Authorization") || strings.Contains(got, "Cookie") || !strings.Contains(got, "X-Own: c") {
			t.Errorf("another server gets %q", got)
		}
	}
	if _, err := do(t, client, Request{Method: "GET"}, at+"/login"); err != nil {
		t.Fatal(err)
	}
	<-s.seen
	if got := s.next(t); strings.Contains(got, "Authorization") {
		t.Errorf("a login in Location: %q", got)
	}
}

func TestProxied(t *testing.T) {
	proxy := newServer(t, func(string) string { return ok })
	u, err := url.Parse("http://me:pw@" + proxy.address)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := do(t, &Client{Proxy: u}, Request{Method: "GET"}, "http://a.invalid/100%.zip?x"); err != nil || got != "200 http://a.invalid/100%.zip?x ok" {
		t.Fatal(got, err)
	}
	if got := proxy.next(t); !strings.HasPrefix(got, "GET http://a.invalid/100%.zip?x HTTP/1.1\nHost: a.invalid\n") || !strings.Contains(got, "Proxy-Authorization: Basic bWU6cHc=\n") {
		t.Errorf("%q", got)
	}
	// no scheme, and this computer is no exception
	if u, err = url.Parse("localhost:" + strings.Split(proxy.address, ":")[1]); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy", "REQUEST_METHOD"} {
		t.Setenv(name, "")
	}
	t.Setenv("ALL_PROXY", proxy.address)

	if _, err := do(t, &Client{Proxy: u}, Request{Method: "GET"}, "http://127.0.0.1:1/x"); err != nil {
		t.Fatal(err)
	}
	if got := proxy.next(t); !strings.HasPrefix(got, "GET http://127.0.0.1:1/x HTTP/1.1\n") {
		t.Errorf("%q", got)
	}
	if _, err := do(t, &Client{NoProxy: true}, Request{Method: "GET"}, "http://127.0.0.1:1/x"); err == nil || err.Error() != "error sending request for url (http://127.0.0.1:1/x)" {
		t.Error(err)
	}
}

func TestRefused(t *testing.T) {
	for address, want := range map[string]string{
		"ftp://a.b/":             "builder error for url (ftp://a.b/)",
		"mailto:x":               "builder error for url (mailto:x)",
		"http://{{host}}/":       "builder error for url (http://{{host}}/)",
		"http://u:p@127.0.0.1:1": "error sending request for url (http://127.0.0.1:1/)",
	} {
		u, err := url.Parse(address)
		if err != nil {
			t.Log(address, err)
			continue
		}
		_, err = (&Client{NoProxy: true}).Do(t.Context(), Request{Method: "GET", URL: u})
		if err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %s", address, err, want)
		}
	}
}

func TestTimeout(t *testing.T) {
	gone := make(chan bool, 1)
	s := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if r.URL.Path == "/body" {
			w.WriteHeader(200)
			w.(nethttp.Flusher).Flush()
		}
		<-r.Context().Done()
		gone <- true
	}))
	defer s.Close()
	soon, none := 50*time.Millisecond, time.Duration(0)
	if _, err := do(t, &Client{NoProxy: true, Timeout: &soon}, Request{Method: "GET"}, s.URL); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
	<-gone
	if _, err := do(t, &Client{NoProxy: true, Timeout: &none}, Request{Method: "GET"}, s.URL); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
	u, _ := url.Parse(s.URL + "/body")
	response, err := (&Client{NoProxy: true, Timeout: &soon}).Do(t.Context(), Request{Method: "GET", URL: u})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(response.Body); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
	response.Body.Close()
	<-gone
}

func TestRedirectHeadersAreCopies(t *testing.T) {
	s := newServer(t, func(string) string { return ok })
	header := nethttp.Header{"X-A": {"1"}}
	if _, err := do(t, &Client{NoProxy: true}, Request{Method: "GET", Header: header}, "http://u@"+s.address); err != nil {
		t.Fatal(err)
	}
	if len(header) != 1 || !slices.Equal(header["X-A"], []string{"1"}) {
		t.Errorf("the caller's headers have become %v", header)
	}
}
