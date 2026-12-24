// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package document is an application of the port that finds out who may call a command, with the pages and
// steps in this folder. It opens a window. ../probe-document/src/main.rs is the same application with Tauri.
package document

import (
	"embed"
	"encoding/json"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
)

//go:embed *.html *.js steps.json
var files embed.FS

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// Step is a script that the page runs, and what comes of it.
type Step struct {
	Name, Script string
	Asks         bool // for the command "secret"
	Sends        bool // the command "send" puts a message into a channel
	Loads        bool // another page, instead of a report
	Value        any  // what the page reports
	Refused      any  // what it reports in the port, if that refuses the request
	Android      any  // the same there, if it differs
}

// Steps are those of steps.json.
func Steps() (out []Step) {
	if err := json.Unmarshal(must(files.ReadFile("steps.json")), &out); err != nil {
		panic(err)
	}
	for i := range out {
		if s := &out[i]; s.Android != nil && runtime.GOOS == "android" {
			s.Refused = s.Android
		}
	}
	return
}

// Values is how many documents have asked for something in the end, each with one value.
const Values = 2

// Want has the facts of the step besides "eval": those of Tauri, or of the port.
func (s Step) Want(port bool) map[string]any {
	if s.Loads {
		return nil
	}
	out := map[string]any{"value": s.Value, "commit": true}
	refused := port && s.Refused != nil
	if refused {
		out["value"] = s.Refused
	}
	if s.Sends {
		out["send"] = "ok"
	}
	if s.Asks {
		out["ran"] = !refused
	}
	return out
}

// Recorder gets what happens. Settle waits for the event, and then until nothing more happens.
type Recorder interface {
	Event(name string, data any)
	Fact(name string, value any, err error)
	Cut(next string)
	Settle(event string)
}

type assets struct{}

func (assets) Iter() (out []tauriutils.AssetEntry) {
	for _, f := range must(files.ReadDir(".")) {
		out = append(out, tauriutils.AssetEntry{Key: "/" + f.Name(), Data: must(files.ReadFile(f.Name()))})
	}
	return
}

func (assets) Get(key tauriutils.AssetKey) ([]byte, bool) {
	data, err := files.ReadFile(strings.TrimPrefix(key.String(), "/"))
	return data, err == nil
}

func (assets) CspHashes(tauriutils.AssetKey) []tauriutils.CspHash { return nil }

// secrets has the private values of the last two documents. No page can read them, so the program takes
// them from the requests. They must not get into the trace or a log.
type secrets struct {
	mu        sync.Mutex
	old, live string
	seen      map[string]bool
}

func (v *secrets) watch(p *rt.PendingWebview) {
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

// watchedType is the runtime with secrets in front of the commands.
type watchedType struct {
	rt.RuntimeType
	secrets *secrets
}

type watchedRuntime struct {
	rt.Runtime
	secrets *secrets
}

type watchedHandle struct {
	rt.RuntimeHandle
	secrets *secrets
}

func (t watchedType) New(args rt.RuntimeInitArgs) (rt.Runtime, error) {
	r, err := t.RuntimeType.New(args)
	if err != nil {
		return nil, err
	}
	return watchedRuntime{r, t.secrets}, nil
}

func (r watchedRuntime) Handle() rt.RuntimeHandle {
	return watchedHandle{r.Runtime.Handle(), r.secrets}
}

func (h watchedHandle) CreateWindow(p *rt.PendingWindow, after func(rt.RawWindow)) (rt.DetachedWindow, error) {
	if p.Webview != nil {
		h.secrets.watch(p.Webview)
	}
	return h.RuntimeHandle.CreateWindow(p, after)
}

// withoutPlace is what the port compares: everything before the #.
func withoutPlace(u *url.URL) string {
	page, _, _ := strings.Cut(u.String(), "#")
	return page
}

func quoted(s string) string { return string(must(json.Marshal(s))) }

// Run opens the window, takes the page through the steps and ends with the exit code 7. change may add to
// the context what the system needs.
func Run(factory rt.RuntimeType, change func(*tauri.Context), rec Recorder) (int32, error) {
	seen := &secrets{seen: map[string]bool{}}
	config := tauriutils.DefaultConfig()
	config.App.Windows = nil
	target := map[string]acl.Target{"darwin": acl.TargetMacOS, "ios": acl.TargetIOS, "android": acl.TargetAndroid, "windows": acl.TargetWindows, "linux": acl.TargetLinux}[runtime.GOOS]
	authority := must(ipc.NewRuntimeAuthority(nil, &acl.Resolved{}, target))
	context := tauri.NewContext(config, assets{}, nil, nil,
		tauriutils.PackageInfo{Name: "test", Version: "0.1.0"}, tauri.NewBrownfieldPattern(), authority, nil)
	if change != nil {
		change(context)
	}

	var commit atomic.Pointer[url.URL]
	b := tauri.NewBuilder(watchedType{factory, seen})
	b = must(b.EnableMacOSDefaultMenu(false))
	b = must(b.OnPageLoad(func(_ *tauri.Webview, p tauri.PageLoadPayload) {
		name := "Finished"
		if p.Event == rt.PageLoadEventStarted {
			name = "Started"
			commit.Store(p.URL)
		}
		rec.Event("page load "+name, p.URL.String())
	}))
	b = must(b.InvokeHandler(func(invoke ipc.Invoke) bool {
		var args struct {
			Value                any
			Start, Kind, Channel string
		}
		switch invoke.Message.Command() {
		case "report":
			if json.Unmarshal(invoke.Message.Payload().IntoJSON(), &args) != nil {
				return false
			}
			start, err := url.Parse(args.Start)
			rec.Fact("value", args.Value, nil)
			rec.Fact("commit", err == nil && withoutPlace(start) == withoutPlace(commit.Load()), err)
			rec.Event("report", nil)
			_ = invoke.Resolver.ResolveAny(nil)
		case "send":
			if json.Unmarshal(invoke.Message.Payload().IntoJSON(), &args) != nil {
				return false
			}
			body := ipc.InvokeResponseBody{JSON: quoted(strings.Repeat("x", 9000))}
			if args.Kind == "raw" {
				raw := make([]byte, 2048)
				for i := range raw {
					raw[i] = byte(i % 251)
				}
				body = ipc.InvokeResponseBody{Kind: ipc.InvokeResponseBodyRaw, Raw: raw}
			}
			id, err := ipc.ParseJavaScriptChannelID(args.Channel)
			if err != nil {
				return false
			}
			channel := id.ChannelOn(invoke.Message.Webview())
			rec.Fact("send", "ok", channel.Send(body))
			channel.Close()
			_ = invoke.Resolver.ResolveAny(nil)
		case "secret":
			rec.Fact("ran", true, nil)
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
	app, err := b.Build(context)
	if err != nil {
		return 0, err
	}
	key := app.InvokeKey()
	return app.RunReturn(func(h *tauri.AppHandle, e tauri.RunEvent) {
		switch e := e.Runtime.(type) {
		case rt.RunEventReady:
			rec.Event("Ready", nil)
			go script(rec, h, window, key, seen)
		case rt.RunEventExitRequested:
			rec.Event("ExitRequested", e.Code)
		case rt.RunEventExit:
			rec.Event("Exit", nil)
		}
	})
}

func script(rec Recorder, h *tauri.AppHandle, window *tauri.WebviewWindow, key string, seen *secrets) {
	rec.Settle("page load Finished")
	for _, s := range Steps() {
		rec.Cut(s.Name)
		if s.Asks {
			rec.Fact("ran", false, nil)
		}
		seen.mu.Lock()
		script := strings.NewReplacer("KEY", quoted(key), "OLD", quoted(seen.old), "LIVE", quoted(seen.live)).Replace(s.Script)
		seen.mu.Unlock()
		rec.Fact("eval", "ok", window.Eval(script))
		if s.Loads {
			rec.Settle("page load Finished")
		} else {
			rec.Settle("report")
		}
	}
	rec.Cut("exit")
	seen.mu.Lock()
	rec.Fact("values", len(seen.seen), nil)
	seen.mu.Unlock()
	rec.Fact("exit", "ok", h.Exit(7))
}
