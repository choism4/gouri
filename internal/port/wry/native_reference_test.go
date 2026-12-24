package wry

import (
	"errors"
	"testing"
)

// reference stands for an Owned of a backend. Copies of the pointer are the same reference.
type reference struct {
	t        *testing.T
	name     string
	released int
}

func (r *reference) Release() {
	if r.released++; r.released > 1 {
		r.t.Errorf("%s is released again", r.name)
	}
}

// eachReference runs a test for the setter of each native reference.
func eachReference(t *testing.T, run func(t *testing.T, set func(*WebViewBuilder, any) *WebViewBuilder, get func(*PlatformSpecificWebViewAttributes) any)) {
	for name, c := range map[string]struct {
		set func(*WebViewBuilder, any) *WebViewBuilder
		get func(*PlatformSpecificWebViewAttributes) any
	}{
		"configuration": {(*WebViewBuilder).WithWebViewConfiguration, func(p *PlatformSpecificWebViewAttributes) any { return p.WebViewConfiguration }},
		"environment":   {(*WebViewBuilder).WithEnvironment, func(p *PlatformSpecificWebViewAttributes) any { return p.Environment }},
		"related view":  {(*WebViewBuilder).WithRelatedView, func(p *PlatformSpecificWebViewAttributes) any { return p.RelatedView }},
	} {
		t.Run(name, func(t *testing.T) { run(t, c.set, c.get) })
	}
}

func TestBuilderReplacesNativeReference(t *testing.T) {
	eachReference(t, func(t *testing.T, set func(*WebViewBuilder, any) *WebViewBuilder, get func(*PlatformSpecificWebViewAttributes) any) {
		first, second := &reference{t: t, name: "first"}, &reference{t: t, name: "second"}
		b := NewWebViewBuilder()
		if set(b, first) != b || set(b, first) != b || first.released != 0 {
			t.Fatal("the same reference again releases it")
		}
		set(b, second)
		snapshot := b.PlatformAttributes()
		if first.released != 1 || second.released != 0 || get(&snapshot) != any(second) {
			t.Fatalf("released %d and %d, builder has %v", first.released, second.released, get(&snapshot))
		}
		set(b, nil)
		b.Close()
		if first.released != 1 || second.released != 1 {
			t.Errorf("released %d and %d", first.released, second.released)
		}
	})
}

func TestBuilderHandsNativeReferenceOver(t *testing.T) {
	eachReference(t, func(t *testing.T, set func(*WebViewBuilder, any) *WebViewBuilder, get func(*PlatformSpecificWebViewAttributes) any) {
		earlier := errors.New("earlier")
		for name, c := range map[string]struct {
			prepare  func(*WebViewBuilder)
			build    func(*WebViewBuilder, *fakeGTKBackend) error
			backend  bool // it gets the reference, and gives it back itself
			released int
		}{
			"close":             {nil, func(b *WebViewBuilder, _ *fakeGTKBackend) error { b.Close(); return nil }, false, 1},
			"build":             {nil, func(b *WebViewBuilder, f *fakeGTKBackend) error { _, err := b.BuildWith(f, nil); return err }, true, 0},
			"child":             {nil, func(b *WebViewBuilder, f *fakeGTKBackend) error { _, err := b.BuildAsChildWith(f, nil); return err }, true, 0},
			"gtk":               {nil, func(b *WebViewBuilder, f *fakeGTKBackend) error { _, err := b.BuildGTKWith(f, nil); return err }, true, 0},
			"no backend":        {nil, func(b *WebViewBuilder, _ *fakeGTKBackend) error { _, err := b.BuildWith(nil, nil); return err }, false, 1},
			"child, no backend": {nil, func(b *WebViewBuilder, _ *fakeGTKBackend) error { _, err := b.BuildAsChildWith(nil, nil); return err }, false, 1},
			"other backend": {nil, func(b *WebViewBuilder, _ *fakeGTKBackend) error {
				_, err := b.BuildGTKWith(&fakeBackend{}, nil)
				return err
			}, false, 1},
			"earlier error": {func(b *WebViewBuilder) { b.recordError(earlier) },
				func(b *WebViewBuilder, f *fakeGTKBackend) error { _, err := b.BuildWith(f, nil); return err }, false, 1},
			"earlier error, close": {func(b *WebViewBuilder) { b.recordError(earlier) },
				func(b *WebViewBuilder, _ *fakeGTKBackend) error { b.Close(); return nil }, false, 1},
		} {
			r, late := &reference{t: t, name: name}, &reference{t: t, name: name + ", late"}
			f := &fakeGTKBackend{}
			b := set(NewWebViewBuilder(), r)
			if c.prepare != nil {
				c.prepare(b)
			}
			err := c.build(b, f)
			if got := f.lastPlat != nil && get(f.lastPlat) == any(r); got != c.backend {
				t.Errorf("%s: the backend has the reference: %v, err %v", name, got, err)
			}
			b.Close()
			set(b, late) // the builder is gone, and the reference has been moved into the call
			if r.released != c.released || late.released != 1 {
				t.Errorf("%s: released %d, late %d, err %v", name, r.released, late.released, err)
			}
		}
	})
}
