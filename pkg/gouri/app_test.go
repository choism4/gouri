package gouri

import (
	"context"
	"encoding/json"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
)

func TestNewAutoDiscoversAssetsAndHandlesTypedCommands(t *testing.T) {
	assets := fstest.MapFS{
		"gouri.conf.json": {
			Data: []byte(`{"productName":"HelloWorld","identifier":"com.example.hello","version":"0.1.0","app":{"windows":[{"label":"main","title":"Hello","width":800,"height":600}]}}`),
		},
		"dist/index.html": {
			Data: []byte(`<!doctype html><html><title>Hello</title><body>Hi</body></html>`),
		},
		"capabilities/default.json": {
			Data: []byte(`{"identifier":"default","windows":["main"],"permissions":["core:default"]}`),
		},
	}

	app, err := New(Options{Assets: assets})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	if app.Config().ProductName != "HelloWorld" {
		t.Fatalf("unexpected product name: %q", app.Config().ProductName)
	}
	if app.Config().Assets == nil {
		t.Fatal("expected dist/ assets to be discovered")
	}

	type greetArgs struct {
		Name string `json:"name"`
	}
	HandleValue(app, "greet", func(_ context.Context, a greetArgs) string {
		return "Hello, " + a.Name
	})
	HandleNoArgsValue(app, "version", func(_ context.Context) string {
		return app.Config().Version
	})

	resp := app.Router().Handle(context.Background(), core.InvokeRequest{
		ID:   "1",
		Cmd:  "greet",
		Args: json.RawMessage(`{"name":"Gouri"}`),
	})
	if resp.Error != "" || resp.Data != "Hello, Gouri" {
		t.Fatalf("greet failed: %+v", resp)
	}

	resp = app.Router().Handle(context.Background(), core.InvokeRequest{
		ID:  "2",
		Cmd: "version",
	})
	if resp.Error != "" || resp.Data != "0.1.0" {
		t.Fatalf("version failed: %+v", resp)
	}

	// Binary streaming helper
	app.Stream("frame", []byte{1, 2, 3, 4}, "application/octet-stream")
	if !app.Binaries().Has("frame") {
		t.Fatal("expected binary stream 'frame' to be registered")
	}
}

func TestVerifyHandlerPassAndFail(t *testing.T) {
	t.Run("pass", func(t *testing.T) {
		app, err := New(Options{Verify: true})
		if err != nil {
			t.Fatalf("New(Verify:true) failed: %v", err)
		}
		resp := app.Router().Handle(context.Background(), core.InvokeRequest{
			ID:   "v1",
			Cmd:  VerifyCommandName,
			Args: json.RawMessage(`{"ok":true,"url":"gouri://localhost/","domTitle":"Demo","readyState":"complete","imagesChecked":2,"mediaChecked":0,"elapsedMs":12.5}`),
		})
		if resp.Error != "" {
			t.Fatalf("verify handler error: %s", resp.Error)
		}
		if !app.verifyDone.Load() || !app.verifyPass.Load() {
			t.Fatalf("expected verify pass, done=%v pass=%v", app.verifyDone.Load(), app.verifyPass.Load())
		}
	})

	t.Run("fail_on_broken_image_and_js_error", func(t *testing.T) {
		app, err := New(Options{Verify: true})
		if err != nil {
			t.Fatalf("New(Verify:true) failed: %v", err)
		}
		resp := app.Router().Handle(context.Background(), core.InvokeRequest{
			ID:   "v2",
			Cmd:  VerifyCommandName,
			Args: json.RawMessage(`{"ok":false,"url":"gouri://localhost/","domTitle":"Demo","jsErrors":["ReferenceError: x"],"brokenImages":["/missing.png"]}`),
		})
		if resp.Error != "" {
			t.Fatalf("verify handler error: %s", resp.Error)
		}
		if !app.verifyDone.Load() || app.verifyPass.Load() {
			t.Fatalf("expected verify fail, done=%v pass=%v", app.verifyDone.Load(), app.verifyPass.Load())
		}
	})
}
