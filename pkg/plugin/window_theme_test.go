package plugin_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type themeMock struct {
	extendedWindowMock
	theme string
}

func (m *themeMock) WindowTheme(label string) (string, error) {
	if err := m.check(label); err != nil {
		return "", err
	}
	return m.theme, nil
}

func TestWindowThemeGetterMatchesTauri(t *testing.T) {
	ctrl := &themeMock{extendedWindowMock: *newExtendedWindowMock("main"), theme: "dark"}
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	call := func(args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: plugin.CmdWindowTheme, Args: json.RawMessage(args)})
	}
	if resp := call(`{"label":"main"}`); !resp.OK || resp.Data != "dark" {
		t.Fatalf("theme = %+v, want \"dark\"", resp)
	}
	ctrl.theme = "light"
	if resp := call(`{"label":"main"}`); !resp.OK || resp.Data != "light" {
		t.Fatalf("theme = %+v, want \"light\"", resp)
	}
	if resp := call(`{"label":"ghost"}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeNotFound) {
		t.Fatalf("missing window = %+v, want ERR_NOT_FOUND", resp)
	}
	ctrl.theme = "sepia"
	if resp := call(`{"label":"main"}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInternal) {
		t.Fatalf("bad backend theme = %+v, want ERR_INTERNAL", resp)
	}
}
