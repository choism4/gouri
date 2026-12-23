// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/assets.rs.
// Note: brotli decompression (feature `compression`) is placed behind the
// BrotliDecompressor interface to avoid adding a new Go dependency.

package tauriutils

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrMissingBrotliDecompressor is returned by GetWithError when an asset is
// compressed (tauri feature `compression`, enabled by default in tauri 2.12.7)
// and no BrotliDecompressor was configured.
var ErrMissingBrotliDecompressor = errors.New("compressed asset requires a BrotliDecompressor")

const (
	// ScriptNonceToken is the token used for script nonces.
	ScriptNonceToken = "__TAURI_SCRIPT_NONCE__"
	// StyleNonceToken is the token used for style nonces.
	StyleNonceToken = "__TAURI_STYLE_NONCE__"
)

// AssetKey represents a normalized asset file path matching tauri_utils::assets::AssetKey.
type AssetKey struct {
	key string
}

// NewAssetKey normalizes path with Unix separators, a leading root '/', and no trailing slash on Windows.
func NewAssetKey(path string) AssetKey {
	return newAssetKeyForOS(path, runtime.GOOS == "windows")
}

func newAssetKeyForOS(path string, isWindows bool) AssetKey {
	if isWindows {
		// Add root if missing, convert separators, strip trailing slash unless root.
		p := filepath.FromSlash(path)
		if !strings.HasPrefix(p, "\\") && !strings.HasPrefix(p, "/") {
			// Check drive prefix (e.g. C:)
			if !(len(p) >= 2 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':') {
				p = "\\" + p
			}
		}
		var b strings.Builder
		parts := strings.Split(strings.ReplaceAll(p, "\\", "/"), "/")
		for _, part := range parts {
			switch part {
			case "":
				if b.Len() == 0 {
					b.WriteByte('/')
				}
			case ".":
				b.WriteString("./")
			case "..":
				b.WriteString("../")
			default:
				b.WriteString(part)
				b.WriteByte('/')
			}
		}
		s := b.String()
		if s != "/" && strings.HasSuffix(s, "/") {
			s = s[:len(s)-1]
		}
		if s == "" {
			s = "/"
		}
		return AssetKey{key: s}
	}
	if strings.HasPrefix(path, "/") {
		return AssetKey{key: path}
	}
	return AssetKey{key: "/" + path}
}

// String returns the normalized asset key string.
func (k AssetKey) String() string { return k.key }

// CspHashKind identifies a CSP hash directive.
type CspHashKind uint8

const (
	// CspHashScript targets script-src.
	CspHashScript CspHashKind = iota
	// CspHashStyle targets style-src.
	CspHashStyle
)

// CspHash represents a Content-Security-Policy hash value matching tauri_utils::assets::CspHash.
type CspHash struct {
	Kind  CspHashKind
	Value string
}

// Directive returns the CSP directive this hash applies to.
func (h CspHash) Directive() string {
	switch h.Kind {
	case CspHashScript:
		return "script-src"
	case CspHashStyle:
		return "style-src"
	default:
		return ""
	}
}

// Hash returns the hash string value.
func (h CspHash) Hash() string { return h.Value }

// BrotliDecompressor decompresses brotli-encoded asset bytes when upstream
// `compression` feature is enabled.
type BrotliDecompressor interface {
	Decompress(src []byte) ([]byte, error)
}

// AssetEntry is a single (key, bytes) pair returned by EmbeddedAssets.Iter.
type AssetEntry struct {
	Key  string
	Data []byte
}

// EmbeddedAssets holds embedded assets and their CSP hashes.
type EmbeddedAssets struct {
	assets       map[string][]byte
	globalHashes []CspHash
	htmlHashes   map[string][]CspHash
	compressed   bool
	brotli       BrotliDecompressor
}

// NewEmbeddedAssets creates an uncompressed EmbeddedAssets instance.
func NewEmbeddedAssets(assets map[string][]byte, globalHashes []CspHash, htmlHashes map[string][]CspHash) *EmbeddedAssets {
	return &EmbeddedAssets{
		assets:       assets,
		globalHashes: globalHashes,
		htmlHashes:   htmlHashes,
	}
}

// NewCompressedEmbeddedAssets creates an EmbeddedAssets instance matching
// `#[cfg(feature = "compression")]`. If decompressor is nil, Get refuses to
// return raw compressed bytes as decompressed data (returns nil, false).
func NewCompressedEmbeddedAssets(assets map[string][]byte, globalHashes []CspHash, htmlHashes map[string][]CspHash, decompressor BrotliDecompressor) *EmbeddedAssets {
	return &EmbeddedAssets{
		assets:       assets,
		globalHashes: globalHashes,
		htmlHashes:   htmlHashes,
		compressed:   true,
		brotli:       decompressor,
	}
}

// Get retrieves an asset by normalized key. Callers that must distinguish a
// missing BrotliDecompressor on compressed assets from a missing asset should
// call GetWithError instead.
func (a *EmbeddedAssets) Get(key AssetKey) ([]byte, bool) {
	data, err := a.GetWithError(key)
	if err != nil {
		return nil, false
	}
	return data, true
}

// GetWithError retrieves an asset by normalized key, returning os.ErrNotExist
// if absent, ErrMissingBrotliDecompressor if compressed with no decompressor
// configured, or the decompressor error on failure.
func (a *EmbeddedAssets) GetWithError(key AssetKey) ([]byte, error) {
	data, ok := a.assets[key.key]
	if !ok {
		return nil, os.ErrNotExist
	}
	if !a.compressed {
		return data, nil
	}
	if a.brotli == nil {
		return nil, ErrMissingBrotliDecompressor
	}
	return a.brotli.Decompress(data)
}

// Iter returns all raw asset entries.
func (a *EmbeddedAssets) Iter() []AssetEntry {
	out := make([]AssetEntry, 0, len(a.assets))
	for k, v := range a.assets {
		out = append(out, AssetEntry{Key: k, Data: v})
	}
	return out
}

// CspHashes returns global CSP hashes followed by any HTML-specific hashes for htmlPath.
func (a *EmbeddedAssets) CspHashes(htmlPath AssetKey) []CspHash {
	extra := a.htmlHashes[htmlPath.key]
	out := make([]CspHash, 0, len(a.globalHashes)+len(extra))
	out = append(out, a.globalHashes...)
	out = append(out, extra...)
	return out
}
