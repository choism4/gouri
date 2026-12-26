// Copyright (c) 2016-2025 Sean McArthur
// Copyright (c) 2019-2021 Tower Contributors
// SPDX-License-Identifier: MIT
//
// Translated from reqwest 0.13.5, src/async_impl/client.rs, src/async_impl/request.rs and src/redirect.rs, and from
// tower-http 0.6.11, src/follow_redirect/mod.rs.

package reqwest

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"io"
	nethttp "net/http"
	neturl "net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/url"
)

// Client is what a plugin gives to a ClientBuilder. A plugin makes a client for each request, so a Client keeps no
// connection.
type Client struct {
	// Proxy is ClientBuilder::proxy with Proxy::all. Without it the environment decides, and then the system.
	Proxy *url.URL
	// NoProxy is ClientBuilder::no_proxy.
	NoProxy bool
	// Timeout is ClientBuilder::timeout: for the whole request with its body. None at all has passed at once.
	Timeout *time.Duration
	// TLS may be nil.
	TLS *tls.Config
	// HTTP2 is the feature http2.
	HTTP2 bool
	// Transport changes the transport before it is used. Its Proxy has no effect.
	Transport func(*nethttp.Transport)
}

// Request is a request. Its headers have the names that net/http gives them.
type Request struct {
	Method string
	URL    *url.URL
	Header nethttp.Header
	Body   []byte
	// Stream takes the place of Body. It is sent once, so no redirect that needs it again is followed.
	Stream io.Reader
	// Length of Stream, or -1 if it is not known.
	Length int64
}

// Response is the answer of the last server. URL is its address.
type Response struct {
	*nethttp.Response
	URL string
}

// maxRedirects is Policy::default.
const maxRedirects = 10

// Do is Client::execute. The caller closes the body. A POST, PUT or PATCH without content says Content-Length: 0, which
// net/http adds and reqwest does not.
func (c *Client) Do(ctx context.Context, r Request) (*Response, error) {
	proxies := matcher{}
	switch {
	case c.NoProxy:
	case c.Proxy != nil:
		var err error
		if proxies, err = intoProxy(c.Proxy); err != nil {
			return nil, err
		}
	default:
		proxies = systemMatcher()
	}

	address, header := *r.URL, r.Header.Clone()
	if header == nil {
		header = nethttp.Header{}
	}
	if name, password, ok := extractAuthority(&address); ok {
		setDefault(header, "Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(name+":"+password)))
	}
	setDefault(header, "Accept", "*/*")
	setDefault(header, "User-Agent", "") // or net/http writes its own
	original := address.String()
	if s := address.Scheme(); s != "http" && s != "https" {
		return nil, &Error{Builder, original, ErrBadScheme}
	}
	uri, err := http.ParseURI(original)
	if err != nil {
		return nil, &Error{Builder, original, err}
	}

	cancel := context.CancelFunc(func() {})
	if c.Timeout != nil {
		ctx, cancel = context.WithTimeout(ctx, *c.Timeout)
	}
	transport := &nethttp.Transport{DisableCompression: true, TLSClientConfig: c.TLS, ForceAttemptHTTP2: c.HTTP2}
	if !c.HTTP2 {
		transport.TLSNextProto = map[string]func(string, *tls.Conn) nethttp.RoundTripper{}
	}
	if c.Transport != nil {
		c.Transport(transport)
	}
	end := func() { transport.CloseIdleConnections(); cancel() }
	response, last, err := follow(ctx, transport, proxies, r, uri, header)
	if err != nil {
		end()
		failed, ok := err.(*Error)
		if !ok {
			failed = &Error{Kind: Sending, Cause: err}
		}
		if failed.URL == "" {
			failed.URL = original
		}
		return nil, failed
	}
	response.Body = &body{response.Body, end}
	return &Response{response, last.String()}, nil
}

// body ends the client with the answer.
type body struct {
	io.ReadCloser
	end func()
}

func (b *body) Close() error {
	defer b.end()
	return b.ReadCloser.Close()
}

// extractAuthority takes the name and the password out of an address.
func extractAuthority(u *url.URL) (name, password string, ok bool) {
	if !u.HasAuthority() {
		return "", "", false
	}
	text := func(s string) string { return strings.ToValidUTF8(string(url.PercentDecodeStr(s)), "\uFFFD") }
	password, has := u.Password()
	name = text(u.Username())
	if name == "" && !has {
		return "", "", false
	}
	_ = u.SetUsername("")
	_ = u.SetPassword("", false)
	return name, text(password), true
}

func setDefault(h nethttp.Header, name, value string) {
	if _, ok := h[name]; !ok {
		h[name] = []string{value}
	}
}

// follow is FollowRedirect with the policy of reqwest.
func follow(ctx context.Context, transport *nethttp.Transport, proxies matcher, r Request, uri http.URI, header nethttp.Header) (*nethttp.Response, http.URI, error) {
	method, hops := r.Method, 0
	content := func() (io.Reader, int64) { return bytes.NewReader(r.Body), int64(len(r.Body)) }
	if r.Stream != nil {
		content = func() (io.Reader, int64) { return r.Stream, r.Length }
	}
	repeatable := r.Stream == nil
	for {
		response, err := send(ctx, transport, proxies.intercept(uri), method, uri, header, content)
		if err != nil {
			return nil, uri, err
		}
		dropPayload := func() {
			repeatable, content = true, func() (io.Reader, int64) { return nil, 0 }
			for _, name := range []string{"Content-Type", "Content-Length", "Content-Encoding", "Transfer-Encoding"} {
				remove(header, name)
			}
		}
		switch response.StatusCode {
		case nethttp.StatusMovedPermanently, nethttp.StatusFound:
			// User agents MAY change the request method from POST to GET
			if method == nethttp.MethodPost {
				method = nethttp.MethodGet
				dropPayload()
			}
		case nethttp.StatusSeeOther:
			// A user agent can perform a GET or HEAD request
			if method != nethttp.MethodHead {
				method = nethttp.MethodGet
			}
			dropPayload()
		case nethttp.StatusTemporaryRedirect, nethttp.StatusPermanentRedirect:
		default:
			return response, uri, nil
		}
		next, ok := resolve(response.Header, uri)
		if !repeatable || !ok {
			return response, uri, nil
		}
		response.Body.Close()
		from, _ := url.Parse(uri.String())
		to, err := url.Parse(next.String())
		if err != nil {
			return nil, uri, &Error{Kind: Builder, Cause: err}
		}
		if hops++; hops > maxRedirects {
			return nil, uri, &Error{Redirect, from.String(), ErrTooManyRedirects}
		}
		if s := to.Scheme(); s != "http" && s != "https" {
			return nil, uri, &Error{Builder, to.String(), ErrBadScheme}
		}
		// reqwest looks at the last hop only, and sends these headers again on the next one. Here they stay away.
		if crossHost(from, to) {
			for _, name := range []string{"Authorization", "Cookie", "Cookie2", "Proxy-Authorization", "Www-Authenticate"} {
				remove(header, name)
			}
		}
		uri = next
	}
}

func remove(h nethttp.Header, name string) {
	for key := range h {
		if strings.EqualFold(key, name) {
			delete(h, key)
		}
	}
}

func crossHost(a, b *url.URL) bool {
	portA, _ := a.PortOrKnownDefault()
	portB, _ := b.PortOrKnownDefault()
	return a.HostStr() != b.HostStr() || portA != portB || a.Scheme() != b.Scheme()
}

// resolve is resolve_uri for the header Location. An address that is none ends the redirects.
func resolve(header nethttp.Header, base http.URI) (http.URI, bool) {
	location, ok := header["Location"]
	if !ok || !utf8.ValidString(location[0]) {
		return http.URI{}, false
	}
	from, err := url.Parse(base.String())
	if err != nil {
		return http.URI{}, false
	}
	to, err := from.Join(location[0])
	if err != nil {
		return http.URI{}, false
	}
	uri, err := http.ParseURI(to.String())
	return uri, err == nil
}

// send does one request with net/http. Its net/url refuses addresses that Rust sends, so the target of the request goes
// past it.
func send(ctx context.Context, transport *nethttp.Transport, proxy *neturl.URL, method string, uri http.URI, header nethttp.Header, content func() (io.Reader, int64)) (*nethttp.Response, error) {
	transport.Proxy = func(*nethttp.Request) (*neturl.URL, error) { return proxy, nil }
	scheme, _ := uri.SchemeStr()
	authority, _ := uri.Authority()
	host := authority.String()
	host = host[strings.LastIndexByte(host, '@')+1:]
	target := "/"
	if path, ok := uri.PathAndQuery(); ok {
		target = path.String()
	}
	address := &neturl.URL{Scheme: scheme, Host: host, Opaque: target}
	switch {
	case proxy != nil && scheme == "http" && strings.HasPrefix(proxy.Scheme, "http"):
		address.Opaque = "//" + host + target
	case strings.HasPrefix(target, "//"): // net/url takes that for a host
		path, query, has := strings.Cut(target, "?")
		plain, err := neturl.PathUnescape(path)
		if err != nil {
			return nil, err
		}
		address = &neturl.URL{Scheme: scheme, Host: host, Path: plain, RawPath: path, RawQuery: query, ForceQuery: has}
	}
	request := (&nethttp.Request{Method: method, URL: address, Host: host, Header: header.Clone(), ProtoMajor: 1, ProtoMinor: 1}).WithContext(ctx)
	if given := header["Host"]; len(given) > 0 {
		request.Host = given[0]
	}
	if reader, length := content(); reader != nil && length != 0 {
		request.Body, request.ContentLength = io.NopCloser(reader), length
	}
	return transport.RoundTrip(request)
}
