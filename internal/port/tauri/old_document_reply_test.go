// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
)

type lateReplyPolicy struct{}

func (lateReplyPolicy) Scripts(_, _ string, gen, user []rt.InitializationScript) []rt.InitializationScript {
	return append(gen, user...)
}
func (lateReplyPolicy) Refused(_, _, _, _, _ string) {}
func (lateReplyPolicy) OwnDocument(string) bool      { return false }

func (lateReplyPolicy) Authorize(_, _, _, cmd string) (context.Context, string, error) {
	return context.Background(), cmd, nil
}

type lateReplyView struct {
	label    string
	window   string
	url      *url.URL
	evals    []string
	channels []ipc.ProtocolBody
	dispatch func(ipc.AuthorizedInvoke, func(ipc.ProtocolReply))
}

func (v *lateReplyView) Label() string            { return v.label }
func (v *lateReplyView) IsRegistered() bool       { return true }
func (v *lateReplyView) WindowLabel() string      { return v.window }
func (v *lateReplyView) IsLocalURL(*url.URL) bool { return true }
func (v *lateReplyView) URL() (*url.URL, error)   { return v.url, nil }
func (v *lateReplyView) FormatRaw(id uint32, s string) (string, error) {
	return fmt.Sprintf("cb(%d,%s)", id, s), nil
}
func (v *lateReplyView) Eval(js string) error {
	v.evals = append(v.evals, js)
	return nil
}
func (v *lateReplyView) SendChannel(_ uint32, b ipc.ProtocolBody) error {
	v.channels = append(v.channels, b)
	return nil
}
func (v *lateReplyView) Dispatch(a ipc.AuthorizedInvoke, respond func(ipc.ProtocolReply)) bool {
	if v.dispatch != nil {
		v.dispatch(a, respond)
	}
	return true
}

func TestLateOldDocumentReplyBlockedAcrossOrigins(t *testing.T) {
	originA, _ := url.Parse("http://app.localhost/")
	originB, _ := url.Parse("http://other.example/")
	const invokeKey = "01234567890123456789"
	const oldDoc = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	for _, withPolicy := range []bool{false, true} {
		for _, kind := range []string{"direct", "rejected", "channel"} {
			name := fmt.Sprintf("policy=%v/%s", withPolicy, kind)
			t.Run(name, func(t *testing.T) {
				auth, err := ipc.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetWindows)
				if err != nil {
					t.Fatal(err)
				}
				auth.AllowCommand("ok_cmd", acl.LocalContext())
				auth.AllowCommand("chan_cmd", acl.LocalContext())

				docs := ipc.NewDocuments("main")
				docs.Commit(originA)
				docs.Announce(ipc.CommittedSender{Label: "main", URL: originA.String(), MainFrame: true}, docs.Prefix()+oldDoc+":"+originA.String())
				// Navigate to origin B before the old message arrives.
				docs.Commit(originB)

				v := &lateReplyView{label: "main", window: "main", url: originB}
				v.dispatch = func(_ ipc.AuthorizedInvoke, respond func(ipc.ProtocolReply)) {
					switch kind {
					case "direct":
						respond(ipc.ProtocolReply{Body: ipc.ProtocolBody{Data: []byte(`"secret-A"`)}})
					case "rejected":
						respond(ipc.ProtocolReply{IsErr: true, Body: ipc.ProtocolBody{Data: []byte(`"err-A"`)}})
					case "channel":
						respond(ipc.ProtocolReply{Body: ipc.ProtocolBody{Data: []byte(`{"secret":"A"}`)}})
					}
				}
				p := ipc.Protocol{
					Authority: auth,
					InvokeKey: invokeKey,
					Documents: func(ipc.ProtocolView) *ipc.Documents { return docs },
					Lookup:    func(string) ipc.ProtocolView { return v },
				}
				if withPolicy {
					p.Policy = lateReplyPolicy{}
				}
				cmd := "ok_cmd"
				if kind == "rejected" {
					cmd = "denied_cmd"
				} else if kind == "channel" {
					cmd = "chan_cmd"
				}
				body := fmt.Sprintf(`{"__TAURI_DOCUMENT__":"%s","cmd":"%s","callback":1,"error":2,"payload":{},"options":{},"__TAURI_INVOKE_KEY__":"%s"}`, oldDoc, cmd, invokeKey)
				req, err := http.BuildRequest(
					http.NewRequestBuilder().URI(originA.String()).Extension(ipc.CommittedSender{Label: "main", URL: originA.String(), MainFrame: true}),
					body,
				)
				if err != nil {
					t.Fatal(err)
				}
				p.MessageHandler()("main", req)
				if len(v.evals) != 0 || len(v.channels) != 0 {
					t.Fatalf("old document %s reply leaked into origin B: evals=%v channels=%v", kind, v.evals, v.channels)
				}
			})
		}

		// A live document whose announcement was lost on the SAME origin still gets its reply.
		t.Run(fmt.Sprintf("policy=%v/lost_announcement_same_origin", withPolicy), func(t *testing.T) {
			auth, err := ipc.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetWindows)
			if err != nil {
				t.Fatal(err)
			}
			auth.AllowCommand("ok_cmd", acl.LocalContext())
			docs := ipc.NewDocuments("main")
			docs.Commit(originA)
			v := &lateReplyView{label: "main", window: "main", url: originA}
			v.dispatch = func(_ ipc.AuthorizedInvoke, respond func(ipc.ProtocolReply)) {
				respond(ipc.ProtocolReply{Body: ipc.ProtocolBody{Data: []byte(`"still-ok"`)}})
			}
			p := ipc.Protocol{
				Authority: auth,
				InvokeKey: invokeKey,
				Documents: func(ipc.ProtocolView) *ipc.Documents { return docs },
				Lookup:    func(string) ipc.ProtocolView { return v },
			}
			if withPolicy {
				p.Policy = lateReplyPolicy{}
			}
			const lostDoc = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
			body := fmt.Sprintf(`{"__TAURI_DOCUMENT__":"%s","cmd":"ok_cmd","callback":1,"error":2,"payload":{},"options":{},"__TAURI_INVOKE_KEY__":"%s"}`, lostDoc, invokeKey)
			req, err := http.BuildRequest(
				http.NewRequestBuilder().URI(originA.String()).Extension(ipc.CommittedSender{Label: "main", URL: originA.String(), MainFrame: true}),
				body,
			)
			if err != nil {
				t.Fatal(err)
			}
			p.MessageHandler()("main", req)
			if len(v.evals) != 1 || v.evals[0] != `cb(1,"still-ok")` {
				t.Fatalf("same-origin live document lost its reply: evals=%v", v.evals)
			}
		})
	}
}

func TestWebviewOnMessageBlocksOldDocumentAcrossOrigins(t *testing.T) {
	originA, _ := url.Parse("http://app.localhost/")
	originB, _ := url.Parse("http://other.example/")

	for _, withPolicy := range []bool{false, true} {
		t.Run(fmt.Sprintf("policy=%v", withPolicy), func(t *testing.T) {
			auth, err := ipc.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetWindows)
			if err != nil {
				t.Fatal(err)
			}
			auth.AllowCommand("ok_cmd", acl.LocalContext())
			a, err := fakeBuilder().Build(&Context{Authority: auth})
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			if withPolicy {
				a.manager().context.DocumentPolicy = lateReplyPolicy{}
			}
			a.manager().invoke = func(inv ipc.Invoke) bool {
				_ = inv.Resolver.ResolveAny(json.RawMessage(`"secret-A"`))
				return true
			}
			w, err := NewWebviewWindowBuilder(a.Handle(), "main", tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlExternal, Value: originB.String()}).Build()
			if err != nil {
				t.Fatal(err)
			}
			wv := w.Webview
			// Allowed command reply must not reach originB.
			var replies int
			req := ipc.InvokeRequest{
				Command:   "ok_cmd",
				InvokeKey: a.InvokeKey(),
				URL:       originA,
				Callback:  1,
				Error:     2,
				Sender:    ipc.CommittedSender{Label: "main", URL: originA.String(), MainFrame: true},
			}
			wv.OnMessage(req, func(ipc.Webview, string, ipc.InvokeResponse, ipc.CallbackFn, ipc.CallbackFn) {
				replies++
			})
			if replies != 0 {
				t.Fatalf("OnMessage delivered direct reply to originB (%d replies)", replies)
			}

			// Rejected command reply must not reach originB either.
			req.Command = "plugin:fs|read_file"
			wv.OnMessage(req, func(ipc.Webview, string, ipc.InvokeResponse, ipc.CallbackFn, ipc.CallbackFn) {
				replies++
			})
			if replies != 0 {
				t.Fatalf("OnMessage delivered rejected reply to originB (%d replies)", replies)
			}
		})
	}
}
