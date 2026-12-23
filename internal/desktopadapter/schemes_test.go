package desktopadapter

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestSchemeRegistration(t *testing.T) {
	dummy := func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		return 200, nil, nil
	}
	for _, name := range []string{"", "tauri", "IPC", "File", "HTTP", " https ", "about", "data", "Private", "a%", "4file", "demo:"} {
		ctx := &tauri.Context{Pattern: tauri.Pattern{Schema: "private"}}
		if _, e := (Schemes{Handlers: map[string]SchemeHandler{name: dummy}}).Connect(nil, ctx, Application{}); e == nil {
			t.Errorf("accepted %q", name)
		}
	}
	for _, m := range []map[string]SchemeHandler{{"Demo": dummy, "demo": dummy}, {"a": nil}} {
		if _, e := (Schemes{Handlers: m}).Connect(nil, &tauri.Context{}, Application{}); e == nil {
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
