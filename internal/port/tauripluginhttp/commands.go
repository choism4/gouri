// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-http 2.9.0, src/commands.rs.

package tauripluginhttp

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	nethttp "net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/internal/port/dataurl"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/reqwest"
	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	"github.com/choism4/gouri/internal/port/url"
)

const userAgent = "tauri-plugin-http/2.9.0"

func (p *plugin) commands() map[string]plugincommand.Command {
	return map[string]plugincommand.Command{
		"fetch":             p.fetch,
		"fetch_cancel":      p.fetchCancel,
		"fetch_send":        p.fetchSend,
		"fetch_read_body":   p.fetchReadBody,
		"fetch_cancel_body": fetchCancelBody,
	}
}

// fetchRequest is FetchRequest: a request that nobody has sent yet.
type fetchRequest struct {
	send     func(context.Context) (*reqwest.Response, error)
	stream   ipc.Channel
	method   string
	dataURL  bool
	abort    context.CancelFunc // 2.10 keeps cancellation in this resource
	sent     atomic.Bool
	abortTx  resources.ResourceId
	abortRx  resources.ResourceId
	canceled context.Context //nolint:containedctx // It is the other end of abortTx.
}

func (*fetchRequest) ResourceName() string { return "" }
func (r *fetchRequest) Close() {
	if r.abort != nil {
		r.abort()
	}
	r.stream.Close()
}

// abortSender is AbortSender. A sender that is gone aborts the request as well.
type abortSender struct{ abort context.CancelFunc }

func (abortSender) ResourceName() string { return "" }
func (s abortSender) Close()             { s.abort() }

// abortReceiver is AbortRecveiver. Who has taken it may send the request.
type abortReceiver struct{}

func (abortReceiver) ResourceName() string { return "" }
func (abortReceiver) Close()               {}

// response is ReqwestResponse.
type response struct {
	*reqwest.Response
	reading sync.Mutex
	abort   context.CancelFunc
	stopped atomic.Bool
}

func (*response) ResourceName() string { return "" }

// In 2.10 cancellation interrupts pending reads. Earlier plugins let a
// command already reading the body come to its end.
func (r *response) Close() {
	if r.abort != nil {
		r.stopped.Store(true)
		r.abort()
	}
	go func() {
		r.reading.Lock()
		defer r.reading.Unlock()
		_ = r.Body.Close()
	}()
}

// chunk is Response::chunk. It is nil at the end of the body.
func (r *response) chunk() ([]byte, error) {
	r.reading.Lock()
	defer r.reading.Unlock()
	const room = 64 << 10
	data := make([]byte, room+1)
	for {
		if r.stopped.Load() {
			return nil, errRequestCanceled
		}
		n, err := r.Body.Read(data[:room])
		if r.stopped.Load() {
			return nil, errRequestCanceled
		}
		switch {
		case n > 0:
			return data[:n], nil
		case err == io.EOF:
			return nil, nil
		case err != nil:
			return nil, &reqwest.Error{Kind: reqwest.Decode, URL: r.URL, Cause: err}
		}
	}
}

// clientConfig is ClientConfig.
type clientConfig struct {
	method          string
	url             address
	headers         [][2]string
	connectTimeout  *uint64
	maxRedirections *uint64
	proxy           *proxy
	danger          *dangerousSettings
}

func (c *clientConfig) UnmarshalJSON(data []byte) error {
	return c.decode(data, nil, true)
}

func (c *clientConfig) decode(data []byte, body **[]byte, danger bool) error {
	fields := []plugincommand.Field{plugincommand.Required("method", &c.method), plugincommand.Required("url", &c.url),
		plugincommand.Required("headers", &c.headers)}
	if body != nil {
		fields = append(fields, plugincommand.Option("data", body))
	}
	fields = append(fields, plugincommand.Option("connectTimeout", &c.connectTimeout),
		plugincommand.Option("maxRedirections", &c.maxRedirections), plugincommand.Option("proxy", &c.proxy))
	if danger {
		fields = append(fields, plugincommand.Option("danger", &c.danger))
	}
	return plugincommand.DecodeStruct(data, "ClientConfig", fields...)
}

// Until 2.9 both text and binary requests arrive in clientConfig.
type jsonConfig struct {
	clientConfig
	data *[]byte
}

func (c *jsonConfig) UnmarshalJSON(data []byte) error {
	return c.decode(data, &c.data, true)
}

type originalConfig jsonConfig

func (c *originalConfig) UnmarshalJSON(data []byte) error {
	return c.decode(data, &c.data, false)
}

// address is Url.
type address struct{ *url.URL }

func (a *address) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	text, ok := v.(string)
	if !ok {
		return ipc.InvalidType(v, "a string representing an URL")
	}
	if a.URL, err = url.Parse(text); err != nil {
		return fmt.Errorf("invalid value: string %s, expected %w", serdejson.Quote(text), err)
	}
	return nil
}

// dangerousSettings is DangerousSettings.
type dangerousSettings struct{ acceptInvalidCerts, acceptInvalidHostnames bool }

func (d *dangerousSettings) UnmarshalJSON(data []byte) error {
	return plugincommand.DecodeStruct(data, "DangerousSettings", plugincommand.Required("acceptInvalidCerts", &d.acceptInvalidCerts),
		plugincommand.Required("acceptInvalidHostnames", &d.acceptInvalidHostnames))
}

func (d dangerousSettings) config() *tls.Config {
	switch {
	case d.acceptInvalidCerts:
		return &tls.Config{InsecureSkipVerify: true} //nolint:gosec // The application has asked for it.
	case d.acceptInvalidHostnames:
		return &tls.Config{InsecureSkipVerify: true, VerifyConnection: func(s tls.ConnectionState) error { //nolint:gosec // as above
			o := x509.VerifyOptions{Intermediates: x509.NewCertPool()}
			for _, c := range s.PeerCertificates[1:] {
				o.Intermediates.AddCert(c)
			}
			_, err := s.PeerCertificates[0].Verify(o)
			return err
		}}
	}
	return nil
}

// proxy is Proxy.
type proxy struct{ all, http, https *urlOrConfig }

func (p *proxy) UnmarshalJSON(data []byte) error {
	return plugincommand.DecodeStruct(data, "Proxy", plugincommand.Option("all", &p.all), plugincommand.Option("http", &p.http),
		plugincommand.Option("https", &p.https))
}

// attach is attach_proxy.
func (p *proxy) attach() (out []reqwest.Proxy, err error) {
	for _, one := range []struct {
		kind string
		*urlOrConfig
	}{{"all", p.all}, {"http", p.http}, {"https", p.https}} {
		if one.urlOrConfig == nil {
			continue
		}
		made, err := reqwest.NewProxy(one.kind, one.url, (*reqwest.Auth)(one.auth), one.noProxy)
		if err != nil {
			return nil, err
		}
		out = append(out, made)
	}
	return out, nil
}

// urlOrConfig is UrlOrConfig.
type urlOrConfig struct {
	url     string
	auth    *basicAuth
	noProxy string
}

func (u *urlOrConfig) UnmarshalJSON(data []byte) error {
	if json.Unmarshal(data, &u.url) == nil {
		return nil
	}
	var noProxy *string
	if plugincommand.DecodeStruct(data, "ProxyConfig", plugincommand.Required("url", &u.url), plugincommand.Option("basicAuth", &u.auth),
		plugincommand.Option("noProxy", &noProxy)) != nil {
		return errors.New("data did not match any variant of untagged enum UrlOrConfig")
	}
	if noProxy != nil {
		u.noProxy = *noProxy
	}
	return nil
}

type basicAuth reqwest.Auth

func (b *basicAuth) UnmarshalJSON(data []byte) error {
	return plugincommand.DecodeStruct(data, "BasicAuth", plugincommand.Required("username", &b.Username), plugincommand.Required("password", &b.Password))
}

// readClientConfig is read_client_config: the options are percent-encoded JSON in a header.
func readClientConfig(headers nethttp.Header) (c clientConfig, err error) {
	header := headers.Values("client-config")
	if len(header) == 0 {
		return c, errors.New("missing client-config header")
	}
	if err := c.UnmarshalJSON(url.PercentDecodeStr(header[0])); err != nil {
		// serde_json says where in the whole text the error is, which is not known here.
		text, _, _ := strings.Cut(err.Error(), " at line ")
		return c, errors.New(text)
	}
	return c, nil
}

// readBody is a raw body, or an array of numbers from a page that cannot send one.
func readBody(body *ipc.InvokeBody) (data []byte, err error) {
	if body.Kind == ipc.InvokeBodyRaw {
		return body.Raw, nil
	}
	v, err := serdejson.Parse(body.JSON)
	if err == nil {
		err = ipc.DecodeValue(v, &data)
	}
	return data, err
}

// byteStringToHeaderValue is byte_string_to_header_value: a ByteString of the page has one byte in each character.
func byteStringToHeaderValue(value string) (http.HeaderValue, error) {
	raw := make([]byte, 0, len(value))
	for _, c := range value {
		if c > math.MaxUint8 {
			return http.HeaderValueFromStr(value)
		}
		raw = append(raw, byte(c))
	}
	return http.ParseHeaderValueBytes(raw)
}

// headerValueToByteString is header_value_to_byte_string.
func headerValueToByteString(value string) string {
	runes := make([]rune, len(value))
	for i := range len(value) {
		runes[i] = rune(value[i])
	}
	return string(runes)
}

// isUnsafeHeader has the forbidden headers of https://fetch.spec.whatwg.org/#terminology-headers.
func isUnsafeHeader(name string) bool {
	switch name {
	case "accept-charset", "accept-encoding", "access-control-request-headers", "access-control-request-method", "connection",
		"content-length", "cookie", "date", "dnt", "expect", "host", "origin", "referer", "set-cookie", "te", "trailer",
		"transfer-encoding", "upgrade", "via":
		return true
	}
	return strings.HasPrefix(name, "proxy-") || strings.HasPrefix(name, "sec-")
}

func (p *plugin) headers(raw [][2]string) (nethttp.Header, error) {
	headers := nethttp.Header{}
	for _, h := range raw {
		name, err := http.ParseHeaderName(h[0])
		if err != nil {
			return nil, err
		}
		if !p.UnsafeHeaders && isUnsafeHeader(name.String()) {
			if p.dev {
				fmt.Fprintf(os.Stderr, "[\x1b[33mWARNING\x1b[0m] Skipping %s header as it is a forbidden header per fetch spec "+
					"https://fetch.spec.whatwg.org/#terminology-headers. tauriplugin.HTTPUnsafeHeaders keeps it.\n", name.String())
			}
			continue
		}
		parse := byteStringToHeaderValue
		if p.api.utf8Headers {
			parse = http.HeaderValueFromStr
		}
		value, err := parse(h[1])
		if err != nil {
			return nil, err
		}
		headers.Add(name.String(), string(value.Bytes()))
	}
	return headers, nil
}

// client is what the ClientBuilder of fetch gets.
func (p *plugin) client(config clientConfig, allowed scope) (*reqwest.Client, error) {
	c := &reqwest.Client{HTTP2: true, Cookies: p.cookies}
	if config.danger != nil {
		if !p.DangerousSettings {
			return nil, errDangerousSettings
		}
		c.TLS = config.danger.config()
	}
	if ms := config.connectTimeout; ms != nil && *ms < math.MaxInt64/uint64(time.Millisecond) {
		timeout := time.Duration(*ms) * time.Millisecond //nolint:gosec // looked at above
		c.ConnectTimeout = &timeout
	}
	if n := config.maxRedirections; n != nil {
		limit := int(min(*n, math.MaxInt32))
		c.MaxRedirects = &limit
	}
	if p.scopeRedirects {
		c.AllowRedirect = func(next *url.URL) error {
			if !allowed.isAllowed(next) {
				return urlNotAllowed{next}
			}
			return nil
		}
	}
	var err error
	if config.proxy != nil {
		c.Proxies, err = config.proxy.attach()
	}
	return c, err
}

func (p *plugin) fetch(c *plugincommand.Call) (any, error) {
	var cfg clientConfig
	var data []byte
	var err error
	if p.api.jsonConfig {
		var arg jsonConfig
		if p.api.beforeDanger {
			err = c.Args("clientConfig", (*originalConfig)(&arg))
		} else {
			err = c.Args("clientConfig", &arg)
		}
		cfg = arg.clientConfig
		if arg.data != nil {
			data = *arg.data
		}
	} else {
		var request ipc.Request
		request, err = ipc.RequestFromCommand(ipc.CommandItem{Name: c.Invoke.Message.Command(), Key: "request", Message: &c.Invoke.Message})
		if err == nil {
			cfg, data, err = requestParts(request)
		}
	}
	if err != nil {
		return nil, err
	}
	var stream ipc.Channel
	if p.api.body == channelDuringSend {
		if err := c.Args("streamChannel", &stream); err != nil {
			return nil, err
		}
	}
	allowed, err := p.scopeOf(c)
	if err != nil {
		stream.Close()
		return nil, err
	}
	var page *url.URL
	if c.Webview != nil {
		if u, err := c.Webview.URL(); err == nil {
			page = u
		}
	}
	send, err := p.prepare(cfg, data, allowed, page)
	if err != nil {
		stream.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &fetchRequest{send: send, stream: stream, method: cfg.method, dataURL: cfg.url.Scheme() == "data", canceled: ctx}
	if p.api.reuseRID {
		r.abort = cancel
	} else {
		r.abortTx = c.Table.Add(abortSender{cancel})
		r.abortRx = c.Table.Add(abortReceiver{})
	}
	return c.Table.Add(r), nil
}

func requestParts(request ipc.Request) (clientConfig, []byte, error) {
	config, err := readClientConfig(request.Headers())
	if err != nil {
		return config, nil, err
	}
	data, err := readBody(request.Body())
	return config, data, err
}

// prepare makes the request of fetch. page is the address of the page, or nil.
func (p *plugin) prepare(config clientConfig, data []byte, allowed scope, page *url.URL) (func(context.Context) (*reqwest.Response, error), error) {
	method, err := http.ParseMethod(config.method)
	if err != nil {
		return nil, err
	}
	headers, err := p.headers(config.headers)
	if err != nil {
		if p.api.originalHeaders && errors.Is(err, http.ErrInvalidHeaderValue) {
			return func(context.Context) (*reqwest.Response, error) { return nil, errors.New("builder error") }, nil
		}
		return nil, err
	}

	switch scheme := config.url.Scheme(); scheme {
	case "http", "https":
	case "data":
		answer, err := fetchData(config.url.URL)
		return func(context.Context) (*reqwest.Response, error) { return answer, nil }, err
	default:
		return nil, fmt.Errorf("scheme %s not supported", scheme)
	}
	if !allowed.isAllowed(config.url.URL) {
		return nil, urlNotAllowed{config.url.URL}
	}
	client, err := p.client(config, allowed)
	if err != nil {
		return nil, err
	}

	// The client itself says Content-Length: 0 for a POST or PUT without a body.
	if _, ok := headers["Range"]; ok {
		// https://fetch.spec.whatwg.org/#http-network-or-cache-fetch step 18
		headers.Add("Accept-Encoding", "identity")
	}
	if _, ok := headers["User-Agent"]; !ok {
		agent := p.api.userAgent
		if agent == "" {
			agent = userAgent
		}
		headers.Set("User-Agent", agent)
	}
	if _, ok := headers["Origin"]; !ok && page != nil && (!p.api.originalHeaders || p.UnsafeHeaders) {
		origin := page.Origin().ASCIISerialization()
		if !p.api.opaqueOrigin && page.Scheme() == "tauri" { // whose origin is opaque
			origin = "tauri://localhost"
		}
		headers.Set("Origin", origin)
	}
	if origin := headers["Origin"]; !p.api.originalHeaders && p.UnsafeHeaders && len(origin) > 0 && origin[0] == "" {
		delete(headers, "Origin") // Some services do not like the header, so a page can take it away.
	}
	return func(ctx context.Context) (*reqwest.Response, error) {
		answer, err := client.Do(ctx, reqwest.Request{Method: method.String(), URL: config.url.URL, Header: headers, Body: data})
		var refused urlNotAllowed
		if errors.As(err, &refused) {
			return nil, refused // The text of reqwest would not have the reason.
		}
		return answer, err
	}, nil
}

// fetchData is the answer of a data: address.
func fetchData(u *url.URL) (*reqwest.Response, error) {
	d, err := dataurl.Process(u.String())
	if err != nil {
		return nil, errDataURL
	}
	body, err := d.Decode()
	if err != nil {
		return nil, errDataURLDecode
	}
	kind, err := http.ParseHeaderValue(d.MIME.String())
	if err != nil {
		return nil, err
	}
	return &reqwest.Response{
		Response: &nethttp.Response{StatusCode: nethttp.StatusOK, Header: nethttp.Header{"Content-Type": {string(kind.Bytes())}}, Body: io.NopCloser(bytes.NewReader(body))},
		URL:      "http://no.url.provided.local/",
	}, nil
}

func (p *plugin) fetchCancel(c *plugincommand.Call) (any, error) {
	var rid resources.ResourceId
	if err := c.Args("rid", &rid); err != nil {
		return nil, err
	}
	if p.api.reuseRID {
		if request, err := resources.Take[*fetchRequest](c.Table, rid); err == nil {
			request.Close()
			return nil, nil
		}
		return nil, closeResponse(c.Table, rid)
	}
	request, err := resources.Get[*fetchRequest](c.Table, rid)
	if err != nil {
		return nil, err
	}
	sender, err := resources.Take[abortSender](c.Table, request.abortTx)
	if err == nil {
		sender.abort()
	}
	return nil, err
}

// fetchResponse is FetchResponse.
type fetchResponse struct {
	Status     int                  `json:"status"`
	StatusText string               `json:"statusText"`
	Headers    [][2]string          `json:"headers"`
	URL        string               `json:"url"`
	RID        resources.ResourceId `json:"rid"`
}

func (p *plugin) fetchSend(c *plugincommand.Call) (any, error) {
	var rid resources.ResourceId
	if err := c.Args("rid", &rid); err != nil {
		return nil, err
	}
	request, err := resources.Get[*fetchRequest](c.Table, rid)
	if err != nil {
		return nil, err
	}
	if p.api.reuseRID {
		if !request.sent.CompareAndSwap(false, true) {
			return nil, errRequestCanceled
		}
	} else if _, err := resources.Take[abortReceiver](c.Table, request.abortRx); err != nil {
		return nil, err
	}
	stream := request.stream.Clone()
	defer stream.Close()
	answer, err := request.send(request.canceled)
	if !p.api.reuseRID {
		_, _ = resources.Take[abortSender](c.Table, request.abortTx)
		_ = c.Table.Close(rid)
	}
	if request.canceled.Err() != nil {
		if err == nil {
			_ = answer.Body.Close()
		}
		return nil, errRequestCanceled
	}
	if err != nil {
		if p.api.reuseRID {
			if !resources.SwapIf(c.Table, rid, request, nil) {
				return nil, errRequestCanceled
			}
			request.Close()
		}
		return nil, err
	}

	out := fetchResponse{Status: answer.StatusCode, Headers: [][2]string{}, URL: answer.URL}
	if status, err := http.StatusCodeFromUint16(uint16(answer.StatusCode)); err == nil { //nolint:gosec // has three digits
		out.StatusText, _ = status.CanonicalReason()
	}
	if len(answer.TransferEncoding) > 0 { // net/http has taken it out
		answer.Header["Transfer-Encoding"] = answer.TransferEncoding
	}
	for _, name := range slices.Sorted(maps.Keys(answer.Header)) {
		for _, value := range answer.Header[name] {
			if p.api.utf8Headers {
				if err := rustio.CheckUTF8([]byte(value)); err != nil {
					_ = answer.Body.Close()
					return nil, err
				}
			} else {
				value = headerValueToByteString(value)
			}
			out.Headers = append(out.Headers, [2]string{strings.ToLower(name), value})
		}
	}
	res := &response{Response: answer}
	if p.api.body == channelDuringSend {
		defer answer.Body.Close()
		out.RID = rid
		if !request.dataURL {
			if err := res.sendBody(stream, false); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	if p.api.reuseRID {
		out.RID = rid
		res.abort = request.abort
		// A single id lets fetch_cancel interrupt either stage. Do not
		// recreate the response if cancellation won the race with send.
		var next resources.Resource = res
		if request.method == "HEAD" || out.Status == 204 || out.Status == 205 || out.Status == 304 {
			next = nil
		}
		if !resources.SwapIf(c.Table, rid, request, next) {
			res.Close()
			return nil, errRequestCanceled
		}
		if next == nil {
			res.Close()
		}
	} else {
		out.RID = c.Table.Add(res)
	}
	return out, nil
}

// sendBody writes the 2.4 stream. In 2.4.2 an end flag replaced the
// empty-vector sentinel, so empty data chunks can be distinguished from EOF.
func (r *response) sendBody(stream ipc.Channel, flagged bool) error {
	for {
		data, err := r.chunk()
		if err != nil {
			return err
		}
		done := data == nil
		if flagged {
			if done {
				data = []byte{1}
			} else {
				data = append(data, 0)
			}
		} else if done {
			data = []byte{}
		}
		if err := stream.Send(ipc.NewInvokeResponseBodyRaw(data)); err != nil || done {
			return err
		}
	}
}

func (p *plugin) fetchReadBody(c *plugincommand.Call) (any, error) {
	var rid resources.ResourceId
	if err := c.Args("rid", &rid); err != nil {
		return nil, err
	}
	if p.api.body != pullChunks {
		var stream ipc.Channel
		if p.api.body != wholeBody {
			if err := c.Args("streamChannel", &stream); err != nil {
				return nil, err
			}
			defer stream.Close()
		}
		res, err := resources.Take[*response](c.Table, rid)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if p.api.body != wholeBody {
			return nil, res.sendBody(stream, p.api.body == channelWithEndFlag)
		}
		data, err := io.ReadAll(res.Body)
		if err != nil {
			return nil, &reqwest.Error{Kind: reqwest.Decode, URL: res.URL, Cause: err}
		}
		return raw(data), nil
	}
	answer, err := resources.Get[*response](c.Table, rid)
	if err != nil {
		return nil, err
	}
	data, err := answer.chunk()
	if p.api.reuseRID && (err != nil || data == nil) && resources.SwapIf(c.Table, rid, answer, nil) {
		answer.Close()
	}
	if err != nil {
		return nil, err
	}
	// The last byte says whether this was the end.
	if data == nil {
		if p.api.reuseRID {
			return raw([]byte{1}), nil
		}
		return raw([]byte{1}), c.Table.Close(rid)
	}
	return raw(append(data, 0)), nil
}

func raw(data []byte) ipc.Response { return ipc.NewResponse(ipc.NewInvokeResponseBodyRaw(data)) }

func fetchCancelBody(c *plugincommand.Call) (any, error) {
	var rid resources.ResourceId
	if err := c.Args("rid", &rid); err != nil {
		return nil, err
	}
	return nil, closeResponse(c.Table, rid)
}

func closeResponse(table *resources.ResourceTable, rid resources.ResourceId) error {
	r, err := resources.Take[*response](table, rid)
	if err == nil {
		r.Close()
	}
	return err
}
