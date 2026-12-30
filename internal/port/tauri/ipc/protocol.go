// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/ipc/protocol.rs.
// Tracing is omitted. ProtocolView supplies the webview and adjacent IPC
// operations until the manager, channel and callback formatter are wired.
package ipc

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/serdejson"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
)

const (
	callbackHeader      = "Tauri-Callback"
	errorHeader         = "Tauri-Error"
	invokeKeyHeader     = "Tauri-Invoke-Key"
	responseHeader      = "Tauri-Response"
	responseError       = "error"
	responseOK          = "ok"
	jsonType            = "application/json"
	rawType             = "application/octet-stream"
	FetchChannelCommand = "plugin:__TAURI_CHANNEL__|fetch"
)

// ProtocolBody is either JSON text or uninterpreted bytes, including empty raw data.
type ProtocolBody struct {
	Raw  bool
	Data []byte
}

// CommittedSender comes only from a native request extension.
type CommittedSender = rt.CommittedSender

type InvokeRequest struct {
	Context         context.Context `json:"-"`
	Sender          CommittedSender `json:"-"`
	document        string          // from the key script, see Documents
	scheme          bool            // a request to the custom scheme, whose answer the page can lose
	Command         string
	Callback, Error uint32
	URL             *url.URL
	Body            ProtocolBody
	// Arguments contains the object decoded from Body for a generated command.
	Arguments        *serdejson.Object  `json:"-"`
	ArgumentFeatures serdejson.Features `json:"-"`
	Headers          *http.HeaderMap
	InvokeKey        string
	Inline           bool // the page cannot fetch, so the answer has to be in the reply itself
}
type ProtocolReply struct {
	Body  ProtocolBody
	IsErr bool
}

// NewProtocolResolver sends responses directly to the custom scheme.
// PostMessage and channel callbacks retain their string representation.
func NewProtocolResolver(view Webview, req InvokeRequest, respond func(ProtocolReply)) InvokeResolver {
	r := NewInvokeResolver(view, nil, req.Command, CallbackFn(req.Callback), CallbackFn(req.Error))
	r.responder.protocol = respond
	return r
}

func (r InvokeResponse) protocolReply() ProtocolReply {
	if r.IsErr {
		return ProtocolReply{IsErr: true, Body: ProtocolBody{Data: r.Err.Value}}
	}
	if r.Ok.Kind == InvokeResponseBodyRaw {
		return ProtocolReply{Body: ProtocolBody{Raw: true, Data: r.Ok.Raw}}
	}
	return ProtocolReply{Body: ProtocolBody{Data: []byte(r.Ok.JSON)}}
}

// ResolveJSON takes one private copy of an encoded response. Scheme
// replies consume bytes directly instead of first converting to a string.
func (r InvokeResolver) ResolveJSON(data []byte) error {
	fn, protocol := r.responder.take()
	if protocol != nil {
		var body []byte
		if len(data) == 0 {
			body = []byte("null")
		} else {
			body = slices.Clone(data)
		}
		protocol(ProtocolReply{Body: ProtocolBody{Data: body}})
		return nil
	}
	if fn == nil {
		return ErrResolverConsumed
	}
	body := NewInvokeResponseBodyJSON(string(data))
	fn(r.webview, r.cmd, InvokeResponse{Ok: body.normalized()}, r.Callback, r.Error)
	return nil
}

// ProtocolView supplies the manager, InvokeResolver, Channel and
// format_callback. IsLocalURL must compare the parsed URL against trusted
// application settings. A caller-supplied header cannot designate locality.
// Dispatch may answer asynchronously. It transfers ownership of the reply
// bytes to the callback. It is false if the authorization has ended and
// nothing ran. FormatRaw takes validated JSON.
type ProtocolView interface {
	Label() string
	IsRegistered() bool
	WindowLabel() string
	IsLocalURL(*url.URL) bool
	Dispatch(AuthorizedInvoke, func(ProtocolReply)) bool
	SendChannel(uint32, ProtocolBody) error
	FormatRaw(uint32, string) (string, error)
	Eval(string) error
}

// DocumentPolicy adds a host policy after sender validation. Authorize
// returns the request context and the canonical spelling to check as well.
type DocumentPolicy interface {
	Scripts(window, view string, generated, user []rt.InitializationScript) []rt.InitializationScript
	Authorize(window, view, document, command string) (context.Context, string, error)
	// OwnDocument says whether the application made the document that the webview shows. It is asked about a document
	// without an origin of its own, about:blank, which is a foreign one otherwise.
	OwnDocument(view string) bool
	// Refused hears of every command that a page may not call, with the reason the page gets.
	Refused(window, view, document, command, reason string)
}

// Protocol is installed for one manager. Lookup must acquire a live view or
// return nil. The host owns the isolation key and must keep it immutable.
type Protocol struct {
	// JSONCommands names bindings that consume serde_json values directly.
	JSONCommands      map[string]bool
	JSONFeatures      serdejson.Features
	Policy            DocumentPolicy
	Lookup            func(label string) ProtocolView
	Authority         *RuntimeAuthority
	InvokeKey         string
	Debug, Apple      bool
	WebKitGTK         bool
	ownsSchemeRequest bool
	Isolation         *[32]byte
	// Documents has the documents of a view. Without it every request over a custom scheme is refused.
	Documents func(ProtocolView) *Documents
}

// MessageHandler returns the postMessage transport for an installed manager.
func (p Protocol) MessageHandler() func(string, http.Request[string]) { return p.handleIPCMessage }

// GetOwned is the native scheme handler. Each desktop WebView gives Wry
// a fresh Go body and header map and transfers them to this handler.
// The caller must not use either after the call, even for delayed replies.
func (p Protocol) GetOwned() func(string, http.Request[[]byte], func(http.Response[[]byte])) {
	p.ownsSchemeRequest = true
	return p.Get()
}

// Get returns the custom protocol handler for POST and preflight requests.
// It keeps a snapshot for callers that reuse the source request.
func (p Protocol) Get() func(string, http.Request[[]byte], func(http.Response[[]byte])) {
	return func(label string, r http.Request[[]byte], respond func(http.Response[[]byte])) {
		send := func(res http.Response[[]byte]) {
			setHeader(res.Headers, "Access-Control-Allow-Origin", "*")
			setHeader(res.Headers, "Access-Control-Expose-Headers", responseHeader)
			respond(res)
		}
		fail := func(status http.StatusCode, msg string) {
			res := http.NewResponse([]byte(msg))
			res.Status = status
			setHeader(res.Headers, "Content-Type", "text/plain")
			send(res)
		}
		switch r.Method {
		case http.MethodPOST:
			view := p.Lookup(label)
			if view == nil || !view.IsRegistered() || view.Label() != label {
				fail(http.StatusInternalServerError, "failed to acquire webview reference")
				return
			}
			req, err := p.parseInvokeRequest(r)
			if err != nil {
				fail(http.StatusInternalServerError, err.Error())
				return
			}
			if !validInvokeKey(p.InvokeKey, req.InvokeKey) {
				return // like upstream
			}
			req.scheme = true
			if h, ok := r.Headers.GetStr(DocumentHeader); ok {
				req.document = h.RawString()
			}
			// Every other request gets an answer. Without one the script would wait, and without the headers
			// for other origins it would use the message route from then on.
			gone := func() { fail(http.StatusForbidden, "the document that sent the request is gone") }
			p.SchemeSender(view, r, func(sender CommittedSender) {
				if !p.ownsSchemeRequest {
					// SchemeSender already removed it from the original map.
					req.Headers.RemoveStr(DocumentHeader)
				}
				if !IsSchemeSender(sender, view.Label()) {
					fail(DocumentRefused, "the document that sent the request is not known")
					return
				}
				req.Sender = sender
				p.onMessage(view, req, func(reply ProtocolReply) {
					status, kind := responseOK, jsonType
					if reply.IsErr {
						status = responseError
					} else if reply.Body.Raw {
						kind = rawType
					}
					res := http.NewResponse(reply.Body.Data)
					// Status, content type and the two CORS headers added by send.
					res.Headers.ReserveKeys(4)
					setHeader(res.Headers, responseHeader, status)
					setHeader(res.Headers, "Content-Type", kind)
					send(res)
				}, gone)
			})
		case http.MethodOPTIONS:
			res := http.NewResponse([]byte{})
			setHeader(res.Headers, "Access-Control-Allow-Headers", "*")
			send(res)
		default:
			fail(http.StatusMethodNotAllowed, "only POST and OPTIONS are allowed")
		}
	}
}
func setHeader(h *http.HeaderMap, k, v string) {
	h.Insert(http.MustParseHeaderName(k), http.MustHeaderValue(v))
}

// validInvokeKey requires a configured key and an exact byte match.
// ConstantTimeCompare compares equal-length inputs in constant time.
func validInvokeKey(expected, received string) bool {
	return expected != "" && subtle.ConstantTimeCompare([]byte(expected), []byte(received)) == 1
}

// Adapter for the checks in webview/mod.rs:2005–2109. Locality comes from
// the manager's configured URLs and protocols, never a flag sent by JavaScript.
// gone runs instead of respond if the document or the view has ended.
func (p Protocol) onMessage(view ProtocolView, req InvokeRequest, respond func(ProtocolReply), gone func()) {
	authorized, denial := p.Authorize(view, req)
	if authorized.view == nil {
		if denial != "" {
			respond(ProtocolReply{IsErr: true, Body: ProtocolBody{Data: jsonString(denial)}})
		} else {
			gone()
		}
		return
	}
	// The page marks every message after a request that failed, not only the repeat of that one.
	var call *startedCall
	if req.scheme || req.Inline {
		if calls := p.startedCalls(view, req.document); calls == nil {
		} else if req.scheme {
			var first bool
			if call, first = calls.request(req.Callback, req.Command); !first {
				gone() // the page has given up this request
				return
			}
		} else if calls.message(req.Callback, req.Command, func(reply ProtocolReply) { p.deliver(view, &authorized, reply, respond, gone) }) {
			return
		}
	}
	var once sync.Once
	if !view.Dispatch(authorized, func(reply ProtocolReply) {
		once.Do(func() {
			call.finish(reply)
			p.deliver(view, &authorized, reply, respond, gone)
		})
	}) {
		once.Do(func() {
			call.forget()
			gone()
		})
	}
}

// deliver gives the answer to the document that asked, if it is still there.
func (p Protocol) deliver(view ProtocolView, asked *AuthorizedInvoke, reply ProtocolReply, respond func(ProtocolReply), gone func()) {
	if asked.req.DocumentCurrent() && (p.Policy == nil || asked.Current(view)) {
		respond(reply)
	} else {
		gone()
	}
}

// AuthorizedInvoke binds the checked command and ACL to this exact view.
// There is no public constructor for an unchecked dispatch.
type AuthorizedInvoke struct {
	view    ProtocolView
	req     InvokeRequest
	entries []acl.ResolvedCommand
	window  string
}

// Current says whether the answer can still go to the page that asked. Whether the view is in another
// window by now does not matter: the command has run, and Tauri does not look again either.
func (a AuthorizedInvoke) Current(view ProtocolView) bool {
	return a.view != nil && a.view == view && view.IsRegistered() && a.req.DocumentCurrent() && (a.req.Context == nil || a.req.Context.Err() == nil)
}

// For gives the request to the view that may run it now.
func (a AuthorizedInvoke) For(view ProtocolView) (InvokeRequest, []acl.ResolvedCommand, bool) {
	if !a.Current(view) || a.window != view.WindowLabel() {
		return InvokeRequest{}, nil, false
	}
	return a.req, a.entries, true
}

func hasSenderOrigin(u *url.URL) bool {
	return u != nil && u.HasHost() && !u.CannotBeABase()
}
func sameSenderOrigin(a, b *url.URL) bool {
	if !hasSenderOrigin(a) || !hasSenderOrigin(b) {
		return false
	}
	ap, explicitA := a.Port()
	bp, explicitB := b.Port()
	return a.Scheme() == b.Scheme() && a.HostStr() == b.HostStr() && ap == bp && explicitA == explicitB
}

// sameDocument is sameSenderOrigin, and true for about:blank twice, which has no origin.
func sameDocument(a, b *url.URL) bool {
	return sameSenderOrigin(a, b) || blankDocument(a) && blankDocument(b)
}

func blankDocument(u *url.URL) bool { return u != nil && u.String() == "about:blank" }

type currentURLView interface {
	URL() (*url.URL, error)
}

// SameCurrentOrigin reports whether view still displays the same origin as
// sender. Minimal test fakes that do not expose URL() fall back to
// DocumentCurrent. When URL() fails or returns a different origin, it returns
// false so a late reply from an old document cannot reach a new origin.
func SameCurrentOrigin(view ProtocolView, sender *url.URL) bool {
	if view == nil {
		return false
	}
	uv, ok := view.(currentURLView)
	if !ok {
		return true
	}
	cur, err := uv.URL()
	if err != nil {
		return false
	}
	return sameDocument(cur, sender)
}

// DocumentCurrent checks the captured generation, including the interval
// between a new commit and the installation of the invoke-key script.
func (r InvokeRequest) DocumentCurrent() bool {
	if current := r.Sender.IsCurrent; current != nil {
		return current()
	}
	return !r.Sender.FrameUnknown
}

// Only script messages of WebKitGTK have an unknown frame. Their adapter also
// attests that the key was injected into the top frame alone. A request over a
// custom scheme has the sender that Documents found for its value.
func (p Protocol) senderURL(req InvokeRequest) *url.URL {
	s := req.Sender
	if s.FrameUnknown {
		if !p.WebKitGTK || s.MainFrame || !s.TopFrameOnly || s.IsCurrent == nil {
			return nil
		}
	} else if !s.MainFrame {
		return nil
	}
	u, err := url.Parse(s.URL)
	if err != nil || !sameDocument(u, req.URL) {
		return nil
	}
	return u
}

// AuthorizeScheme checks native metadata for a host transport without
// requiring Tauri's callback numbers. The host parses the command once.
func (p Protocol) AuthorizeScheme(view ProtocolView, command string, r http.Request[[]byte], sender CommittedSender) (AuthorizedInvoke, string) {
	if p.Policy == nil || view == nil {
		return AuthorizedInvoke{}, ""
	}
	originVals := r.Headers.GetAllStr("Origin")
	var u *url.URL
	var err error
	switch len(originVals) {
	case 1:
		origin, oerr := originVals[0].ToStr()
		if oerr != nil || origin == "" {
			return AuthorizedInvoke{}, ""
		}
		u, err = url.Parse(origin)
		if err != nil {
			return AuthorizedInvoke{}, ""
		}
	case 0:
		// WebKit omits Origin on same-origin fetches to a custom scheme. Allow
		// an absent Origin only for a live main-frame document whose attested
		// address has the same custom-scheme origin as the request URI.
		if !p.Apple && !p.WebKitGTK || sender.Label != view.Label() || !sender.MainFrame || sender.FrameUnknown {
			return AuthorizedInvoke{}, ""
		}
		su, serr := url.Parse(sender.URL)
		ru, rerr := url.Parse(r.URI.String())
		if serr != nil || rerr != nil || su.Scheme() == "http" || su.Scheme() == "https" || !sameSenderOrigin(su, ru) {
			return AuthorizedInvoke{}, ""
		}
		u = su
	default:
		return AuthorizedInvoke{}, ""
	}
	key, err := readHeader(r.Headers, invokeKeyHeader, "Tauri invoke key")
	if err != nil {
		return AuthorizedInvoke{}, ""
	}
	return p.Authorize(view, InvokeRequest{Command: command, Sender: sender, URL: u, InvokeKey: key})
}

// Authorize is shared by direct invocation, postMessage and the IPC scheme.
// Empty denial means drop without responding. A transport Origin only
// corroborates the native sender. Use the committed document for ACL lookup.
func (p Protocol) Authorize(view ProtocolView, req InvokeRequest) (AuthorizedInvoke, string) {
	allowed, denied, hostErr := p.authorize(view, req)
	if hostErr != nil {
		denied = hostErr.Error()
	}
	if denied != "" && p.Policy != nil {
		p.Policy.Refused(view.WindowLabel(), view.Label(), req.Sender.URL, req.Command, denied)
		// Keep the host diagnosis in the log. Only a source ACL refusal
		// can supply a validated origin for a development page.
		if policy, ok := p.Policy.(interface{ TauriACLErrors() bool }); ok && policy.TauriACLErrors() {
			if !p.Debug {
				denied = "Command " + req.Command + " not allowed by ACL"
			} else if aclErr, ok := hostErr.(interface{ ACLOrigin() Origin }); ok {
				if msg := p.accessMessage(req.Command, view.WindowLabel(), view.Label(), aclErr.ACLOrigin()); msg != "allowed" {
					denied = msg
				}
			}
		}
	}
	return allowed, denied
}

func (p Protocol) authorize(view ProtocolView, req InvokeRequest) (AuthorizedInvoke, string, error) {
	if !validInvokeKey(p.InvokeKey, req.InvokeKey) || !view.IsRegistered() {
		return AuthorizedInvoke{}, "", nil
	}
	label := view.Label()
	denied := "Command " + req.Command + " not allowed by ACL"
	if !req.DocumentCurrent() {
		return AuthorizedInvoke{}, "", nil
	}
	u := p.senderURL(req)
	if req.Sender.Label != label || u == nil {
		return AuthorizedInvoke{}, denied, nil
	}
	req.URL = u
	req.Context = nil
	o := RemoteOrigin(u.String())
	if view.IsLocalURL(u) || blankDocument(u) && p.Policy != nil && p.Policy.OwnDocument(label) {
		o = LocalOrigin()
	}
	if p.Authority == nil || o == (Origin{}) {
		return AuthorizedInvoke{}, denied, nil
	}
	window := view.WindowLabel()
	access := p.Authority.ResolveAccess
	if p.Policy != nil {
		ctx, canonical, err := p.Policy.Authorize(window, label, u.String(), req.Command)
		if err != nil {
			return AuthorizedInvoke{}, "", err
		}
		if ctx == nil || ctx.Err() != nil {
			return AuthorizedInvoke{}, "", nil
		}
		// The host can name its own servers. Keep the native checks for opaque origins.
		if local, ok := ctx.Value(Origin{}).(bool); ok && u.Origin().IsTuple() {
			if local {
				o = LocalOrigin()
			} else {
				o = RemoteOrigin(u.String())
			}
		}
		access = func(cmd, window, webview string, o Origin) []acl.ResolvedCommand {
			return p.Authority.hostAccess(cmd, window, webview, o, u.String())
		}
		if canonical != req.Command && access(canonical, window, label, o) == nil {
			return AuthorizedInvoke{}, denied, nil
		}
		req.Context = ctx
	}
	entries := access(req.Command, window, label, o)
	plugin := strings.HasPrefix(req.Command, "plugin:")
	if (plugin || p.Authority.HasAppManifest() || !o.local) && req.Command != FetchChannelCommand && entries == nil {
		msg := "Command " + req.Command + " not allowed by ACL"
		if p.Debug {
			msg = p.accessMessage(req.Command, window, label, o)
		}
		return AuthorizedInvoke{}, msg, nil
	}
	return AuthorizedInvoke{view, req, entries, window}, "", nil
}

func (p Protocol) accessMessage(command, window, label string, o Origin) string {
	key, name := acl.AppACLKey, command
	if rest, ok := strings.CutPrefix(command, "plugin:"); ok {
		key, name, _ = strings.Cut(rest, "|")
		name, _, _ = strings.Cut(name, "|")
	}
	return p.Authority.ResolveAccessMessage(key, name, window, label, o)
}
func jsonString(s string) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// serde derives are case sensitive, reject repeated known fields, ignore
// unknown keys and accept structs as positional sequences.
// Go syntax and typed decoding errors do not all have serde_json's visitor
// wording or byte positions. Transport header errors are explicit below.
func protocolFields(data []byte, names ...string) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	start, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if start != json.Delim('{') && start != json.Delim('[') {
		return nil, errors.New("expected struct")
	}
	fields := map[string]json.RawMessage{}
	for i := 0; dec.More(); i++ {
		var name string
		if start == json.Delim('{') {
			k, e := dec.Token()
			if e != nil {
				return nil, e
			}
			name, _ = k.(string)
		} else if i < len(names) {
			name = names[i]
		} else {
			return nil, errors.New("too many fields")
		}
		keyEnd := int(dec.InputOffset())
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		if !slices.Contains(names, name) {
			continue
		}
		if fields[name] != nil {
			return nil, jsonAt(data, keyEnd, fmt.Sprintf("duplicate field `%s`", name))
		}
		fields[name] = raw
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if len(bytes.Trim(data[dec.InputOffset():], " \t\r\n")) != 0 {
		return nil, errors.New("trailing characters")
	}
	return fields, nil
}
func requiredField(fields map[string]json.RawMessage, key string, dest any) error {
	data := fields[key]
	if data == nil {
		return fmt.Errorf("missing field `%s`", key)
	}
	err := json.Unmarshal(data, dest)
	if string(data) != "null" && err == nil {
		return nil
	}
	var expected string
	switch dest.(type) {
	case *uint32:
		expected = "u32"
	case *string:
		expected = "a string"
	case *bool:
		expected = "a boolean"
	default:
		expected = "a sequence"
	}
	got := string(data)
	switch data[0] {
	case '"':
		got = "string `" + got + "`"
	case '{':
		got = "map"
	case '[':
		got = "sequence"
	case 't', 'f':
		got = "boolean `" + got + "`"
	case 'n':
	default:
		if strings.ContainsAny(got, ".eE") {
			got = "floating point `" + got + "`"
		} else {
			got = "integer `" + got + "`"
			if expected == "u32" {
				return fmt.Errorf("invalid value: %s, expected %s", got, expected)
			}
		}
	}
	return fmt.Errorf("invalid type: %s, expected %s", got, expected)
}
func messageHeaders(data []byte) (*http.HeaderMap, error) {
	var values map[string]*string
	if err := json.Unmarshal(data, &values); err != nil {
		return nil, err
	}
	if values == nil {
		return nil, errors.New("invalid type: null, expected a map")
	}
	h := http.NewHeaderMap()
	for k, v := range values {
		if v == nil {
			return nil, errors.New("invalid type: null, expected a string")
		}
		key, ke := http.ParseHeaderName(k)
		value, ve := http.ParseHeaderValue(*v)
		if ke != nil || ve != nil {
			return nil, fmt.Errorf("invalid header `%s` `%s`", k, *v)
		}
		// Avoid HeaderMap::insert's capacity panic for untrusted messages.
		if _, _, err := h.TryInsert(key, value); err != nil {
			return nil, err
		}
	}
	return h, nil
}
func (p Protocol) parseMessage(data []byte) (req InvokeRequest, blocked bool, err error) {
	defer func() {
		if err == nil || strings.HasPrefix(err.Error(), "isolation pattern error: ") {
			return
		}
		if strings.HasPrefix(err.Error(), "missing field `") {
			err = jsonAt(data, len(bytes.TrimRight(data, " \t\r\n")), err.Error())
		}
		err = fmt.Errorf("JSON error: %w", err)
	}()
	if err := p.validateJSON(data); err != nil {
		return req, false, err
	}
	f, e := protocolFields(data, "cmd", "callback", "error", "payload", "options", "__TAURI_INVOKE_KEY__", "__TAURI_DOCUMENT__")
	if e != nil {
		return req, false, e
	}
	for _, item := range []struct {
		name string
		dest any
	}{{"cmd", &req.Command}, {"callback", &req.Callback}, {"error", &req.Error}, {"__TAURI_INVOKE_KEY__", &req.InvokeKey}} {
		if e := requiredField(f, item.name, item.dest); e != nil {
			if raw := f[item.name]; raw != nil {
				if key := bytes.Index(data, jsonString(item.name)); key >= 0 {
					if start := bytes.Index(data[key+len(item.name)+2:], raw); start >= 0 {
						e = jsonAt(data, key+len(item.name)+2+start+len(raw), e.Error())
					}
				}
			}
			return req, false, e
		}
	}
	_ = json.Unmarshal(f["__TAURI_DOCUMENT__"], &req.document) // empty if it is no string
	req.Headers = http.NewHeaderMap()
	if options := f["options"]; options != nil && string(options) != "null" {
		opts, e := protocolFields(options, "headers", "customProtocolIpcBlocked")
		if e != nil {
			return req, false, e
		}
		if h := opts["headers"]; h != nil {
			req.Headers, e = messageHeaders(h)
			if e != nil {
				return req, false, jsonAt(data, bytes.Index(data, h)+len(h), e.Error())
			}
		}
		if opts["customProtocolIpcBlocked"] != nil {
			if e := requiredField(opts, "customProtocolIpcBlocked", &blocked); e != nil {
				return req, false, e
			}
		}
	}
	payload := f["payload"]
	if payload == nil {
		return req, false, errors.New("missing field `payload`")
	}
	if p.Isolation != nil {
		plain, m, e := p.decrypt(payload)
		if e != nil {
			if e.Error() == "AES-GCM" || strings.HasPrefix(e.Error(), "Nonce:") {
				return req, false, fmt.Errorf("isolation pattern error: %w", e)
			}
			return req, false, e
		}
		if m == rawType {
			payload = byteArray(plain)
		} else {
			payload = plain
		}
	}
	req.Body.Data, err = p.protocolJSON(payload)
	return
}
func (p Protocol) handleIPCMessage(label string, r http.Request[string]) {
	view := p.Lookup(label)
	if view == nil || !view.IsRegistered() || view.Label() != label {
		return
	}
	req, blocked, err := p.parseMessage([]byte(r.Body))
	if err != nil {
		_ = view.Eval("console.error(" + string(jsonString(err.Error())) + ")")
		return
	}
	// Upstream expects a valid transport URL. Refuse malformed URLs instead of panicking.
	req.URL, err = url.Parse(r.URI.String())
	if err != nil {
		return
	}
	req.Sender, _ = http.GetExtension[CommittedSender](r.Extensions)
	if p.Documents != nil {
		if d := p.Documents(view); d != nil {
			d.Message(req.Sender, req.document, func(sender CommittedSender) {
				req.Sender = sender
				p.runMessage(view, req, blocked)
			})
			return
		}
	}
	p.runMessage(view, req, blocked)
}

func (p Protocol) runMessage(view ProtocolView, req InvokeRequest, blocked bool) {
	req.Inline = blocked
	callback, failure, cmd := req.Callback, req.Error, req.Command
	senderURL := req.URL
	if req.Sender.URL != "" {
		if parsed, err := url.Parse(req.Sender.URL); err == nil {
			senderURL = parsed
		}
	}
	p.onMessage(view, req, func(reply ProtocolReply) {
		// A delayed response must not reach a replacement with the same label
		// or a newly navigated document on a different origin when IsCurrent is nil.
		if !view.IsRegistered() || !req.DocumentCurrent() || (req.Sender.IsCurrent == nil && !SameCurrentOrigin(view, senderURL)) {
			return
		}
		data := reply.Body.Data
		if reply.IsErr {
			p.responderEval(view, failure, failure, data)
			return
		}
		compound := len(data) > 0 && (data[0] == '{' || data[0] == '[')
		if !p.Apple && cmd != FetchChannelCommand && !blocked && (reply.Body.Raw || compound) {
			_ = view.SendChannel(callback, reply.Body)
			return
		}
		if reply.Body.Raw {
			data = byteArray(data)
		}
		p.responderEval(view, callback, failure, data)
	}, func() {})
}
func (p Protocol) responderEval(view ProtocolView, id, failure uint32, data []byte) {
	js, err := view.FormatRaw(id, string(data))
	if err != nil {
		js, err = view.FormatRaw(failure, string(jsonString(err.Error())))
		if err != nil {
			return
		}
	}
	_ = view.Eval(js)
}
func byteArray(data []byte) []byte {
	b := []byte{'['}
	for i, c := range data {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendUint(b, uint64(c), 10)
	}
	return append(b, ']')
}

// Standard-library equivalent of tauri-utils pattern/isolation.rs. Decode
// arrays of u8 explicitly because encoding/json accepts base64 strings for []byte.
func (p Protocol) decrypt(data []byte) ([]byte, string, error) {
	f, err := protocolFields(data, "nonce", "payload", "contentType")
	if err != nil {
		return nil, "", err
	}
	var nonce, encrypted []json.RawMessage
	var kind string
	for _, field := range []struct {
		k string
		v any
	}{{"nonce", &nonce}, {"payload", &encrypted}, {"contentType", &kind}} {
		if e := requiredField(f, field.k, field.v); e != nil {
			return nil, "", e
		}
	}
	decode := func(items []json.RawMessage) ([]byte, error) {
		b := make([]byte, len(items))
		for i, v := range items {
			if string(v) == "null" || json.Unmarshal(v, &b[i]) != nil {
				return nil, errors.New("expected u8")
			}
		}
		return b, nil
	}
	n, e := decode(nonce)
	if e != nil {
		return nil, "", e
	}
	b, e := decode(encrypted)
	if e != nil {
		return nil, "", e
	}
	if len(n) != 12 {
		return nil, "", errors.New("Nonce: could not convert slice to array")
	}
	block, e := aes.NewCipher(p.Isolation[:])
	if e != nil {
		return nil, "", e
	}
	gcm, e := cipher.NewGCM(block)
	if e != nil {
		return nil, "", e
	}
	plain, e := gcm.Open(nil, n, b, nil)
	if e != nil {
		return nil, "", errors.New("AES-GCM")
	}
	return plain, kind, nil
}
func readHeader(h *http.HeaderMap, name, what string) (string, error) {
	v, ok := h.GetStr(name)
	if !ok {
		return "", fmt.Errorf("missing %s header", name)
	}
	s, err := v.ToStr()
	if err != nil {
		return "", fmt.Errorf("%s header value must be a string", what)
	}
	return s, nil
}
func readCallback(h *http.HeaderMap, name, what string) (uint32, error) {
	s, err := readHeader(h, name, what)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseUint(strings.TrimPrefix(s, "+"), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s header value must be a numeric string", what)
	}
	return uint32(n), nil
}
func (p Protocol) parseInvokeRequest(r http.Request[[]byte]) (req InvokeRequest, err error) {
	path := strings.TrimPrefix(r.URI.Path(), "/")
	req.Command = lossyCommand(url.PercentDecodeStr(path))
	body := r.Body
	hasPayload := len(body) > 0
	kind := rawType
	if h, ok := r.Headers.GetStr("content-type"); ok {
		if s, e := h.ToStr(); e == nil {
			kind = parseMIME(s)
			if kind == "" {
				return req, errors.New("unknown content type")
			}
		}
	}
	if p.Isolation != nil && hasPayload {
		if err = p.validateJSON(body); err != nil {
			return req, err
		}
		var m string
		body, m, err = p.decrypt(body)
		if err != nil {
			return req, err
		}
		kind = parseMIME(m)
		if kind == "" {
			kind = rawType
		}
	}
	req.Headers = r.Headers
	if !p.ownsSchemeRequest {
		req.Headers = r.Headers.Clone()
	}
	req.InvokeKey, err = readHeader(r.Headers, invokeKeyHeader, "Tauri invoke key")
	if err != nil {
		return req, err
	}
	origin, err := readHeader(r.Headers, "Origin", "Origin")
	if err != nil {
		return req, err
	}
	req.URL, err = url.Parse(origin)
	if err != nil {
		return req, errors.New("Origin header is not a valid URL")
	}
	req.Callback, err = readCallback(r.Headers, callbackHeader, "Tauri callback")
	if err != nil {
		return req, err
	}
	req.Error, err = readCallback(r.Headers, errorHeader, "Tauri error")
	if err != nil {
		return req, err
	}
	switch kind {
	case rawType:
		if !p.ownsSchemeRequest {
			body = slices.Clone(body)
		}
		req.Body = ProtocolBody{Raw: true, Data: slices.Clip(body)}
	case jsonType:
		if !hasPayload {
			body = []byte("{}")
		}
		if p.JSONCommands[req.Command] {
			// Tauri decodes the JSON once, before visiting individual arguments.
			// Keep the bytes as well for Request and for routers that edit them.
			var v any
			v, err = p.JSONFeatures.Parse(body)
			if err == nil {
				req.Body.Data = p.jsonBody(body)
				req.Arguments, _ = v.(*serdejson.Object)
				req.ArgumentFeatures = p.JSONFeatures
			}
		} else {
			req.Body.Data, err = p.protocolJSON(body)
		}
	default:
		err = fmt.Errorf("content type %s is not implemented", kind)
	}
	return
}

// Keep the full MIME value for comparison, including parameters. A bare
// trailing semicolon is discarded by mime 0.3.
func parseMIME(s string) string {
	token := func(c byte) bool {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0
	}
	i := 0
	scan := func() {
		for i < len(s) && token(s[i]) {
			i++
		}
	}
	scan()
	if i == 0 || i == len(s) || s[i] != '/' {
		return ""
	}
	i++
	start := i
	scan()
	if i == len(s) {
		return strings.ToLower(s)
	}
	if i == start || s[i] != ';' {
		return ""
	}
	base := strings.ToLower(s[:i])
	out := []byte(s)
	copy(out, base)
	params := 0
	for i < len(s) {
		if s[i] != ';' {
			return ""
		}
		i++
		for i < len(s) && s[i] == ' ' {
			i++
		}
		if i == len(s) {
			break
		}
		start = i
		scan()
		if i == start || i == len(s) || s[i] != '=' {
			return ""
		}
		key := strings.ToLower(s[start:i])
		copy(out[start:], key)
		i++
		start = i
		if i < len(s) && s[i] == '"' {
			i++
			start = i
			for i < len(s) && s[i] != '"' {
				if s[i] < 32 || s[i] == 127 {
					return ""
				}
				i++
			}
			if i == len(s) || i == start {
				return ""
			}
			if key == "charset" {
				copy(out[start:], strings.ToLower(s[start:i]))
			}
			i++
			for i < len(s) && s[i] == ' ' {
				i++
			}
		} else {
			scan()
			if start == i && i < len(s) {
				return ""
			}
			if key == "charset" {
				copy(out[start:], strings.ToLower(s[start:i]))
			}
		}
		params++
	}
	if params == 0 {
		return base
	}
	return string(out)
}

// Rust's from_utf8_lossy consumes a truncated code point as a single error.
func lossyCommand(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var s strings.Builder
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			for n < len(b) && !utf8.FullRune(b[:n]) && !utf8.FullRune(b[:n+1]) {
				n++
			}
		}
		s.WriteRune(r)
		b = b[n:]
	}
	return s.String()
}

func jsonAt(data []byte, pos int, detail string) error {
	prefix := data[:min(len(data), pos)]
	line := bytes.Count(prefix, []byte{'\n'}) + 1
	col := len(prefix) - bytes.LastIndexByte(prefix, '\n') - 1
	return fmt.Errorf("%s at line %d column %d", detail, line, col)
}

func (p Protocol) validateJSON(b []byte) error {
	if p.JSONFeatures.ArbitraryPrecision {
		return serdejson.ValidateIgnoreOverflow(b)
	}
	return serdejson.Validate(b)
}

// Keep the original spelling and duplicate fields for the command visitor.
func (p Protocol) protocolJSON(b []byte) ([]byte, error) {
	if err := p.validateJSON(b); err != nil {
		return nil, err
	}
	return p.jsonBody(b), nil
}

// A potentially deferred command needs its own bytes. Clip the native
// buffer so an append cannot expose anything after the JSON. Copy a
// heavily padded document to avoid retaining a large unused backing array.
func (p Protocol) jsonBody(b []byte) []byte {
	body := bytes.Trim(b, " \t\r\n")
	if !p.ownsSchemeRequest || (cap(b) > 4096 && len(body) < cap(b)/2) {
		return slices.Clone(body)
	}
	return slices.Clip(body)
}
