//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	goruntime "runtime"
	"slices"
	"testing"
)

type assetOverlay struct {
	Assets
	path   string
	bytes  []byte
	hashes []CSPHash
	setup  func(AppHandle)
}

func (o *assetOverlay) Get(key AssetKey) ([]byte, bool) {
	if key.String() == o.path {
		return o.bytes, true
	}
	return o.Assets.Get(key)
}
func (o *assetOverlay) Iter() []AssetEntry {
	return append(o.Assets.Iter(), AssetEntry{Key: o.path, Data: o.bytes})
}
func (o *assetOverlay) CspHashes(key AssetKey) []CSPHash {
	if key.String() == o.path {
		return o.hashes
	}
	return o.Assets.CspHashes(key)
}
func (o *assetOverlay) Setup(app AppHandle) { o.setup(app) }

func TestContextAssets(t *testing.T) {
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	defer buildmode.SetProductionForTest(true)()
	var steps []string
	var custom *assetOverlay
	first := WithAssets(func(b Assets) Assets {
		return &assetOverlay{Assets: b, path: "/region.txt", bytes: []byte("Seoul"), setup: func(AppHandle) { t.Fatal("replaced store initialized") }}
	})
	next := WithAssets(func(b Assets) Assets {
		custom = &assetOverlay{Assets: b, path: "/panel.html", bytes: []byte("panel"), hashes: []CSPHash{{Kind: CSPHashScript, Value: "inline"}}, setup: func(h AppHandle) {
			if file := h.AssetResolver().Get("panel"); file == nil || string(file.Bytes) != "panel" {
				t.Errorf("setup read %#v", file)
			}
			steps = append(steps, "assets")
		}}
		return custom
	})
	encode := WithAssetEncoder(func(v []byte) ([]byte, error) { return append([]byte("stored-"), v...), nil })
	for _, options := range [][]AppOption{{first, encode, next}, {encode, first, next}, {first, next, encode}} {
		steps = nil
		ctx := &tauri.Context{HostCreatesWindows: true, Assets: tauriutils.NewEmbeddedAssets(map[string][]byte{"/index.html": []byte("home")}, nil, nil)}
		ctx.SetupAssets = func(*tauri.App) error { steps = append(steps, "previous"); return nil }
		opts := collectOptions(options...)
		if err := opts.Assets.install(ctx); err != nil {
			t.Fatal(err)
		}
		b, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Setup(func(*tauri.App) error { steps = append(steps, "app"); return nil })
		if err != nil {
			t.Fatal(err)
		}
		app, err := b.Build(ctx)
		if err != nil {
			t.Fatal(err)
		}
		h := appHandle{app.Handle()}
		resolver := h.AssetResolver()
		for k, v := range map[string]string{"panel": "panel", "region.txt": "Seoul", "unknown": "home"} {
			file := resolver.Get(k)
			if file == nil || string(file.Bytes) != v {
				t.Fatalf("file %s: %+v", k, file)
			}
			file.Bytes[0] = 'x'
		}
		key := NewAssetKey("panel.html")
		hashes := ctx.Assets.CspHashes(key)
		if len(hashes) != 1 || hashes[0].Directive() != "script-src" {
			t.Fatal(hashes)
		}
		hashes[0].Value = "changed"
		for i := 0; i < 2; i++ {
			entries := resolver.Iter()
			if len(entries) != 3 || string(entries[0].Data) != "stored-home" || string(entries[1].Data) != "Seoul" || !slices.Equal(entries[2].Data, custom.bytes) {
				t.Fatalf("entries %+v", entries)
			}
			entries[2].Data[0] = '?'
			custom.bytes = []byte("live")
		}
		custom.bytes = []byte("panel")
		if custom.hashes[0].Value != "inline" || string(resolver.Get("region.txt").Bytes) != "Seoul" {
			t.Fatal("borrowed asset was modified")
		}
		_, err = app.RunReturn(nativeRunHandler(func(a AppHandle, e RunEvent) {
			if _, ok := e.(RunEventReady); ok {
				steps = append(steps, "ready")
				if err := a.Exit(0); err != nil {
					t.Error(err)
				}
			}
		}))
		app.Close()
		if err != nil || !slices.Equal(steps, []string{"previous", "assets", "app", "ready"}) {
			t.Fatalf("setup order %v (%v)", steps, err)
		}
	}
}
func TestContextAssetsInvalid(t *testing.T) {
	for _, layer := range []func(Assets) Assets{nil, func(Assets) Assets { return nil }, func(Assets) Assets { return (*assetOverlay)(nil) }} {
		ctx := &tauri.Context{}
		if err := collectOptions(WithAssets(layer)).Assets.install(ctx); err == nil || ctx.Assets != nil {
			t.Fatal("installed invalid assets")
		}
	}
}
