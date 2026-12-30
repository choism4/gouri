//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func assetHandle(t *testing.T, files map[string][]byte, encode func([]byte) ([]byte, error)) AppHandle {
	t.Helper()
	ctx := &tauri.Context{HostCreatesWindows: true, Assets: tauriutils.NewEmbeddedAssets(files, nil, nil)}
	if encode != nil {
		if err := collectOptions(WithAssetEncoder(encode)).Assets.install(ctx); err != nil {
			t.Fatal(err)
		}
	}
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close() })
	return appHandle{app.Handle()}
}

func TestAssetResolver(t *testing.T) {
	h := assetHandle(t, map[string][]byte{"/index.html": []byte("home"), "/안 녕.txt": []byte("hello"), "/about/index.html": []byte("about"), "/panel.html": []byte("panel")}, nil)
	if !h.SupportsMultipleWindows() {
		t.Fatal("desktop handle should support multiple windows")
	}
	r := h.AssetResolver()
	for path, want := range map[string]string{"/": "home", "/%EC%95%88%20%EB%85%95.txt": "hello", "about": "about", "/panel": "panel", "/client/route": "home"} {
		for _, asset := range []*Asset{r.Get(path), r.GetForScheme(path, false), r.GetForScheme(path, true)} {
			if asset == nil || string(asset.Bytes) != want || asset.MimeType == "" {
				t.Fatalf("%s: %+v, want %q", path, asset, want)
			}
			asset.Bytes[0] = 'x'
		}
	}
	files := r.Iter()
	if len(files) != 4 {
		t.Fatalf("got %d files", len(files))
	}
	for _, entry := range files {
		if entry.Key[0] != '/' || !slices.Equal(entry.Data, r.Get(entry.Key).Bytes) {
			t.Fatal(entry)
		}
		entry.Data[0] = 'x'
	}
	if got := h.AssetResolver().Get("/panel"); got == nil || string(got.Bytes) != "panel" {
		t.Fatalf("changed asset: %+v", got)
	}
	empty := assetHandle(t, nil, nil).AssetResolver()
	if len(empty.Iter()) != 0 || empty.Get("missing") != nil || empty.GetForScheme("missing", true) != nil {
		t.Fatal("unexpected fallback without index.html")
	}
}

func TestAssetEncoding(t *testing.T) {
	defer buildmode.SetProductionForTest(true)()
	var calls atomic.Int32
	encode := func(data []byte) ([]byte, error) { calls.Add(1); data[0] = 'X'; return data, nil }
	h := assetHandle(t, map[string][]byte{"/a": []byte("abc")}, encode)
	if got := h.AssetResolver().Get("a"); got == nil || string(got.Bytes) != "abc" || calls.Load() != 0 {
		t.Fatal("decoded read should not encode")
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			files := h.AssetResolver().Iter()
			if len(files) != 1 || files[0].Key != "/a" || string(files[0].Data) != "Xbc" {
				t.Errorf("encoded files: %v", files)
				return
			}
			files[0].Data[1] = '?'
		})
	}
	wg.Wait()
	if calls.Load() != 1 || string(h.AssetResolver().Get("a").Bytes) != "abc" {
		t.Fatalf("calls=%d or changed source", calls.Load())
	}
	other := assetHandle(t, map[string][]byte{"/a": []byte("def")}, encode)
	if got := other.AssetResolver().Iter(); len(got) != 1 || string(got[0].Data) != "Xef" || calls.Load() != 2 {
		t.Fatalf("cache should be per app, got %v", got)
	}
	var opts AppOptions
	WithAssetEncoder(nil)(&opts)
	if opts.Assets.encode != nil {
		t.Fatal("nil encoder registered")
	}
	WithAssetEncoder(encode)(&opts)
	if opts.Assets.encode == nil {
		t.Fatal("missing encoder")
	}
}

func TestAssetEncodingDevelopment(t *testing.T) {
	defer buildmode.SetProductionForTest(false)()
	var buf [1]byte
	n := 0
	h := assetHandle(t, map[string][]byte{"/one": {1}, "/two": {2}, "/other": {0}}, func(data []byte) ([]byte, error) {
		n++
		if data[0] == 0 {
			return nil, errors.New("unsupported asset")
		}
		buf[0] = data[0] + 10
		return buf[:], nil
	})
	for range 2 {
		got := h.AssetResolver().Iter()
		if len(got) != 2 {
			t.Fatal(got)
		}
		for _, entry := range got {
			if entry.Data[0] != map[string]byte{"/one": 11, "/two": 12}[entry.Key] {
				t.Fatal(got)
			}
		}
	}
	if n != 6 {
		t.Fatalf("cached %d calls in development", n)
	}
}
