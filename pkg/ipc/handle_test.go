package ipc_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type parityService struct{}

type parityArgs struct {
	Name string `json:"name"`
	Age  int    `json:"age,omitempty"`
}

func (parityService) Greet(ctx context.Context, a parityArgs) (string, error) {
	if a.Name == "boom" {
		return "", errors.New("boom error")
	}
	if a.Name == "panic" {
		panic("boom panic")
	}
	trace, _ := ctx.Value(ctxKey{}).(string)
	if trace != "" {
		return a.Name + ":" + trace, nil
	}
	return a.Name, nil
}

func (parityService) Ping(msg string) string {
	return "pong:" + msg
}

func (parityService) Double(n int) int {
	return n * 2
}

func (parityService) EchoPtr(p *parityArgs) string {
	if p == nil {
		return "<nil>"
	}
	return p.Name
}

func (parityService) EchoRaw(raw json.RawMessage) string {
	return string(raw)
}

func (parityService) List(a parityArgs) []string {
	if a.Name == "" {
		return nil
	}
	return []string{a.Name}
}

func (parityService) Save(a parityArgs) error {
	if a.Name == "" {
		return errors.New("missing name")
	}
	return nil
}

func (parityService) Version() (string, error) {
	return "1.0.0", nil
}

func (parityService) Ready() bool {
	return true
}

func (parityService) Reset() error {
	return errors.New("reset denied")
}

func normalizeBindError(msg string) string {
	for _, cmd := range []string{"greet", "ping", "double", "echoPtr", "echoRaw", "list", "save", "version", "ready", "reset"} {
		upper := strings.ToUpper(cmd[:1]) + cmd[1:]
		msg = strings.ReplaceAll(msg, "method "+upper+" ", "CMD ")
		msg = strings.ReplaceAll(msg, "command "+cmd+" ", "CMD ")
		msg = strings.ReplaceAll(msg, `command "`+cmd+`"`, "CMD_Q")
	}
	return msg
}

func newParityRouters(t *testing.T) (bound, typed *ipc.Router) {
	t.Helper()
	svc := parityService{}

	bound = ipc.NewRouter()
	if err := bound.BindStruct(svc); err != nil {
		t.Fatalf("BindStruct failed: %v", err)
	}

	typed = ipc.NewRouter()
	ipc.Handle(typed, "greet", svc.Greet)
	ipc.HandleValue(typed, "ping", func(_ context.Context, msg string) string { return svc.Ping(msg) })
	ipc.HandleValue(typed, "double", func(_ context.Context, n int) int { return svc.Double(n) })
	ipc.HandleValue(typed, "echoPtr", func(_ context.Context, p *parityArgs) string { return svc.EchoPtr(p) })
	ipc.HandleValue(typed, "echoRaw", func(_ context.Context, raw json.RawMessage) string { return svc.EchoRaw(raw) })
	ipc.HandleValue(typed, "list", func(_ context.Context, a parityArgs) []string { return svc.List(a) })
	ipc.HandleVoid(typed, "save", func(_ context.Context, a parityArgs) error { return svc.Save(a) })
	ipc.HandleNoArgs(typed, "version", func(_ context.Context) (string, error) { return svc.Version() })
	ipc.HandleNoArgsValue(typed, "ready", func(_ context.Context) bool { return svc.Ready() })
	ipc.HandleAction(typed, "reset", func(_ context.Context) error { return svc.Reset() })
	return bound, typed
}

func TestHandleParityWithBindStruct(t *testing.T) {
	bound, typed := newParityRouters(t)

	cases := []struct {
		name string
		cmd  string
		args string
		ctx  context.Context
	}{
		// Valid inputs and context propagation
		{name: "struct valid", cmd: "greet", args: `{"name":"Alice","age":30}`, ctx: context.WithValue(context.Background(), ctxKey{}, "t1")},
		{name: "struct array fallback", cmd: "greet", args: `[{"name":"Bob"}]`},
		{name: "struct unknown field ignored", cmd: "greet", args: `{"name":"Carol","extra":123}`},
		{name: "struct only unknown field", cmd: "greet", args: `{"unknown":1}`},
		{name: "struct null", cmd: "greet", args: `null`},
		{name: "struct missing arg", cmd: "greet", args: ``},
		{name: "struct wrong field type", cmd: "greet", args: `{"name":123}`},
		{name: "struct wrong top-level type", cmd: "greet", args: `"not-a-struct"`},
		{name: "struct multi-element array", cmd: "greet", args: `[{"name":"a"},{"name":"b"}]`},
		{name: "struct multi-field wrong type", cmd: "greet", args: `{"name":123,"age":"bad"}`},
		{name: "struct error return", cmd: "greet", args: `{"name":"boom"}`},
		{name: "struct panic recovery", cmd: "greet", args: `{"name":"panic"}`},
		{name: "scalar direct", cmd: "ping", args: `"hi"`},
		{name: "scalar array unwrap", cmd: "ping", args: `["hi"]`},
		{name: "scalar object unwrap", cmd: "ping", args: `{"msg":"hi"}`},
		{name: "scalar null", cmd: "ping", args: `null`},
		{name: "scalar missing", cmd: "ping", args: ``},
		{name: "scalar wrong type", cmd: "ping", args: `42`},
		{name: "scalar multi-field object", cmd: "ping", args: `{"a":"x","b":"y"}`},
		{name: "int object unwrap", cmd: "double", args: `{"n":21}`},
		{name: "int wrong type in object", cmd: "double", args: `{"n":"nope"}`},
		{name: "int null", cmd: "double", args: `null`},
		{name: "pointer null", cmd: "echoPtr", args: `null`},
		{name: "pointer valid", cmd: "echoPtr", args: `{"name":"Dana"}`},
		{name: "raw message object", cmd: "echoRaw", args: `{"k":1}`},
		{name: "raw message null", cmd: "echoRaw", args: `null`},
		{name: "raw message invalid json", cmd: "echoRaw", args: `{bad`},
		{name: "nil slice normalized", cmd: "list", args: `{}`},
		{name: "non-empty slice", cmd: "list", args: `{"name":"x"}`},
		{name: "void success", cmd: "save", args: `{"name":"ok"}`},
		{name: "void error", cmd: "save", args: `{}`},
		{name: "void missing", cmd: "save", args: ``},
		{name: "noargs empty", cmd: "version", args: ``},
		{name: "noargs null", cmd: "version", args: `null`},
		{name: "noargs empty object", cmd: "version", args: `{}`},
		{name: "noargs empty array", cmd: "version", args: `[]`},
		{name: "noargs rejects extra object", cmd: "version", args: `{"x":1}`},
		{name: "noargs rejects extra array", cmd: "ready", args: `[1]`},
		{name: "noargs rejects scalar", cmd: "ready", args: `"x"`},
		{name: "action error", cmd: "reset", args: ``},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := tc.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			req := core.InvokeRequest{ID: "1", Cmd: tc.cmd, Args: json.RawMessage(tc.args)}
			want := bound.Handle(ctx, req)
			got := typed.Handle(ctx, req)

			if got.OK != want.OK {
				t.Fatalf("OK mismatch: got=%+v want=%+v", got, want)
			}
			if !reflect.DeepEqual(got.Data, want.Data) {
				t.Fatalf("Data mismatch: got=%#v want=%#v", got.Data, want.Data)
			}
			gotErr := normalizeBindError(got.Error)
			wantErr := normalizeBindError(want.Error)
			if gotErr != wantErr {
				t.Fatalf("Error mismatch:\n got:  %q (norm: %q)\n want: %q (norm: %q)", got.Error, gotErr, want.Error, wantErr)
			}
		})
	}
}

func TestHandlePermissionChecksMatchBindStruct(t *testing.T) {
	bound, typed := newParityRouters(t)

	policy := &ipc.IPCPolicy{
		DefaultDeny: true,
		Rules: []ipc.CapabilityRule{
			{
				ID:              "main-only",
				Windows:         []string{"main"},
				Local:           true,
				AllowedCommands: []string{"greet", "save"},
			},
		},
	}
	bound.SetPolicy(policy)
	typed.SetPolicy(policy)

	checker := func(_ context.Context, cmd string) error {
		if cmd == "save" {
			return errors.New("checker denied")
		}
		return nil
	}
	bound.SetCapabilityChecker(checker)
	typed.SetCapabilityChecker(checker)

	cases := []struct {
		name   string
		window string
		cmd    string
		args   string
		wantOK bool
	}{
		{name: "allowed window and command", window: "main", cmd: "greet", args: `{"name":"ok"}`, wantOK: true},
		{name: "denied by capability checker", window: "main", cmd: "save", args: `{"name":"ok"}`, wantOK: false},
		{name: "denied by policy command", window: "main", cmd: "ping", args: `"hi"`, wantOK: false},
		{name: "denied by policy window", window: "other", cmd: "greet", args: `{"name":"ok"}`, wantOK: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := ipc.WithWindowLabel(context.Background(), tc.window)
			req := core.InvokeRequest{ID: "p", Cmd: tc.cmd, Args: json.RawMessage(tc.args)}
			want := bound.Handle(ctx, req)
			got := typed.Handle(ctx, req)
			if got.OK != tc.wantOK || want.OK != tc.wantOK {
				t.Fatalf("OK mismatch: got=%+v want=%+v wantOK=%v", got, want, tc.wantOK)
			}
			if got.Error != want.Error {
				t.Fatalf("Error mismatch: got=%q want=%q", got.Error, want.Error)
			}
		})
	}
}
