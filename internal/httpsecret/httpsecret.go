// Package httpsecret keeps the secrets of an HTTP request with the server that they are for.
package httpsecret

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Strip removes what may name or prove the caller from the header of next, the request after a redirect, if a hop so
// far has left the origin of the first request. net/http alone compares the names of the hosts: it goes on with these
// headers on another port, on a subdomain and without TLS, and it does not know all of them. Call it in CheckRedirect.
func Strip(next *http.Request, via []*http.Request) {
	// Go copies the headers of the first request to every hop, so all hops count, not only the last one.
	hops := append(via[1:len(via):len(via)], next)
	if !slices.ContainsFunc(hops, func(hop *http.Request) bool { return origin(hop.URL) != origin(via[0].URL) }) {
		return
	}
	for _, name := range []string{"Authorization", "Cookie", "Cookie2", "Proxy-Authorization", "Www-Authenticate"} {
		for key := range next.Header { // a caller can have set one without the canonical form
			if strings.EqualFold(key, name) {
				delete(next.Header, key)
			}
		}
	}
}

func origin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return u.Scheme + "://" + strings.ToLower(u.Hostname()) + ":" + port
}

// Client returns c with Strip before its own CheckRedirect.
func Client(c *http.Client) *http.Client {
	client, check := *c, c.CheckRedirect
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		Strip(next, via)
		if check != nil {
			return check(next, via)
		}
		if len(via) >= 10 { // as net/http
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	return &client
}

// Address returns raw for a message: without a user name and a password, which can also be a token.
func Address(raw string) string {
	// An address without a host is a mistake, such as "http//user:secret@a/", and no part of it is known to be harmless.
	at := strings.LastIndexByte(raw, '@') + 1
	if i := strings.LastIndex(raw, "%40"); i >= at {
		at = i + len("%40")
	}
	if u, err := url.Parse(raw); err == nil && u.Opaque == "" && (u.Host != "" || u.User != nil || at == 0) {
		if u.User == nil {
			return raw
		}
		u.User = nil
		return u.String()
	}
	// The part before the last @ can have any character, also a slash.
	if scheme, _, ok := strings.Cut(raw, "://"); ok {
		return scheme + "://" + raw[max(at, len(scheme+"://")):]
	}
	return raw[at:]
}

// Error returns err of net/http for a message, with Address.
func Error(err error) error {
	var e *url.Error
	if !errors.As(err, &e) {
		return err
	}
	if e.Op == "parse" { // the reason can have a part of the password, as in `invalid port ":secret" after host`
		return &url.Error{Op: e.Op, URL: Address(e.URL), Err: errors.New("invalid URL")}
	}
	// net/http quotes the entire Location in a plain error before CheckRedirect runs.
	if e.Err != nil && strings.HasPrefix(e.Err.Error(), "failed to parse Location header ") {
		return &url.Error{Op: e.Op, URL: Address(e.URL), Err: errors.New("invalid redirect URL")}
	}
	return &url.Error{Op: e.Op, URL: Address(e.URL), Err: e.Err}
}
