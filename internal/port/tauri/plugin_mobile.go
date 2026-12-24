// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/plugin/mobile.rs.

package tauri

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	jni "github.com/choism4/gouri/internal/port/wry/android"
)

type ErrorResponse struct {
	Code    *string `json:"code"`
	Message *string `json:"message"`
}

func (e ErrorResponse) Error() string {
	var s string
	if e.Code != nil {
		s = "[" + *e.Code + "]"
		if e.Message != nil {
			s += " - "
		}
	}
	if e.Message != nil {
		s += *e.Message
	}
	return s
}

type pluginReply func(ok bool, data json.RawMessage)
type pendingPluginCalls struct {
	sync.Mutex
	next  int32
	calls map[int32]pluginReply
}

var mobileCalls pendingPluginCalls

// Reserve before entering native code, which may answer synchronously. No
// timeout is implied by the Rust API. An unanswered call stays pending.
func (p *pendingPluginCalls) reserve(f pluginReply) int32 {
	p.Lock()
	defer p.Unlock()
	if p.calls == nil {
		p.calls = make(map[int32]pluginReply)
	}
	for {
		id := p.next
		p.next++
		if _, busy := p.calls[id]; !busy {
			p.calls[id] = f
			return id
		}
	}
}
func (p *pendingPluginCalls) take(id int32) pluginReply {
	p.Lock()
	defer p.Unlock()
	f := p.calls[id]
	delete(p.calls, id)
	return f
}
func rejectMobile(f pluginReply, err error) { data, _ := json.Marshal(err.Error()); f(false, data) }

// Both platforms cross a serde_json::Value boundary before handing a
// response to application code. Resolve duplicate keys first and reject
// malformed Unicode instead of substituting replacement characters.
func mobileJSON(data []byte) (json.RawMessage, error) {
	tree, err := serdejson.Parse(data)
	if err != nil {
		return nil, err
	}
	text, err := serdejson.Marshal(serdejson.Generic(tree))
	return json.RawMessage(text), err
}
func (p *pendingPluginCalls) answer(id int32, ok bool, data string) {
	f := p.take(id)
	if f == nil {
		return
	}
	raw, err := mobileJSON([]byte(data))
	// A malformed Android answer panics in Rust. Never unwind across JNI.
	if err != nil {
		rejectMobile(f, fmt.Errorf("%v, data: %s", err, data))
		return
	}
	f(ok, raw)
}
func HandleAndroidPluginResponse(id int32, success, failure *string) {
	switch {
	case success != nil && failure != nil:
		AndroidPluginFailure(id, errors.New("both success and error supplied"))
	case success != nil:
		mobileCalls.answer(id, true, *success)
	case failure != nil:
		mobileCalls.answer(id, false, *failure)
	default:
		mobileCalls.answer(id, true, "null")
	}
}

// AndroidPluginFailure also consumes the entry on JNI failure. Unlike the
// cloned Rust error path this cannot leave a live sender or answer twice.
func AndroidPluginFailure(id int32, err error) {
	if f := mobileCalls.take(id); f != nil {
		rejectMobile(f, err)
	}
}
func SendChannelData(id uint64, data string) error {
	return sendChannelData(ipc.MobileChannel, id, data)
}
func sendChannelData(lookup func(uint32) ipc.Channel, id uint64, data string) error {
	ch := lookup(uint32(id))
	if ch.IsZero() {
		return nil
	}
	defer ch.Close()
	raw, err := mobileJSON([]byte(data))
	if err != nil {
		return err
	}
	return ch.SendValue(raw)
}

// The native runtime supplies the local JNI frame. Only string creation,
// construction and method calls are needed inside that frame.
type androidWebviewHandle = jni.JniHandle
type pluginRef = jni.Ref
type pluginArg = jni.Arg
type pluginValue = jni.Value
type pluginEnv interface {
	String(string) (pluginRef, error)
	New(pluginRef, string, ...pluginRef) (pluginRef, error)
	Call(pluginRef, string, string, ...pluginArg) (pluginValue, error)
}

var _ pluginEnv = (jni.Env)(nil)

type androidContext struct {
	env            pluginEnv
	activity, view pluginRef
}

func borrowAndroid(env, activity, view any) (androidContext, error) {
	e, ok := env.(pluginEnv)
	a, _ := activity.(pluginRef)
	v, hasView := view.(pluginRef)
	if !ok || a == 0 || view != nil && !hasView {
		return androidContext{}, MissingSliceError{"Android JNI context"}
	}
	return androidContext{e, a, v}, nil
}
func (c androidContext) managerCall(name, sig string, args ...pluginArg) error {
	m, err := c.env.Call(c.activity, "getPluginManager", "()Lapp/tauri/plugin/PluginManager;")
	if err != nil {
		return err
	}
	if m.Object == 0 {
		return errors.New("getPluginManager returned null")
	}
	_, err = c.env.Call(m.Object, name, sig, args...)
	return err
}
func (c androidContext) run(id int32, name, command, payload string) error {
	args := []pluginArg{{Int: id}}
	for _, s := range []string{name, command, payload} {
		r, err := c.env.String(s)
		if err != nil {
			return err
		}
		args = append(args, pluginArg{Object: r})
	}
	return c.managerCall("runCommand", "(ILjava/lang/String;Ljava/lang/String;Ljava/lang/String;)V", args...)
}
func (c androidContext) load(h rt.RuntimeHandle, class, name, config string) error {
	cls, err := h.FindClass(c.env, c.activity, class)
	if err != nil {
		return err
	}
	ref, ok := cls.(pluginRef)
	if !ok || ref == 0 {
		return errors.New("invalid Android plugin class")
	}
	instance, err := c.env.New(ref, "(Landroid/app/Activity;)V", c.activity)
	if err != nil {
		return err
	}
	// Rust obtains the manager before converting either string.
	m, err := c.env.Call(c.activity, "getPluginManager", "()Lapp/tauri/plugin/PluginManager;")
	if err != nil {
		return err
	}
	if m.Object == 0 {
		return errors.New("getPluginManager returned null")
	}
	n, err := c.env.String(name)
	if err != nil {
		return err
	}
	cfg, err := c.env.String(config)
	if err != nil {
		return err
	}
	_, err = c.env.Call(m.Object, "load", "(Landroid/webkit/WebView;Ljava/lang/String;Lapp/tauri/plugin/Plugin;Ljava/lang/String;)V", pluginArg{Object: c.view}, pluginArg{Object: n}, pluginArg{Object: instance}, pluginArg{Object: cfg})
	return err
}
func (p *PluginAPI[C]) mobileConfig() (string, error) {
	if len(p.raw) == 0 {
		return "null", nil
	}
	raw, err := mobileJSON(p.raw)
	return string(raw), err
}

// waitMainThreadJob runs work inside post through AppManager.jobs so that if
// the event loop ends before work runs (or work panics before sending), the
// caller receives an error instead of waiting forever.
//
// Runtime limitation: tauriruntime.RuntimeHandle.RunOnAndroidContext and
// tauriruntime.WebviewDispatch.WithWebview do not expose a per-closure drop
// signal if a single closure is discarded while the event loop is still running.
func waitMainThreadJob(core *AppManager, post func(run, dropped func()) error, work func() error, droppedMsg string) error {
	done := make(chan error, 1)
	var mu sync.Mutex
	var state uint8 // 0 pending, 1 running, 2 dropped
	drop := func() {
		mu.Lock()
		if state == 0 {
			state = 2
			close(done)
		}
		mu.Unlock()
	}
	send := func() {
		mu.Lock()
		if state != 0 {
			mu.Unlock()
			return
		}
		state = 1
		mu.Unlock()
		var err error
		completed := false
		defer func() {
			mu.Lock()
			if state == 1 {
				state = 2
				if completed {
					done <- err
				} else {
					close(done)
				}
			}
			mu.Unlock()
		}()
		err = work()
		completed = true
	}
	var err error
	if core == nil {
		err = post(send, drop)
	} else {
		err = core.jobs.run(func(run func()) error { return post(run, drop) }, send, drop)
	}
	if err != nil {
		return err
	}
	if callErr, ok := <-done; ok {
		return callErr
	}
	return errors.New(droppedMsg)
}

func (p *PluginAPI[C]) RegisterAndroidPlugin(identifier, class string) (PluginHandle, error) {
	if p.handle == nil || p.handle.handle == nil {
		return PluginHandle{}, MissingSliceError{"Android runtime handle"}
	}
	cfg, err := p.mobileConfig()
	if err != nil {
		return PluginHandle{}, err
	}
	h := p.handle.handle
	type androidArgs struct{ env, activity, view any }
	args := new(androidArgs)
	err = waitMainThreadJob(
		p.handle.core,
		func(run, dropped func()) error {
			h.RunOnAndroidContext(func(env, activity, view any) {
				args.env, args.activity, args.view = env, activity, view
				run()
			}, dropped)
			return nil
		},
		func() error {
			c, err := borrowAndroid(args.env, args.activity, args.view)
			if err == nil {
				err = c.load(h, strings.ReplaceAll(identifier, ".", "/")+"/"+class, p.name, cfg)
			}
			return err
		},
		"failed to receive Android plugin registration result",
	)
	if err != nil {
		return PluginHandle{}, fmt.Errorf("jni error: %w", err)
	}
	return p.PluginHandle, nil
}
func (p *PluginAPI[C]) RegisterIOSPlugin(init IOSPluginBinding) (PluginHandle, error) {
	if p.handle == nil || init == nil {
		return PluginHandle{}, MissingSliceError{"iOS plugin initializer"}
	}
	cfg, err := p.mobileConfig()
	if err != nil {
		return PluginHandle{}, err
	}
	bridge := p.handle.iosBridge()
	if bridge == nil {
		return PluginHandle{}, MissingSliceError{"iOS register_plugin"}
	}
	register := func(v any) error { return bridge.RegisterPlugin(p.name, init, cfg, v) }
	for _, w := range p.handle.Webviews() {
		var view any
		var refused bool
		err := waitMainThreadJob(
			p.handle.core,
			func(run, dropped func()) error {
				if err := w.WithWebview(func(v PlatformWebview) {
					view = v.Inner
					run()
				}, dropped); err != nil {
					refused = true
					return err
				}
				return nil
			},
			func() error { return register(view) },
			"failed to receive iOS plugin registration result",
		)
		if refused {
			return PluginHandle{}, errors.New("the webview is unreachable")
		}
		if err != nil {
			return PluginHandle{}, err
		}
		return p.PluginHandle, nil
	}
	if err := register(nil); err != nil {
		return PluginHandle{}, err
	}
	return p.PluginHandle, nil
}

func (p PluginHandle) runCommand(os, cmd string, data json.RawMessage, f pluginReply) error {
	if p.handle == nil {
		return MissingSliceError{"mobile plugin application"}
	}
	switch os {
	case "android":
		h := p.handle.handle
		if h == nil {
			return MissingSliceError{"Android runtime handle"}
		}
		id := mobileCalls.reserve(f)
		// Runtime owns thread attachment and the local JNI frame. Capture strings
		// only. No local or global reference survives the callback.
		h.RunOnAndroidContext(func(env, activity, view any) {
			c, err := borrowAndroid(env, activity, view)
			if err == nil {
				err = c.run(id, p.name, cmd, string(data))
			}
			if err != nil {
				AndroidPluginFailure(id, err)
			}
		}, func() {
			AndroidPluginFailure(id, errors.New("Android context dropped"))
		})
	case "ios":
		b := p.handle.iosBridge()
		if b == nil {
			return MissingSliceError{"iOS run_plugin_command"}
		}
		id := mobileCalls.reserve(f)
		if err := b.RunPluginCommand(id, p.name, cmd, string(data), HandleIOSPluginResponse, SendChannelData); err != nil && mobileCalls.take(id) != nil {
			return err
		}
	default:
		return MissingSliceError{"native mobile plugin bridge"}
	}
	return nil
}

func decodePluginResponse(ok bool, data json.RawMessage, dst any) error {
	var rejected ErrorResponse
	if !ok {
		dst = &rejected
		if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
			return errors.New("failed to deserialize response: expected error object")
		}
	}
	if dst == nil {
		dst = new(any)
	}
	if err := ipc.NewInvokeResponseBodyJSON(string(data)).DeserializeInto(dst); err != nil {
		return fmt.Errorf("failed to deserialize response: %w", err)
	}
	if !ok {
		return rejected
	}
	return nil
}

// MobilePluginResponse owns the JSON after the native callback returns.
// As in the Rust future, the receiver runs user-defined deserializers.
type MobilePluginResponse struct {
	ok   bool
	data json.RawMessage
	err  error
}

func (r MobilePluginResponse) Decode(dst any) error {
	if r.err != nil {
		return r.err
	}
	return decodePluginResponse(r.ok, r.data, dst)
}

// RunMobilePluginAsync returns a buffered one-shot receiver. Dropping the
// receiver cannot block a late reply on the native callback thread.
func (p PluginHandle) RunMobilePluginAsync(command string, payload any) <-chan MobilePluginResponse {
	return p.mobileRequest(runtime.GOOS, command, payload)
}

func (p PluginHandle) mobileRequest(os, command string, payload any) <-chan MobilePluginResponse {
	done := make(chan MobilePluginResponse, 1)
	finish := func(r MobilePluginResponse) { done <- r; close(done) }
	encoded, err := serdejson.Marshal(payload)
	var data json.RawMessage
	if err == nil {
		data, err = mobileJSON([]byte(encoded))
	}
	if err != nil {
		finish(MobilePluginResponse{err: fmt.Errorf("failed to serialize payload: %w", err)})
		return done
	}
	if err = p.runCommand(os, command, data, func(ok bool, data json.RawMessage) { finish(MobilePluginResponse{ok: ok, data: data}) }); err != nil {
		finish(MobilePluginResponse{err: err})
	}
	return done
}

func (p PluginHandle) RunMobilePlugin(command string, payload, dst any) error {
	return (<-p.RunMobilePluginAsync(command, payload)).Decode(dst)
}
