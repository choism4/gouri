// Package httpzstd supplies the optional Zstandard decoder for Tauri HTTP.
package httpzstd

import (
	"bufio"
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
	return stream(src, r)
}

type failed struct{ err error }

func (e failed) Read([]byte) (int, error) { return 0, e.err }

// libzstd can deliver the available portion of an uncompressed block
// before its footer arrives. The full decoder still checks the block,
// frame size and checksum when reading continues.
func rawPrefix(data []byte) []byte {
	var h zstd.Header
	if h.Decode(data) != nil || !rawFrame(&h) {
		return nil
	}
	n := h.FirstBlock.DecompressedSize
	if n > 128<<10 || uint64(n) > h.WindowSize || h.HasFCS && uint64(n) > h.FrameContentSize {
		return nil
	}
	// Section 3.1.1.2 of the Zstandard format has a three-byte block header.
	payload := data[h.HeaderSize+3:]
	if len(payload) >= n {
		return nil
	}
	return payload
}

// A Zstandard block can be up to 128 KiB. libzstd exposes bytes of
// a raw block immediately. The Go decoder waits for the complete block
// and, on the last one, its checksum. Keep the current block available
// for that decoder to process once, including its history and checks.
type rawBlocks struct {
	io.ReadCloser
	src                           *bufio.Reader
	frame                         zstd.Header
	header, size, sent, remaining int
	last                          bool
}

func rawFrame(h *zstd.Header) bool {
	if h.Skippable || h.DictionaryID != 0 || !h.FirstBlock.OK || h.FirstBlock.Compressed {
		return false
	}
	if h.SingleSegment {
		h.WindowSize = max(zstd.MinWindowSize, h.FrameContentSize)
	}
	return h.WindowSize <= 1<<27
}

func stream(src io.Reader, dec *zstd.Decoder) (io.ReadCloser, error) {
	r := bufio.NewReader(src)
	b := &rawBlocks{ReadCloser: dec.IOReadCloser()}
	// Do not wait for the largest possible header. A small frame may
	// already contain data, even if the sender is keeping the stream open.
	for n := 1; n <= zstd.HeaderMaxSize; n = r.Buffered() + 1 {
		if _, err := r.Peek(n); err != nil {
			if err != io.EOF {
				dec.Close()
				return nil, err
			}
			break
		}
		data, _ := r.Peek(r.Buffered())
		err := b.frame.Decode(data)
		if err == io.ErrUnexpectedEOF {
			continue
		}
		if err != nil || b.frame.Skippable {
			break
		}
		if rawFrame(&b.frame) {
			// The decoder consumes at most one block per synchronous read.
			maxBlock := min(128<<10, b.frame.WindowSize)
			b.header = b.frame.HeaderSize
			b.src = bufio.NewReaderSize(r, b.header+3+int(maxBlock)+4)
			r = b.src
			break
		}
		if len(data) >= b.frame.HeaderSize+3 {
			break
		}
	}
	if err := dec.Reset(r); err != nil {
		dec.Close()
		return nil, err
	}
	if b.src == nil {
		return b.ReadCloser, nil
	}
	return b, nil
}

func blockReadError(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

func (b *rawBlocks) next() (bool, error) {
	// Section 3.1.1.2. Leave compressed blocks and malformed data to
	// the full decoder. It also handles any following concatenated frames.
	data, err := b.src.Peek(b.header + 3)
	if err != nil {
		return false, blockReadError(err)
	}
	x := data[b.header:]
	bits := int(x[0]) | int(x[1])<<8 | int(x[2])<<16
	n := bits >> 3
	if bits&6 != 0 || n == 0 || n > 128<<10 || uint64(n) > b.frame.WindowSize {
		return false, nil
	}
	b.last = bits&1 != 0
	if b.frame.HasFCS {
		if uint64(n) > b.frame.FrameContentSize || b.last && uint64(n) != b.frame.FrameContentSize {
			return false, nil
		}
		b.frame.FrameContentSize -= uint64(n)
	}
	b.header += 3
	b.size = n
	return true, nil
}

func (b *rawBlocks) Read(p []byte) (int, error) {
	n, err := b.readBlock(p)
	// async-compression enables multiple members for Zstandard. A second
	// buffered frame can fill the same output, but never wait for it.
	for n > 0 && err == nil && b.src != nil && b.last && b.remaining == 0 && b.size == 0 {
		data, _ := b.src.Peek(b.src.Buffered())
		var h zstd.Header
		if h.Decode(data) != nil || !rawFrame(&h) || len(data) <= h.HeaderSize+3 || h.FirstBlock.DecompressedSize == 0 ||
			h.HeaderSize+3+int(min(h.WindowSize, 128<<10))+4 > b.src.Size() {
			b.src = nil
			break
		}
		b.frame, b.header, b.last = h, h.HeaderSize, false
		if n == len(p) {
			break
		}
		var m int
		m, err = b.readBlock(p[n:])
		n += m
	}
	return n, err
}

func (b *rawBlocks) readBlock(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for b.src != nil && b.remaining == 0 {
		if b.size == 0 {
			ok, err := b.next()
			if err != nil {
				return 0, err
			}
			if !ok {
				b.src = nil
				break
			}
		}
		end := b.header + b.size
		complete := end
		if b.last && b.frame.HasCheckSum {
			complete += 4
		}
		if b.sent < b.size && b.src.Buffered() < complete {
			// Wait only if the application has received everything buffered.
			if _, err := b.src.Peek(b.header + b.sent + 1); err != nil {
				return 0, blockReadError(err)
			}
			if b.src.Buffered() < complete {
				data, _ := b.src.Peek(min(end, b.src.Buffered()))
				if n := copy(p, data[b.header+b.sent:]); n > 0 {
					b.sent += n
					return n, nil
				}
			}
		}
		if b.sent != 0 {
			if _, err := io.CopyN(io.Discard, b.ReadCloser, int64(b.sent)); err != nil {
				return 0, err
			}
		}
		b.remaining = b.size - b.sent
		b.header, b.size, b.sent = 0, 0, 0
		if b.last && b.remaining == 0 {
			b.src = nil
		}
	}
	if b.remaining == 0 {
		return b.ReadCloser.Read(p)
	}
	n, err := b.ReadCloser.Read(p[:min(len(p), b.remaining)])
	b.remaining -= n
	return n, err
}
