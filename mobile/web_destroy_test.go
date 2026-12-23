//go:build !ios

package main

import (
	"slices"
	"testing"

	w "github.com/choism4/gouri/internal/port/wry/android"
)

type adapterHost struct {
	w.Env
	calls   []string
	globals map[w.Ref]w.Ref
}

func (h *adapterHost) OnUI() bool                         { return true }
func (h *adapterHost) Wake() error                        { return nil }
func (h *adapterHost) WithEnv(fn func(w.Env) error) error { return fn(h) }
func (h *adapterHost) Call(r w.Ref, method, sig string, _ ...w.Arg) (w.Value, error) {
	h.calls = append(h.calls, method)
	switch method {
	case "getId":
		return w.Value{Int: int32(r)}, nil
	case "getWindowManager":
		return w.Value{Object: r + 10}, nil
	case "isChangingConfigurations":
		return w.Value{}, nil
	}
	panic(method)
}
func (h *adapterHost) Global(r w.Ref) (w.Ref, error) { h.globals[r+100] = r; return r + 100, nil }
func (h *adapterHost) Local(r w.Ref) (w.Ref, error)  { return h.globals[r], nil }
func (h *adapterHost) DeleteGlobal(r w.Ref) {
	if h.globals[r] == 0 {
		panic("double delete")
	}
	delete(h.globals, r)
	h.calls = append(h.calls, "release")
}
func TestDestroyAdapterAtCapacity(t *testing.T) {
	h := &adapterHost{globals: map[w.Ref]w.Ref{}}
	p := w.NewMainPipe(h, "org.example", false)
	defer p.Shutdown(h)
	for _, id := range []w.Ref{1, 2} {
		if err := p.AndroidSetup(h, id); err != nil {
			t.Fatal(err)
		}
	}
	h.calls = nil
	for range 8 {
		if err := p.ForActivity(2, func(c w.Context) {
			if c.Activity != 2 {
				t.Error(c)
			}
			h.calls = append(h.calls, "other")
		}); err != nil {
			t.Fatal(err)
		}
	}
	err := destroyWebView(p, h, 1, "", func(g w.Ref) bool { return h.globals[g] == 1 }, func() {
		if len(h.globals) != 2 {
			t.Error(h.globals)
		}
		h.calls = append(h.calls, "log")
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Recv(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.calls, []string{"getId", "isChangingConfigurations", "other", "other", "other", "other", "other", "other", "other", "other", "release", "release", "log"}) {
		t.Fatal(h.calls)
	}
}
