// Package httpbrotli supplies the optional Brotli decoder for Tauri HTTP.
package httpbrotli

import (
	"io"

	"github.com/andybalholm/brotli"
)

// Open returns a decoder for tauriplugin.HTTPBrotli.
func Open(src io.Reader) (io.ReadCloser, error) {
	return io.NopCloser(firstMember{brotli.NewReader(src)}), nil
}

type firstMember struct{ src *brotli.Reader }

func (r firstMember) Read(p []byte) (int, error) {
	n, err := r.src.Read(p)
	// async-compression stops after one Brotli member. The Go decoder
	// returns its unexported errExcessiveInput for the remaining bytes.
	if err != nil && err.Error() == "brotli: excessive input" {
		err = io.EOF
	}
	return n, err
}
