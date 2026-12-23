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
	js, err := buildEmitJS("x", "value")
	if err != nil || js != `window.dispatchEvent(new CustomEvent("gouri://x", { detail: "value" }));` {
		t.Fatal(js, err)
	}
	if err := app.Emit("x", make(chan int)); err == nil {
		t.Fatal("Emit lost formatting error")
	}
}
