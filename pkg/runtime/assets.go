//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"slices"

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

type assetResolver struct{ tauri.AssetResolver }

func (a appHandle) AssetResolver() AssetResolver {
	return assetResolver{a.AppHandle.AssetResolver()}
}

func (r assetResolver) Iter() []AssetEntry { return cloneEntries(r.AssetResolver.Iter()) }

func cloneEntries(files []AssetEntry) []AssetEntry {
	out := make([]AssetEntry, len(files))
	for i, file := range files {
		out[i] = AssetEntry{Key: file.Key, Data: slices.Clone(file.Data)}
	}
	return out
}
