package desktopadapter

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// BindingOptions has the public WithRouter and WithDirectIPCHandler forms.
// WithRawIPCHandler supplies ipc.NewDirectIPCHandlerFromRaw as Direct.
// Async says whether a command runs on a goroutine of its own. It receives
// the literal name for imported plugins and the canonical name otherwise.
// With a nil callback the command runs on the main thread. OnMainThread
// says where the caller is. Without it no command may wait there.
type BindingOptions struct {
	Router       func(context.Context, []byte) (string, error)
	Direct       ipc.DirectIPCHandler
	Async        func(command string, exact bool) bool
	OnMainThread func() bool
	Store        ipc.ResponseStoreConfig
	// Requests names the direct bindings that consume tauri::ipc::Request.
	Requests []string
}

type Bindings struct {
	options        BindingOptions
	commands       *ipc.Router
	requests       map[string]bool
	responses      *responseQueue
	inflight       *ipc.DirectInflightTracker
	handoffs       sync.Map // commandView to *handoff
	generation     atomic.Uint64
	useTauriOrigin bool
	goos           string
	policy         *policySlot
	itself         sync.Map // true for a registered plugin, false for its guest API alone
}

func NewBindings(o BindingOptions) *Bindings {
	return &Bindings{
		options:   o,
		commands:  ipc.NewRouter(),
		responses: newResponseQueue(o.Store),
		inflight:  ipc.NewDirectInflightTracker(0),
	}
}

// SetHandlers replaces Router and Direct of the options before the application is built.
func (b *Bindings) SetHandlers(router func(context.Context, []byte) (string, error), direct ipc.DirectIPCHandler, requests ...string) {
	b.options.Router, b.options.Direct = router, direct
	b.options.Requests = slices.Clone(requests)
}

func (b *Bindings) Bind(name string, h core.InvokeHandler) { b.commands.Bind(name, h) }
func (b *Bindings) BindStruct(v any) error                 { return b.commands.BindStruct(v) }

// Connect follows ConnectIPC in the owner's connection list. Scheme
// wrapping happens per view, after all custom schemes have been registered.
func (b *Bindings) Connect(builder *tauri.Builder, c *tauri.Context, app Application) (*tauri.Builder, error) {
	if c == nil || c.Authority == nil {
		return nil, errors.New("bindings require an IPC authority")
	}
	slot, ok := c.DocumentPolicy.(*policySlot)
	if !ok || c.DesktopIPC != nil {
		return nil, errors.New("bindings require a single desktop IPC policy")
	}
	b.useTauriOrigin = app.UseTauriOrigin
	b.goos = app.effectiveGOOS()
	b.responses.useTauriOrigin = app.UseTauriOrigin
	b.responses.goos = b.goos
	b.commands.SetPolicy(slot.current.Load().Policy)
	c.DesktopIPC, slot.bindings, b.policy = b, b, slot
	if b.options.Direct != nil && len(b.options.Requests) > 0 {
		b.requests = make(map[string]bool, len(b.options.Requests))
		for _, name := range b.options.Requests {
			if !strings.HasPrefix(name, "plugin:") {
				b.requests[name] = true
			}
		}
		c.JSONCommands = b.requests
	}
	return builder, nil
}

// UseTauriOrigin reports whether Connect bound this adapter in Tauri origin mode.
func (b *Bindings) UseTauriOrigin() bool { return b != nil && b.useTauriOrigin }

func (b *Bindings) effectiveGOOS() string {
	if b != nil && b.goos != "" {
		return b.goos
	}
	return runtime.GOOS
}

//go:embed bindings.js
var bindingScript string

// KeyScript keeps the credential in the marked closure. Only a fixed
// application endpoint receives it, regardless of the page's base URL.
func (b *Bindings) KeyScript(script string, https bool) (string, error) {
	const anchor = "const processIpcMessage ="
	if strings.Count(script, anchor) != 1 {
		return "", errors.New("desktop IPC requires the standard invoke script")
	}
	var base string
	if b.useTauriOrigin {
		base = TauriOrigin(b.effectiveGOOS(), https)
	} else {
		base = "gouri://localhost" // on Windows too, see Schemes.Connect
	}
	const directIPCMaxURLLength = 4096
	js := strings.ReplaceAll(bindingScript, "__DESKTOP_BASE__", strconv.Quote(base))
	js = strings.ReplaceAll(js, "__DIRECT_LIMIT__", strconv.Itoa(directIPCMaxURLLength))
	return strings.Replace(script, anchor, js+"\n"+anchor, 1), nil
}

func entryError(msg string) ipc.ResponseEntry {
	return ipc.ResponseEntry{Data: []byte(msg), ContentType: "text/plain; charset=utf-8"}
}
func (b *Bindings) execute(d document, r core.InvokeRequest) (out ipc.ResponseEntry) {
	ctx := d.ctx
	defer func() {
		if rec := recover(); rec != nil {
			out = entryError(fmt.Sprintf("%s: command %q panicked: %v", ipc.ErrCodeHandlerPanic, r.Cmd, rec))
		}
	}()
	var response core.InvokeResponse
	switch {
	case b.options.Direct != nil:
		response = b.options.Direct(ctx, r)
	case b.options.Router != nil:
		captureCtx, take := ipc.WithDirectResponseCapture(ctx)
		raw := ipc.BuildRawRequestEnvelope(r.ID, r.Cmd, r.Args, ipc.NativeWindowLabelFromContext(ctx))
		js, err := b.options.Router(captureCtx, raw)
		if entry, ok := take(); ok {
			return entry
		}
		if err != nil {
			return entryError(err.Error())
		}
		if js == "" {
			return ipc.ResponseEntry{OK: true, Data: []byte("null")}
		}
		if entry, ok := ipc.DecodeEvalJSResponse(js, nil); ok && json.Valid(entry.Data) {
			return entry
		}
		return entryError(ipc.ErrCodeInternal + ": unsupported router response on direct IPC")
	default:
		response = b.commands.Handle(ctx, r)
	}
	if d.tauriCommand {
		entry, err := ipc.EncodeTauriResponseEntry(response)
		if err != nil {
			return entryError(err.Error())
		}
		return entry
	}
	return b.encode(response, d.envelope)
}

func (b *Bindings) encode(response core.InvokeResponse, envelope bool) ipc.ResponseEntry {
	// Legacy binary maps follow FormatResolveJSWithStore on the envelope
	// route. Small maps go through normal JSON sizing, while direct replies
	// and RawBinary use the binary representation at every size.
	if envelope && response.OK {
		var encoded string
		var legacy bool
		switch m := response.Data.(type) {
		case map[string]string:
			encoded, legacy = m[ipc.BinaryResponseKey]
			legacy = legacy && len(m) == 1
		case map[string]any:
			encoded, legacy = m[ipc.BinaryResponseKey].(string)
			legacy = legacy && len(m) == 1
		}
		if legacy && len(encoded) <= b.responses.store.Threshold() {
			data, err := json.Marshal(response.Data)
			if err != nil {
				return entryError(err.Error())
			}
			response.Data = json.RawMessage(data)
		}
	}
	entry, err := ipc.EncodeDirectResponseEntry(response)
	if err != nil {
		return entryError(err.Error())
	}
	return entry
}

type commandView interface {
	port.ProtocolView
	RunOnMainThread(func()) error
	OnMainThread(work, lost func()) error
}

type document struct {
	view                    commandView
	window, origin, command string
	current                 func() bool
	ctx                     context.Context
	envelope, tauriCommand  bool
}

func bindingDocument(v commandView, r port.InvokeRequest) document {
	d := document{v, ipc.NativeWindowLabelFromContext(r.Context), ipc.OriginFromContext(r.Context), r.Command, r.Sender.IsCurrent, r.Context, false, false}
	var sender ipc.ChannelSender = d
	if native, ok := v.(port.Webview); ok {
		sender = channelDocument{native, d}
	}
	d.ctx = ipc.WithChannelSender(r.Context, sender)
	return d
}

// Eval delivers channel messages to the document that owns the callback.
// Reparenting keeps that document, navigation and window closure do not.
func (d document) Eval(js string) error {
	if !d.live() {
		return ErrWindowClosed
	}
	return d.view.Eval(js)
}

// channelDocument binds queued data and inline callbacks to the same document.
type channelDocument struct {
	port.Webview
	doc document
}

// CheckWebviewWindow resolves the injected handle against the live registry.
// Even a call from the primary view fails while a sibling shares its window.
func (v channelDocument) CheckWebviewWindow() error {
	_, err := v.CommandWebviewWindow()
	return err
}

// CommandWebviewWindow uses the same pair and eligibility check for both
// argument validation and access from a Go command body.
func (v channelDocument) CommandWebviewWindow() (*tauri.WebviewWindow, error) {
	if !v.doc.live() {
		return nil, ErrWindowClosed
	}
	message := port.NewInvokeMessage(v.Webview, v.doc.command, port.InvokeBody{}, nil)
	return tauri.WebviewWindowFromCommand(port.CommandItem{Message: &message})
}

// ResolveCommandImage uses the resource table of the invoking document.
// A label could already belong to a replacement view.
func (v channelDocument) ResolveCommandImage(input image.JsImage) (*image.Image, error) {
	w, err := v.CommandWebview()
	if err != nil {
		return nil, err
	}
	return w.ResolveImage(input)
}

// CommandWebview returns the invoking view only while its document is live.
func (v channelDocument) CommandWebview() (*tauri.Webview, error) {
	if !v.doc.live() {
		return nil, ErrWindowClosed
	}
	message := port.NewInvokeMessage(v.Webview, v.doc.command, port.InvokeBody{}, nil)
	return tauri.WebviewFromCommand(port.CommandItem{Message: &message})
}

// CommandWindow resolves the invoking webview's current parent. A
// reparented child may no longer belong to its original window.
func (v channelDocument) CommandWindow() (*tauri.Window, error) {
	w, err := v.CommandWebview()
	if err != nil {
		return nil, err
	}
	if win := w.Window(); win != nil {
		return win, nil
	}
	return nil, ErrWindowClosed
}

func (v channelDocument) Eval(js string) error { return v.doc.Eval(js) }
func (v channelDocument) IsRegistered() bool   { return v.doc.live() }

func (v channelDocument) ChannelFormat() port.ChannelFormat { return port.ChannelFormatOf(v.Webview) }

func (v channelDocument) OmitsChannelEnd() bool { return v.ChannelFormat() == port.ChannelIDs }

func (v channelDocument) SendChannelMessage(callback, index uint32, data []byte, raw bool) error {
	if !v.IsRegistered() {
		return ErrWindowClosed
	}
	id := port.JavaScriptChannelID{Callback: port.CallbackFn(callback)}
	if raw {
		return id.SendMessage(v, uint64(index), port.NewInvokeResponseBodyRaw(data))
	}
	return id.SendMessage(v, uint64(index), port.NewInvokeResponseBodyJSON(string(data)))
}

// live says that the page is still there. Its view can be in another window by now.
func (d document) live() bool {
	return d.ctx.Err() == nil && d.view.IsRegistered() && (d.current == nil || d.current())
}

// mayRun is for the time before a command: the permission is for this window.
func (d document) mayRun() bool { return d.live() && d.view.WindowLabel() == d.window }

// dispatchOwned takes ownership of req.Args. A handler may change them
// or keep them beyond the return of the native callback.
func (b *Bindings) dispatchOwned(d document, req core.InvokeRequest, done func(ipc.ResponseEntry), cancelled func()) {
	b.start(d, b.beside(req.Cmd), func() ipc.ResponseEntry { return b.execute(d, req) }, done, cancelled)
}

// needLoop has the commands of the port that wait for something which the event loop brings, or make, move or close a
// webview, which must not happen inside a callback of its own. Tauri has them async.
var needLoop = []string{
	"plugin:app|fetch_data_store_identifiers", "plugin:app|remove_data_store",
	"plugin:app|fetch_profile_identifiers", "plugin:app|remove_profile",
	"plugin:webview|create_webview", "plugin:webview|create_webview_window", "plugin:window|create",
	"plugin:webview|reparent", "plugin:webview|webview_close",
}

// DecidesItself is for a plugin of Tauri that the application has added. Its commands wait for the user, a process or a
// server beside the main thread, whatever Async says, and those that are not async in Tauri go there by themselves.
// The Tauri bridge also follows that plugin's command names instead of falling back to Gouri aliases.
func (b *Bindings) DecidesItself(plugin string) { b.itself.Store(plugin, true) }

// GuestOnly keeps a compiled plugin's JS API separate from registration.
// An explicit registration always takes precedence.
func (b *Bindings) GuestOnly(plugin string) { b.itself.LoadOrStore(plugin, false) }

func (b *Bindings) beside(command string) bool {
	if name, ok := strings.CutPrefix(command, "plugin:"); ok {
		name, _, _ = strings.Cut(name, "|")
		if _, ok := b.itself.Load(name); ok {
			return true
		}
	}
	if slices.Contains(needLoop, command) {
		return true
	}
	if b.options.Async == nil {
		return false
	}
	if b.policy != nil && b.policy.current.Load().Policy.UsesExactCommandNames(command) {
		return b.options.Async(command, true)
	}
	return b.options.Async(ipc.CanonicalCommand(command), false)
}

// answered keeps a panic from ending the application: a page could have caused it.
func answered(run func() ipc.ResponseEntry) (out ipc.ResponseEntry) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("desktopadapter: a command panicked", "panic", rec, "stack", string(debug.Stack()))
			out = entryError(ipc.ErrCodeHandlerPanic + ": the command panicked")
		}
	}()
	return run()
}

// start calls run on a goroutine of its own or on the main thread.
func (b *Bindings) start(d document, beside bool, run func() ipc.ResponseEntry, done func(ipc.ResponseEntry), cancelled func()) {
	guarded := func() {
		if !d.mayRun() {
			cancelled()
			return
		}
		out := answered(run)
		if d.live() {
			done(out)
		} else {
			cancelled()
		}
	}
	if beside {
		go guarded()
		return
	}
	if err := d.view.RunOnMainThread(guarded); err != nil {
		if d.live() {
			done(entryError(err.Error()))
		} else {
			cancelled()
		}
	}
}

// ownContract marks a plugin command that comes over window.__GOURI__ or the packages of Gouri. It has the arguments and
// the answer that pkg/plugin documents, which for a few commands are not those of Tauri. @tauri-apps/api does not send it.
const ownContract = "X-Gouri-Contract"

// passesBy says whether the application's handler does not see the command, as in v0.5.0. Three are for the mouse button
// that is down on a drag region. The page itself listened to events then. The policy of the runtime decides about all of
// them if there is one, and that of the router if not.
func passesBy(command string, own bool) bool {
	switch command {
	case "plugin:window|start_dragging", "plugin:window|toggle_maximize", "plugin:window|internal_toggle_maximize":
		return true
	case "plugin:event|listen", "plugin:event|unlisten":
		return !own
	}
	return false
}

// Invoke gives a request to the application's handler. next is for a command that a plugin of the port has as well. The
// handler sees it like any other, as in v0.5.0, and can refuse it. In its router the port takes the place of the plugin
// of pkg/plugin if the request comes over window.__TAURI_INTERNALS__. If no router has a handler, the port carries the
// command out when the application has let it pass.
func (b *Bindings) Invoke(w *tauri.Webview, r port.InvokeRequest, resolver port.InvokeResolver, next func(args []byte, resolver port.InvokeResolver) bool) bool {
	if r.Command == port.FetchChannelCommand {
		return false
	}
	pluginName, isPlugin := "", false
	var alias, unbound, guestOnly bool
	if raw, ok := strings.CutPrefix(r.Command, "plugin:"); ok {
		isPlugin = true
		pluginName, _, _ = strings.Cut(raw, "|")
		registered, tracked := b.itself.Load(pluginName)
		if tracked {
			var policy *ipc.IPCPolicy
			if b.policy != nil {
				policy = b.policy.current.Load().Policy
			}
			alias = policy.IsGatedCommand(r.Command)
		}
		guestOnly = registered == false && next == nil
		unbound = b.options.Direct == nil && b.options.Router == nil && !b.commands.Has(r.Command)
		if unbound && !alias && !guestOnly {
			return false
		}
	}
	if r.Context == nil {
		_ = resolver.Reject("the request has no document")
		return true
	}
	headers, ok := publicHeaders(r.Headers)
	if !ok {
		_ = resolver.Reject(ipc.ErrCodeInvalidArgs + ": ambiguous headers")
		return true
	}
	own := headers[ownContract] != ""
	// Both bridges have already passed the same permission checks.
	// A translated plugin exposes its upstream command names to Tauri.
	// Do not fall through to a Gouri-only alias in the public router.
	if alias && !own {
		_ = resolver.Reject("Command " + r.Command + " not allowed by ACL")
		return true
	}
	if guestOnly && !own {
		// Preserve application bindings and policy checks. At the point
		// a standard Gouri plugin would run, report the missing backend.
		next = func(_ []byte, r port.InvokeResolver) bool {
			_ = r.Reject("plugin " + pluginName + " not found")
			return true
		}
		if unbound {
			return next(nil, resolver)
		}
	}
	if unbound {
		return false
	}
	id := headers[ipc.HeaderIPCReqID]
	envelope := id != ""
	if !envelope {
		id = strconv.FormatUint(uint64(r.Callback), 10)
	}
	d := bindingDocument(w, r)
	d.envelope = envelope
	d.tauriCommand = !envelope && !own && !isPlugin
	inline := r.Inline
	kind := headers["X-Gouri-Args"]
	wrapped := envelope && kind == "json"
	delete(headers, "X-Gouri-Args")
	delete(headers, ownContract)
	d.ctx = ipc.WithHeaders(d.ctx, headers)
	args := r.Body.Data
	if wrapped {
		var payload struct {
			JSON *string `json:"json"`
		}
		if r.Body.Raw || json.Unmarshal(args, &payload) != nil || (payload.JSON != nil && !json.Valid([]byte(*payload.JSON))) {
			_ = resolver.Reject(ipc.ErrCodeInvalidJSON + ": malformed IPC arguments")
			return true
		}
		args = nil
		if payload.JSON != nil {
			args = []byte(*payload.JSON)
		}
	} else if r.Body.Raw {
		if !isPlugin && !own && b.requests[r.Command] {
			// A generated request binding reads the raw bytes from context.
			// There is no JSON argument to parse or expand into decimal digits.
			args = nil
		} else {
			args = port.InvokeBody{Kind: port.InvokeBodyRaw, Raw: args}.IntoJSON()
		}
		if !isPlugin && !own {
			d.ctx = portcommand.WithRawRequest(d.ctx, r.Command, args, r.Body.Data)
		}
	}
	if !wrapped && !own && !isPlugin && r.Arguments != nil {
		d.ctx = portcommand.WithArguments(d.ctx, r.Command, args, r.Arguments, r.ArgumentFeatures)
	}
	reply := func(entry ipc.ResponseEntry) {
		if !envelope {
			if !entry.OK && entry.ContentType == "application/json" {
				_ = resolver.InvokeError(port.InvokeError{Value: entry.Data})
			} else if !entry.OK {
				_ = resolver.Reject(string(entry.Data))
			} else if entry.IsBinary {
				_ = resolver.Resolve(port.InvokeResponseBody{Kind: port.InvokeResponseBodyRaw, Raw: entry.Data})
			} else {
				_ = resolver.ResolveJSON(entry.Data)
			}
			return
		}
		if !inline {
			if token, ok := b.responses.put(d, entry); ok {
				_ = resolver.ResolveAny(map[string]string{"id": id, "token": token})
				return
			}
		}
		data, err := envelopeBytes(id, entry)
		if err != nil {
			_ = resolver.Reject(err.Error())
			return
		}
		_ = resolver.ResolveJSON(data)
	}
	// The page could reach the IPC scheme but not the response scheme.
	// The port has authorized the original command again. Never run it here.
	if token, fetch := strings.CutPrefix(kind, "receipt:"); fetch && envelope {
		entry, status := b.responses.take(b.responses.lookup(token), d)
		if status != 200 {
			_ = resolver.Reject("ipc response not found")
			return true
		}
		inline = true
		reply(entry)
		return true
	}
	finish := func(entry ipc.ResponseEntry) {
		if !envelope {
			entry = openEnvelope(entry)
		}
		// The words of tauri. The bridge of Gouri gets ERR_UNKNOWN_COMMAND, as pkg/ipc documents.
		if !own && next == nil && unknown(entry) {
			if isPlugin {
				_ = resolver.Reject("plugin " + pluginName + " not found")
				return
			}
			if string(entry.Data) == fmt.Sprintf("%s: unknown command %q", ipc.ErrCodeUnknownCommand, r.Command) {
				_ = resolver.Reject("Command " + r.Command + " not found")
				return
			}
		}
		reply(entry)
	}
	gone := func() {
		// The next document does not see it, but the system waits for an answer to its request.
		_ = resolver.Reject(errGone.Error())
	}
	req := core.InvokeRequest{ID: id, Cmd: r.Command, Args: slices.Clone(args)}
	run := func() {
		if next == nil {
			b.dispatchOwned(d, req, finish, gone)
			return
		}
		if name := twice(r.Command, req.Args); name != "" {
			finish(entryError(ambiguous(name)))
			return
		}
		sent := slices.Clone(req.Args) // the application may write into the arguments that it gets
		var missing atomic.Bool        // the plugin of the port does not have the command
		native := func(ctx context.Context, args json.RawMessage) (any, bool, error) {
			same := bytes.Equal(args, sent)
			switch {
			case same && !wrapped:
				args = nil // the port reads the body as the page sent it, which can be bytes
			case len(args) == 0:
				args = json.RawMessage("{}")
			case !same:
				if name := twice(r.Command, args); name != "" {
					return nil, true, errors.New(ambiguous(name))
				}
			}
			data, known, err := b.native(ctx, d, w, r.Command, args, next)
			// Keep non-string rejections on the Tauri bridge. An empty
			// string also needs its JSON representation: the text path
			// treats an empty message as an unknown IPC failure.
			if e, ok := err.(port.InvokeError); ok && !own && !envelope {
				raw := bytes.TrimSpace(e.Value)
				if len(raw) > 0 && (raw[0] != '"' || len(raw) == 2) && json.Valid(raw) {
					err = portcommand.Rejection{RawMessage: raw, Message: e.Error()}
				}
			}
			if !known {
				// A translated plugin owns its Tauri command set. For example,
				// fs without the watch feature must not fall back to pkg/plugin
				// and start a watcher. An explicit app binding still runs first.
				if _, installed := b.itself.Load(pluginName); installed && !own {
					_, name, _ := strings.Cut(r.Command, "|")
					return nil, true, errors.New("Command " + name + " not found")
				}
				missing.Store(true)
			}
			return data, known, err
		}
		asked, command := d, (*portcommand.Command)(nil)
		asked.ctx, command = portcommand.With(d.ctx, r.Command, !own, native)
		b.start(d, b.beside(r.Command), func() ipc.ResponseEntry {
			entry := b.execute(asked, req)
			e := openEnvelope(entry)
			if e.OK {
				return entry
			}
			if strings.HasPrefix(string(e.Data), ipc.ErrCodePermissionDenied) {
				b.policy.Refused(d.window, w.Label(), r.Sender.URL, r.Command, string(e.Data))
			}
			data, known, err := command.Finish(asked.ctx, string(e.Data))
			switch {
			case !known && !own && missing.Load() && unknown(e):
				_, name, _ := strings.Cut(r.Command, "|")
				return b.encode(core.NewInvokeErrorResponse(id, errors.New("Command "+name+" not found")), envelope) // as Tauri
			case !known:
				return entry
			case err != nil:
				return b.encode(portcommand.ErrorResponse(id, err), envelope)
			}
			return b.encode(core.NewInvokeResponse(id, data), envelope)
		}, finish, gone)
	}
	switch {
	case envelope && b.secondRoad(d, id, func(entry ipc.ResponseEntry) {
		if next != nil && unknown(openEnvelope(entry)) {
			run() // the first road ends at the router
		} else {
			finish(entry)
		}
	}, gone):
	case next != nil && passesBy(r.Command, own):
		if d.view.RunOnMainThread(func() {
			defer func() {
				if recover() != nil {
					_ = resolver.Reject("Command handler panicked")
				}
			}()
			if !d.mayRun() {
				gone()
			} else if !next(nil, resolver) {
				b.dispatchOwned(d, req, finish, gone)
			}
		}) != nil {
			gone()
		}
	default:
		run()
	}
	return true
}

var errGone = errors.New("the page that sent the request is gone, or it moved before the command ran")

// native has the port carry out a command on the main thread and waits for the answer, as long as ctx of the caller and the
// page last. A caller on the main thread gets the result as well: the port then does nothing beside it.
func (b *Bindings) native(ctx context.Context, d document, w *tauri.Webview, command string, args []byte, next func([]byte, port.InvokeResolver) bool) (any, bool, error) {
	type answer struct {
		data  any
		known bool
		err   error
	}
	got := make(chan answer, 1)
	say := func(a answer) {
		select {
		case got <- a:
		default: // the first one counts
		}
	}
	resolver := port.NewInvokeResolver(w, func(_ port.Webview, _ string, r port.InvokeResponse, _, _ port.CallbackFn) {
		switch {
		case r.IsErr:
			say(answer{known: true, err: r.Err})
		case r.Ok.Kind == port.InvokeResponseBodyRaw:
			say(answer{known: true, data: ipc.NewRawBinary(r.Ok.Raw, "")})
		default:
			say(answer{known: true, data: plain(r.Ok.JSON)})
		}
	}, command, 0, 0)
	main := b.options.OnMainThread != nil && b.options.OnMainThread()
	if main {
		resolver = resolver.AtOnce()
	}
	_ = d.view.OnMainThread(func() {
		defer func() {
			if recover() != nil {
				say(answer{known: true, err: errors.New("Command handler panicked")})
			}
		}()
		if !d.mayRun() {
			say(answer{known: true, err: errGone})
		} else if ctx.Err() != nil {
			say(answer{known: true, err: ctx.Err()})
		} else if !next(args, resolver) {
			say(answer{})
		}
	}, func() { say(answer{known: true, err: errGone}) })
	if main {
		// It waits for the event loop, which would be for ever here.
		say(answer{known: true, err: fmt.Errorf("%s: %s has begun, but its result cannot be waited for on the main thread", ipc.ErrCodeInternal, command)})
	}
	select {
	case a := <-got:
		return a.data, a.known, a.err
	case <-d.ctx.Done():
		return nil, true, errGone
	case <-ctx.Done():
		if d.ctx.Err() != nil {
			return nil, true, errGone
		}
		return nil, true, ctx.Err()
	}
}

// plain gives a handler that looks at a result the types that the plugins of pkg/plugin have for it, where they are
// simple ones.
func plain(text string) any {
	switch text {
	case "", "null":
		return nil
	case "true", "false":
		return text == "true"
	}
	var s string
	if text[0] == '"' && json.Unmarshal([]byte(text), &s) == nil {
		return s
	}
	return json.RawMessage(text)
}

// twice returns a name that one object of the arguments has more than once, also in another case. encoding/json takes
// them for the same and the port does not, so a handler could judge another value than the one that counts.
func twice(command string, args []byte) string {
	tree, err := serdejson.Parse(args)
	if err != nil {
		return "" // the port cannot read them either
	}
	if o, ok := tree.(*serdejson.Object); ok && strings.HasPrefix(command, "plugin:event|") {
		for i := range o.Pairs {
			if o.Pairs[i].Key == "payload" {
				o.Pairs[i].Val = nil // data of the page, which the port only passes on
			}
		}
	}
	if o, ok := tree.(*serdejson.Object); ok && strings.HasPrefix(command, "plugin:shell|") {
		for _, p := range o.Pairs {
			if options, ok := p.Val.(*serdejson.Object); ok && p.Key == "options" {
				for i := range options.Pairs {
					if options.Pairs[i].Key == "env" {
						options.Pairs[i].Val = nil // names of variables, of which http_proxy and HTTP_PROXY are two
					}
				}
			}
		}
	}
	var look func(v any) string
	look = func(v any) string {
		switch v := v.(type) {
		case *serdejson.Object:
			seen := make(map[string]bool, len(v.Pairs))
			for _, p := range v.Pairs {
				name := strings.Map(fold, p.Key)
				if seen[name] {
					return p.Key
				}
				seen[name] = true
				if found := look(p.Val); found != "" {
					return found
				}
			}
		case []any:
			for _, x := range v {
				if found := look(x); found != "" {
					return found
				}
			}
		}
		return ""
	}
	return look(tree)
}

func ambiguous(name string) string {
	return fmt.Sprintf("%s: %q is there twice", ipc.ErrCodeInvalidArgs, name)
}

// fold returns the same letter for all that strings.EqualFold and encoding/json take for one.
func fold(r rune) rune {
	least := r
	for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
		least = min(least, next)
	}
	return least
}

func unknown(e ipc.ResponseEntry) bool {
	return !e.OK && strings.HasPrefix(string(e.Data), ipc.ErrCodeUnknownCommand+":")
}

// Each document of each view starts numbering its requests at one.
type handoff struct {
	key     string
	current func() bool
}

// openHandoff returns the handoff of d, or nil if d is no longer live.
func (b *Bindings) openHandoff(d document) *handoff {
	for d.live() {
		actual, ok := b.handoffs.Load(d.view)
		if !ok {
			actual, _ = b.handoffs.LoadOrStore(d.view, &handoff{strconv.FormatUint(b.generation.Add(1), 10), d.current})
		}
		h := actual.(*handoff)
		// An old request may have reached LoadOrStore after DocumentEnd.
		if h.current == nil || h.current() {
			if d.live() {
				return h
			}
			break
		}
		if b.handoffs.CompareAndDelete(d.view, h) {
			b.inflight.CancelWindow(h.key)
		}
	}
	return nil
}

// checkHandoff is for the time after a call was stored for h: DocumentEnd may have run before that.
func (b *Bindings) checkHandoff(d document, h *handoff) {
	if now, _ := b.handoffs.Load(d.view); now != h {
		b.inflight.CancelWindow(h.key)
	}
}

// beginHandoff tracks a direct request. The result is Overtaken if a message has run the command already.
func (b *Bindings) beginHandoff(d document, id string, cancel context.CancelFunc) *ipc.DirectInflightCall {
	h := b.openHandoff(d)
	if h == nil {
		return nil
	}
	call := b.inflight.Begin(h.key, d.window+"\x00"+id, d.command, d.origin, cancel)
	b.checkHandoff(d, h)
	return call
}

// claimHandoff says whether a direct request has started the command of a message. The call is nil if its answer cannot
// be given any more. If there was none, the message runs the command, and its request does not when it comes later.
func (b *Bindings) claimHandoff(d document, id string) (*ipc.DirectInflightCall, bool) {
	if d.current == nil { // perhaps of an earlier document, so it must not stop a request of this one
		h, _ := b.handoffs.Load(d.view)
		if h, ok := h.(*handoff); ok && (h.current == nil || h.current()) && d.live() {
			call, ok := b.inflight.Claim(h.key, d.window+"\x00"+id, d.command, d.origin)
			return call, ok || b.inflight.Started(h.key, d.window+"\x00"+id, d.command, d.origin)
		}
		return nil, false
	}
	h := b.openHandoff(d)
	if h == nil {
		return nil, false
	}
	call, started := b.inflight.Repeat(h.key, d.window+"\x00"+id, d.command, d.origin)
	b.checkHandoff(d, h)
	return call, started
}

// secondRoad answers a message that repeats a direct request which still runs, with the result of that. The engine
// breaks off the requests of a page when a navigation begins, also one that becomes a download, and the bridge then
// sends the message. The command can take any time, and this is the main thread, so nothing waits here. A message that
// comes when the result is no longer kept, or went to another message, gets an error, because the command must not
// run again. The message can also overtake its request, which may wait for its document while a command turns the event
// loop. Then the message runs the command and the request does not.
func (b *Bindings) secondRoad(d document, id string, done func(ipc.ResponseEntry), gone func()) bool {
	call, started := b.claimHandoff(d, id)
	if !started {
		return false
	}
	if call == nil {
		done(entryError(ipc.ErrCodeInternal + ": this call has started its command already, and the answer cannot be given again"))
		return true
	}
	go func() {
		if entry, ok := call.Wait(d.ctx); ok && d.live() {
			done(entry)
		} else {
			gone()
		}
	}()
	return true
}

// openEnvelope returns the answer that is in an envelope. A function of WithRouter that calls ipc.FormatResolveJS makes
// one, and only the bridge of Gouri opens it. @tauri-apps/api gets what is inside.
func openEnvelope(e ipc.ResponseEntry) ipc.ResponseEntry {
	if !e.IsEnvelope {
		return e
	}
	var r struct {
		OK    bool            `json:"ok"`
		Data  json.RawMessage `json:"data"`
		Error string          `json:"error"`
	}
	if err := json.Unmarshal(e.Data, &r); err != nil {
		return entryError(ipc.ErrCodeInternal + ": invalid IPC envelope")
	}
	response := core.InvokeResponse{OK: r.OK, Error: r.Error, Data: r.Data}
	var binary map[string]string
	if json.Unmarshal(r.Data, &binary) == nil && len(binary) == 1 && binary[ipc.BinaryResponseKey] != "" {
		response.Data = binary
	}
	entry, err := ipc.EncodeDirectResponseEntry(response)
	if err != nil {
		return entryError(err.Error())
	}
	return entry
}

func envelopeBytes(id string, e ipc.ResponseEntry) ([]byte, error) {
	if e.IsEnvelope {
		if !json.Valid(e.Data) {
			return nil, errors.New("invalid IPC envelope")
		}
		return slices.Clone(e.Data), nil
	}
	r := core.InvokeResponse{ID: id, OK: e.OK}
	switch {
	case !e.OK:
		r.Error = string(e.Data)
	case e.IsBinary:
		r.Data = ipc.BinaryResponse(e.Data)
	default:
		r.Data = json.RawMessage(e.Data)
	}
	return json.Marshal(r)
}
