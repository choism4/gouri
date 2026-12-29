//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"slices"
	"sync"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Asset holds a resolved frontend file and its response metadata.
// The caller owns the bytes.
type Asset = protocol.TauriAsset

// AssetEntry is one stored file. Key includes the leading slash.
type AssetEntry = tauriutils.AssetEntry

// AssetResolver accesses the frontend assets of a running application.
// Get and GetForScheme return nil when resolution fails. They follow
// Tauri's HTML and index fallbacks in a packaged application.
type AssetResolver interface {
	Get(path string) *Asset
	GetForScheme(path string, useHTTPS bool) *Asset
	// Iter returns snapshots of the stored bytes, which can be compressed.
	// The order is unspecified. Use Get to read a file's decoded contents.
	Iter() []AssetEntry
}

type assetResolver struct {
	tauri.AssetResolver
	encoding *assetEncoding
}

type assetEncoding struct {
	encode func([]byte) ([]byte, error)
	once   sync.Once
	files  []AssetEntry
}

// WithAssetEncoder supplies the storage format for AssetResolver.Iter.
// Migration registers assetbrotli.Encode for Rust asset iterators using
// Tauri's compression feature. Encoding errors omit the affected entry.
func WithAssetEncoder(encode func([]byte) ([]byte, error)) AppOption {
	return func(o *AppOptions) {
		if encode != nil {
			WithState(&assetEncoding{encode: encode})(o)
		}
	}
}

func (a appHandle) AssetResolver() AssetResolver {
	r := assetResolver{AssetResolver: a.AppHandle.AssetResolver()}
	if e, ok := tauri.TryState[*assetEncoding](a.AppHandle); ok {
		r.encoding = *e.Get()
	}
	return r
}

func (r assetResolver) encoded() []AssetEntry {
	files := r.AssetResolver.Iter()
	out := make([]AssetEntry, 0, len(files))
	for _, file := range files {
		data, err := r.encoding.encode(slices.Clone(file.Data))
		if err == nil {
			out = append(out, AssetEntry{Key: file.Key, Data: slices.Clone(data)})
		}
	}
	return out
}

func (r assetResolver) Iter() []AssetEntry {
	var files []AssetEntry
	switch {
	case r.encoding == nil:
		files = r.AssetResolver.Iter()
	case buildmode.Production():
		// Packaged assets are immutable. Encode lazily once per application,
		// without retaining any extra bytes in applications that never iterate.
		e := r.encoding
		e.once.Do(func() { e.files = r.encoded() })
		files = e.files
	default:
		return r.encoded()
	}
	out := make([]AssetEntry, len(files))
	for i, file := range files {
		out[i] = AssetEntry{Key: file.Key, Data: slices.Clone(file.Data)}
	}
	return out
}
