package desktopadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestSchemeRegistration(t *testing.T) {
	guitest.Headless(t, "build scheme tables with the in-memory runtime only")
	builder := func() *tauri.Builder { return tauri.NewBuilder(&runtimetest.Fake{}) }
	dummy := func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		return 200, nil, nil
	}
	for _, name := range []string{"a", " DEMO ", "app+7.a-b"} {
		if _, e := (Schemes{Handlers: map[string]SchemeHandler{name: dummy}}).Connect(builder(), &tauri.Context{}, Application{}); e != nil {
			t.Fatal(e)
		}
	}
	for _, name := range []string{"", "tauri", "IPC", "File", "HTTP", " https ", "about", "data", "Private", "a%", "4file", "demo:"} {
		ctx := &tauri.Context{Pattern: tauri.Pattern{Schema: "private"}}
		if _, e := (Schemes{Handlers: map[string]SchemeHandler{name: dummy}}).Connect(builder(), ctx, Application{}); e == nil {
			t.Errorf("accepted %q", name)
		}
	}
	for _, m := range []map[string]SchemeHandler{{"Demo": dummy, "demo": dummy}, {"a": nil}} {
		if _, e := (Schemes{Handlers: m}).Connect(builder(), &tauri.Context{}, Application{}); e == nil {
			t.Error("accepted duplicate or nil handler")
		}
	}
}

func TestSchemeCompletion(t *testing.T) {
	for _, tc := range []struct {
		mode string
		want int
	}{{"panic", 500}, {"invalid", 500}, {"status", 500}, {"gone", 403}, {"lookup", 403}, {"duplicate", 400}, {"ok", 201}} {
		t.Run(tc.mode, func(t *testing.T) {
			h := AdaptScheme(func(c context.Context, m, u string, fields map[string]string, b []byte) (int, map[string]string, []byte) {
				if tc.mode == "panic" {
					panic("failed")
				}
				if tc.mode == "invalid" {
					return 200, map[string]string{"bad": "x\ny"}, nil
				}
				if tc.mode == "status" {
					return 65536 + 200, nil, nil
				}
				if m != "POST" || u != "demo://localhost/p?q=a%20b" || string(b) != "in" || fields["X-Test"] != "yes" || ipc.NativeWindowLabelFromContext(c) != "window" {
					return 400, nil, nil
				}
				return 201, map[string]string{"X-Test": "response"}, b
			}, func(view string) (context.Context, error) {
				if view != "child" || tc.mode == "gone" {
					return nil, errors.New("gone")
				}
				if tc.mode == "lookup" {
					panic("gone")
				}
				return ipc.WithNativeWindowLabel(context.Background(), "window"), nil
			})
			b := http.NewRequestBuilder().Method("POST").URI("demo://localhost/p?q=a%20b").Header("x-test", "yes")
			if tc.mode == "duplicate" {
				b.Header("X-Test", "no")
			}
			r, e := http.BuildRequest(b, []byte("in"))
			if e != nil {
				t.Fatal(e)
			}
			var wg sync.WaitGroup
			for i := 0; i < 16; i++ {
				wg.Add(1)
				h("child", r, func(v http.Response[[]byte]) {
					defer wg.Done()
					if int(v.Status.Uint16()) != tc.want {
						t.Errorf("status %d", v.Status.Uint16())
					}
					if tc.mode == "ok" {
						x, ok := v.Headers.GetStr("x-test")
						if !ok || string(x.Bytes()) != "response" || string(v.Body) != "in" {
							t.Error("wrong reply")
						}
					}
				})
			}
			r.Body[0] = 'x'
			done := make(chan struct{})
			go func() { wg.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("missing reply")
			}
		})
	}
}

func TestSchemeCancelDuringRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reply := make(chan http.Response[[]byte], 1)
	h := AdaptScheme(func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		cancel()
		return 200, nil, []byte("late")
	}, func(string) (context.Context, error) { return ctx, nil })
	h("old", http.NewRequest([]byte(nil)), func(r http.Response[[]byte]) { reply <- r })
	select {
	case r := <-reply:
		if r.Status.Uint16() != 403 || len(r.Body) != 0 {
			t.Fatal("late reply")
		}
	case <-time.After(time.Second):
		t.Fatal("no completion")
	}
}

func TestSchemeBeforeAndDuringSchedule(t *testing.T) {
	for _, mode := range []string{"before", "queued", "failed"} {
		ctx, cancel := context.WithCancel(context.Background())
		if mode == "before" {
			cancel()
		}
		scheduled := false
		h := adaptScheme(func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
			t.Fatal("unexpected handler")
			return 200, nil, nil
		}, func(string) (context.Context, error) { return ctx, nil }, func(f func()) error {
			scheduled = true
			if mode == "failed" {
				return errors.New("closed")
			}
			cancel()
			f()
			return nil
		})
		code := 0
		h("main", http.NewRequest([]byte(nil)), func(r http.Response[[]byte]) { code = int(r.Status.Uint16()) })
		cancel()
		want := 403
		if mode == "failed" {
			want = 500
		}
		if code != want || scheduled != (mode != "before") {
			t.Fatalf("%s: status %d scheduled %v", mode, code, scheduled)
		}
	}
}

func TestAssetScopeUsesAppDirectory(t *testing.T) {
	guitest.Headless(t, "only temporary files and an asset scope")
	root := t.TempDir()
	inside, outside := filepath.Join(root, "photo.png"), filepath.Join(t.TempDir(), "photo.png")
	for _, name := range []string{inside, outside} {
		if err := os.WriteFile(name, []byte("sample"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := core.Config{Identifier: "org.example.asset"}
	raw, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	cfg.App.AppDirectoriesOverride = raw
	app, err := ConvertConfig(cfg, Settings{})
	if err != nil {
		t.Fatal(err)
	}
	p := &app.Config.App.Security.AssetProtocol
	p.Enable = true
	p.Scope.AllowedPaths = []string{"$APPDATA/photo.png"}
	ctx := &tauri.Context{}
	if err := configureFiles(ctx, app, nil); err != nil {
		t.Fatal(err)
	}
	allow := ctx.AssetProtocol.Scope.IsAllowed
	if !allow(inside) || allow(outside) {
		t.Fatal("configured asset scope did not follow the app data directory")
	}
}

func TestSchemeDrops(t *testing.T) {
	guitest.Headless(t, "only a fake builder and temporary file scopes")
	app := Application{}
	c := &tauri.Context{}
	if err := configureFiles(c, app, nil); err != nil || c.AssetProtocol != nil || c.AllowDrop != nil {
		t.Fatal("disabled asset protocol")
	}
	app.Config.App.Security.AssetProtocol.Enable = true
	if _, e := (Schemes{Handlers: map[string]SchemeHandler{"bad%": nil}}).Connect(tauri.NewBuilder(&runtimetest.Fake{}), c, app); e == nil || c.AssetProtocol != nil || c.AllowDrop != nil {
		t.Fatal("failed connection changed context")
	}
	var last string
	c.AllowDrop = func(name string, dir, recursive bool) { last = fmt.Sprint(name, dir, recursive) }
	if err := configureFiles(c, app, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ dir, recursive bool }{{false, false}, {true, false}, {true, true}} {
		root := t.TempDir()
		p := filepath.Join(root, "drop")
		child := filepath.Join(p, "sub")
		leaf := filepath.Join(child, "file")
		if tc.dir {
			if err := os.MkdirAll(child, 0700); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.WriteFile(p, nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		c.AllowDrop(p, tc.dir, tc.recursive)
		allow := c.AssetProtocol.Scope.IsAllowed
		if !allow(p) || allow(child) != tc.dir || allow(leaf) != tc.recursive || last != fmt.Sprint(p, tc.dir, tc.recursive) {
			t.Fatalf("drop %v: %v %v %v", tc, allow(p), allow(child), allow(leaf))
		}
	}
	f, e := (assetFiles{}).Open(t.TempDir())
	if e == nil {
		f.Close()
		if runtime.GOOS == "windows" {
			t.Fatal("directory opened on Windows")
		}
	}
}

func TestNativeSchemeStop(t *testing.T) {
	window, closeWindow := context.WithCancel(context.Background())
	defer closeWindow()
	var stop context.CancelFunc
	r := http.NewRequest([]byte(nil))
	r.Extensions.Insert(func(cancel context.CancelFunc) func() bool {
		stop = cancel
		return func() bool { stop = nil; return true }
	})
	var task context.Context
	var answer func(int, map[string]string, []byte)
	h := adaptSchemeWithRequest(func(ctx context.Context, _, _ string, _ map[string]string, _ []byte, respond func(int, map[string]string, []byte)) {
		task, answer = ctx, respond
	}, func(string) (context.Context, error) { return window, nil }, nil, func(run func()) error { run(); return nil })
	h("main", r, func(http.Response[[]byte]) {})
	pending := task.Value((*AsyncSchemeHandler)(nil)).(context.Context)
	if stop != nil {
		stop()
	}
	if pending.Err() == nil || task.Err() != nil || window.Err() != nil {
		t.Fatal("native stop must cancel just the request")
	}
	h("main", r, func(http.Response[[]byte]) {})
	done := task.Done()
	pending = task.Value((*AsyncSchemeHandler)(nil)).(context.Context)
	answer(200, nil, nil)
	if stop != nil || pending.Err() == nil {
		t.Fatal("completed request still registered")
	}
	if err := task.Err(); err != nil {
		t.Fatalf("successful response ended the handler context: %v", err)
	}
	closeWindow()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("handler context survived the window")
	}
}
