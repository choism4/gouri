// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/protocol/asset.rs.
//
// Interfaces for SafePathBuf, fs::Scope, MimeType::parse, and file I/O keep
// this package independent from the parallel matcher/asset translation slice.
//
// Upstream quirks preserved verbatim:
// - 416 Range Not Satisfiable builds a fresh response with ONLY Content-Range:
//   bytes */<len> and empty body (no Access-Control-Allow-Origin, Accept-Ranges,
//   Access-Control-Expose-Headers, or Content-Type).
// - MAX_LEN is 1000 * 1024 (1,024,000 bytes, not 1 MiB).
// - Empty range header ("Range: " or "Range: bytes=") returns Ok([]) from
//   http-range 0.1.5, entering the multipart else-branch and returning 206
//   multipart/byteranges with only the closing boundary "\r\n--<boundary>--\r\n".
// - Multipart branch sets NO Content-Length header, starts body with "\r\n--",
//   and encodes 30 random bytes as unpadded lowercase hex (format!("{x:x}")).
// - File shrinking between metadata().len() and read_to_end keeps original len
//   in Content-Length / Content-Range headers while returning the fewer bytes read.
// - Magic buffer is reused for non-range GET only when len < 8192 (strict <).
// - Range header is checked even for HEAD requests (before the HEAD branch).
// - On bytes=-1 with size=0, http-range 0.1.5 returns {Start:0, Length:0};
//   end computation guards uint64 underflow (matching release wrap -> 416).

package protocol

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/httprange"
)

// AssetMaxLen is MAX_LEN in asset.rs (1000 * 1024 bytes).
const AssetMaxLen uint64 = 1000 * 1024

// AssetMagicLen is the sniff buffer size in asset.rs (8192 bytes).
const AssetMagicLen uint64 = 8192

// AssetScope validates SafePathBuf and checks scope::fs::Scope::is_allowed.
type AssetScope interface {
	SafePath(decodedPath string) (string, error)
	IsAllowed(safePath string) bool
}

// AssetMimeParser abstracts tauri_utils::mime_type::MimeType::parse.
type AssetMimeParser interface {
	Parse(magicBytes []byte, decodedPath string) string
}

// AssetFile abstracts tokio::fs::File operations used by asset.rs.
type AssetFile interface {
	Size() (uint64, error)
	Seek(offset int64, whence int) (int64, error)
	Read(p []byte) (int, error)
	Close() error
}

// AssetFS abstracts opening files for asset.rs.
type AssetFS interface {
	Open(safePath string) (AssetFile, error)
}

// BoundarySource generates the multipart boundary string (defaults to randomBoundary).
type BoundarySource func() (string, error)

// AssetOptions configures GetAssetResponse.
type AssetOptions struct {
	WindowOrigin string
	Scope        AssetScope
	Mime         AssetMimeParser
	FS           AssetFS
	Boundary     BoundarySource
}

// GetAssetResponse translates src/protocol/asset.rs::get_response (and get's error wrapper).
func GetAssetResponse(req Request, opts AssetOptions) Response {
	resp, err := getAssetResponseErr(req, opts)
	if err != nil {
		return Response{
			Status: 500,
			Headers: []Header{
				{Name: "content-type", Value: "text/plain"},
				{Name: "Access-Control-Allow-Origin", Value: opts.WindowOrigin},
			},
			Body: []byte(err.Error()),
		}
	}
	return resp
}

func getAssetResponseErr(req Request, opts AssetOptions) (Response, error) {
	rawPath := strings.TrimPrefix(req.Path, "/")
	decoded := percentDecodeLossy(rawPath)

	resp := Response{
		Status: 200,
		Headers: []Header{
			{Name: "Access-Control-Allow-Origin", Value: opts.WindowOrigin},
		},
	}

	safePath, err := opts.Scope.SafePath(decoded)
	if err != nil {
		resp.Status = 403
		resp.Body = []byte{}
		return resp, nil
	}
	if !opts.Scope.IsAllowed(safePath) {
		resp.Status = 403
		resp.Body = []byte{}
		return resp, nil
	}

	file, err := opts.FS.Open(safePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			resp.Status = 404
			resp.Body = []byte{}
			return resp, nil
		}
		if errors.Is(err, fs.ErrPermission) {
			resp.Status = 403
			resp.Body = []byte{}
			return resp, nil
		}
		return Response{}, err
	}
	defer func() { _ = file.Close() }()

	fileLen, err := file.Size()
	if err != nil {
		return Response{}, err
	}

	nbytes := fileLen
	if nbytes > AssetMagicLen {
		nbytes = AssetMagicLen
	}
	magicBuf, err := readAll(io.LimitReader(file, int64(nbytes)))
	if err != nil {
		return Response{}, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return Response{}, err
	}
	mimeType := opts.Mime.Parse(magicBuf, decoded)
	var readBytes []byte
	if fileLen < AssetMagicLen {
		readBytes = magicBuf
	}

	resp.AddHeader("content-type", mimeType)

	if rangeHeader, hasRange := req.GetHeader("range"); hasRange && utf8.ValidString(rangeHeader) {
		resp.AddHeader("accept-ranges", "bytes")
		resp.AddHeader("access-control-expose-headers", "content-range")

		notSatisfiable := func() Response {
			return Response{
				Status: 416,
				Headers: []Header{
					{Name: "content-range", Value: fmt.Sprintf("bytes */%d", fileLen)},
				},
				Body: []byte{},
			}
		}

		parsed, err := httprange.Parse(rangeHeader, fileLen)
		if err != nil {
			return notSatisfiable(), nil
		}
		type byteRange struct{ start, end uint64 }
		ranges := make([]byteRange, len(parsed))
		for i, r := range parsed {
			var end uint64
			if r.Length == 0 {
				// Match Rust release wrap (0 - 1 = MaxUint64), which fails end >= fileLen -> 416.
				end = math.MaxUint64
			} else {
				end = r.Start + r.Length - 1
			}
			ranges[i] = byteRange{start: r.Start, end: end}
		}

		if len(ranges) == 1 {
			start, end := ranges[0].start, ranges[0].end
			if start >= fileLen || end >= fileLen || end < start {
				return notSatisfiable(), nil
			}
			end = start + minU64(end-start, fileLen-start, AssetMaxLen-1)
			readLen := end + 1 - start
			if _, err := file.Seek(int64(start), io.SeekStart); err != nil {
				return Response{}, err
			}
			buf, err := readAll(io.LimitReader(file, int64(readLen)))
			if err != nil {
				return Response{}, err
			}
			resp.AddHeader("content-range", fmt.Sprintf("bytes %d-%d/%d", start, end, fileLen))
			resp.AddHeader("content-length", strconv.FormatUint(readLen, 10))
			resp.Status = 206
			resp.Body = buf
			return resp, nil
		}

		// Multi-part range response (also reached when len(ranges) == 0).
		var valid []byteRange
		for _, r := range ranges {
			if r.start >= fileLen || r.end >= fileLen || r.end < r.start {
				continue
			}
			end := r.start + minU64(r.end-r.start, fileLen-r.start, AssetMaxLen-1)
			valid = append(valid, byteRange{start: r.start, end: end})
		}

		boundaryFn := opts.Boundary
		if boundaryFn == nil {
			boundaryFn = randomBoundary
		}
		boundary, err := boundaryFn()
		if err != nil {
			return Response{}, err
		}
		boundarySep := "\r\n--" + boundary + "\r\n"
		boundaryCloser := "\r\n--" + boundary + "--\r\n"

		resp.SetHeader("content-type", "multipart/byteranges; boundary="+boundary)

		var buf bytes.Buffer
		for _, r := range valid {
			buf.WriteString(boundarySep)
			fmt.Fprintf(&buf, "content-type: %s\r\n", mimeType)
			fmt.Fprintf(&buf, "content-range: bytes %d-%d/%d\r\n", r.start, r.end, fileLen)
			buf.WriteString("\r\n")
			readLen := r.end + 1 - r.start
			if _, err := file.Seek(int64(r.start), io.SeekStart); err != nil {
				return Response{}, err
			}
			part, err := readAll(io.LimitReader(file, int64(readLen)))
			if err != nil {
				return Response{}, err
			}
			buf.Write(part)
		}
		buf.WriteString(boundaryCloser)
		resp.Status = 206
		resp.Body = buf.Bytes()
		return resp, nil
	}

	if req.Method == "HEAD" {
		resp.AddHeader("content-length", strconv.FormatUint(fileLen, 10))
		resp.Body = []byte{}
		return resp, nil
	}

	var body []byte
	if readBytes != nil {
		body = readBytes
	} else {
		body, err = readAll(file)
		if err != nil {
			return Response{}, err
		}
	}
	resp.AddHeader("content-length", strconv.FormatUint(fileLen, 10))
	resp.Body = body
	return resp, nil
}

func readAll(r io.Reader) ([]byte, error) {
	var buf bytes.Buffer
	_, err := io.Copy(&buf, r)
	if err != nil {
		return nil, err
	}
	if buf.Len() == 0 {
		return []byte{}, nil
	}
	return buf.Bytes(), nil
}

func minU64(a, b, c uint64) uint64 {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

// randomBoundary mirrors asset.rs::random_boundary (30 random bytes formatted
// with unpadded lowercase hex format!("{x:x}")).
func randomBoundary() (string, error) {
	var x [30]byte
	if _, err := rand.Read(x[:]); err != nil {
		return "", err
	}
	var b strings.Builder
	b.Grow(60)
	for _, v := range x {
		fmt.Fprintf(&b, "%x", v)
	}
	return b.String(), nil
}

// percentDecodeLossy mirrors percent_encoding::percent_decode(...).decode_utf8_lossy().
func percentDecodeLossy(s string) string {
	raw := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			hi, ok1 := hexVal(s[i+1])
			lo, ok2 := hexVal(s[i+2])
			if ok1 && ok2 {
				raw = append(raw, (hi<<4)|lo)
				i += 2
				continue
			}
		}
		raw = append(raw, s[i])
	}
	return utf8Lossy(raw)
}

// utf8Lossy mirrors Rust's String::from_utf8_lossy (Unicode Table 3-7 maximal
// subpart rule for U+FFFD replacement).
func utf8Lossy(raw []byte) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); {
		if raw[i] < utf8.RuneSelf {
			b.WriteByte(raw[i])
			i++
			continue
		}
		r, sz := utf8.DecodeRune(raw[i:])
		if r != utf8.RuneError || sz != 1 {
			b.Write(raw[i : i+sz])
			i += sz
			continue
		}
		b.WriteRune(utf8.RuneError)
		i += invalidUTF8SubpartLen(raw[i:])
	}
	return b.String()
}

func invalidUTF8SubpartLen(s []byte) int {
	b0 := s[0]
	n := len(s)
	isCont := func(b byte) bool { return b >= 0x80 && b <= 0xBF }
	switch {
	case b0 >= 0xC2 && b0 <= 0xDF:
		return 1
	case b0 == 0xE0:
		if n >= 2 && s[1] >= 0xA0 && s[1] <= 0xBF {
			return 2
		}
		return 1
	case (b0 >= 0xE1 && b0 <= 0xEC) || b0 == 0xEE || b0 == 0xEF:
		if n >= 2 && isCont(s[1]) {
			return 2
		}
		return 1
	case b0 == 0xED:
		if n >= 2 && s[1] >= 0x80 && s[1] <= 0x9F {
			return 2
		}
		return 1
	case b0 == 0xF0:
		if n >= 2 && s[1] >= 0x90 && s[1] <= 0xBF {
			if n >= 3 && isCont(s[2]) {
				return 3
			}
			return 2
		}
		return 1
	case b0 >= 0xF1 && b0 <= 0xF3:
		if n >= 2 && isCont(s[1]) {
			if n >= 3 && isCont(s[2]) {
				return 3
			}
			return 2
		}
		return 1
	case b0 == 0xF4:
		if n >= 2 && s[1] >= 0x80 && s[1] <= 0x8F {
			if n >= 3 && isCont(s[2]) {
				return 3
			}
			return 2
		}
		return 1
	default:
		return 1
	}
}

func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}
