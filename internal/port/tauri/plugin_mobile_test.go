// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

type mobileJNI struct {
	null  string
	trace []string
	fail  string
	id    int32
	sdk   int
}

func (e *mobileJNI) mark(s string) error {
	e.trace = append(e.trace, s)
	if s == e.fail {
		return errors.New("Java exception")
	}
	return nil
}
func (e *mobileJNI) SDK() int { return e.sdk }
func (e *mobileJNI) String(s string) (pluginRef, error) {
	return pluginRef(10 + len(e.trace)), e.mark("string " + s)
}
func (e *mobileJNI) New(c pluginRef, s string, args ...pluginRef) (pluginRef, error) {
	if c != 3 || s != "(Landroid/app/Activity;)V" || len(args) != 1 || args[0] != 1 {
		panic("constructor")
	}
	return 4, e.mark("new")
}
func (e *mobileJNI) Call(r pluginRef, name, sig string, args ...pluginArg) (pluginValue, error) {
	switch name {
	case "getPluginManager":
		if e.null == "manager" {
			return pluginValue{}, e.mark(name)
		}
		if r != 1 || sig != "()Lapp/tauri/plugin/PluginManager;" || len(args) != 0 {
			panic("manager")
		}
		return pluginValue{Object: 5}, e.mark(name)
	case "load":
		if r != 5 || sig != "(Landroid/webkit/WebView;Ljava/lang/String;Lapp/tauri/plugin/Plugin;Ljava/lang/String;)V" || !reflect.DeepEqual(args, []pluginArg{{Object: 2}, {Object: 14}, {Object: 4}, {Object: 15}}) {
			panic(fmt.Sprint(args))
		}
	case "runCommand":
		if r != 5 || sig != "(ILjava/lang/String;Ljava/lang/String;Ljava/lang/String;)V" || !reflect.DeepEqual(args[1:], []pluginArg{{Object: 11}, {Object: 12}, {Object: 13}}) {
			panic(fmt.Sprint(args))
		}
		e.id = args[0].Int
	case "onWebViewCreated":
		if r != 5 || sig != "(Landroid/webkit/WebView;)V" || len(args) != 1 || args[0].Object != 2 {
			panic("created")
		}
	default:
		panic(name)
	}
	return pluginValue{}, e.mark(name)
}

type mobileRuntime struct {
	rt.RuntimeHandle
	e *mobileJNI
}

func (h mobileRuntime) FindClass(env, activity any, name string) (any, error) {
	if env != h.e || activity != pluginRef(1) {
		panic("class")
	}
	if h.e.null == "class" {
		return pluginRef(0), h.e.mark("class " + name)
	}
	return pluginRef(3), h.e.mark("class " + name)
}
func (h mobileRuntime) RunOnAndroidContext(f func(any, any, any), _ ...func()) {
	_ = h.e.mark("enter")
	defer h.e.mark("leave")
	f(h.e, pluginRef(1), pluginRef(2))
}
func mobileAPI(e *mobileJNI, b IOSBridge) *PluginAPI[struct{}] {
	h := &AppHandle{handle: mobileRuntime{e: e}, core: &AppManager{context: &Context{IOS: b}}}
	h.app = h
	return &PluginAPI[struct{}]{PluginHandle: PluginHandle{"example", h}, raw: json.RawMessage(`{"a": 1}`)}
}
func TestMobileJNI(t *testing.T) {
	guitest.Headless(t, "The mobile runtime and native calls are simulated in Go.")
	e := &mobileJNI{}
	api := mobileAPI(e, nil)
	p, err := api.RegisterAndroidPlugin("org.example", "MyPlugin")
	if err != nil || p.App() != api.App() || strings.Join(e.trace, ",") != `enter,class org/example/MyPlugin,new,getPluginManager,string example,string {"a":1},load,leave` {
		t.Fatal(e.trace, err)
	}
	e.trace = nil
	if err := androidWebviewCreated(rt.CreationContext{Env: e, Activity: pluginRef(1), Webview: pluginRef(2)}); err != nil || strings.Join(e.trace, ",") != "getPluginManager,onWebViewCreated" {
		t.Fatal(e.trace, err)
	}
	for _, view := range []any{nil, pluginRef(0)} {
		if err := androidWebviewCreated(rt.CreationContext{Env: e, Activity: pluginRef(1), Webview: view}); err == nil {
			t.Fatal("creation accepted a missing webview")
		}
	}
	for _, sdk := range []int{31, 32, 33} {
		e.sdk = sdk
		if p.App().androidMultipleWindows() != (sdk >= 32) {
			t.Fatal(sdk)
		}
	}
	for _, fail := range []string{"class org/example/MyPlugin", "new", "getPluginManager", "string example", `string {"a":1}`, "load"} {
		e.trace = nil
		e.fail = fail
		if _, err := api.RegisterAndroidPlugin("org.example", "MyPlugin"); err == nil || err.Error() != "jni error: Java exception" || e.trace[len(e.trace)-2] != fail || e.trace[len(e.trace)-1] != "leave" {
			t.Fatal(e.trace, err)
		}
	}
	for _, failure := range []bool{false, true} {
		e.trace = nil
		e.fail = ""
		if failure {
			e.fail = "runCommand"
		}
		var got []string
		if err := p.runCommand("android", "goNow", json.RawMessage("null"), func(ok bool, data json.RawMessage) { got = append(got, fmt.Sprint(ok, ":", string(data))) }); err != nil {
			t.Fatal(err)
		}
		if strings.Join(e.trace, ",") != "enter,string example,string goNow,string null,getPluginManager,runCommand,leave" {
			t.Fatal(e.trace)
		}
		if !failure && len(got) != 0 {
			t.Fatal("answered early")
		}
		HandleAndroidPluginResponse(e.id, nil, nil)
		HandleAndroidPluginResponse(e.id, nil, nil)
		want := "true:null"
		if failure {
			want = `false:"Java exception"`
		}
		if len(got) != 1 || got[0] != want {
			t.Fatal(got)
		}
	}
}
func TestMobilePending(t *testing.T) {
	guitest.Headless(t, "The mobile runtime and native calls are simulated in Go.")
	var p pendingPluginCalls
	var n atomic.Int32
	id := p.reserve(func(ok bool, data json.RawMessage) {
		if ok && string(data) == "42" {
			n.Add(1)
		}
		if p.take(0) != nil {
			t.Error("entry still live")
		}
	})
	if id != 0 {
		t.Fatal(id)
	}
	var wg sync.WaitGroup
	for range 40 {
		wg.Add(1)
		go func() { defer wg.Done(); p.answer(id, true, "42") }()
	}
	wg.Wait()
	if n.Load() != 1 || len(p.calls) != 0 {
		t.Fatal(n.Load())
	}
	p.next = 2147483647
	first := p.reserve(func(bool, json.RawMessage) {})
	p.next = first
	if p.reserve(func(bool, json.RawMessage) {}) != -2147483648 || p.take(first) == nil {
		t.Fatal("overwrote pending call")
	}
	for _, pair := range []struct {
		success, failure string
		ok               bool
		want             string
	}{{"1", "", true, "1"}, {"", "false", false, "false"}, {"1", "2", false, "both success"}, {"?", "", false, "data: ?"}} {
		var a, b *string
		if pair.success != "" {
			a = &pair.success
		}
		if pair.failure != "" {
			b = &pair.failure
		}
		seen := false
		id := mobileCalls.reserve(func(ok bool, data json.RawMessage) { seen = ok == pair.ok && strings.Contains(string(data), pair.want) })
		HandleAndroidPluginResponse(id, a, b)
		if !seen {
			t.Fatal(pair)
		}
	}
}

type fakeSwift struct {
	trace   []string
	failure error
}

func (b *fakeSwift) RegisterPlugin(name string, init IOSPluginBinding, config string, v any) error {
	b.trace = append(b.trace, fmt.Sprint(name, ":", init(), ":", config, ":", v))
	return b.failure
}
func (b *fakeSwift) RunPluginCommand(id int32, name, cmd, data string, f PluginMessageCallback, send ChannelSendDataCallback) error {
	b.trace = append(b.trace, name+":"+cmd+":"+data)
	if b.failure != nil {
		return b.failure
	}
	f(id, 0, `{"code":"e","message":"NSError"}`)
	f(id, 1, "true")
	return send(1<<33, "null")
}
func (b *fakeSwift) OnWebviewCreated(v, c any) error {
	b.trace = append(b.trace, fmt.Sprint(v, c))
	return b.failure
}
func (b *fakeSwift) LogStdout() error { return b.failure }

type mobileIOSView struct{}

func (mobileIOSView) IOSWebviewHandles() (uintptr, uintptr, uintptr) { return 22, 24, 23 }

type mobileView struct {
	rt.WebviewDispatch
	b *fakeSwift
}

func (v mobileView) WithWebview(f func(any), dropped ...func()) error {
	if v.b == nil {
		for _, d := range dropped {
			if d != nil {
				d()
			}
		}
		return errors.New("gone")
	}
	v.b.trace = append(v.b.trace, "borrow")
	f(mobileIOSView{})
	v.b.trace = append(v.b.trace, "release")
	return nil
}
func TestMobileSwift(t *testing.T) {
	guitest.Headless(t, "The mobile runtime and native calls are simulated in Go.")
	b := &fakeSwift{}
	p := mobileAPI(nil, b)
	init := func() uintptr { b.trace = append(b.trace, "init"); return 9 }
	if _, err := p.RegisterIOSPlugin(init); err != nil {
		t.Fatal(err)
	}
	v := &Webview{detached: rt.DetachedWebview{Dispatcher: mobileView{b: b}}}
	p.handle.core.webviews = map[string]*Webview{"x": v}
	if _, err := p.RegisterIOSPlugin(init); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(b.trace, ","); got != `init,example:9:{"a":1}:<nil>,borrow,init,example:9:{"a":1}:22,release` {
		t.Fatal(got)
	}
	v.detached.Dispatcher = mobileView{}
	if _, err := p.RegisterIOSPlugin(init); err == nil || err.Error() != "the webview is unreachable" {
		t.Fatal(err)
	}
	replies := 0
	finish := func(ok bool, data json.RawMessage) {
		replies++
		err := decodePluginResponse(ok, data, nil)
		if err == nil || err.Error() != "[e] - NSError" {
			t.Error(ok, string(data), err)
		}
	}
	if err := p.runCommand("ios", "show", json.RawMessage("null"), finish); err != nil || replies != 1 || b.trace[len(b.trace)-1] != "example:show:null" {
		t.Fatal(err, replies, b.trace)
	}
	b.failure = errors.New("missing native function")
	if err := p.runCommand("ios", "show", nil, finish); err != b.failure || replies != 1 {
		t.Fatal(err, replies)
	}
	if err := mobileAPI(nil, nil).runCommand("ios", "show", nil, finish); err == nil {
		t.Fatal("missing bridge succeeded")
	}
}
func TestMobileConversions(t *testing.T) {
	for input, want := range map[string]string{"ΟΣ_ßeta": "οςSSeta", "do_something": "doSomething", "openURLRequest": "openUrlRequest", "HTTP_server-ID": "httpServerId", "": "", "getFileNameFromUri": "getFileNameFromUri"} {
		if got := mobileCommand(input); got != want {
			t.Fatal(input, got)
		}
	}
	for raw, want := range map[string]string{`{"code":"bad"}`: "[bad]", `{"message":"oops"}`: "oops", `{}`: ""} {
		err := decodePluginResponse(false, json.RawMessage(raw), nil)
		if err == nil || err.Error() != want {
			t.Fatal(err)
		}
	}
	var dst int
	if err := decodePluginResponse(true, json.RawMessage("5"), &dst); err != nil || dst != 5 {
		t.Fatal(err, dst)
	}
	if err := decodePluginResponse(true, json.RawMessage("false"), &dst); err == nil {
		t.Fatal("type mismatch")
	}
	if err := (PluginHandle{}).RunMobilePlugin("x", make(chan int), nil); err == nil || !strings.HasPrefix(err.Error(), "failed to serialize payload:") {
		t.Fatal(err)
	}
}
func TestMobileRecording(t *testing.T) {
	var want struct {
		ID       uint32
		Channel  string
		Events   []json.RawMessage
		Multiple bool
	}
	data, err := os.ReadFile("testdata/mobile/record.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	var got []string
	ch := ipc.NewChannel(func(body ipc.InvokeResponseBody) error { got = append(got, body.JSON); return nil })
	defer ch.Close()
	clone := ch.Clone()
	defer clone.Close()
	if err := ch.SendValue(map[string]int{"index": 1}); err != nil {
		t.Fatal(err)
	}
	if err := clone.SendValue(nil); err != nil {
		t.Fatal(err)
	}
	id, err := ipc.ParseJavaScriptChannelID(want.Channel)
	if err != nil || uint32(id.Callback) != want.ID || len(want.Events) != 2 || len(got) != 2 || got[0] != string(want.Events[0]) || got[1] != string(want.Events[1]) || (&App{}).SupportsMultipleWindows() != want.Multiple {
		t.Fatal(want, got, err)
	}
}

func TestMobileOwner(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	app, w, d, _, _ := newTestWindowEnv(t, "source")
	d.activityName = "Main"
	d.sceneID = "scene"
	for _, m := range []Manager{app, w} {
		want := m == w
		if id, ok, err := managerActivityName(m); err != nil || ok != want || want && id != "Main" {
			t.Fatal(id, ok, err)
		}
		if id, ok, err := managerSceneIdentifier(m); err != nil || ok != want || want && id != "scene" {
			t.Fatal(id, ok, err)
		}
	}
}

func TestMobileIOSCreation(t *testing.T) {
	guitest.Headless(t, "The mobile runtime and native calls are simulated in Go.")
	b := &fakeSwift{failure: errors.New("missing Swift function")}
	v := &Webview{detached: rt.DetachedWebview{Dispatcher: mobileView{b: b}}}
	if err := iosWebviewCreated(v, b); err != b.failure || strings.Join(b.trace, ",") != "borrow,22 23,release" {
		t.Fatal(err, b.trace)
	}
	if err := iosWebviewCreated(v, nil); err == nil {
		t.Fatal("missing bridge succeeded")
	}
}

func TestMobileSwiftStrings(t *testing.T) {
	for _, fail := range []string{"third", "call"} {
		var trace []string
		fault := errors.New("failed")
		err := withSwiftStrings(func(s string) (string, error) {
			trace = append(trace, "+"+s)
			if s == fail {
				return "", fault
			}
			return s, nil
		}, func(s string) { trace = append(trace, "-"+s) }, func(args []string) error {
			trace = append(trace, strings.Join(args, "/"))
			return fault
		}, "first", "second", "third")
		want := "+first,+second,+third,"
		if fail == "call" {
			want += "first/second/third,-third,"
		}
		if err != fault || strings.Join(trace, ",") != want+"-second,-first" {
			t.Fatal(err, trace)
		}
	}
}

func TestMobileChannelDelivery(t *testing.T) {
	var got []string
	ch := ipc.NewChannel(func(body ipc.InvokeResponseBody) error { got = append(got, body.JSON); return nil })
	defer ch.Close()
	var held ipc.Channel
	lookup := func(id uint32) ipc.Channel {
		if id != 17 {
			t.Fatalf("id %d", id)
		}
		held = ch.Clone()
		return held
	}
	if err := sendChannelData(lookup, 1<<32|17, `{"value":1}`); err != nil || len(got) != 1 || got[0] != `{"value":1}` {
		t.Fatal(err, got)
	}
	if !held.Clone().IsZero() {
		t.Fatal("temporary clone leaked")
	}
	if err := sendChannelData(lookup, 17, "invalid"); err == nil || len(got) != 1 || !held.Clone().IsZero() {
		t.Fatal(err, got)
	}
}

func TestMobileWebviewReply(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, _ := testView(t)
	b := &fakeSwift{}
	v.AppHandle().core.context.IOS = b
	var responses []ipc.InvokeResponse
	resolver := ipc.NewInvokeResolver(v, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) {
		responses = append(responses, r)
	}, "run", 1, 2)
	v.invokeMobile("ios", "example", "open_url", ipc.InvokeBody{Kind: ipc.InvokeBodyRaw, Raw: []byte{1, 2}}, resolver)
	if len(responses) != 1 || !responses[0].IsErr || string(responses[0].Err.Value) != `{"code":"e","message":"NSError"}` || b.trace[0] != "example:openUrl:[1,2]" {
		t.Fatal(responses, b.trace)
	}
}

type deferredMobileView struct {
	rt.WebviewDispatch
	queued func(any)
}

func (v *deferredMobileView) WithWebview(f func(any), _ ...func()) error { v.queued = f; return nil }
func TestMobileQueuedCreation(t *testing.T) {
	guitest.Headless(t, "The mobile runtime and native calls are simulated in Go.")
	d := &deferredMobileView{}
	v := &Webview{detached: rt.DetachedWebview{Dispatcher: d}}
	b := &fakeSwift{}
	if err := iosWebviewCreated(v, b); err != nil || d.queued == nil || len(b.trace) != 0 {
		t.Fatal(err, b.trace)
	}
	d.queued(PlatformWebview{Inner: uintptr(33), ViewController: uintptr(44)})
	if strings.Join(b.trace, ",") != "33 44" {
		t.Fatal(b.trace)
	}
}

func TestMobileLateReply(t *testing.T) {
	guitest.Headless(t, "The mobile runtime and native calls are simulated in Go.")
	e := &mobileJNI{}
	p := mobileAPI(e, nil)
	ch := p.mobileRequest("android", "goNow", nil)
	select {
	case <-ch:
		t.Fatal("unanswered request completed")
	default:
	}
	data := "42"
	HandleAndroidPluginResponse(e.id, &data, nil)
	HandleAndroidPluginResponse(e.id, nil, &data)
	var n int
	if err := (<-ch).Decode(&n); err != nil || n != 42 {
		t.Fatal(err, n)
	}
	if _, ok := <-ch; ok {
		t.Fatal("duplicate reply")
	}
	e.trace = nil
	_ = p.mobileRequest("android", "goNow", nil)
	HandleAndroidPluginResponse(e.id, &data, nil)
	if mobileCalls.take(e.id) != nil {
		t.Fatal("entry retained after abandoned receiver")
	}
}

func TestMobilePlatformHandles(t *testing.T) {
	guitest.Headless(t, "A fake dispatcher passes inert handles without opening a native view.")
	d := &deferredMobileView{}
	v := &Webview{detached: rt.DetachedWebview{Dispatcher: d}}
	var got PlatformWebview
	if err := v.WithWebview(func(p PlatformWebview) { got = p }); err != nil {
		t.Fatal(err)
	}
	d.queued(androidWebviewHandle{})
	if _, ok := got.JNIHandle.(androidWebviewHandle); !ok || got.Inner != nil {
		t.Fatalf("unexpected platform webview %#v", got)
	}
	if err := v.WithWebview(func(p PlatformWebview) {
		if p.Inner != uintptr(22) || p.Controller != uintptr(24) || p.ViewController != uintptr(23) || p.JNIHandle != nil {
			t.Fatalf("unexpected iOS webview %#v", p)
		}
	}); err != nil {
		t.Fatal(err)
	}
	d.queued(mobileIOSView{})
}

func TestMobileValueBoundary(t *testing.T) {
	for _, bad := range []string{`"\ud800"`, `1e400`, `{"v":}`} {
		if _, err := mobileJSON([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	raw, err := mobileJSON([]byte(`{"z":4,"a":"<&>","z":5}`))
	if err != nil || string(raw) != `{"a":"<&>","z":5}` {
		t.Fatal(string(raw), err)
	}
	if err := decodePluginResponse(false, json.RawMessage(`{"Code":"wrong","message":"ok"}`), nil); err == nil || err.Error() != "ok" {
		t.Fatal(err)
	}
	var result int
	if err := decodePluginResponse(true, json.RawMessage("null"), &result); err == nil {
		t.Fatal("null as an integer")
	}
}

// Pin the simulated UI worker and reuse the same local reference numbers
// in every frame. A native call after PopLocalFrame is a test failure.
type frameRuntime struct {
	rt.RuntimeHandle
	queue             chan func()
	active            bool
	locals            int
	created, released int
	owner             string
	fail              string
	view              pluginRef
	calls             []string
	id                int32
}

func (f *frameRuntime) check() {
	if !f.active {
		panic("JNI outside local frame")
	}
	if runtime.GOOS == "linux" {
		id, err := os.Readlink("/proc/thread-self")
		if err != nil || id != f.owner {
			panic("JNI on wrong thread")
		}
	}
}
func (f *frameRuntime) alloc() pluginRef {
	f.check()
	f.locals++
	f.created++
	return pluginRef(f.locals)
}
func (f *frameRuntime) RunOnAndroidContext(fn func(any, any, any), _ ...func()) {
	done := make(chan struct{})
	f.queue <- func() {
		defer close(done)
		f.active = true
		defer func() { f.released += f.locals; f.locals = 0; f.active = false }()
		activity := f.alloc()
		var v any
		if f.view != 0 {
			v = f.alloc()
		}
		fn(f, activity, v)
	}
	<-done
}
func (f *frameRuntime) FindClass(env, activity any, name string) (any, error) {
	f.check()
	if env != f || activity != pluginRef(1) || name != "app/tauri/PathPlugin" {
		panic("wrong class lookup")
	}
	return f.alloc(), nil
}
func (f *frameRuntime) String(s string) (pluginRef, error) {
	f.calls = append(f.calls, s)
	return f.alloc(), nil
}
func (f *frameRuntime) New(c pluginRef, s string, args ...pluginRef) (pluginRef, error) {
	if c != 2 || args[0] != 1 || s != "(Landroid/app/Activity;)V" {
		panic("bad PathPlugin constructor")
	}
	return f.alloc(), nil
}
func (f *frameRuntime) Call(r pluginRef, name, sig string, args ...pluginArg) (pluginValue, error) {
	f.check()
	f.calls = append(f.calls, name)
	if name == f.fail {
		return pluginValue{}, errors.New("Java exception")
	}
	switch name {
	case "getPluginManager":
		return pluginValue{Object: f.alloc()}, nil
	case "load":
		if r != 4 || !reflect.DeepEqual(args, []pluginArg{{}, {Object: 5}, {Object: 3}, {Object: 6}}) {
			panic("load before webview")
		}
	case "runCommand":
		f.id = args[0].Int
	default:
		panic(name)
	}
	return pluginValue{}, nil
}

func TestMobilePathRegistrationAndRotation(t *testing.T) {
	guitest.Headless(t, "Pinned fake JNI worker and local reference counter")
	f := &frameRuntime{queue: make(chan func())}
	quit := make(chan struct{})
	go func() {
		defer close(quit)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if runtime.GOOS == "linux" {
			f.owner, _ = os.Readlink("/proc/thread-self")
		}
		for fn := range f.queue {
			fn()
		}
	}()
	defer func() { close(f.queue); <-quit }()
	h := mobileAPI(nil, nil).handle
	h.handle = f
	h.core.state = NewStateManager()
	p := mobilePathPlugin("android")
	f.fail = "load"
	if err := p.Initialize(h, nil); err == nil {
		t.Fatal("failed registration succeeded")
	}
	if _, ok := TryState[*path.PathResolver](h); ok || f.locals != 0 || f.created != f.released {
		t.Fatal("published failed resolver or leaked frame")
	}
	f.fail = ""
	f.calls = nil
	if err := p.Initialize(h, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.calls, ",") != "getPluginManager,path,null,load" || f.created != 12 || f.released != 12 {
		t.Fatal(f.calls, f.created, f.released)
	}
	resolver, ok := TryState[*path.PathResolver](h)
	if !ok || *resolver.Get() != h.Path() {
		t.Fatal("missing resolver")
	}
	handle := h.Path().Android.(PluginHandle)
	if handle.name != "path" || handle.App() != h {
		t.Fatal("wrong path owner")
	}
	f.view = 2
	old := handle.mobileRequest("android", "getDataDir", nil)
	oldID := f.id
	f.view = 3
	next := handle.mobileRequest("android", "getDataDir", nil)
	if oldID == f.id || f.active || f.locals != 0 || f.created != 24 || f.released != 24 {
		t.Fatal(f.created, f.released)
	}
	denied := `{"code":"denied","message":"permission"}`
	answer := `{"path":"dir"}`
	HandleAndroidPluginResponse(f.id, &answer, nil)
	HandleAndroidPluginResponse(oldID, nil, &denied)
	var data struct {
		Path string `json:"path"`
	}
	if err := (<-old).Decode(&data); err == nil || err.Error() != "[denied] - permission" {
		t.Fatal(err)
	}
	if err := (<-next).Decode(&data); err != nil || data.Path != "dir" {
		t.Fatal(data, err)
	}
}

func TestMobileSwiftABI(t *testing.T) {
	guitest.Headless(t, "Swift functions are Go fakes counting borrowed objects")
	retained := map[string]int{}
	calls := 0
	b := SwiftBridge[string]{
		String: func(s string) (string, error) { retained[s]++; return s, nil },
		Release: func(s string) {
			retained[s]--
			if retained[s] == 0 {
				delete(retained, s)
			}
		},
		HasRegister: func() bool { return true },
		Register: func(name string, ptr uintptr, config string, view uintptr) {
			if name != "example" || ptr != 17 || view != 22 || config != `{"a":1}` || retained[name] != 1 || retained[config] != 1 {
				t.Fatal(name, ptr, config, view, retained)
			}
			calls++
		},
		Created: func(view, controller uintptr) bool { return view == 22 && controller == 23 },
		Run: func(id int32, name, cmd, data string) bool {
			if len(retained) != 3 || name != "example" || cmd != "goNow" || data != `"<&>"` {
				t.Fatal(retained, name, cmd, data)
			}
			HandleIOSPluginResponse(id, 1, "42")
			HandleIOSPluginResponse(id, 0, "null")
			return true
		},
		Scenes: func() bool { return true },
		Log:    func() bool { return false },
	}
	p := mobileAPI(nil, b)
	p.handle.core.webviews = map[string]*Webview{"x": {detached: rt.DetachedWebview{Dispatcher: mobileView{b: &fakeSwift{}}}}}
	if _, err := p.RegisterIOSPlugin(func() uintptr { return 17 }); err != nil || len(retained) != 0 || calls != 1 {
		t.Fatal(err, retained, calls)
	}
	if _, err := p.RegisterIOSPlugin(func() uintptr { return 0 }); err == nil || len(retained) != 0 {
		t.Fatal("nil plugin or leaked strings", err, retained)
	}
	if err := b.OnWebviewCreated(uintptr(22), uintptr(23)); err != nil {
		t.Fatal(err)
	}
	if b.OnWebviewCreated(uintptr(22), uintptr(0)) == nil || b.LogStdout() == nil || !b.SupportsMultipleScenes() {
		t.Fatal("invalid Swift exports")
	}
	var dst int
	if err := (<-p.mobileRequest("ios", "goNow", "<&>")).Decode(&dst); err != nil || dst != 42 || len(retained) != 0 {
		t.Fatal(err, dst, retained)
	}
	b.Run = func(int32, string, string, string) bool { return false }
	p.handle.core.context.IOS = b
	if err := (<-p.mobileRequest("ios", "goNow", nil)).Decode(nil); err == nil || len(retained) != 0 {
		t.Fatal("missing Swift export", err, retained)
	}
}

func TestMobilePathDispatch(t *testing.T) {
	guitest.Headless(t, "Fake path plugin and in-memory command resolver")
	h := mobileAPI(nil, nil).handle
	h.core.state = NewStateManager()
	p := mobilePathPlugin("ios")
	if err := p.Initialize(h, nil); err != nil {
		t.Fatal(err)
	}
	if !p.InitializationScript.ForMainFrameOnly || p.InitializationScript.Script != path.InitScript("ios") {
		t.Fatal("wrong separators")
	}
	for _, c := range []struct{ cmd, input, want string }{
		{"join", `{"paths":["abc"]}`, `"abc"`},
		{"normalize", `{"path":"abc"}`, `"abc"`},
		{"basename", `{"path":"a.txt","ext":".txt"}`, `"a"`},
		{"extname", `{"path":"a.txt"}`, `"txt"`},
		{"is_absolute", `{"path":"abc"}`, `false`},
		{"dirname", `{"path":"abc/xyz"}`, `"abc"`},
		{"resolve", `{"paths":[]}`, ""},
		{"resolve_directory", `{"directory":12}`, ""},
	} {
		var got ipc.InvokeResponse
		n := 0
		r := ipc.NewInvokeResolver(nil, func(_ ipc.Webview, _ string, v ipc.InvokeResponse, _, _ ipc.CallbackFn) { got = v; n++ }, c.cmd, 1, 2)
		if !p.ExtendAPI(ipc.Invoke{Message: ipc.NewInvokeMessage(nil, c.cmd, ipc.NewInvokeBodyJSON(json.RawMessage(c.input)), nil), Resolver: r}) || n != 1 || got.IsErr || got.Ok.JSON == "" || c.want != "" && got.Ok.JSON != c.want {
			t.Errorf("%s: %+v", c.cmd, got)
		}
	}
}

func TestMissingMobileObjects(t *testing.T) {
	guitest.Headless(t, "Simulated JNI null references")
	if _, err := borrowAndroid(&mobileJNI{}, pluginRef(0), pluginRef(1)); err == nil {
		t.Fatal("missing activity")
	}
	for _, name := range []string{"class", "manager"} {
		e := &mobileJNI{null: name}
		if _, err := mobileAPI(e, nil).RegisterAndroidPlugin("app.tauri", "PathPlugin"); err == nil {
			t.Fatal(name)
		}
	}
	if err := androidWebviewCreated(rt.CreationContext{Env: &mobileJNI{null: "manager"}, Activity: pluginRef(1), Webview: pluginRef(2)}); err == nil {
		t.Fatal("null manager")
	}
}

func TestMobileRunCommandFailure(t *testing.T) {
	guitest.Headless(t, "Fake Swift dispatcher fails before registration")
	v, _ := testView(t)
	v.AppHandle().core.context.IOS = &fakeSwift{failure: errors.New("failed dispatch")}
	replies := 0
	resolver := ipc.NewInvokeResolver(v, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) {
		replies++
		if !r.IsErr || !strings.Contains(string(r.Err.Value), "failed dispatch") {
			t.Error(r)
		}
	}, "run", 1, 2)
	v.invokeMobile("ios", "example", "run", ipc.NewInvokeBodyJSON(json.RawMessage(`{}`)), resolver)
	if replies != 1 {
		t.Fatal(replies)
	}
}

type homePlugin struct{}

func (homePlugin) RunMobilePlugin(cmd string, _ any, dst any) error {
	if cmd != "getHomeDir" {
		return errors.New("unexpected directory")
	}
	return json.Unmarshal([]byte(`{"path":"/home"}`), dst)
}
func TestAndroidPathDispatch(t *testing.T) {
	guitest.Headless(t, "Fake directory provider and JNI registration")
	h := mobileAPI(&mobileJNI{}, nil).handle
	h.core.state = NewStateManager()
	p := mobilePathPlugin("android")
	if err := p.Initialize(h, nil); err != nil {
		t.Fatal(err)
	}
	if !p.InitializationScript.ForMainFrameOnly {
		t.Fatal("script in subframes")
	}
	h.Path().Env.GOOS = "android"
	h.Path().Android = homePlugin{}
	for _, tc := range []struct{ cmd, input, want string }{
		{"resolve_directory", `{"directory":0}`, "invalid args `directory` for command `resolve_directory`: invalid value: 0, expected one of: 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 21"},
		{"resolve_directory", `{"directory":18}`, "invalid args `directory` for command `resolve_directory`: invalid value: 18, expected one of: 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 21"},
		{"resolve_directory", `{"directory":19}`, "invalid args `directory` for command `resolve_directory`: invalid value: 19, expected one of: 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 21"},
		{"resolve_directory", `{"directory":20}`, "invalid args `directory` for command `resolve_directory`: invalid value: 20, expected one of: 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 21"},
		{"resolve_directory", `{"directory":22}`, "invalid args `directory` for command `resolve_directory`: invalid value: 22, expected one of: 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 21"},
		{"resolve_directory", `{"directory":23}`, "invalid args `directory` for command `resolve_directory`: invalid value: 23, expected one of: 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 21"},
		{"resolve_directory", `{"directory":24}`, "invalid args `directory` for command `resolve_directory`: invalid value: 24, expected one of: 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 21"},
		{"resolve_directory", `{"directory":65535}`, "invalid args `directory` for command `resolve_directory`: invalid value: 65535, expected one of: 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 21"},
		{"resolve_directory", `{"directory":65536}`, "invalid args `directory` for command `resolve_directory`: invalid value: integer `65536`, expected u16"},
		{"resolve_directory", `{"directory":-1}`, "invalid args `directory` for command `resolve_directory`: invalid value: integer `-1`, expected u16"},
		{"resolve_directory", `{"directory":"x"}`, `invalid args ` + "`directory`" + ` for command ` + "`resolve_directory`" + `: invalid type: string "x", expected u16`},
		{"resolve_directory", `{"directory":21,"path":"part"}`, `"/home/part"`},
		{"resolve_directory", `{}`, "error"},
		{"extname", `{"path":"filename"}`, "error"},
		{"unknown", `{}`, "skip"},
	} {
		n := 0
		var reply ipc.InvokeResponse
		r := ipc.NewInvokeResolver(nil, func(_ ipc.Webview, _ string, v ipc.InvokeResponse, _, _ ipc.CallbackFn) { reply = v; n++ }, tc.cmd, 1, 2)
		ok := p.ExtendAPI(ipc.Invoke{Message: ipc.NewInvokeMessage(nil, tc.cmd, ipc.NewInvokeBodyJSON(json.RawMessage(tc.input)), nil), Resolver: r})
		if tc.want == "skip" {
			if ok || n != 0 {
				t.Fatal("swallowed unknown command")
			}
			continue
		}
		if strings.HasPrefix(tc.want, "invalid args ") {
			wantJSON, _ := json.Marshal(tc.want)
			if !ok || n != 1 || !reply.IsErr || string(reply.Err.Value) != string(wantJSON) {
				t.Errorf("%s %s: got n=%d isErr=%v val=%s, want %s", tc.cmd, tc.input, n, reply.IsErr, reply.Err.Value, wantJSON)
			}
			continue
		}
		if !ok || n != 1 || reply.IsErr != (tc.want == "error") || !reply.IsErr && reply.Ok.JSON != tc.want {
			t.Error(tc, n, reply)
		}
	}
}

type blockingMobileJNI struct {
	mobileJNI
	entered chan struct{}
	proceed chan struct{}
}

func (b *blockingMobileJNI) Call(r pluginRef, name, sig string, args ...pluginArg) (pluginValue, error) {
	if name == "load" {
		close(b.entered)
		<-b.proceed
	}
	return b.mobileJNI.Call(r, name, sig, args...)
}

type blockingFakeSwift struct {
	fakeSwift
	entered chan struct{}
	proceed chan struct{}
}

func (b *blockingFakeSwift) RegisterPlugin(name string, init IOSPluginBinding, config string, v any) error {
	close(b.entered)
	<-b.proceed
	return b.fakeSwift.RegisterPlugin(name, init, config, v)
}

type queuedAndroidRuntime struct {
	rt.RuntimeHandle
	mu      sync.Mutex
	queued  func(env, activity, view any)
	dropped []func()
}

func (q *queuedAndroidRuntime) FindClass(env, activity any, name string) (any, error) {
	if m, ok := env.(interface{ mark(string) error }); ok {
		_ = m.mark("class " + name)
	}
	return pluginRef(3), nil
}

func (q *queuedAndroidRuntime) RunOnAndroidContext(f func(env, activity, view any), dropped ...func()) {
	q.mu.Lock()
	q.queued = f
	q.dropped = dropped
	q.mu.Unlock()
}

func (q *queuedAndroidRuntime) takeQueued() func(env, activity, view any) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.queued
}

func (q *queuedAndroidRuntime) dropQueued() {
	q.mu.Lock()
	ds := q.dropped
	q.dropped = nil
	q.mu.Unlock()
	for _, d := range ds {
		if d != nil {
			d()
		}
	}
}

type refuseIOSView struct {
	rt.WebviewDispatch
	err     error
	mu      sync.Mutex
	queued  func(any)
	dropped []func()
}

func (v *refuseIOSView) WithWebview(f func(any), dropped ...func()) error {
	if v.err != nil {
		for _, d := range dropped {
			if d != nil {
				d()
			}
		}
		return v.err
	}
	v.mu.Lock()
	v.queued = f
	v.dropped = dropped
	v.mu.Unlock()
	return nil
}

func (v *refuseIOSView) takeQueued() func(any) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.queued
}

func (v *refuseIOSView) dropQueued() {
	v.mu.Lock()
	ds := v.dropped
	v.dropped = nil
	v.mu.Unlock()
	for _, d := range ds {
		if d != nil {
			d()
		}
	}
}

func TestRegisterPluginLoopEndAndRefusal(t *testing.T) {
	guitest.Headless(t, "Simulated runtime loop termination and refusal")

	t.Run("AndroidLoopEndsBeforeClosureRuns", func(t *testing.T) {
		qr := &queuedAndroidRuntime{}
		h := &AppHandle{handle: qr, core: &AppManager{context: &Context{}}}
		h.app = h
		api := &PluginAPI[struct{}]{PluginHandle: PluginHandle{"example", h}}
		resCh := make(chan error, 1)
		go func() {
			_, err := api.RegisterAndroidPlugin("org.example", "MyPlugin")
			resCh <- err
		}()
		waitFor(t, func() bool {
			h.core.jobs.mu.Lock()
			defer h.core.jobs.mu.Unlock()
			return len(h.core.jobs.pending) == 1 && qr.takeQueued() != nil
		})
		h.core.jobs.end()
		if err := <-resCh; err == nil || !strings.Contains(err.Error(), "failed to receive Android plugin registration result") {
			t.Fatalf("got %v, want dropped-registration error", err)
		}
		// Running the discarded closure later must be a safe no-op.
		qr.takeQueued()(&mobileJNI{}, pluginRef(1), pluginRef(2))
	})

	t.Run("AndroidLoopEndsWhileClosureRuns", func(t *testing.T) {
		qr := &queuedAndroidRuntime{}
		h := &AppHandle{handle: qr, core: &AppManager{context: &Context{}}}
		h.app = h
		api := &PluginAPI[struct{}]{PluginHandle: PluginHandle{"example", h}}
		resCh := make(chan error, 1)
		go func() {
			_, err := api.RegisterAndroidPlugin("org.example", "MyPlugin")
			resCh <- err
		}()
		waitFor(t, func() bool { return qr.takeQueued() != nil })
		e := &blockingMobileJNI{entered: make(chan struct{}), proceed: make(chan struct{})}
		_ = e.mark("enter")
		doneRun := make(chan struct{})
		go func() {
			defer close(doneRun)
			qr.takeQueued()(e, pluginRef(1), pluginRef(2))
		}()
		<-e.entered
		h.core.jobs.end()
		select {
		case err := <-resCh:
			t.Fatalf("jobs.end() returned early while closure was running: %v", err)
		default:
		}
		close(e.proceed)
		<-doneRun
		if err := <-resCh; err != nil {
			t.Fatalf("unexpected error after in-flight closure finished: %v", err)
		}
	})

	t.Run("AndroidRefusedAfterLoopEnd", func(t *testing.T) {
		qr := &queuedAndroidRuntime{}
		h := &AppHandle{handle: qr, core: &AppManager{context: &Context{}}}
		h.app = h
		h.core.jobs.end()
		api := &PluginAPI[struct{}]{PluginHandle: PluginHandle{"example", h}}
		if _, err := api.RegisterAndroidPlugin("org.example", "MyPlugin"); err == nil || !strings.Contains(err.Error(), "failed to receive Android plugin registration result") {
			t.Fatalf("got %v, want dropped-registration error", err)
		}
	})

	t.Run("IOSLoopEndsBeforeClosureRuns", func(t *testing.T) {
		v, _ := testView(t)
		dv := &refuseIOSView{}
		v.detached.Dispatcher = dv
		v.AppHandle().core.context.IOS = &fakeSwift{}
		api := &PluginAPI[struct{}]{PluginHandle: PluginHandle{"example", v.AppHandle()}}
		resCh := make(chan error, 1)
		go func() {
			_, err := api.RegisterIOSPlugin(func() uintptr { return 1 })
			resCh <- err
		}()
		waitFor(t, func() bool {
			v.AppHandle().core.jobs.mu.Lock()
			defer v.AppHandle().core.jobs.mu.Unlock()
			return len(v.AppHandle().core.jobs.pending) == 1 && dv.takeQueued() != nil
		})
		v.AppHandle().core.jobs.end()
		if err := <-resCh; err == nil || !strings.Contains(err.Error(), "failed to receive iOS plugin registration result") {
			t.Fatalf("got %v, want dropped-registration error", err)
		}
		dv.takeQueued()(uintptr(1))
	})

	t.Run("IOSLoopEndsWhileClosureRuns", func(t *testing.T) {
		v, _ := testView(t)
		dv := &refuseIOSView{}
		v.detached.Dispatcher = dv
		swift := &blockingFakeSwift{entered: make(chan struct{}), proceed: make(chan struct{})}
		v.AppHandle().core.context.IOS = swift
		api := &PluginAPI[struct{}]{PluginHandle: PluginHandle{"example", v.AppHandle()}}
		resCh := make(chan error, 1)
		go func() {
			_, err := api.RegisterIOSPlugin(func() uintptr { return 1 })
			resCh <- err
		}()
		waitFor(t, func() bool { return dv.takeQueued() != nil })
		doneRun := make(chan struct{})
		go func() {
			defer close(doneRun)
			dv.takeQueued()(uintptr(1))
		}()
		<-swift.entered
		v.AppHandle().core.jobs.end()
		select {
		case err := <-resCh:
			t.Fatalf("jobs.end() returned early while closure was running: %v", err)
		default:
		}
		close(swift.proceed)
		<-doneRun
		if err := <-resCh; err != nil {
			t.Fatalf("unexpected error after in-flight closure finished: %v", err)
		}
	})

	t.Run("IOSRefusedAtOnce", func(t *testing.T) {
		v, _ := testView(t)
		v.detached.Dispatcher = &refuseIOSView{err: errors.New("closed")}
		v.AppHandle().core.context.IOS = &fakeSwift{}
		api := &PluginAPI[struct{}]{PluginHandle: PluginHandle{"example", v.AppHandle()}}
		if _, err := api.RegisterIOSPlugin(func() uintptr { return 1 }); err == nil || err.Error() != "the webview is unreachable" {
			t.Fatalf("got %v, want the webview is unreachable", err)
		}
	})

	t.Run("AndroidDroppedByRuntime", func(t *testing.T) {
		qr := &queuedAndroidRuntime{}
		h := &AppHandle{handle: qr, core: &AppManager{context: &Context{}}}
		h.app = h
		api := &PluginAPI[struct{}]{PluginHandle: PluginHandle{"example", h}}
		resCh := make(chan error, 1)
		go func() {
			_, err := api.RegisterAndroidPlugin("org.example", "MyPlugin")
			resCh <- err
		}()
		waitFor(t, func() bool { return qr.takeQueued() != nil })
		qr.dropQueued()
		if err := <-resCh; err == nil || !strings.Contains(err.Error(), "failed to receive Android plugin registration result") {
			t.Fatalf("got %v, want dropped-registration error", err)
		}
		// Running the discarded closure afterwards must not execute work.
		qr.takeQueued()(&mobileJNI{}, pluginRef(1), pluginRef(2))
	})

	t.Run("IOSDroppedByRuntime", func(t *testing.T) {
		v, _ := testView(t)
		dv := &refuseIOSView{}
		v.detached.Dispatcher = dv
		v.AppHandle().core.context.IOS = &fakeSwift{}
		api := &PluginAPI[struct{}]{PluginHandle: PluginHandle{"example", v.AppHandle()}}
		resCh := make(chan error, 1)
		go func() {
			_, err := api.RegisterIOSPlugin(func() uintptr { return 1 })
			resCh <- err
		}()
		waitFor(t, func() bool { return dv.takeQueued() != nil })
		dv.dropQueued()
		if err := <-resCh; err == nil || !strings.Contains(err.Error(), "failed to receive iOS plugin registration result") {
			t.Fatalf("got %v, want dropped-registration error", err)
		}
		dv.takeQueued()(uintptr(1))
	})

	t.Run("AndroidRunCommandDropped", func(t *testing.T) {
		qr := &queuedAndroidRuntime{}
		h := &AppHandle{handle: qr, core: &AppManager{context: &Context{}}}
		h.app = h
		ph := PluginHandle{"example", h}
		got := make(chan struct {
			ok   bool
			data json.RawMessage
		}, 1)
		if err := ph.runCommand("android", "ping", json.RawMessage(`{}`), func(ok bool, data json.RawMessage) {
			got <- struct {
				ok   bool
				data json.RawMessage
			}{ok, data}
		}); err != nil {
			t.Fatal(err)
		}
		qr.dropQueued()
		res := <-got
		if res.ok || !strings.Contains(string(res.data), "Android context dropped") {
			t.Fatalf("got ok=%v data=%s, want dropped failure", res.ok, res.data)
		}
	})

	t.Run("AndroidMultipleWindowsDropped", func(t *testing.T) {
		qr := &queuedAndroidRuntime{}
		h := &AppHandle{handle: qr, core: &AppManager{context: &Context{}}}
		h.app = h
		panicked := make(chan any, 1)
		go func() {
			defer func() { panicked <- recover() }()
			_ = h.androidMultipleWindows()
		}()
		waitFor(t, func() bool { return qr.takeQueued() != nil })
		qr.dropQueued()
		if p := <-panicked; p == nil {
			t.Fatal("expected panic when Android SDK query is dropped")
		}
	})

	t.Run("WaitMainThreadJobCoreNilDropped", func(t *testing.T) {
		savedDrop := make(chan func(), 1)
		resCh := make(chan error, 1)
		go func() {
			resCh <- waitMainThreadJob(nil, func(_, dropped func()) error {
				savedDrop <- dropped
				return nil
			}, func() error {
				t.Error("work must not run after drop")
				return nil
			}, "dropped with nil core")
		}()
		(<-savedDrop)()
		if err := <-resCh; err == nil || !strings.Contains(err.Error(), "dropped with nil core") {
			t.Fatalf("got %v, want dropped with nil core", err)
		}
	})
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("timed out waiting for queued job")
}
