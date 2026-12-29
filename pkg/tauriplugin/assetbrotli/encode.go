// Package assetbrotli encodes the stored bytes returned by a compressed
// Tauri asset iterator. Normal asset lookups always return decoded data.
package assetbrotli

import (
	"bytes"

	"github.com/andybalholm/brotli"
	"github.com/choism4/gouri/internal/buildmode"
)

// Encode follows tauri-codegen's debug and release compression profiles.
func Encode(data []byte) ([]byte, error) {
	quality := 2
	if buildmode.Production() {
		quality = 9
	}
	var buf bytes.Buffer
	w := brotli.NewWriterLevel(&buf, quality)
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
