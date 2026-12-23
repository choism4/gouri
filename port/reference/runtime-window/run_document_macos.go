// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The scenario "document": an application of the port with the commands that probe-document/src/main.rs has.

//go:build darwin && !ios

package main

import (
	"embed"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
)

//go:embed document
var documentFiles embed.FS

type documentAssets struct{}

func (documentAssets) Iter() (out []tauriutils.AssetEntry) {
	for _, f := range must(documentFiles.ReadDir("document")) {
		out = append(out, tauriutils.AssetEntry{Key: "/" + f.Name(), Data: must(documentFiles.ReadFile("document/" + f.Name()))})
	}
	return
}

func (documentAssets) Get(key tauriutils.AssetKey) ([]byte, bool) {
	data, err := documentFiles.ReadFile("document" + key.String())
	return data, err == nil
}

func (documentAssets) CspHashes(tauriutils.AssetKey) []tauriutils.CspHash { return nil }

// documentValues are the private values of the last two documents. No page can read them, so the program
// takes them from the requests. They must not get into the trace or a log.
type documentValues struct {
	mu        sync.Mutex
	old, live string
	seen      map[string]bool
}

func (v *documentValues) watch(p *rt.PendingWebview) {
	next := p.UriSchemeProtocols["ipc"]
	p.UriSchemeProtocols["ipc"] = func(label string, r http.Request[[]byte], respond func(http.Response[[]byte])) {
		if h, ok := r.Headers.GetStr(ipc.DocumentHeader); ok {
			v.mu.Lock()
			if value := string(h.Bytes()); !v.seen[value] {
				v.seen[value] = true
				v.old, v.live = v.live, value
			}
			v.mu.Unlock()
		}
		next(label, r, respond)
	}
}

// watchedType is the runtime with documentValues in front of the commands.
type watchedType struct {
	rt.RuntimeType
	values *documentValues
}

type watchedRuntime struct {
	rt.Runtime
	values *documentValues
}

type watchedHandle struct {
	rt.RuntimeHandle
	values *documentValues
}

func (t watchedType) New(args rt.RuntimeInitArgs) (rt.Runtime, error) {
	r, err := t.RuntimeType.New(args)
	if err != nil {
		return nil, err
	}
	return watchedRuntime{r, t.values}, nil
}

func (r watchedRuntime) Handle() rt.RuntimeHandle { return watchedHandle{r.Runtime.Handle(), r.values} }

func (h watchedHandle) CreateWindow(p *rt.PendingWindow, after func(rt.RawWindow)) (rt.DetachedWindow, error) {
	h.values.watch(p.Webview)
	return h.RuntimeHandle.CreateWindow(p, after)
}

// withoutPlace is what the port compares: everything before the #.
func withoutPlace(u *url.URL) string {
	page, _, _ := strings.Cut(u.String(), "#")
	return page
}

func quoted(s string) string { return string(must(json.Marshal(s))) }

func init() { recordDocument = runDocument }

func runDocument(rec *recorder) int32 {
	values := &documentValues{seen: map[string]bool{}}
	runtimeType := watchedType{tauriruntimewry.Type{System: tauriruntimewry.NativeSystem()}, values}
	config := tauriutils.DefaultConfig()
	config.App.Windows = nil
	authority := must(ipc.NewRuntimeAuthority(nil, &acl.Resolved{}, acl.TargetMacOS))
	context := tauri.NewContext(config, documentAssets{}, nil, nil,
		tauriutils.PackageInfo{Name: "test", Version: "0.1.0"}, tauri.NewBrownfieldPattern(), authority, nil)
	context.Dev = true // like the other program, which has no feature custom-protocol

	var commit atomic.Pointer[url.URL]
	b := tauri.NewBuilder(runtimeType)
	b = must(b.EnableMacOSDefaultMenu(false))
	b = must(b.OnPageLoad(func(_ *tauri.Webview, p tauri.PageLoadPayload) {
		name := "Finished"
		if p.Event == rt.PageLoadEventStarted {
			name = "Started"
			commit.Store(p.URL)
		}
		rec.event("page load "+name, p.URL.String())
	}))
	b = must(b.InvokeHandler(func(invoke ipc.Invoke) bool {
		var args struct {
			Value         any
			Start         string
			Kind, Channel string
			From          string
		}
		if err := json.Unmarshal(invoke.Message.Payload().IntoJSON(), &args); err != nil {
			return false
		}
		switch invoke.Message.Command() {
		case "report":
			rec.fact("value", args.Value, nil)
			rec.fact("commit", withoutPlace(must(url.Parse(args.Start))) == withoutPlace(commit.Load()), nil)
			rec.event("report", nil)
			_ = invoke.Resolver.ResolveAny(nil)
		case "send":
			body := ipc.InvokeResponseBody{JSON: quoted(strings.Repeat("x", 9000))}
			if args.Kind == "raw" {
				raw := make([]byte, 2048)
				for i := range raw {
					raw[i] = byte(i % 251)
				}
				body = ipc.InvokeResponseBody{Kind: ipc.InvokeResponseBodyRaw, Raw: raw}
			}
			channel := must(ipc.ParseJavaScriptChannelID(args.Channel)).ChannelOn(invoke.Message.Webview())
			rec.fact("send", "ok", channel.Send(body))
			channel.Close()
			_ = invoke.Resolver.ResolveAny(nil)
		case "secret":
			rec.fact("ran", true, nil)
			_ = invoke.Resolver.ResolveAny("the secret")
		default:
			return false
		}
		return true
	}))
	var window *tauri.WebviewWindow
	b = must(b.Setup(func(app *tauri.App) (err error) {
		window, err = tauri.NewWebviewWindowBuilder(app, "main", tauriutils.DefaultWebviewUrl()).
			Title("Document").InnerSize(640, 480).Position(60, 80).Build()
		return
	}))
	app := must(b.Build(context))
	key := app.InvokeKey()
	return must(app.RunReturn(func(h *tauri.AppHandle, e tauri.RunEvent) {
		switch e := e.Runtime.(type) {
		case rt.RunEventReady:
			rec.event("Ready", nil)
			go scriptDocument(rec, h, window, key, values)
		case rt.RunEventExitRequested:
			rec.event("ExitRequested", e.Code)
		case rt.RunEventExit:
			rec.event("Exit", nil)
		}
	}))
}

func scriptDocument(rec *recorder, h *tauri.AppHandle, window *tauri.WebviewWindow, key string, values *documentValues) {
	var steps []struct {
		Name, Script string
		Asks, Loads  bool
	}
	if err := json.Unmarshal(must(documentFiles.ReadFile("document/steps.json")), &steps); err != nil {
		panic(err)
	}
	rec.settle(event{"page load Finished", nil})
	for _, s := range steps {
		rec.cut(s.Name)
		if s.Asks {
			rec.fact("ran", false, nil)
		}
		values.mu.Lock()
		script := strings.NewReplacer("KEY", quoted(key), "OLD", quoted(values.old), "LIVE", quoted(values.live)).Replace(s.Script)
		values.mu.Unlock()
		rec.fact("eval", "ok", window.Eval(script))
		wanted := event{"report", nil}
		if s.Loads {
			wanted.Name = "page load Finished"
		}
		rec.settle(wanted)
	}
	rec.cut("exit")
	values.mu.Lock()
	rec.fact("values", len(values.seen), nil)
	values.mu.Unlock()
	rec.fact("exit", "ok", h.Exit(7))
}
