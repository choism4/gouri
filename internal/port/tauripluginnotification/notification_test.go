// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Tests mirroring tauri-plugin-notification 2.8.1 src/desktop.rs tests plus
// command dispatch and model serialization tests.

package tauripluginnotification

import (
	"encoding/json"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

func testInvoke(cmd string, args map[string]any) (ipc.Invoke, *captureResolver) {
	raw, _ := json.Marshal(args)
	res := &captureResolver{done: make(chan struct{})}
	msg := ipc.NewInvokeMessage(nil, cmd, ipc.NewInvokeBodyJSON(json.RawMessage(raw)), nil)
	return ipc.Invoke{
		Message:  msg,
		Resolver: res.resolver(cmd),
	}, res
}

type captureResolver struct {
	mu       sync.Mutex
	resolved bool
	rejected bool
	body     ipc.InvokeResponseBody
	err      *ipc.InvokeError
	done     chan struct{}
	once     sync.Once
}

func (c *captureResolver) resolver(cmd string) ipc.InvokeResolver {
	return ipc.NewInvokeResolver(nil, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) {
		c.mu.Lock()
		if !r.IsErr {
			c.resolved = true
			c.body = r.Ok
		} else {
			c.rejected = true
			e := r.Err
			c.err = &e
		}
		c.mu.Unlock()
		c.once.Do(func() { close(c.done) })
	}, cmd, 1, 2)
}

func TestPerformedActionReachesHandlers(t *testing.T) {
	s := newShared()
	if s.hasListeners() {
		t.Fatal("expected no listeners")
	}
	type seenItem struct {
		actionID string
		id       int32
		title    string
	}
	var seen []seenItem
	s.handlers = append(s.handlers, func(p *ActionPerformed) {
		item := seenItem{actionID: p.ActionID}
		if p.Notification != nil {
			item.id = p.Notification.ID
			if p.Notification.Title != nil {
				item.title = *p.Notification.Title
			}
		}
		seen = append(seen, item)
	})
	if !s.hasListeners() {
		t.Fatal("expected listeners after adding handler")
	}
	data := map[string]any{"id": 7, "title": "Standup"}
	s.dispatch(performedPayload("tap", data))
	s.dispatch(performedPayload("snooze", data))
	if len(seen) != 2 || seen[0] != (seenItem{"tap", 7, "Standup"}) || seen[1] != (seenItem{"snooze", 7, "Standup"}) {
		t.Fatalf("unexpected seen: %+v", seen)
	}
}

func TestUnreadableNotificationStillReportsAction(t *testing.T) {
	raw := []byte(`{"actionId":"tap","inputValue":null,"notification":{"id":"not a number"}}`)
	var p ActionPerformed
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if p.ActionID != "tap" || p.Notification != nil {
		t.Fatalf("unexpected ActionPerformed: %+v", p)
	}
}

func TestListenersOfGonePageStopTracking(t *testing.T) {
	n := initDesktop(nil)
	n.registerListener(actionPerformedEvent, nil, "main", "main")
	n.registerListener(actionPerformedEvent, nil, "side", "other")
	n.removeWebviewListeners("main")
	if !n.shared.hasListeners() {
		t.Fatal("side listener should still exist")
	}
	n.removeWindowListeners("other")
	if n.shared.hasListeners() {
		t.Fatal("all listeners should be gone")
	}
}

func TestHandlerMayRegisterAnotherHandler(t *testing.T) {
	s := newShared()
	s.handlers = append(s.handlers, func(_ *ActionPerformed) {
		s.mu.Lock()
		s.handlers = append(s.handlers, func(_ *ActionPerformed) {})
		s.mu.Unlock()
	})
	s.dispatch(performedPayload("tap", nil))
	if len(s.handlers) != 2 {
		t.Fatalf("expected 2 handlers, got %d", len(s.handlers))
	}
}

func TestPermissionCommandsMatchDesktopOracle(t *testing.T) {
	n := initDesktop(nil)
	h := n.extendAPI()

	inv, res := testInvoke("is_permission_granted", map[string]any{})
	if !h(inv) {
		t.Fatal("is_permission_granted not handled")
	}
	<-res.done
	if !res.resolved || string(res.body.JSON) != "true" {
		t.Fatalf("is_permission_granted = resolved:%v body:%q err:%+v", res.resolved, string(res.body.JSON), res.err)
	}

	inv, res = testInvoke("request_permission", map[string]any{})
	if !h(inv) {
		t.Fatal("request_permission not handled")
	}
	<-res.done
	if !res.resolved || string(res.body.JSON) != `"granted"` {
		t.Fatalf("request_permission = resolved:%v body:%q err:%+v", res.resolved, string(res.body.JSON), res.err)
	}

	inv, _ = testInvoke("unknown_cmd", map[string]any{})
	if h(inv) {
		t.Fatal("unknown_cmd should not be handled")
	}
}

func TestRegisterActionTypesAndRemoveActive(t *testing.T) {
	n := initDesktop(nil)
	h := n.extendAPI()

	inv, res := testInvoke("register_action_types", map[string]any{
		"types": []map[string]any{
			{
				"id": "reply-type",
				"actions": []map[string]any{
					{"id": "ok", "title": "OK"},
				},
			},
		},
	})
	if !h(inv) {
		t.Fatal("register_action_types not handled")
	}
	<-res.done
	if !res.resolved {
		t.Fatalf("register_action_types failed: %+v", res.err)
	}
	n.shared.mu.Lock()
	at, ok := n.shared.actionTypes["reply-type"]
	n.shared.mu.Unlock()
	if !ok || len(at.Actions) != 1 || at.Actions[0].ID != "ok" {
		t.Fatalf("unexpected actionTypes: %+v", at)
	}

	inv, res = testInvoke("remove_active", map[string]any{"notifications": []map[string]any{{"id": 1}}})
	if !h(inv) {
		t.Fatal("remove_active not handled")
	}
	<-res.done
	if !res.resolved {
		t.Fatalf("remove_active failed: %+v", res.err)
	}

	inv, res = testInvoke("remove_active", map[string]any{})
	if !h(inv) {
		t.Fatal("remove_active(nil) not handled")
	}
	<-res.done
	if !res.resolved {
		t.Fatalf("remove_active(nil) failed: %+v", res.err)
	}
}

func TestInitScriptTemplateReplacement(t *testing.T) {
	s := initScript()
	if strings.Contains(s, "__TEMPLATE_windows__") {
		t.Fatal("template placeholder not replaced")
	}
	want := "!!false||"
	if runtime.GOOS == "windows" {
		want = "!!true||"
	}
	if !strings.Contains(s, want) {
		t.Fatalf("expected %q in init script", want)
	}
}

func TestNotificationDataDefaultsAndScheduleEvery(t *testing.T) {
	var d NotificationData
	if err := json.Unmarshal([]byte(`{"title":"Hello"}`), &d); err != nil {
		t.Fatalf("unmarshal NotificationData: %v", err)
	}
	if d.Title == nil || *d.Title != "Hello" || d.InboxLines == nil || d.Attachments == nil || d.Extra == nil {
		t.Fatalf("unexpected defaults: %+v", d)
	}
	var e ScheduleEvery
	if err := json.Unmarshal([]byte(`"twoWeeks"`), &e); err != nil || e != ScheduleEveryTwoWeeks {
		t.Fatalf("ScheduleEvery = %q err=%v", e, err)
	}
	if err := json.Unmarshal([]byte(`"invalid"`), &e); err == nil {
		t.Fatal("expected error for invalid ScheduleEvery")
	}
}
