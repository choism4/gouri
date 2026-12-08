package notification_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin/notification"
)

type mockNotificationBackend struct {
	sent       []notification.NotificationOptions
	granted    bool
	reqState   notification.PermissionState
	notifyErr  error
}

func (m *mockNotificationBackend) Notify(_ context.Context, opts notification.NotificationOptions) error {
	if m.notifyErr != nil {
		return m.notifyErr
	}
	m.sent = append(m.sent, opts)
	return nil
}

func (m *mockNotificationBackend) IsPermissionGranted(_ context.Context) (bool, error) {
	return m.granted, nil
}

func (m *mockNotificationBackend) RequestPermission(_ context.Context) (notification.PermissionState, error) {
	return m.reqState, nil
}

func TestNotificationPluginCommands(t *testing.T) {
	backend := &mockNotificationBackend{
		granted:  true,
		reqState: notification.PermissionGranted,
	}
	p := notification.New(notification.WithBackend(backend))
	if p.Name() != notification.PluginName {
		t.Fatalf("Name() = %q, want %q", p.Name(), notification.PluginName)
	}

	r := ipc.NewRouter()
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}

	// Flat payload
	resp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "1",
		Cmd:  notification.CmdNotify,
		Args: json.RawMessage(`{"title":"Build Complete","body":"All checks passed","subtitle":"CI","sound":"Glass"}`),
	})
	if !resp.OK {
		t.Fatalf("notify flat failed: %+v", resp)
	}

	// Nested {options: ...} payload (Tauri v2 compat)
	resp = r.Handle(context.Background(), core.InvokeRequest{
		ID:   "2",
		Cmd:  notification.CmdNotify,
		Args: json.RawMessage(`{"options":{"title":"Nested Title","body":"Hello"}}`),
	})
	if !resp.OK {
		t.Fatalf("notify nested failed: %+v", resp)
	}

	if len(backend.sent) != 2 {
		t.Fatalf("expected 2 notifications, got %d", len(backend.sent))
	}
	if backend.sent[0].Title != "Build Complete" || backend.sent[0].Subtitle != "CI" || backend.sent[0].Sound != "Glass" {
		t.Fatalf("unexpected first notification: %+v", backend.sent[0])
	}
	if backend.sent[1].Title != "Nested Title" || backend.sent[1].Body != "Hello" {
		t.Fatalf("unexpected second notification: %+v", backend.sent[1])
	}

	// Empty title rejected
	resp = r.Handle(context.Background(), core.InvokeRequest{
		ID:   "3",
		Cmd:  notification.CmdNotify,
		Args: json.RawMessage(`{"title":"   ","body":"Missing title"}`),
	})
	if resp.OK || !strings.Contains(resp.Error, "ERR_INVALID_ARGS") {
		t.Fatalf("expected ERR_INVALID_ARGS for empty title, got %+v", resp)
	}

	// Permission queries
	resp = r.Handle(context.Background(), core.InvokeRequest{
		ID:  "4",
		Cmd: notification.CmdIsPermissionGranted,
	})
	if !resp.OK || resp.Data != true {
		t.Fatalf("is_permission_granted = %+v, want true", resp)
	}

	resp = r.Handle(context.Background(), core.InvokeRequest{
		ID:  "5",
		Cmd: notification.CmdRequestPermission,
	})
	if !resp.OK || resp.Data != "granted" {
		t.Fatalf("request_permission = %+v, want granted", resp)
	}
}

func TestBuildAppleScriptEscaping(t *testing.T) {
	script := notification.BuildAppleScript(notification.NotificationOptions{
		Title:    `Say "Hi" \ now`,
		Body:     "Line1\nLine2\tTab",
		Subtitle: "Sub",
		Sound:    "Ping",
	})
	want := `display notification "Line1\nLine2\tTab" with title "Say \"Hi\" \\ now" subtitle "Sub" sound name "Ping"`
	if script != want {
		t.Fatalf("BuildAppleScript =\n%s\nwant:\n%s", script, want)
	}
}

func TestBuildWindowsToastXMLAndEncodedCommand(t *testing.T) {
	xmlStr := notification.BuildWindowsToastXML(notification.NotificationOptions{
		Title:    `Alert <script> & "test"`,
		Subtitle: "CI's sub",
		Body:     "Done\x00 & verified",
	})
	if strings.Contains(xmlStr, "<script>") || strings.ContainsRune(xmlStr, '\x00') {
		t.Fatalf("unescaped XML or NUL in Windows toast payload: %s", xmlStr)
	}
	if !strings.Contains(xmlStr, "&lt;script&gt;") || !strings.Contains(xmlStr, "&amp;") {
		t.Fatalf("expected XML entities in toast payload: %s", xmlStr)
	}

	ps := notification.BuildWindowsToastScript(notification.NotificationOptions{
		Title: "Build Finished",
		Body:  "OK",
	})
	if !strings.Contains(ps, "ToastNotificationManager") {
		t.Fatalf("expected ToastNotificationManager in PowerShell script: %s", ps)
	}
	encoded := notification.EncodePowerShellUTF16LE(ps)
	if len(encoded) < 20 {
		t.Fatalf("unexpected short EncodedCommand output: %q", encoded)
	}
}
