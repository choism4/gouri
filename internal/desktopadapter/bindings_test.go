package desktopadapter

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestResolveImageAfterNavigation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	v := channelDocument{doc: document{ctx: ctx}}
	if _, err := v.ResolveCommandImage(image.JsImage{Kind: image.JsImageResource, Resource: 7}); !errors.Is(err, ErrWindowClosed) {
		t.Fatalf("image on a retired document: %v", err)
	}
	if _, err := v.CommandWindow(); !errors.Is(err, ErrWindowClosed) {
		t.Fatalf("window on a retired document: %v", err)
	}
}

type boundView struct {
	*policyView
	run func(func()) error
}

func (v *boundView) RunOnMainThread(f func()) error {
	if v.run != nil {
		return v.run(f)
	}
	f()
	return nil
}

func (v *boundView) OnMainThread(work, lost func()) error {
	err := v.RunOnMainThread(work)
	if err != nil {
		lost()
	}
	return err
}

type bindingFixture struct {
	*Bindings
	p   port.Protocol
	v   *boundView
	req port.InvokeRequest
	d   document
	// The page of the requests, and its value. held says that the last request had to wait for one.
	docs  *port.Documents
	value string
	held  bool
}

// openDocument lets sender announce a value, as the key script does.
func openDocument(sender port.CommittedSender, gtk bool) (*port.Documents, string) {
	d, value := port.NewDocuments(sender.Label), strings.Repeat("a", 32)
	d.WebKitGTK = gtk
	d.Announce(sender, d.Prefix()+value+":"+sender.URL)
	return d, value
}
func (f *bindingFixture) open() { f.docs, f.value = openDocument(f.req.Sender, false) }

func fixture8(t testing.TB, o BindingOptions) *bindingFixture {
	t.Helper()
	p, v, r := policyFixture(t, IPCOptions{Policy: allowPolicy("read")}, "read")
	view := &boundView{policyView: v}
	p.Lookup = func(string) port.ProtocolView { return view }
	b := NewBindings(o)
	c := &tauri.Context{Authority: p.Authority, DocumentPolicy: p.Policy}
	if _, err := b.Connect(nil, c, Application{}); err != nil {
		t.Fatal(err)
	}
	a, _ := p.Authorize(view, r)
	checked, _, ok := a.For(view)
	if !ok {
		t.Fatal("not authorized")
	}
	f := &bindingFixture{Bindings: b, p: p, v: view, req: r, d: bindingDocument(view, checked)}
	f.p.Documents = func(port.ProtocolView) *port.Documents { return f.docs }
	f.open()
	return f
}

func (f *bindingFixture) request(t *testing.T, method, path string) http.Response[[]byte] {
	return f.requestBody(t, method, path, nil)
}
func (f *bindingFixture) requestBody(t testing.TB, method, path string, body []byte) http.Response[[]byte] {
	t.Helper()
	builder := http.NewRequestBuilder().Method(method).URI(appBaseURL + path).Extension(f.req.Sender) // the extension does not count
	if f.value != "" {
		builder.Header(port.DocumentHeader, f.value)
	}
	if f.req.URL != nil {
		builder.Header("Origin", ipc.OriginFromURL(f.req.URL.String()))
	}
	if f.req.InvokeKey != "" {
		builder.Header("Tauri-Invoke-Key", f.req.InvokeKey)
	}
	r, e := http.BuildRequest(builder, body)
	if e != nil {
		t.Fatal(e)
	}
	got := make(chan http.Response[[]byte], 1)
	f.Scheme(f.p, func(string, http.Request[[]byte], func(http.Response[[]byte])) { t.Error("IPC reached assets") })(f.v.label, r, func(reply http.Response[[]byte]) { got <- reply })
	if f.held = len(got) == 0; f.held {
		f.docs.Close()
	}
	select {
	case res := <-got:
		return res
	case <-time.After(time.Second):
		t.Fatal("missing response")
		panic("unreachable")
	}
}

func TestAdapterReceipt(t *testing.T) {
	for _, name := range []string{"owner", "replacement", "window", "another view", "old generation", "no document", "stale", "old context", "origin", "policy", "port", "key", "child", "missing origin", "foreign", "no view", "replay", "head", "options", "method", "corrupt"} {
		t.Run(name, func(t *testing.T) {
			f := fixture8(t, BindingOptions{})
			ctx, cancel := context.WithCancel(f.d.ctx)
			defer cancel()
			f.d.ctx = ctx
			oldLive := true
			f.d.current = func() bool { return oldLive }
			data := []byte("sealed")
			token, ok := f.responses.put(f.d, ipc.ResponseEntry{Data: data, OK: true, IsBinary: true})
			if !ok {
				t.Fatal("store")
			}
			data[0] = 'x'
			path := "__ipc_res__/" + token
			method := "GET"
			want := 403
			switch name {
			case "owner":
				want = 200
			case "replacement":
				copy := *f.v
				f.p.Lookup = func(string) port.ProtocolView { return &copy }
			case "window":
				f.v.window = "two"
			case "another view":
				f.v = &boundView{policyView: &policyView{window: "two", label: "two"}}
				f.req.Sender.Label = "two"
				f.open()
				f.p.Lookup = func(string) port.ProtocolView { return f.v }
			case "old generation":
				oldLive = false
			case "no document":
				f.value = ""
				want = 412
			case "stale": // the first commit belongs to the document itself
				f.docs.Commit(f.req.URL)
				f.docs.Commit(f.req.URL)
				want = 412
			case "old context":
				cancel()
				waitReleased(t, f.responses)
				want = 404
			case "origin":
				f.req.URL, _ = url.Parse("http://localhost:8123/")
				f.req.Sender.URL = f.req.URL.String()
				f.open()
			case "policy":
				f.p.Policy.(*policySlot).current.Load().Policy.DefaultDeny = true
				f.p.Policy.(*policySlot).current.Load().Policy.Rules = nil
			case "port":
				f.p.Authority = nil
			case "key":
				f.req.InvokeKey = ""
				want = 412
			case "child":
				f.req.Sender.MainFrame = false
				f.open()
				want = 412
			case "missing origin":
				f.req.URL = nil
			case "foreign":
				f.req.URL, _ = url.Parse("https://example.org/")
			case "no view":
				f.p.Lookup = func(string) port.ProtocolView { return nil }
			case "replay":
				f.request(t, method, path)
				want = 404
			case "head":
				method = "HEAD"
				want = 200
			case "options":
				method = "OPTIONS"
				want = 204
			case "method":
				method = "DELETE"
				want = 405
			case "corrupt":
				path += "%2F"
				want = 400
			}
			got := f.request(t, method, path)
			if int(got.Status.Uint16()) != want {
				t.Fatalf("status %d want %d", got.Status.Uint16(), want)
			}
			if f.held != (name == "child") {
				t.Fatal("waited for a document")
			}
			if (name == "owner") != (string(got.Body) == "sealed") {
				t.Fatal("incorrect body")
			}
			if (f.responses.lookup(token) == nil) != (name == "owner" || name == "replay" || name == "head" || name == "old context") {
				t.Fatal("incorrect consumption")
			}
		})
	}
}

func TestAdapterQueueLimits(t *testing.T) {
	now := time.Unix(0, 0)
	f := fixture8(t, BindingOptions{Store: ipc.ResponseStoreConfig{MaxEntries: 2, MaxBytes: 8, Threshold: 2, TTL: time.Second, Now: func() time.Time { return now }}})
	q := f.responses
	put := func(s string, ok bool) string {
		t.Helper()
		tok, stored := q.put(f.d, ipc.ResponseEntry{OK: true, Data: []byte(s)})
		if stored != ok {
			t.Fatalf("length %d", len(s))
		}
		return tok
	}
	put("12", false)
	a := put("123", true)
	b := put("12345", true)
	if q.store.TotalBytes() != 8 || q.lookup(a) == nil {
		t.Fatal("exact byte limit")
	}
	put("123456789", false)
	if q.lookup(a) == nil {
		t.Fatal("oversize evicted a live response")
	}
	c := put("123", true)
	if q.lookup(a) != nil || q.lookup(b) == nil {
		t.Fatal("FIFO")
	}
	now = now.Add(time.Second)
	if q.lookup(c) == nil {
		t.Fatal("expired at TTL")
	}
	now = now.Add(time.Nanosecond)
	if q.lookup(c) != nil || q.fifo.Len() != 0 {
		t.Fatal("expired metadata")
	}
	put("12345678", true)
	d := put("123", true)
	if q.fifo.Len() != 1 || q.lookup(d) == nil {
		t.Fatal("byte pressure")
	}
	f.d.current = nil
	put("123", false)
	f.d.current = func() bool { return false }
	put("123", false)
	f.d.current = func() bool { return true }
	f.d.origin = "file://"
	put("123", false)
}

func TestAdapterDefaultStore(t *testing.T) {
	now := time.Unix(0, 0)
	f := fixture8(t, BindingOptions{Store: ipc.ResponseStoreConfig{Now: func() time.Time { return now }}})
	q := f.responses
	entry := ipc.ResponseEntry{Data: make([]byte, 16*1024)}
	if _, ok := q.put(f.d, entry); ok {
		t.Fatal("threshold")
	}
	entry.Data = append(entry.Data, 0)
	first, ok := q.put(f.d, entry)
	if !ok {
		t.Fatal("threshold + 1")
	}
	for range 511 {
		if _, ok = q.put(f.d, ipc.ResponseEntry{IsBinary: true, Data: []byte{0}}); !ok {
			t.Fatal("binary")
		}
	}
	if q.lookup(first) == nil {
		t.Fatal("before count limit")
	}
	last, _ := q.put(f.d, entry)
	if q.lookup(first) != nil || len(q.index) != 512 {
		t.Fatal("count limit")
	}
	now = now.Add(30 * time.Second)
	if q.lookup(last) == nil {
		t.Fatal("TTL boundary")
	}
	now = now.Add(time.Nanosecond)
	if q.lookup(last) != nil {
		t.Fatal("stale")
	}
}

func TestAdapterSingleConsumer(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	q := f.responses
	token, _ := q.put(f.d, ipc.ResponseEntry{IsBinary: true, OK: true, Data: []byte("answer")})
	el := q.lookup(token)
	var count atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if q.read(el, f.d, "GET", nil).Status.Uint16() == 200 {
				count.Add(1)
			}
		})
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal(count.Load())
	}
}

type bindingExample struct{}

func (bindingExample) Read(x string) string { return x + "!" }

func TestAdapterBindings(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	if err := f.BindStruct(bindingExample{}); err != nil {
		t.Fatal(err)
	}
	req := core.InvokeRequest{ID: "q", Cmd: "read", Args: json.RawMessage(`["ok"]`)}
	first := f.execute(f.d, req)
	if !first.OK || string(first.Data) != `"ok!"` {
		t.Fatal(string(first.Data))
	}
	f.Bind("read", func(context.Context, json.RawMessage) (any, error) { panic("probe") })
	got := f.request(t, "POST", "__ipc__/read")
	if !strings.Contains(string(got.Body), ipc.ErrCodeHandlerPanic) {
		t.Fatal("panic lost")
	}
	f.Bind("read", func(c context.Context, args json.RawMessage) (any, error) {
		if ipc.NativeWindowLabelFromContext(c) != "main" || string(args) != "123" {
			return nil, errors.New("bad identity or arguments")
		}
		if _, ok := ipc.HeaderFromContext(c, "Tauri-Invoke-Key"); ok {
			return nil, errors.New("private header")
		}
		if _, ok := ipc.HeaderFromContext(c, port.DocumentHeader); ok {
			return nil, errors.New("value of the document")
		}
		return ipc.NewRawBinary([]byte{1, 2, 3}, ""), nil
	})
	got = f.requestBody(t, "POST", "__ipc__/read?w=foreign&a=999", []byte("123"))
	if string(got.Body) != "\x01\x02\x03" {
		t.Fatal("binary")
	}
	for _, name := range []string{"absent", "key", "frame", "policy"} {
		f := fixture8(t, BindingOptions{Direct: func(context.Context, core.InvokeRequest) core.InvokeResponse {
			t.Error("unexpected handler")
			return core.InvokeResponse{}
		}})
		switch name {
		case "absent":
			f.req.URL = nil
		case "key":
			f.req.InvokeKey = ""
		case "frame":
			f.req.Sender.MainFrame = false
			f.open()
		case "policy":
			f.p.Policy.(*policySlot).current.Load().Policy = &ipc.IPCPolicy{DefaultDeny: true}
		}
		got = f.request(t, "POST", "__ipc__/read")
		if name == "policy" {
			if got.Status.Uint16() != 200 || !strings.HasPrefix(string(got.Body), ipc.ErrCodePermissionDenied+": ") {
				t.Fatal("policy text")
			}
		} else if name == "frame" {
			if got.Status.Uint16() != 412 || !f.held {
				t.Fatal("frame denial")
			}
		} else if want := map[string]uint16{"absent": 403, "key": 412}[name]; got.Status.Uint16() != want {
			t.Fatal(name)
		}
	}
}

func TestAdapterCommandSchedule(t *testing.T) {
	for _, mode := range []string{"sync", "async", "cancel before", "cancel during", "navigate", "closed"} {
		f := fixture8(t, BindingOptions{Async: func(string, bool) bool { return mode == "async" }})
		ctx, cancel := context.WithCancel(f.d.ctx)
		f.d.ctx = ctx
		count := 0
		called := make(chan bool, 1)
		replies := make(chan bool, 1)
		f.v.run = func(fn func()) error {
			count++
			if mode == "cancel before" {
				cancel()
			}
			if mode == "closed" {
				return errors.New("closed")
			}
			fn()
			return nil
		}
		active := true
		f.d.current = func() bool { return active }
		f.Bind("read", func(context.Context, json.RawMessage) (any, error) {
			called <- true
			if mode == "cancel during" {
				cancel()
			}
			if mode == "navigate" {
				active = false
			}
			return "x", nil
		})
		f.dispatchOwned(f.d, core.InvokeRequest{Cmd: "read"}, func(e ipc.ResponseEntry) { replies <- e.OK }, func() {})
		if mode == "async" {
			select {
			case ok := <-replies:
				if !ok || count != 0 {
					t.Fatal("async")
				}
			case <-time.After(time.Second):
				t.Fatal("not delivered")
			}
		} else {
			if count != 1 || (len(called) == 0) != (mode == "closed" || mode == "cancel before") || (len(replies) == 1) != (mode == "sync" || mode == "closed") {
				t.Fatal(mode)
			}
		}
		cancel()
	}
}

func TestAdapterLegacyRouter(t *testing.T) {
	for _, capture := range []bool{false, true} {
		f := fixture8(t, BindingOptions{Router: func(c context.Context, raw []byte) (string, error) {
			var r core.InvokeRequest
			if err := json.Unmarshal(raw, &r); err != nil {
				t.Fatal(err)
			}
			if !capture {
				c = context.Background()
			}
			return ipc.FormatResolveJSContext(c, core.NewInvokeResponse(r.ID, r.Args))
		}})
		got := f.requestBody(t, "POST", "__ipc__/read?id=5", []byte("123"))
		if capture && string(got.Body) != "123" || !capture && string(got.Body) != `{"id":"5","ok":true,"data":123}` {
			t.Fatal(string(got.Body))
		}
	}
}

func TestAdapterReceiptAtTake(t *testing.T) {
	for _, name := range []string{"view", "reparented", "context", "registration", "generation", "changed origin", "command", "stale receipt"} {
		t.Run(name, func(t *testing.T) {
			f := fixture8(t, BindingOptions{})
			q := f.responses
			token, _ := q.put(f.d, ipc.ResponseEntry{OK: true, IsBinary: true, Data: []byte("test")})
			el := q.lookup(token)
			now := f.d
			switch name {
			case "view":
				copy := *f.v
				now.view = &copy
			case "reparented":
				now.window = "moved"
			case "context":
				ctx, cancel := context.WithCancel(now.ctx)
				cancel()
				now.ctx = ctx
			case "registration":
				f.v.closed = true
			case "command":
				now.command = "other"
			case "changed origin":
				now.origin = "https://different.example"
			case "generation":
				now.current = func() bool { return false }
			case "stale receipt":
				if q.read(el, now, "GET", nil).Status.Uint16() != 200 {
					t.Fatal("first read")
				}
			}
			got := q.read(el, now, "GET", nil)
			if name == "stale receipt" {
				if got.Status.Uint16() != 404 || string(got.Body) != "ipc response not found" {
					t.Fatal("stale receipt")
				}
			} else if got.Status.Uint16() != 403 || q.lookup(token) == nil {
				t.Fatal("invalid lease")
			}
		})
	}
}

func TestAdapterRouteLabels(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	token, _ := f.responses.put(f.d, ipc.ResponseEntry{OK: true, IsBinary: true, Data: []byte("test")})
	h := f.Scheme(f.p, nil)
	for _, mode := range []string{"other label", "duplicate", "missing policy", "unknown sender", "wrong verb", "wrong header", "method"} {
		b := http.NewRequestBuilder().URI(appBaseURL+"__ipc_res__/"+token).Header("Tauri-Invoke-Key", f.p.InvokeKey).Header("Origin", f.d.origin)
		label := f.v.label
		b.Extension(f.req.Sender)
		if mode != "unknown sender" {
			b.Header(port.DocumentHeader, f.value)
		}
		switch mode {
		case "other label":
			label = "other"
		case "duplicate":
			b.Header("Origin", f.d.origin)
		case "missing policy":
			p := f.p
			p.Policy = nil
			h = f.Scheme(p, nil)
		case "wrong verb":
			b.Method("DELETE").Header("X-Gouri-Response-Method", "GET")
		case "wrong header":
			b.Method("POST").Header("X-Gouri-Response-Method", "HEAD")
		case "method":
			b.Method("POST")
		}
		req, e := http.BuildRequest(b, []byte(nil))
		if e != nil {
			t.Fatal(e)
		}
		var code uint16
		h(label, req, func(res http.Response[[]byte]) { code = res.Status.Uint16() })
		if code < 400 || f.responses.lookup(token) == nil {
			t.Fatal(mode, code)
		}
		h = f.Scheme(f.p, nil)
	}
}

func TestAdapterDirectRaw(t *testing.T) {
	f := fixture8(t, BindingOptions{Direct: ipc.NewDirectIPCHandlerFromRaw(func(c context.Context, cmd string, a json.RawMessage) ipc.RawIPCResponse {
		if ipc.WindowLabelFromContext(c) != "main" || cmd != "read" || string(a) != "1" {
			t.Fatal("bad command")
		}
		return ipc.RawIPCResponse{Data: []byte{1, 0, 2}, OK: true, IsBinary: true}
	})})
	f.Bind("read", func(context.Context, json.RawMessage) (any, error) { t.Fatal("wrong precedence"); return nil, nil })
	got := f.requestBody(t, "POST", "__ipc__/read", []byte("1"))
	if string(got.Body) != "\x01\x00\x02" {
		t.Fatal("raw response")
	}
}

func TestAdapterOutOfOrder(t *testing.T) {
	for _, method := range []string{"GET", "HEAD"} {
		f := fixture8(t, BindingOptions{})
		q := f.responses
		e := ipc.ResponseEntry{IsBinary: true, OK: true, Data: []byte{1}}
		first, _ := q.put(f.d, e)
		last, _ := q.put(f.d, e)
		if q.read(q.lookup(last), f.d, method, nil).Status.Uint16() != 200 || q.lookup(first) == nil || q.lookup(last) != nil {
			t.Fatal(method)
		}
		// The command began in one window and ends in another: the page there reads its reply.
		f.v.window = "two"
		moved, ok := q.put(f.d, e)
		now := f.d
		now.window = "two"
		if !ok || q.read(q.lookup(moved), f.d, method, nil).Status.Uint16() != 403 || q.read(q.lookup(moved), now, method, nil).Status.Uint16() != 200 {
			t.Fatal("moved view")
		}
		if q.read(q.lookup(first), now, method, nil).Status.Uint16() != 403 {
			t.Fatal("a reply of the window before")
		}
	}
}

func TestAdapterLegacyBinary(t *testing.T) {
	f := fixture8(t, BindingOptions{Store: ipc.ResponseStoreConfig{Threshold: 64}})
	for _, n := range []int{48, 49} {
		f.Bind("read", func(context.Context, json.RawMessage) (any, error) { return ipc.BinaryResponse(make([]byte, n)), nil })
		for _, env := range []bool{false, true} {
			d := f.d
			d.envelope = env
			e := f.execute(d, core.InvokeRequest{Cmd: "read"})
			if !e.OK || e.IsBinary != (!env || n > 48) {
				t.Fatal(n, env)
			}
		}
	}
}

func TestAdapterAmbiguousEndpoint(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	token, _ := f.responses.put(f.d, ipc.ResponseEntry{IsBinary: true, OK: true, Data: []byte("one")})
	b := http.NewRequestBuilder().URI("gouri://__ipc__/__ipc_res__/"+token).Header(port.DocumentHeader, f.value).Header("Origin", f.d.origin).Header("Tauri-Invoke-Key", f.req.InvokeKey)
	r, err := http.BuildRequest(b, []byte(nil))
	if err != nil {
		t.Fatal(err)
	}
	var code uint16
	f.Scheme(f.p, nil)(f.v.label, r, func(res http.Response[[]byte]) { code = res.Status.Uint16() })
	if code != 400 || f.responses.lookup(token) == nil {
		t.Fatal(code)
	}
}

func TestAdapterDirectCancellation(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.p.Policy.(*policySlot).current.Load().DocumentContext = func(string, string) context.Context { return ctx }
	f.Bind("read", func(context.Context, json.RawMessage) (any, error) { cancel(); return "late", nil })
	got := f.request(t, "POST", "__ipc__/read")
	if got.Status.Uint16() != 403 || len(got.Body) != 0 {
		t.Fatal("cancelled load")
	}
}

// The two live checks can observe different parents if a reparent happens
// between them. The two captured identities must agree independently.
func TestAdapterReceiptReparentBetweenChecks(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	q := f.responses
	move := false
	f.d.current = func() bool {
		if move {
			f.v.window = "next"
		}
		return true
	}
	token, _ := q.put(f.d, ipc.ResponseEntry{OK: true, IsBinary: true, Data: []byte("one")})
	move = true
	now := f.d
	now.window = "next"
	if q.read(q.lookup(token), now, "GET", nil).Status.Uint16() != 403 || q.lookup(token) == nil {
		t.Fatal("mixed window snapshots")
	}
}

// Simulate an index replacement between lookup and take without relying
// on the token generator ever returning a particular value.
func TestAdapterReceiptIndexReplacement(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	q := f.responses
	token, _ := q.put(f.d, ipc.ResponseEntry{OK: true, IsBinary: true, Data: []byte("one")})
	old := q.lookup(token)
	q.remove(old)
	q.index[token] = q.fifo.PushBack(old.Value)
	if q.read(old, f.d, "GET", nil).Status.Uint16() != 404 || q.lookup(token) == nil || q.store.Len() != 1 {
		t.Fatal("replaced receipt")
	}
}

// Do not call lookup here. It would itself trigger expiry.
func waitReleased(t *testing.T, q *responseQueue) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		q.mu.Lock()
		done := q.fifo.Len() == 0 && len(q.index) == 0 && q.store.TotalBytes() == 0
		q.mu.Unlock()
		if done {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("a dead receipt stayed in memory")
}
func TestAdapterReceiptExpiresWhileIdle(t *testing.T) {
	f := fixture8(t, BindingOptions{Store: ipc.ResponseStoreConfig{TTL: 10 * time.Millisecond}})
	if _, ok := f.responses.put(f.d, ipc.ResponseEntry{IsBinary: true, Data: []byte("receipt")}); !ok {
		t.Fatal("not stored")
	}
	waitReleased(t, f.responses)
}
func TestAdapterDirectErrors(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	// OPTIONS preflight must list only the headers the injected script sends, never "*".
	opt := f.request(t, "OPTIONS", "__ipc__/read")
	if opt.Status.Uint16() != 204 {
		t.Fatalf("OPTIONS: status %d want 204", opt.Status.Uint16())
	}
	allowHdr, ok := opt.Headers.GetStr("access-control-allow-headers")
	if !ok || strings.Contains(string(allowHdr.Bytes()), "*") {
		t.Fatalf("OPTIONS Access-Control-Allow-Headers=%q (present=%v), must not be empty or wildcard", string(allowHdr.Bytes()), ok)
	}
	for _, want := range []string{"Tauri-Invoke-Key", "X-Gouri-Response-Method", "X-Gouri-Args", "X-Gouri-Req-Id", "Content-Type"} {
		if !strings.Contains(string(allowHdr.Bytes()), want) {
			t.Errorf("OPTIONS Access-Control-Allow-Headers=%q missing %q", string(allowHdr.Bytes()), want)
		}
	}
	// Non-POST methods (including GET and DELETE) are refused with 405 and no wildcard CORS.
	for _, method := range []string{"GET", "HEAD", "DELETE"} {
		r := f.request(t, method, "__ipc__/read?a=1")
		if r.Status.Uint16() != 405 {
			t.Errorf("%s: status %d want 405", method, r.Status.Uint16())
		}
		if v, ok := r.Headers.GetStr("access-control-allow-origin"); ok && string(v.Bytes()) == "*" {
			t.Errorf("%s: unexpected wildcard CORS header", method)
		}
	}
	r := f.request(t, "POST", "__ipc__/a%2Fb")
	if r.Status.Uint16() != 200 || !strings.Contains(string(r.Body), ipc.ErrCodeInvalidArgs) {
		t.Errorf("encoded slash: status %d body %q", r.Status.Uint16(), r.Body)
	}
	f.p.Authority = nil
	if got := f.request(t, "POST", "__ipc__/read"); string(got.Body) != "Command read not allowed by ACL" {
		t.Fatal("missing denial")
	}
	f.req.InvokeKey = ""
	got := f.request(t, "POST", "__ipc__/read")
	if got.Status.Uint16() != 412 {
		t.Fatalf("status %d want 412", got.Status.Uint16())
	}
	if v, ok := got.Headers.GetStr("access-control-allow-origin"); ok && string(v.Bytes()) == "*" {
		t.Fatal("refusal must not emit wildcard CORS")
	}
	if v, ok := got.Headers.GetStr("vary"); !ok || string(v.Bytes()) != "Origin" {
		t.Fatal("refusal must carry Vary: Origin")
	}
}
func TestAdapterAsyncAlias(t *testing.T) {
	for _, names := range [][2]string{{"plugin:fs|read_file", "plugin:fs|readFile"}, {"plugin:fs|readFile", "plugin:fs|read_file"}} {
		f := fixture8(t, BindingOptions{Async: func(cmd string, _ bool) bool { return cmd == ipc.CanonicalCommand(names[0]) }, Direct: func(context.Context, core.InvokeRequest) core.InvokeResponse { return core.InvokeResponse{OK: true} }})
		f.v.run = func(func()) error { t.Error("alias used owner thread"); return errors.New("unexpected") }
		done := make(chan bool, 1)
		f.dispatchOwned(f.d, core.InvokeRequest{Cmd: names[1]}, func(e ipc.ResponseEntry) { done <- e.OK }, func() { done <- false })
		select {
		case ok := <-done:
			if !ok {
				t.Fatal("no response")
			}
		case <-time.After(time.Second):
			t.Fatal("timeout")
		}
	}
}

func TestAdapterDiscardStaleBeforeEviction(t *testing.T) {
	f := fixture8(t, BindingOptions{Store: ipc.ResponseStoreConfig{MaxEntries: 2}})
	store := func(d document) string {
		token, ok := f.responses.put(d, ipc.ResponseEntry{IsBinary: true, Data: []byte("data")})
		if !ok {
			t.Fatal("not stored")
		}
		return token
	}
	oldest := store(f.d)
	obsolete := f.d
	alive := true
	obsolete.current = func() bool { return alive }
	dead := store(obsolete)
	alive = false
	newest := store(f.d)
	if f.responses.lookup(dead) != nil || f.responses.lookup(oldest) == nil || f.responses.lookup(newest) == nil {
		t.Fatal("dead receipt displaced a live response")
	}
}

func TestAdapterDocumentEnd(t *testing.T) {
	one, two := new(tauri.Webview), new(tauri.Webview) // the same label, one after the other
	f := fixture8(t, BindingOptions{})
	q := f.responses
	put := func() string {
		token, ok := q.put(f.d, ipc.ResponseEntry{IsBinary: true, OK: true, Data: []byte("data")})
		if !ok {
			t.Fatal("not stored")
		}
		return token
	}
	first, second := put(), put()
	for token, view := range map[string]*tauri.Webview{first: one, second: two} {
		el := q.lookup(token)
		r := el.Value.(receipt)
		r.doc.view = view
		el.Value = r
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.handoffs.Store(one, &handoff{key: "first"})
	f.inflight.Begin("first", "req_1", "read", f.d.origin, cancel)
	f.DocumentEnd(one)
	if f.inflight.HasActive() || ctx.Err() == nil {
		t.Error("the direct call survived the document")
	}
	if q.index[first] != nil || q.index[second] == nil || q.store.Len() != 1 || q.store.TotalBytes() != 4 {
		t.Error("the end of a document drops the wrong replies, or keeps their data")
	}
	// The document ends while its reply is being stored, after DocumentEnd has looked.
	q = newResponseQueue(ipc.ResponseStoreConfig{})
	calls := 0
	f.d.current = func() bool { calls++; return calls == 1 }
	if _, ok := q.put(f.d, ipc.ResponseEntry{IsBinary: true, OK: true, Data: []byte("data")}); ok || q.store.Len() != 0 || len(q.index) != 0 {
		t.Error("a reply is stored for a document that is gone")
	}
}

// The permission is for the window that the view was in. A command that still waits for its turn does not run
// when the view is in another one by then.
func TestAdapterMovedBeforeTheCommand(t *testing.T) {
	calls := 0
	f := fixture8(t, BindingOptions{Direct: func(context.Context, core.InvokeRequest) core.InvokeResponse {
		calls++
		return core.InvokeResponse{OK: true}
	}})
	f.v.run = func(command func()) error { f.v.window = "two"; command(); return nil }
	if got := f.request(t, "POST", "__ipc__/read"); got.Status.Uint16() != 403 || calls != 0 {
		t.Fatalf("status %d, %d calls", got.Status.Uint16(), calls)
	}
}

// When the runtime policy and a user-supplied router policy are both installed,
// the scope handed to the command handler is the intersection of both.
func TestAdapterTwoPoliciesIntersect(t *testing.T) {
	runtimePol := &ipc.IPCPolicy{
		DefaultDeny: true,
		ScopedACL:   true,
		Rules: []ipc.CapabilityRule{{
			ID:              "rt",
			Windows:         []string{"main"},
			AllowedCommands: []string{"read"},
			Scopes: []ipc.ScopedCommands{{
				Commands: []string{"read"},
				Scope:    ipc.CommandScope{Allow: []json.RawMessage{json.RawMessage(`{"path":"$HOME/**"}`)}},
			}},
		}},
	}
	router := ipc.NewRouter()
	router.SetPolicy(&ipc.IPCPolicy{
		DefaultDeny: true,
		ScopedACL:   true,
		Rules: []ipc.CapabilityRule{{
			ID:              "router",
			Windows:         []string{"main"},
			AllowedCommands: []string{"read"},
			Scopes: []ipc.ScopedCommands{{
				Commands: []string{"read"},
				Scope:    ipc.CommandScope{Allow: []json.RawMessage{json.RawMessage(`{"path":"$APPDATA/**"}`)}},
			}},
		}},
	})
	var gotScope *ipc.CommandScope
	var gotOK bool
	router.Bind("read", func(ctx context.Context, _ json.RawMessage) (any, error) {
		gotScope, gotOK = ipc.CommandScopeFromContext(ctx)
		return "ok", nil
	})
	f := fixture8(t, BindingOptions{Router: func(ctx context.Context, raw []byte) (string, error) {
		return ipc.FormatResolveJSContext(ctx, router.HandleRaw(ctx, raw))
	}})
	f.p.Policy.(*policySlot).current.Load().Policy = runtimePol
	got := f.requestBody(t, "POST", "__ipc__/read", []byte(`{}`))
	if got.Status.Uint16() != 200 || string(got.Body) != `"ok"` {
		t.Fatalf("status %d body %s", got.Status.Uint16(), got.Body)
	}
	if !gotOK || gotScope == nil || len(gotScope.Allow) != 0 {
		t.Fatalf("expected empty intersected scope (ok=%v), got %+v", gotOK, gotScope)
	}
}

func TestOpenEnvelope(t *testing.T) {
	for _, c := range []struct {
		in   core.InvokeResponse
		want string
		ok   bool
		raw  bool
	}{
		{core.NewInvokeResponse("1", "pong"), `"pong"`, true, false},
		{core.NewInvokeResponse("1", json.RawMessage(`{"n":12345678901234567890}`)), `{"n":12345678901234567890}`, true, false},
		{core.NewInvokeResponse("1", nil), "null", true, false},
		{core.NewInvokeResponse("1", ipc.BinaryResponse([]byte{1, 2})), "\x01\x02", true, true},
		{core.InvokeResponse{ID: "1", Error: "no"}, "no", false, false},
	} {
		js, err := ipc.FormatResolveJS(c.in)
		if err != nil {
			t.Fatal(err)
		}
		entry, ok := ipc.DecodeEvalJSResponse(js, nil)
		if !ok || !entry.IsEnvelope {
			t.Fatalf("%q is no envelope", js)
		}
		if got := openEnvelope(entry); string(got.Data) != c.want || got.OK != c.ok || got.IsBinary != c.raw || got.IsEnvelope {
			t.Errorf("%s becomes %+v %q", entry.Data, got, got.Data)
		}
	}
	if got := openEnvelope(ipc.ResponseEntry{IsEnvelope: true, OK: true, Data: []byte("{")}); got.OK {
		t.Error("a broken envelope is an answer")
	}
	plain := ipc.ResponseEntry{OK: true, Data: []byte(`{"ok":false}`)}
	if got := openEnvelope(plain); string(got.Data) != string(plain.Data) || !got.OK {
		t.Error("an answer that is no envelope was opened")
	}
}

// The message that repeats a broken off direct request comes on the main thread, which must not wait for the command.
func TestAdapterSecondRoadDoesNotWait(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	call := f.beginHandoff(f.d, "slow", func() {})
	answer := make(chan string, 1)
	asked := make(chan bool, 1)
	go func() {
		asked <- f.secondRoad(f.d, "slow", func(e ipc.ResponseEntry) { answer <- string(e.Data) }, func() { answer <- "gone" })
	}()
	select {
	case ok := <-asked:
		if !ok {
			t.Fatal("the message did not find its request")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the message waits for the command")
	}
	if f.secondRoad(f.d, "other", nil, nil) {
		t.Error("a message found the request of another")
	}
	select {
	case got := <-answer:
		t.Fatalf("answered with %q before the command has ended", got)
	default:
	}
	f.inflight.Complete(call, ipc.ResponseEntry{OK: true, Data: []byte("1")})
	if got := <-answer; got != "1" {
		t.Errorf("answered with %q", got)
	}
}

func TestAdapterSecondRoadTwice(t *testing.T) {
	for _, running := range []bool{false, true} {
		f := fixture8(t, BindingOptions{})
		call := f.beginHandoff(f.d, "1", func() {})
		result := ipc.ResponseEntry{OK: true, Data: []byte("1")}
		if !running {
			f.inflight.Complete(call, result)
		}
		first, second := make(chan ipc.ResponseEntry, 1), make(chan ipc.ResponseEntry, 1)
		gone := func() { t.Error("gone") }
		if !f.secondRoad(f.d, "1", func(e ipc.ResponseEntry) { first <- e }, gone) {
			t.Fatal("the first repeat did not find its request")
		}
		if !f.secondRoad(f.d, "1", func(e ipc.ResponseEntry) { second <- e }, gone) {
			t.Fatalf("running %v: the second repeat runs the command again", running)
		}
		if e := <-second; e.OK || !strings.Contains(string(e.Data), "cannot be given again") {
			t.Errorf("running %v: the second repeat got %q", running, e.Data)
		}
		if running {
			f.inflight.Complete(call, result)
		}
		if e := <-first; !e.OK || string(e.Data) != "1" {
			t.Errorf("running %v: the first repeat got %q", running, e.Data)
		}
	}
}

func TestHandoffEndsWithDocument(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	f.inflight = ipc.NewDirectInflightTracker(time.Minute)
	f.Bind("read", func(context.Context, json.RawMessage) (any, error) { return "old", nil })
	if got := f.request(t, "POST", "__ipc__/read?id=req_1"); string(got.Body) != `"old"` {
		t.Fatalf("first reply: %s", got.Body)
	}
	next := f.req.Sender
	next.URL = "gouri://localhost/next"
	u, err := url.Parse(next.URL)
	if err != nil {
		t.Fatal(err)
	}
	f.docs.Commit(u)
	value := strings.Repeat("b", 32)
	f.docs.Announce(next, f.docs.Prefix()+value+":"+next.URL)
	var sender port.CommittedSender
	f.docs.Sender(value, func(s port.CommittedSender) { sender = s })
	if sender.Label == "" {
		t.Fatal("new document missing")
	}
	d := f.d
	d.current = sender.IsCurrent
	if f.secondRoad(d, "req_1", func(ipc.ResponseEntry) {}, func() {}) {
		t.Fatal("new document claimed an earlier document's answer")
	}
}

// The message comes first, and then its request. After that the next document sends calls with the same numbers.
func TestAnOvertakenRequestDoesNotRun(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	f.inflight = ipc.NewDirectInflightTracker(time.Minute)
	runs := 0
	f.Bind("read", func(context.Context, json.RawMessage) (any, error) { runs++; return runs, nil })
	request := func(status uint16) {
		t.Helper()
		if got := f.request(t, "POST", "__ipc__/read?id=req_1"); got.Status.Uint16() != status {
			t.Fatalf("status %d, body %s", got.Status.Uint16(), got.Body)
		}
	}
	message := func(d document) bool {
		return f.secondRoad(d, "req_1", func(ipc.ResponseEntry) {}, func() {})
	}
	live := func() document {
		t.Helper()
		d := f.d
		f.docs.Sender(f.value, func(s port.CommittedSender) { d.current = s.IsCurrent })
		if d.current == nil || !d.live() {
			t.Fatal("document missing")
		}
		return d
	}
	next := func(value string) document {
		t.Helper()
		sender := f.req.Sender
		sender.IsCurrent = nil
		u, err := url.Parse(sender.URL)
		if err != nil {
			t.Fatal(err)
		}
		f.docs.Commit(u)
		f.docs.Announce(sender, f.docs.Prefix()+value+":"+sender.URL)
		f.value = value
		return live()
	}

	old := live()
	if message(old) {
		t.Fatal("the first message does not run the command")
	}
	if message(old) {
		t.Fatal("one message stops another")
	}
	request(403)
	if runs != 0 || f.inflight.HasActive() {
		t.Fatal("the overtaken request ran the command, or is kept")
	}

	// Late messages of the first document, which the system can tell from the next one or not.
	next(strings.Repeat("b", 32))
	lost := old
	lost.current = nil
	for _, d := range []document{old, lost} {
		if message(d) {
			t.Fatal("a call of the next document has started already")
		}
	}
	request(200)
	if message(next(strings.Repeat("c", 32))) {
		t.Fatal("a new message is taken for a repeat")
	}
}

// Requests and messages of the same calls race. Whoever wins, the command runs once.
func TestARepeatRacesWithItsRequest(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	f.inflight = ipc.NewDirectInflightTracker(time.Minute)
	const calls = 500
	var runs [calls]atomic.Int32
	var wait sync.WaitGroup
	for i := range calls {
		id := strconv.Itoa(i)
		wait.Go(func() {
			if call := f.beginHandoff(f.d, id, func() {}); !call.Overtaken() {
				runs[i].Add(1)
				f.inflight.Complete(call, ipc.ResponseEntry{OK: true})
			}
		})
		wait.Go(func() {
			if !f.secondRoad(f.d, id, func(ipc.ResponseEntry) {}, func() {}) {
				runs[i].Add(1)
			}
		})
	}
	wait.Wait()
	for i := range runs {
		if n := runs[i].Load(); n != 1 {
			t.Errorf("call %d ran %d times", i, n)
		}
	}
}

func TestDirectPreflightAllowsDocumentHeader(t *testing.T) {
	f := fixture8(t, BindingOptions{})
	for _, path := range []string{"__ipc__/read", "__ipc_res__/ticket"} {
		r := f.request(t, "OPTIONS", path)
		h, ok := r.Headers.GetStr("access-control-allow-headers")
		if !ok {
			t.Fatal("missing preflight headers")
		}
		found := false
		for _, name := range strings.Split(string(h.Bytes()), ",") {
			if strings.EqualFold(strings.TrimSpace(name), port.DocumentHeader) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s excludes %s: %s", path, port.DocumentHeader, h.Bytes())
		}
	}
}

func TestPublicHeadersPreserveValuesAndRejectDuplicates(t *testing.T) {
	h := http.NewHeaderMap()
	add := func(name, value string) {
		v, err := http.ParseHeaderValueBytes([]byte(value))
		if err != nil {
			t.Fatal(err)
		}
		h.Append(http.MustParseHeaderName(name), v)
	}
	add(port.DocumentHeader, "document")
	add("tauri-invoke-key", "internal")
	add("x-example", "a\x80b")
	headers, ok := publicHeaders(h)
	if !ok || len(headers) != 1 || headers["X-Example"] != "a\x80b" {
		t.Fatalf("public headers: %#v, %v", headers, ok)
	}
	if all, ok := uniqueHeaders(h); !ok || len(all) != 3 {
		t.Fatal("generic scheme lost headers")
	}
	headers["X-Example"] = "changed"
	if v, _ := h.GetStr("x-example"); v.RawString() != "a\x80b" {
		t.Fatal("caller changed the request")
	}
	add("X-EXAMPLE", "other")
	if _, ok := publicHeaders(h); ok {
		t.Fatal("accepted a repeated field")
	}
	h.RemoveStr("x-example")
	add("TAURI-INVOKE-KEY", "duplicate")
	if _, ok := publicHeaders(h); ok {
		t.Fatal("filtered duplicate before validation")
	}
}

func BenchmarkPublicHeaders(b *testing.B) {
	h := http.NewHeaderMap()
	for _, name := range []string{"Content-Type", "Origin", "Accept", "User-Agent", "Tauri-Callback", "Tauri-Error", "Referer", "Accept-Language", "Accept-Encoding", "Cache-Control", "Content-Length", "Connection", "Sec-Fetch-Mode", "Sec-Fetch-Dest"} {
		h.Insert(http.MustParseHeaderName(name), http.MustHeaderValue("application/json"))
	}
	b.ReportAllocs()
	for b.Loop() {
		publicHeaders(h)
	}
}

// A direct request of the bridge, and the look of a message for the request that it repeats when there is none.
func BenchmarkDirectHandoff(b *testing.B) {
	f := fixture8(b, BindingOptions{Direct: func(_ context.Context, r core.InvokeRequest) core.InvokeResponse {
		return core.InvokeResponse{ID: r.ID, OK: true}
	}})
	b.Run("request", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			if got := f.requestBody(b, "POST", "__ipc__/read?id=req_"+strconv.Itoa(i), nil); got.Status.Uint16() != 200 {
				b.Fatal(got.Status)
			}
		}
	})
	b.Run("message", func(b *testing.B) {
		for f.inflight.HasActive() {
			time.Sleep(time.Millisecond)
		}
		b.ReportAllocs()
		for b.Loop() {
			if f.secondRoad(f.d, "req_new", nil, nil) {
				b.Fatal("found")
			}
		}
	})
	b.Run("new message", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			if f.secondRoad(f.d, "req_m"+strconv.Itoa(i), nil, nil) {
				b.Fatal("found")
			}
		}
	})
}
