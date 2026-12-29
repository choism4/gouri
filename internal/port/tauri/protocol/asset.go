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
// - Range header is ignored unless it passes HeaderValue::to_str (only HTAB 0x09
//   and 0x20..=0x7E; non-ASCII and other CTLs return 200 with full body).
// - The Android-only external storage log line ("Failed to open Android external
//   storage file ...") in asset.rs:62-69 is omitted.

package protocol

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/httprange"
	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/semver"
)

// AssetMaxLen is MAX_LEN in asset.rs (1000 * 1024 bytes).
const AssetMaxLen uint64 = 1000 * 1024

// AssetMagicLen is the sniff buffer size in asset.rs (8192 bytes).
const AssetMagicLen uint64 = 8192

// AssetScope validates SafePathBuf and checks scope::fs::Scope::is_allowed.
//
// In upstream Tauri:
//   - SafePathBuf rejects paths containing ".." components.
//   - scope::fs::Scope resolves canonical paths, evaluates patterns with
//     forbidden checked before allowed, and rejects dot files (e.g. "..dots"
//     in an allowed directory returns 403 in Tauri). Those rules belong to the
//     scope/matcher slice.
type AssetScope interface {
	SafePath(decodedPath string) (string, error)
	IsAllowed(safePath string) bool
}

// AssetMimeParser abstracts tauri_utils::mime_type::MimeType::parse.
// Upstream performs magic-byte sniffing and extension lookup; that belongs to
// the mime-type translation slice.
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
//
// Directory contract (matching Rust's std::fs::File::open):
//   - On Unix, opening a directory succeeds and the subsequent Read fails with
//     EISDIR, producing 500 text/plain (without exposing the full path).
//   - On Windows, Go's os.Open passes FILE_FLAG_BACKUP_SEMANTICS and succeeds
//     on directories, unlike Rust's std::fs::File::open (ERROR_ACCESS_DENIED /
//     PermissionDenied -> 403). Real AssetFS implementations on Windows MUST
//     check Stat().IsDir() and return fs.ErrPermission.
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
	Ranges       httprange.Parser

	headWithBody, unexposedRange, legacyOpenErrors bool
}

// WithTauriVersion selects the response rules from the application's tauri
// crate. Resolve once when the handler is created, never from the request.
func (o AssetOptions) WithTauriVersion(version string) AssetOptions {
	v, err := semver.ParseVersion(version)
	before := func(minor, patch uint64) bool {
		return err == nil && v.Major == 2 && v.Compare(semver.Version{Major: 2, Minor: minor, Patch: patch}) < 0
	}
	o.headWithBody = before(0, 3)
	o.unexposedRange = before(0, 5)
	o.legacyOpenErrors = before(10, 0)
	return o
}

// GetAssetResponse translates src/protocol/asset.rs::get_response (and get's error wrapper).
//
// This function is synchronous and performs blocking file I/O; callers must run
// it off the UI thread. Invalid header values are refused with 500
// "failed to parse header value" (never passing CR/LF through). Read errors
// strip the full filesystem path before placing the message in the 500 body.
func GetAssetResponse(req Request, opts AssetOptions) Response {
	resp, err := getAssetResponseErr(req, opts)
	if err != nil {
		hdrs := []Header{{Name: "content-type", Value: "text/plain"}}
		if isValidHeaderValue(opts.WindowOrigin) {
			hdrs = append(hdrs, Header{Name: "Access-Control-Allow-Origin", Value: opts.WindowOrigin})
		}
		return Response{
			Status:  500,
			Headers: hdrs,
			Body:    []byte(sanitizeOSError(err)),
		}
	}
	return resp
}

func getAssetResponseErr(req Request, opts AssetOptions) (Response, error) {
	rawPath := strings.TrimPrefix(req.Path, "/")
	decoded := percentDecodeLossy(rawPath)

	if err := validateHeaderValue(opts.WindowOrigin); err != nil {
		return Response{}, err
	}
	resp := Response{
		Status: 200,
		Headers: []Header{
			{Name: "Access-Control-Allow-Origin", Value: opts.WindowOrigin},
		},
	}

	safePath, err := opts.Scope.SafePath(decoded)
	if err != nil {
		slog.Error(fmt.Sprintf("tauri: asset protocol path %q is not valid: %v", decoded, err))
		resp.Status = 403
		resp.Body = []byte{}
		return resp, nil
	}
	if !opts.Scope.IsAllowed(safePath) {
		slog.Error(fmt.Sprintf("tauri: asset protocol not configured to allow the path: %s", decoded))
		resp.Status = 403
		resp.Body = []byte{}
		return resp, nil
	}

	file, err := opts.FS.Open(safePath)
	if err != nil {
		// Through 2.9, File::open propagated the I/O error to the
		// outer 500 handler. Scope denials above still return 403.
		if opts.legacyOpenErrors {
			return Response{}, rustio.Error(err)
		}
		if errors.Is(err, fs.ErrNotExist) {
			slog.Error(fmt.Sprintf("tauri: File does not exist at path: %s", decoded))
			resp.Status = 404
			resp.Body = []byte{}
			return resp, nil
		}
		if errors.Is(err, fs.ErrPermission) {
			slog.Error(fmt.Sprintf("tauri: Missing OS permission to access path %q: %v", decoded, err))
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
	magicBuf, err := readAllCap(io.LimitReader(file, int64(nbytes)), nbytes)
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

	if err := validateHeaderValue(mimeType); err != nil {
		return Response{}, err
	}
	resp.AddHeader("content-type", mimeType)

	// HeaderValue::to_str accepts only HTAB (0x09) and visible ASCII / space (0x20..=0x7E).
	if rangeHeader, hasRange := req.GetHeader("range"); hasRange && isValidHeaderValueStr(rangeHeader) {
		resp.AddHeader("accept-ranges", "bytes")
		if !opts.unexposedRange {
			resp.AddHeader("access-control-expose-headers", "content-range")
		}

		notSatisfiable := func() Response {
			return Response{
				Status: 416,
				Headers: []Header{
					{Name: "content-range", Value: fmt.Sprintf("bytes */%d", fileLen)},
				},
				Body: []byte{},
			}
		}

		parsed, err := opts.Ranges.Parse(rangeHeader, fileLen)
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
			buf, err := readAllCap(io.LimitReader(file, int64(readLen)), readLen)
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

		ctVal := "multipart/byteranges; boundary=" + boundary
		if err := validateHeaderValue(ctVal); err != nil {
			return Response{}, err
		}
		resp.SetHeader("content-type", ctVal)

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
			part, err := readAllCap(io.LimitReader(file, int64(readLen)), readLen)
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

	if req.Method == "HEAD" && !opts.headWithBody {
		resp.AddHeader("content-length", strconv.FormatUint(fileLen, 10))
		resp.Body = []byte{}
		return resp, nil
	}

	var body []byte
	if readBytes != nil {
		body = readBytes
	} else {
		body, err = readAllCap(file, fileLen)
		if err != nil {
			return Response{}, err
		}
	}
	resp.AddHeader("content-length", strconv.FormatUint(fileLen, 10))
	resp.Body = body
	return resp, nil
}

// readAllCap reads r to EOF, pre-allocating capHint bytes so known-length reads
// do not trigger exponential buffer doubling.
func readAllCap(r io.Reader, capHint uint64) ([]byte, error) {
	if capHint == 0 {
		return []byte{}, nil
	}
	hint := capHint
	if hint > uint64(math.MaxInt) {
		hint = uint64(math.MaxInt)
	}
	buf := make([]byte, 0, int(hint))
	for {
		if len(buf) == cap(buf) {
			// Probe 1 byte before growing so exact-sized files keep cap == fileLen.
			var one [1]byte
			n, err := r.Read(one[:])
			if n > 0 {
				next := cap(buf) + 512
				if cap(buf) >= 1024 {
					next = cap(buf) + cap(buf)/4
				}
				grown := make([]byte, len(buf), next)
				copy(grown, buf)
				buf = append(grown, one[0])
			}
			if err != nil {
				if err == io.EOF {
					if len(buf) == 0 {
						return []byte{}, nil
					}
					return buf, nil
				}
				return nil, err
			}
			continue
		}
		n, err := r.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if err != nil {
			if err == io.EOF {
				if len(buf) == 0 {
					return []byte{}, nil
				}
				return buf, nil
			}
			return nil, err
		}
	}
}

// sanitizeOSError strips full filesystem paths from *fs.PathError values so
// 500 response bodies do not disclose local directory layout to the page.
func sanitizeOSError(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) && pe.Err != nil {
		return pe.Err.Error()
	}
	return err.Error()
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
	return formatBoundary(x), nil
}

func formatBoundary(x [30]byte) string {
	var b strings.Builder
	b.Grow(60)
	for _, v := range x {
		fmt.Fprintf(&b, "%x", v)
	}
	return b.String()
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
