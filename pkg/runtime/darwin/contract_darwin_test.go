//go:build darwin && !ios && !gouri_port

package darwin

import (
	"testing"
	"time"
)

func TestDesktopWireAndDefaults(t *testing.T) {
	var app App
	WithSmokeTest(0)(&app)
	WithInitScript("a")(&app)
	WithInitScript("b")(&app)
	if app.smokeTimeout != 10*time.Second {
		t.Error("desktop smoke timeout")
	}
	if len(app.initScripts) != 2 || app.initScripts[0] != "a" || app.initScripts[1] != "b" {
		t.Error("desktop script order")
	}
	for _, tc := range []struct {
		payload any
		want    string
	}{
		{"value", `window.dispatchEvent(new CustomEvent("gouri://x", { detail: "value" }));`},
		{nil, `window.dispatchEvent(new CustomEvent("gouri://x", { detail: null }));`},
		{[]string(nil), `window.dispatchEvent(new CustomEvent("gouri://x", { detail: [] }));`},
	} {
		js, err := buildEmitJS("x", tc.payload)
		if err != nil || js != tc.want {
			t.Fatalf("buildEmitJS(%T) = %q, %v; want %q", tc.payload, js, err, tc.want)
		}
		if err := app.Emit("x", tc.payload); err != nil {
			t.Fatalf("Emit(%T) failed: %v", tc.payload, err)
		}
	}
	if err := app.Emit("x", make(chan int)); err == nil {
		t.Fatal("Emit lost formatting error")
	}
}
