package desktopadapter

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// BindingOptions has the public WithRouter and WithDirectIPCHandler forms.
// WithRawIPCHandler supplies ipc.NewDirectIPCHandlerFromRaw as Direct.
// Async says for the canonical name of a command whether it runs on a goroutine of its own. The others run on the main
// thread. nil says no. The page that calls cannot choose.
type BindingOptions struct {
	Router func(context.Context, []byte) (string, error)
	Direct ipc.DirectIPCHandler
	Async  func(command string) bool
	Store  ipc.ResponseStoreConfig
}

type Bindings struct {
	options        BindingOptions
	commands       *ipc.Router
	responses      *responseQueue
	inflight       *ipc.DirectInflightTracker
	useTauriOrigin bool
	goos           string
	policy         *policySlot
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
func (b *Bindings) SetHandlers(router func(context.Context, []byte) (string, error), direct ipc.DirectIPCHandler) {
	b.options.Router, b.options.Direct = router, direct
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
	b.commands.SetPolicy(copyPolicy(slot.current.Load().Policy))
	c.DesktopIPC, slot.bindings, b.policy = b, b, slot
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
func (b *Bindings) execute(ctx context.Context, r core.InvokeRequest, envelope bool) (out ipc.ResponseEntry) {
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
	return b.encode(response, envelope)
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
}

type document struct {
	view                    commandView
	window, origin, command string
	current                 func() bool
	ctx                     context.Context
	envelope                bool
}

func bindingDocument(v commandView, r port.InvokeRequest) document {
	return document{v, ipc.NativeWindowLabelFromContext(r.Context), ipc.OriginFromContext(r.Context), r.Command, r.Sender.IsCurrent, r.Context, false}
}

// live says that the page is still there. Its view can be in another window by now.
func (d document) live() bool {
	return d.ctx.Err() == nil && d.view.IsRegistered() && (d.current == nil || d.current())
}

// mayRun is for the time before a command: the permission is for this window.
func (d document) mayRun() bool { return d.live() && d.view.WindowLabel() == d.window }

func (b *Bindings) dispatch(d document, req core.InvokeRequest, done func(ipc.ResponseEntry), cancelled func()) {
	req.Args = slices.Clone(req.Args)
	b.start(d, req.Cmd, func() ipc.ResponseEntry { return b.execute(d.ctx, req, d.envelope) }, done, cancelled)
}

// start calls run on the goroutine or thread that the options have for the command.
func (b *Bindings) start(d document, command string, run func() ipc.ResponseEntry, done func(ipc.ResponseEntry), cancelled func()) {
	guarded := func() {
		if !d.mayRun() {
			cancelled()
			return
		}
		out := run()
		if d.live() {
			done(out)
		} else {
			cancelled()
		}
	}
	if b.options.Async != nil && b.options.Async(ipc.CanonicalCommand(command)) {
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

// movesWindow says whether the command is for the mouse button that is down on a drag region. As in v0.5.0, the policy
// of the runtime decides about it if there is one, and the router is not asked as well.
func movesWindow(command string) bool {
	switch command {
	case "plugin:window|start_dragging", "plugin:window|toggle_maximize", "plugin:window|internal_toggle_maximize":
		return true
	}
	return false
}

// Invoke gives a request to the application's handler. next is for a command that a plugin of the port has as well. That
// goes first for window.__TAURI_INTERNALS__, and the application's own plugin for the bridge of Gouri. Both ways the
// handler sees the request before, as in v0.5.0, so that a function in front of the router can refuse it.
func (b *Bindings) Invoke(w *tauri.Webview, r port.InvokeRequest, resolver port.InvokeResolver, next func(args []byte) bool) bool {
	if r.Command == port.FetchChannelCommand {
		return false
	}
	pluginName, isPlugin := "", false
	if raw, ok := strings.CutPrefix(r.Command, "plugin:"); ok {
		isPlugin = true
		pluginName, _, _ = strings.Cut(raw, "|")
		if b.options.Direct == nil && b.options.Router == nil && !b.commands.Has(r.Command) {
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
	id := headers[ipc.HeaderIPCReqID]
	envelope := id != ""
	if !envelope {
		id = strconv.FormatUint(uint64(r.Callback), 10)
	}
	d := bindingDocument(w, r)
	d.envelope = envelope
	wrapped := envelope && headers["X-Gouri-Args"] == "json"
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
		args = json.RawMessage(port.InvokeBody{Kind: port.InvokeBodyRaw, Raw: args}.IntoJSON())
	}
	reply := func(entry ipc.ResponseEntry) {
		if !envelope {
			if !entry.OK {
				_ = resolver.Reject(string(entry.Data))
			} else if entry.IsBinary {
				_ = resolver.Resolve(port.NewInvokeResponseBodyRaw(slices.Clone(entry.Data)))
			} else {
				_ = resolver.Resolve(port.NewInvokeResponseBodyJSON(string(entry.Data)))
			}
			return
		}
		if token, ok := b.responses.put(d, entry); ok {
			_ = resolver.ResolveAny(map[string]string{"id": id, "token": token})
			return
		}
		data, err := envelopeBytes(id, entry)
		if err != nil {
			_ = resolver.Reject(err.Error())
			return
		}
		_ = resolver.Resolve(port.NewInvokeResponseBodyJSON(string(data)))
	}
	finish := func(entry ipc.ResponseEntry) {
		if !envelope {
			entry = openEnvelope(entry)
		}
		// The words of tauri. The bridge of Gouri gets ERR_UNKNOWN_COMMAND, as pkg/ipc documents.
		if !own && isPlugin && unknown(entry) {
			_ = resolver.Reject("plugin " + pluginName + " not found")
			return
		}
		reply(entry)
	}
	gone := func() {
		// The next document does not see it, but the system waits for an answer to its request.
		_ = resolver.Reject("the page that sent the request is gone, or it moved before the command ran")
	}
	// native has the port carry out the command, or calls missing if it does not know it.
	native := func(args []byte, missing func()) {
		if d.view.RunOnMainThread(func() {
			defer func() {
				if recover() != nil {
					_ = resolver.Reject("Command handler panicked")
				}
			}()
			if !d.mayRun() {
				gone()
			} else if !next(args) {
				missing()
			}
		}) != nil {
			gone()
		}
	}
	req := core.InvokeRequest{ID: id, Cmd: r.Command, Args: slices.Clone(args)}
	run := func() {
		if next == nil {
			b.dispatch(d, req, finish, gone)
			return
		}
		asked, command := d, (*ipc.NativeCommand)(nil)
		asked.ctx, command = ipc.WithNativeCommand(d.ctx, r.Command, !own)
		b.dispatch(asked, req, func(entry ipc.ResponseEntry) {
			args, left := command.Left()
			if e := openEnvelope(entry); !left || !e.OK {
				if !e.OK && strings.HasPrefix(string(e.Data), ipc.ErrCodePermissionDenied) {
					b.policy.Refused(d.window, w.Label(), r.Sender.URL, r.Command, string(e.Data))
				}
				finish(entry)
				return
			}
			if sameJSON(args, req.Args) {
				args = nil // the port reads the body as the page sent it
			}
			native(args, func() {
				b.start(d, r.Command, func() ipc.ResponseEntry { return b.encode(command.Run(), envelope) }, finish, gone)
			})
		}, gone)
	}
	switch {
	case envelope && b.secondRoad(d, id, func(entry ipc.ResponseEntry) {
		if next != nil && unknown(openEnvelope(entry)) {
			run() // the first road ends at the router
		} else {
			finish(entry)
		}
	}, gone):
	case next != nil && movesWindow(r.Command):
		native(nil, func() { b.dispatch(d, req, finish, gone) })
	default:
		run()
	}
	return true
}

func unknown(e ipc.ResponseEntry) bool {
	return !e.OK && strings.HasPrefix(string(e.Data), ipc.ErrCodeUnknownCommand+":")
}

// sameJSON says whether a handler of the application left the arguments as they were. The envelope of WithRouter can
// write them in another way.
func sameJSON(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	var x, y any
	read := func(data []byte, v *any) bool {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		return len(data) == 0 || dec.Decode(v) == nil
	}
	return read(a, &x) && read(b, &y) && reflect.DeepEqual(x, y)
}

// secondRoad answers a message that repeats a direct request which still runs, with the result of that. The engine
// breaks off the requests of a page when a navigation begins, also one that becomes a download, and the bridge then
// sends the message. The command can take any time, and this is the main thread, so nothing waits here.
func (b *Bindings) secondRoad(d document, id string, done func(ipc.ResponseEntry), gone func()) bool {
	if !b.inflight.HasActive() {
		return false
	}
	call, claimed := b.inflight.Claim(d.window, id, d.command, d.origin)
	if !claimed {
		return false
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
