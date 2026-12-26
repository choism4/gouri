package httpsecret

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestStrip(t *testing.T) {
	for _, c := range []struct {
		hops []string
		kept bool
	}{
		{[]string{"https://a.example/", "https://a.example/b"}, true},
		{[]string{"https://a.example/", "https://A.example:443/b"}, true},
		{[]string{"https://a.example/", "https://a.example:8443/"}, false},
		{[]string{"https://a.example/", "http://a.example/"}, false},
		{[]string{"https://a.example/", "https://b.a.example/"}, false},
		{[]string{"https://a.example/", "https://b.example/", "https://a.example/"}, false},
	} {
		var requests []*http.Request
		for _, hop := range c.hops {
			r := httptest.NewRequest("GET", hop, nil)
			r.Header = http.Header{"Authorization": {"1"}, "Cookie": {"1"}, "Cookie2": {"1"}, "Proxy-Authorization": {"1"}, "Www-Authenticate": {"1"}, "cookie": {"1"}, "X-Other": {"1"}}
			requests = append(requests, r)
		}
		next := requests[len(requests)-1]
		via := requests[:len(requests)-1]
		before := slices.Clone(via)
		Strip(next, via)
		if want := map[bool]int{true: 7, false: 1}[c.kept]; len(next.Header) != want || next.Header.Get("X-Other") != "1" {
			t.Errorf("%v: %v", c.hops, next.Header)
		}
		if !slices.Equal(via, before) || len(via[0].Header) != 7 {
			t.Error("an earlier request has changed")
		}
	}
}

func TestClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusFound) }))
	defer server.Close()
	if _, err := Client(&http.Client{}).Get(server.URL); err == nil || !strings.Contains(err.Error(), "10 redirects") {
		t.Error(err)
	}
	own := errors.New("own")
	if _, err := Client(&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return own }}).Get(server.URL); !errors.Is(err, own) {
		t.Error(err)
	}
}

func TestAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"https://a.example/x?q=me@b":      "https://a.example/x?q=me@b",
		"https://user:secret@a.example/x": "https://a.example/x",
		"https://secret@a.example/x":      "https://a.example/x",
		"https://user:sec/ret@a.example/": "https://a.example/",
		"https://user:secret@a%zz/":       "https://a%zz/",
		"user:sec ret@a":                  "a",
		"http//user:secret@a.example/":    "a.example/",
		"http:/user:secret@a.example/":    "a.example/",
		"http//user:secret%40a.example/":  "a.example/",
		"https://user:secret%40a%zz/":     "https://a%zz/",
		"https://a%zz/x":                  "https://a%zz/x",
		"/x/y":                            "/x/y",
	} {
		if got := Address(raw); got != want {
			t.Errorf("%q becomes %q, want %q", raw, got, want)
		}
		if _, err := url.Parse(raw); err != nil && strings.Contains(Error(err).Error(), "sec") {
			t.Error(Error(err))
		}
	}
	sent := &url.Error{Op: "Get", URL: "https://user:***@a/", Err: errors.New("no")}
	if got := Error(sent).Error(); got != `Get "https://a/": no` {
		t.Error(got)
	}
	if plain := errors.New("x"); Error(plain) != plain {
		t.Error("another error has changed")
	}
}

func TestErrorKeepsTimeout(t *testing.T) {
	err := Error(&url.Error{Op: "Get", URL: "https://user:secret@a/", Err: context.DeadlineExceeded})
	if !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "secret") {
		t.Fatal(err)
	}
}
