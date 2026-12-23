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
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

type mobileJNI struct {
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
	return pluginRef(3), h.e.mark("class " + name)
}
func (h mobileRuntime) RunOnAndroidContext(f func(any, any, any)) {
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

func (v mobileView) WithWebview(f func(any)) error {
	if v.b == nil {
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
	b := &fakeRTBuilder{}
	s := windowBuilderState{manager: w, rtBuilder: b}
	for _, os := range []string{"android", "ios"} {
		if err := s.inheritMobileOwner(os); err != nil {
			t.Fatal(err)
		}
	}
	s.createdByActivityNameSet = true
	s.requestedBySceneIDSet = true
	for _, os := range []string{"android", "ios"} {
		if err := s.inheritMobileOwner(os); err != nil {
			t.Fatal(err)
		}
	}
	s = windowBuilderState{manager: app, rtBuilder: b}
	for _, os := range []string{"android", "ios"} {
		if err := s.inheritMobileOwner(os); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(b.calls, ",") != `CreatedByActivityName("Main"),RequestedBySceneIdentifier("scene")` {
		t.Fatal(b.calls)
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

func (v *deferredMobileView) WithWebview(f func(any)) error { v.queued = f; return nil }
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
