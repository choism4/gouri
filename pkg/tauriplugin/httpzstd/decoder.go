// Package httpzstd supplies the optional Zstandard decoder for Tauri HTTP.
package httpzstd

import (
	"bytes"
	"errors"
	"io"

	"github.com/klauspost/compress/zstd"
)

// Open returns a streaming decoder for tauriplugin.HTTPZstd.
func Open(src io.Reader) (io.ReadCloser, error) {
	// Use the 128 MiB streaming window limit of libzstd.
	r, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(1<<27), zstd.WithDecodeAllCapLimit(true))
	if err != nil {
		return nil, err
	}
	// Decode small, already available bodies together. This lets a read
	// span frames and preserves bytes produced before a truncated footer.
	// Keep a hard output bound and stream larger bodies.
	if input, ok := src.(*bytes.Buffer); ok && input.Len() <= 4096 {
		out, err := r.DecodeAll(input.Bytes(), make([]byte, 0, 32<<10))
		if !errors.Is(err, zstd.ErrDecoderSizeExceeded) {
			r.Close()
			if len(out) == 0 && errors.Is(err, io.ErrUnexpectedEOF) {
				out = rawPrefix(input.Bytes())
			}
			if err != nil && (len(out) == 0 || errors.Is(err, zstd.ErrCRCMismatch)) {
				return nil, err
			}
			var body io.Reader = bytes.NewReader(out)
			if err != nil {
				body = io.MultiReader(body, failed{err})
			}
			return io.NopCloser(body), nil
		}
	}
	if err := r.Reset(src); err != nil {
		r.Close()
		return nil, err
	}
	return r.IOReadCloser(), nil
}

type failed struct{ err error }

func (e failed) Read([]byte) (int, error) { return 0, e.err }

// libzstd can deliver the available portion of an uncompressed block
// before its footer arrives. The full decoder still checks the block,
// frame size and checksum when reading continues.
func rawPrefix(data []byte) []byte {
	var h zstd.Header
	if h.Decode(data) != nil || h.Skippable || h.DictionaryID != 0 || h.WindowSize > 1<<27 ||
		!h.FirstBlock.OK || h.FirstBlock.Compressed {
		return nil
	}
	n := h.FirstBlock.DecompressedSize
	if n > 128<<10 || h.HasFCS && uint64(n) > h.FrameContentSize {
		return nil
	}
	// Section 3.1.1.2 of the Zstandard format has a three-byte block header.
	payload := data[h.HeaderSize+3:]
	if len(payload) >= n {
		return nil
	}
	return payload
}
