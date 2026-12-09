package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type attentionMock struct {
	extendedWindowMock
	requests []string
	fail     error
}

func (m *attentionMock) RequestWindowAttention(label, kind string) error {
	if err := m.check(label); err != nil {
		return err
	}
	if m.fail != nil {
		return m.fail
	}
	m.requests = append(m.requests, label+":"+kind)
	return nil
}

func TestRequestUserAttentionMatchesTauri(t *testing.T) {
	ctrl := &attentionMock{extendedWindowMock: *newExtendedWindowMock("main")}
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	call := func(args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: plugin.CmdWindowRequestUserAttention, Args: json.RawMessage(args)})
	}

	for _, args := range []string{
		`{"label":"main","value":{"type":"Critical"}}`,
		`{"label":"main","value":{"type":"Informational"}}`,
		`{"label":"main","value":null}`,
	} {
		if resp := call(args); !resp.OK {
			t.Fatalf("request_user_attention(%s) = %+v", args, resp)
		}
	}
	want := []string{"main:critical", "main:informational", "main:"}
	if strings.Join(ctrl.requests, ",") != strings.Join(want, ",") {
		t.Fatalf("requests = %q, want %q", ctrl.requests, want)
	}

	if resp := call(`{"label":"main","value":{"type":"Loud"}}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("unknown type = %+v, want ERR_INVALID_ARGS", resp)
	}
	if resp := call(`{"label":"ghost","value":null}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeNotFound) {
		t.Fatalf("missing window = %+v, want ERR_NOT_FOUND", resp)
	}
	ctrl.fail = errors.ErrUnsupported
	if resp := call(`{"label":"main","value":{"type":"Critical"}}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeUnsupported) {
		t.Fatalf("backend unsupported = %+v, want ERR_UNSUPPORTED", resp)
	}
}
