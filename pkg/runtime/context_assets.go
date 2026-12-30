//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"fmt"
	"slices"
	"sync"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Assets is the backend's source of packaged frontend files. Get receives
// an exact decoded key and returns uncompressed bytes. Iter reports the
// stored representation. CspHashes supplies hashes for an HTML page.
// The runtime can read the store concurrently. Keep returned slices immutable.
type Assets interface {
	Get(AssetKey) ([]byte, bool)
	Iter() []AssetEntry
	CspHashes(AssetKey) []CSPHash
}

// AssetKey is a path in the store, with a leading slash.
type AssetKey = tauriutils.AssetKey

// NewAssetKey constructs a key with the target platform's path separators
// converted to the form used by the application.
func NewAssetKey(path string) AssetKey { return tauriutils.NewAssetKey(path) }

// CSPHash is a script or style hash for a page in the store.
type CSPHash = tauriutils.CspHash

const (
	CSPHashScript = tauriutils.CspHashScript
	CSPHashStyle  = tauriutils.CspHashStyle
)

// AssetOptions collects transformations of the generated context's assets.
type AssetOptions struct {
	layers []func(Assets) Assets
	encode func([]byte) ([]byte, error)
}

// WithAssets replaces the packaged asset store as in Context::set_assets.
// The factory receives the previous store and may embed it for fallback.
// Factories run in registration order for each app. Only the final store's
// optional Setup(AppHandle) method runs, after window creation and before
// application setup. It must also support reads before setup.
func WithAssets(makeStore func(Assets) Assets) AppOption {
	return func(o *AppOptions) { o.Assets.layers = append(o.Assets.layers, makeStore) }
}

// WithAssetEncoder supplies the stored format for the bundled files in
// AssetResolver.Iter. It never re-encodes files added by WithAssets.
// Migration uses assetbrotli.Encode for Tauri's compression feature.
// An encoding error omits that entry.
func WithAssetEncoder(encode func([]byte) ([]byte, error)) AppOption {
	return func(o *AppOptions) {
		if encode != nil {
			o.Assets.encode = encode
		}
	}
}

func (o AssetOptions) install(ctx *tauri.Context) error {
	files := ctx.Assets
	if files == nil {
		files = tauriutils.NewEmbeddedAssets(nil, nil, nil)
	}
	if o.encode != nil {
		files = &encodedAssets{Assets: files, encode: o.encode}
	}
	for i, layer := range o.layers {
		if layer == nil {
			return fmt.Errorf("WithAssets: missing factory at index %d", i)
		}
		files = layer(files)
		if missingDesktopSource(files) {
			return fmt.Errorf("WithAssets: factory %d returned nil", i)
		}
	}
	if setup, ok := files.(interface{ Setup(AppHandle) }); ok {
		previous := ctx.SetupAssets
		ctx.SetupAssets = func(app *tauri.App) error {
			if previous != nil {
				if err := previous(app); err != nil {
					return err
				}
			}
			setup.Setup(appHandle{app.Handle()})
			return nil
		}
	}
	if len(o.layers) != 0 {
		files = assetSnapshot{files}
	}
	ctx.SetAssets(files)
	return nil
}

// A custom store can lend the same bytes to several page loads. Give the
// resolver a private copy before any page-specific processing.
type assetSnapshot struct{ Assets }

func (s assetSnapshot) Get(k AssetKey) ([]byte, bool) {
	data, ok := s.Assets.Get(k)
	return slices.Clone(data), ok
}
func (s assetSnapshot) CspHashes(k AssetKey) []CSPHash { return slices.Clone(s.Assets.CspHashes(k)) }

type encodedAssets struct {
	Assets
	encode func([]byte) ([]byte, error)
	once   sync.Once
	files  []AssetEntry
}

func (a *encodedAssets) encoded() []AssetEntry {
	entries := a.Assets.Iter()
	out := make([]AssetEntry, 0, len(entries))
	for _, file := range entries {
		if data, err := a.encode(slices.Clone(file.Data)); err == nil {
			out = append(out, AssetEntry{Key: file.Key, Data: slices.Clone(data)})
		}
	}
	return out
}
func (a *encodedAssets) Iter() []AssetEntry {
	if !buildmode.Production() {
		return a.encoded()
	}
	// Only immutable bundled files can be cached, and only for this app.
	a.once.Do(func() { a.files = a.encoded() })
	return cloneEntries(a.files)
}
