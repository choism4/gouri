// Copyright (c) 2016-2025 Sean McArthur
// Copyright (c) 2019-2021 Tower Contributors
// SPDX-License-Identifier: MIT
//
// Translated from reqwest 0.13.5, src/async_impl/client.rs, src/async_impl/request.rs, src/cookie.rs and src/redirect.rs,
// and from tower-http 0.6.11, src/follow_redirect/mod.rs.

package reqwest

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"io"
	nethttp "net/http"
	"net/http/httptrace"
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
	// Proxies come after Proxy. The first that is for an address gets it.
	Proxies []Proxy
	// NoProxy is ClientBuilder::no_proxy.
	NoProxy bool
	// ConnectTimeout is ClientBuilder::connect_timeout: for each connection until its TLS is there.
	ConnectTimeout *time.Duration
	// MaxRedirects is Policy::limited, and Policy::none if it is 0. Without it there are 10.
	MaxRedirects *int
	// AllowRedirect may refuse the next address with an error.
	AllowRedirect func(next *url.URL) error
	// Cookies is ClientBuilder::cookie_provider. It may be nil.
	Cookies CookieStore
	// Timeout is ClientBuilder::timeout: for the whole request with its body. None at all has passed at once.
	Timeout *time.Duration
	// TLS may be nil.
	TLS *tls.Config
	// HTTP2 is the feature http2.
	HTTP2 bool
	// Decoders controls automatic content negotiation and decompression.
	Decoders Decoders
	// Transport changes the transport before it is used. Its Proxy has no effect.
	Transport func(*nethttp.Transport)
}

// CookieStore is cookie::CookieStore.
type CookieStore interface {
	// SetCookies takes the headers Set-Cookie of an answer from u. There is at least one.
	SetCookies(headers []string, u *url.URL)
	// Cookies is the header Cookie for u, or empty.
	Cookies(u *url.URL) string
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
	URL    string
	chunks chunkReader
}

// maxRedirects is Policy::default.
const maxRedirects = 10

// Do is Client::execute. The caller closes the body.
func (c *Client) Do(ctx context.Context, r Request) (*Response, error) {
	var proxies matchers
	if c.Proxy != nil && !c.NoProxy {
		m, err := intoProxy(c.Proxy)
		if err != nil {
			return nil, err
		}
		proxies = matchers{m}
	}
	for _, p := range c.Proxies {
		proxies = append(proxies, p.matcher)
	}
	if proxies == nil && !c.NoProxy {
		proxies = matchers{systemMatcher()}
	}

	address, header := *r.URL, r.Header.Clone()
	if header == nil {
		header = nethttp.Header{}
	}
	if name, password, ok := extractAuthority(&address); ok {
		setDefault(header, "Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(name+":"+password)))
	}
	setDefault(header, "Accept", "*/*")
	if accept := c.Decoders.acceptEncoding(); accept != "" && (!c.Decoders.Legacy || header["Range"] == nil) {
		setDefault(header, "Accept-Encoding", accept)
	}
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
	transport := &nethttp.Transport{
		DisableCompression: true, TLSClientConfig: c.TLS, ForceAttemptHTTP2: c.HTTP2,
		ReadBufferSize: initialRead,
	}
	if !c.HTTP2 {
		transport.TLSNextProto = map[string]func(string, *tls.Conn) nethttp.RoundTripper{}
	}
	if c.Transport != nil {
		c.Transport(transport)
	}
	end := func() { transport.CloseIdleConnections(); cancel() }
	observed := watchHTTP1(transport)
	response, last, err := c.follow(ctx, observed, proxies, r, uri, header)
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
	chunks := observed.chunks
	if c.Decoders.apply(response, chunks.stream) {
		// Transport framing describes compressed bytes. The client
		// reads decoded data into a fixed-size buffer.
		chunks = chunkReader{readSize: readSize{next: c.Decoders.chunkSize()}, decoded: true}
	}
	response.Body = &body{response.Body, end}
	return &Response{Response: response, URL: last.String(), chunks: chunks}, nil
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
func (c *Client) follow(ctx context.Context, transport *observedTransport, proxies matchers, r Request, uri http.URI, header nethttp.Header) (*nethttp.Response, http.URI, error) {
	method, hops := r.Method, 0
	content := func() (io.Reader, int64) { return bytes.NewReader(r.Body), int64(len(r.Body)) }
	if r.Stream != nil {
		content = func() (io.Reader, int64) { return r.Stream, r.Length }
	}
	repeatable := r.Stream == nil
	limit := maxRedirects
	if c.MaxRedirects != nil {
		limit = *c.MaxRedirects
	}
	referer := ""
	for {
		sent := header.Clone()
		if referer != "" {
			remove(sent, "Referer")
			sent["Referer"] = []string{referer}
		}
		response, err := c.exchange(ctx, transport, proxies.intercept(uri), method, uri, sent, content)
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
		if !repeatable || !ok || limit == 0 {
			return response, uri, nil
		}
		response.Body.Close()
		from, _ := url.Parse(uri.String())
		to, err := url.Parse(next.String())
		if err != nil {
			return nil, uri, &Error{Kind: Builder, Cause: err}
		}
		if hops++; hops > limit {
			return nil, uri, &Error{Redirect, from.String(), ErrTooManyRedirects}
		}
		if c.AllowRedirect != nil {
			if err := c.AllowRedirect(to); err != nil {
				return nil, uri, &Error{Redirect, from.String(), err}
			}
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
		referer = makeReferer(to, from)
		uri = next
	}
}

// makeReferer is make_referer. It is empty for a step from https to http.
func makeReferer(next, previous *url.URL) string {
	if next.Scheme() == "http" && previous.Scheme() == "https" {
		return ""
	}
	from := *previous
	_ = from.SetUsername("")
	_ = from.SetPassword("", false)
	from.SetFragment("", false)
	return from.String()
}

// exchange is CookieService: one request with the cookies for its address.
func (c *Client) exchange(ctx context.Context, transport *observedTransport, proxy *neturl.URL, method string, uri http.URI, header nethttp.Header, content func() (io.Reader, int64)) (*nethttp.Response, error) {
	if c.Cookies == nil {
		return c.connected(ctx, transport, proxy, method, uri, header, content)
	}
	u, err := url.Parse(uri.String())
	if err != nil {
		return nil, err
	}
	if _, own := header["Cookie"]; !own {
		if cookies, err := http.ParseHeaderValue(c.Cookies.Cookies(u)); err == nil && !cookies.IsEmpty() {
			header["Cookie"] = []string{string(cookies.Bytes())}
		}
	}
	response, err := c.connected(ctx, transport, proxy, method, uri, header, content)
	if err == nil && len(response.Header["Set-Cookie"]) > 0 {
		c.Cookies.SetCookies(response.Header["Set-Cookie"], u)
	}
	return response, err
}

var errConnectTimeout = errors.New("operation timed out")

// connected ends a request that has no connection when the time for that is over.
func (c *Client) connected(ctx context.Context, transport *observedTransport, proxy *neturl.URL, method string, uri http.URI, header nethttp.Header, content func() (io.Reader, int64)) (*nethttp.Response, error) {
	if c.ConnectTimeout == nil {
		return send(ctx, transport, proxy, method, uri, header, content)
	}
	if *c.ConnectTimeout <= 0 {
		return nil, errConnectTimeout
	}
	ctx, cancel := context.WithCancelCause(ctx)
	timer := time.AfterFunc(*c.ConnectTimeout, func() { cancel(errConnectTimeout) })
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { timer.Stop() }})
	response, err := send(ctx, transport, proxy, method, uri, header, content)
	if err != nil {
		timer.Stop()
		cancel(err)
		return nil, err
	}
	response.Body = &body{response.Body, func() { cancel(nil) }}
	return response, nil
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
func send(ctx context.Context, transport *observedTransport, proxy *neturl.URL, method string, uri http.URI, header nethttp.Header, content func() (io.Reader, int64)) (*nethttp.Response, error) {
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
	} else if method == nethttp.MethodPatch {
		// For an empty PATCH reqwest omits Content-Length. net/http
		// otherwise supplies 0 like POST and PUT. An empty reader with
		// unknown length and identity framing sends neither a length
		// nor chunk markers. This applies only when there are no bytes.
		request.Body = io.NopCloser(bytes.NewReader(nil))
		request.ContentLength = -1
		request.TransferEncoding = []string{"identity"}
	}
	if scheme == "http" && proxy == nil {
		request = request.WithContext(context.WithValue(request.Context(), directHTTP{}, true))
	}
	return transport.RoundTrip(request)
}
