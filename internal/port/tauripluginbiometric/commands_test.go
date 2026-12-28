package tauripluginbiometric

import (
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/internal/port/plugincommand/plugintest"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

type probe struct {
	reason  string
	opts    AuthOptions
	problem *failure
	calls   int
}

func (*probe) status() Status { return Status{IsAvailable: true, BiometryType: 1} }
func (p *probe) authenticate(reason string, opts AuthOptions) *failure {
	p.calls++
	p.reason, p.opts = reason, opts
	return p.problem
}

func TestDesktopCommands(t *testing.T) {
	b := new(probe)
	page := plugintest.Page{Plugin: newPlugin(b)}
	if got := page.Call(t, "status", nil); got != `{"isAvailable":true,"biometryType":1,"error":null,"errorCode":null}` {
		t.Fatal(got)
	}
	if page.Plugin.ExtendAPI(ipc.Invoke{Message: ipc.NewInvokeMessage(&page, "biometric_cipher", ipc.InvokeBody{}, nil)}) {
		t.Fatal("mobile-only command on desktop")
	}
	if got := page.Call(t, "authenticate", map[string]any{"reason": "Test"}); got != "null" || b.reason != "Test" || b.opts != (AuthOptions{}) {
		t.Fatalf("%s: %+v", got, b)
	}
	args := map[string]any{"reason": "확인", "allowDeviceCredential": true, "title": "Test", "subtitle": "One", "cancelTitle": "Cancel", "fallbackTitle": "", "confirmationRequired": false}
	if got := page.Call(t, "authenticate", args); got != "null" || b.reason != "확인" || !b.opts.AllowDeviceCredential || *b.opts.CancelTitle != "Cancel" || *b.opts.FallbackTitle != "" || *b.opts.Title != "Test" || *b.opts.Subtitle != "One" || *b.opts.ConfirmationRequired {
		t.Fatalf("%s: %+v", got, b)
	}
	args["confirmationRequired"] = "on"
	if got := page.Call(t, "authenticate", args); got != "error invalid args `confirmationRequired` for command `authenticate`: invalid type: string \"on\", expected a boolean" || b.calls != 2 {
		t.Fatalf("%s: %d calls", got, b.calls)
	}
}

func TestDesktopRejections(t *testing.T) {
	for _, tc := range []struct {
		problem failure
		want    string
	}{
		{failure{Message: "Canceled by user.", Code: "userCancel"}, `{"code":"userCancel","message":"Canceled by user."}`},
		{failure{Message: "No biometry"}, `{"message":"No biometry"}`},
	} {
		b := &probe{problem: &tc.problem}
		page := plugintest.Page{Plugin: newPlugin(b)}
		ch := make(chan ipc.InvokeResponse, 1)
		resolver := ipc.NewInvokeResolver(&page, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) { ch <- r }, "authenticate", 1, 2)
		msg := ipc.NewInvokeMessage(&page, "authenticate", ipc.NewInvokeBodyJSON(json.RawMessage(`{"reason":"test"}`)), nil)
		if !page.Plugin.ExtendAPI(ipc.Invoke{Message: msg, Resolver: resolver}) {
			t.Fatal("no handler")
		}
		r := <-ch
		if !r.IsErr || string(r.Err.Value) != tc.want {
			t.Errorf("%+v: got %s, want %s", tc.problem, r.Err.Value, tc.want)
		}
	}
}
