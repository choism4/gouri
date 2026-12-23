//go:build !gouri_port && ((darwin && !ios) || windows || linux)

package runtime

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type fixtureTask struct {
	fixtureTaskBase
	status int
}

func (*fixtureTask) WindowLabel() string        { return "tools" }
func (*fixtureTask) Method() string             { return "GET" }
func (*fixtureTask) URL() string                { return "asset://localhost/item" }
func (*fixtureTask) Headers() map[string]string { return nil }
func (*fixtureTask) Body() []byte               { return nil }
func (t *fixtureTask) Respond(status int, _ map[string]string, _ []byte) error {
	t.status = status
	return nil
}

func TestPortableOptions(t *testing.T) {
	if collectOptions().Scheme != "gouri" {
		t.Error("default scheme")
	}
	var calls []string
	handler := func(ctx context.Context, _ string, _ string, _ map[string]string, _ []byte) (int, map[string]string, []byte) {
		calls = append(calls, ipc.WindowLabelFromContext(ctx))
		return 201, nil, nil
	}
	o := collectOptions(nil,
		WithInitScript("first"), WithInitScript("second"), WithSmokeTest(0),
		WithOnReopen(func(bool) bool { return true }), WithUserAgent("fixture"),
		WithOnWindowDestroyed(func(string) { calls = append(calls, "destroyed") }),
		WithWindowLifecycleHooks(core.WindowLifecycleHooks{OnResized: func(string, int, int) { calls = append(calls, "resize") }}),
	)
	if !o.SmokeTest || o.SmokeTimeout != 10*time.Second {
		t.Error("smoke timeout")
	}
	if !reflect.DeepEqual(o.InitScripts, []string{"first", "second"}) {
		t.Error("script order")
	}
	if o.OnWindowDestroyed == nil || o.OnWindowResized == nil || o.OnReopen == nil {
		t.Error("merged hooks")
	} else {
		o.OnWindowDestroyed("tools")
		o.OnWindowResized("tools", 1, 2)
		if !reflect.DeepEqual(calls, []string{"destroyed", "resize"}) {
			t.Error(calls)
		}
	}
	calls = nil
	var a fixtureDesktop
	for _, apply := range platformOptions(o) {
		apply(&a)
	}
	v := reflect.ValueOf(&a).Elem()
	if v.FieldByName("userAgent").String() != "fixture" {
		t.Error("user agent")
	}
	if v.FieldByName("onReopen").IsNil() {
		t.Error("reopen callback")
	}
	protocols := collectOptions(WithProtocolHandler("", handler), WithProtocolHandler(" Asset ", handler))
	if protocols.ProtocolHandler == nil || protocols.ExtraProtocolHandlers["asset"] == nil || protocols.Scheme != "gouri" {
		t.Error("protocol registration")
	}
	task := &fixtureTask{}
	schemeAdapter(handler, false)(task)
	if task.status != 201 || !reflect.DeepEqual(calls, []string{"tools"}) {
		t.Fatal(calls, task.status)
	}
}
