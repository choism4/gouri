package assetbrotli

import (
	"bytes"
	"encoding/hex"
	"io"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/choism4/gouri/internal/buildmode"
)

func TestStoredAssetBytes(t *testing.T) {
	// Bytes emitted by tauri-codegen 2.7.6 for an HTML file in a release build.
	data := []byte(`<!doctype html><html><head><meta charset="utf-8"><title>파일</title></head><body>내용</body></html>`)
	const release = "1b6600001ca9515fcceeec6ca99a6eaa70a46e4348849a7e5f3cece09003f6f8406dcdf330a79c68601e4719b624bae13dc6a63e83e7c92202d059dc6d88dabc9d6f478cc3e0f9303f11bb88cd785a970a86ba02"
	for _, prod := range []bool{false, true} {
		restore := buildmode.SetProductionForTest(prod)
		stored, err := Encode(data)
		restore()
		if err != nil {
			t.Fatal(err)
		}
		if (hex.EncodeToString(stored) == release) != prod {
			t.Fatalf("production=%t: %x", prod, stored)
		}
		decoded, err := io.ReadAll(brotli.NewReader(bytes.NewReader(stored)))
		if err != nil || !bytes.Equal(data, decoded) {
			t.Fatalf("production=%t: %q, %v", prod, decoded, err)
		}
	}
}
