package protocol

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/scopedfile"
)

const (
	// DefaultRangeChunkMax caps a single 206 Partial Content response served
	// from local files so open-ended byte ranges (e.g. "bytes=0-") on large
	// files do not allocate unbounded memory per scheme task.
	DefaultRangeChunkMax int64 = 2 << 20 // 2 MiB

	// DefaultRangeReadBuffer is the chunk size used when reading local file
	// ranges into a response buffer.
	DefaultRangeReadBuffer int = 256 << 10 // 256 KiB

	// DefaultMaxFullBodyBytes is 0 (disabled by default) so non-ranged GET
	// requests comply with RFC 9110 and return 200 OK with the full body.
	// Callers that explicitly want oversized non-ranged GETs converted to a
	// bounded 206 Partial Content response can set RangeConfig.MaxFullBodyBytes > 0.
	DefaultMaxFullBodyBytes int64 = 0
)

// RangeConfig tunes byte-range streaming caps and read buffering for local
// file responses. Zero values select the package defaults (2 MiB max chunk for
// ranged requests, 256 KiB read buffer, and no forced 206 cap on non-ranged
// GET requests); negative values on MaxChunkBytes or MaxFullBodyBytes disable
// the respective cap.
type RangeConfig struct {
	MaxChunkBytes    int64
	ReadBufferBytes  int
	MaxFullBodyBytes int64
}

// DefaultRangeConfig returns the default byte-range streaming configuration.
func DefaultRangeConfig() RangeConfig {
	return RangeConfig{
		MaxChunkBytes:    DefaultRangeChunkMax,
		ReadBufferBytes:  DefaultRangeReadBuffer,
		MaxFullBodyBytes: DefaultMaxFullBodyBytes,
	}
}

func (c RangeConfig) normalized() RangeConfig {
	if c.MaxChunkBytes == 0 {
		c.MaxChunkBytes = DefaultRangeChunkMax
	}
	if c.ReadBufferBytes <= 0 {
		c.ReadBufferBytes = DefaultRangeReadBuffer
	}
	return c
}

// ApplyRangeWindow clamps an inclusive [start, end] byte range against total
// and cfg.MaxChunkBytes while preserving valid RFC 7233 bounds.
func ApplyRangeWindow(start, end, total int64, cfg RangeConfig) (int64, int64) {
	if total <= 0 {
		return 0, -1
	}
	if start < 0 {
		start = 0
	}
	if start >= total {
		start = total - 1
	}
	if end < start {
		end = start
	}
	if end >= total {
		end = total - 1
	}
	n := cfg.normalized()
	if n.MaxChunkBytes > 0 && end-start+1 > n.MaxChunkBytes {
		end = start + n.MaxChunkBytes - 1
		if end >= total {
			end = total - 1
		}
	}
	return start, end
}

func findRangeHeader(headers map[string]string) (string, bool) {
	for k, v := range headers {
		if strings.EqualFold(k, "Range") {
			trimmed := strings.TrimSpace(v)
			if trimmed != "" {
				return trimmed, true
			}
		}
	}
	return "", false
}

// parseByteRange parses a single RFC 7233 byte range specifier against total bytes.
func parseByteRange(header string, total int64) (start int64, end int64, ok bool) {
	if total <= 0 {
		return 0, 0, false
	}

	trimmed := strings.TrimSpace(header)
	eqIdx := strings.IndexByte(trimmed, '=')
	if eqIdx <= 0 {
		return 0, 0, false
	}
	unit := strings.TrimSpace(trimmed[:eqIdx])
	if !strings.EqualFold(unit, "bytes") {
		return 0, 0, false
	}

	spec := strings.TrimSpace(trimmed[eqIdx+1:])
	if spec == "" || strings.ContainsRune(spec, ',') {
		return 0, 0, false
	}

	dashIdx := strings.IndexByte(spec, '-')
	if dashIdx < 0 {
		return 0, 0, false
	}

	startStr := strings.TrimSpace(spec[:dashIdx])
	endStr := strings.TrimSpace(spec[dashIdx+1:])
	if startStr == "" && endStr == "" {
		return 0, 0, false
	}

	if startStr == "" {
		suffixLen, valid := parseASCIINonNegativeInt64(endStr)
		if !valid || suffixLen <= 0 {
			return 0, 0, false
		}
		if suffixLen >= total {
			return 0, total - 1, true
		}
		return total - suffixLen, total - 1, true
	}

	startVal, valid := parseASCIINonNegativeInt64(startStr)
	if !valid || startVal >= total {
		return 0, 0, false
	}

	if endStr == "" {
		return startVal, total - 1, true
	}

	endVal, valid := parseASCIINonNegativeInt64(endStr)
	if !valid || endVal < startVal {
		return 0, 0, false
	}
	if endVal >= total {
		endVal = total - 1
	}
	return startVal, endVal, true
}

func parseASCIINonNegativeInt64(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

func rangeUnsatisfiableResponse(total int64) *SchemeResponse {
	return &SchemeResponse{
		Data:       nil,
		MimeType:   "text/plain; charset=utf-8",
		StatusCode: http.StatusRequestedRangeNotSatisfiable,
		Headers: map[string]string{
			"Content-Type":   "text/plain; charset=utf-8",
			"Accept-Ranges":  "bytes",
			"Content-Range":  fmt.Sprintf("bytes */%d", total),
			"Content-Length": "0",
			"Cache-Control":  "no-store",
		},
	}
}

func applyRangeToResponse(resp *SchemeResponse, reqHeaders map[string]string) *SchemeResponse {
	return applyMethodAndRangeToResponse(resp, http.MethodGet, reqHeaders)
}

func applyMethodAndRangeToResponse(resp *SchemeResponse, method string, reqHeaders map[string]string) *SchemeResponse {
	if resp == nil {
		return nil
	}
	if resp.Headers == nil {
		resp.Headers = make(map[string]string, 4)
	}
	isHead := strings.EqualFold(method, http.MethodHead)
	if resp.StatusCode != http.StatusOK {
		if isHead {
			resp.Data = nil
		}
		return resp
	}

	total := int64(len(resp.Data))
	if _, exists := resp.Headers["Accept-Ranges"]; !exists {
		resp.Headers["Accept-Ranges"] = "bytes"
	}
	if _, exists := resp.Headers["Content-Length"]; !exists {
		resp.Headers["Content-Length"] = strconv.FormatInt(total, 10)
	}

	rangeHeader, hasRange := findRangeHeader(reqHeaders)
	if !hasRange {
		if isHead {
			return &SchemeResponse{
				Data:       nil,
				MimeType:   resp.MimeType,
				StatusCode: resp.StatusCode,
				Headers:    cloneHeaderMap(resp.Headers),
			}
		}
		return resp
	}

	start, end, ok := parseByteRange(rangeHeader, total)
	if !ok {
		return rangeUnsatisfiableResponse(total)
	}

	chunkLen := end - start + 1
	var chunk []byte
	if !isHead {
		chunk = resp.Data[start : end+1]
	}
	headers := make(map[string]string, len(resp.Headers)+3)
	for k, v := range resp.Headers {
		headers[k] = v
	}
	mimeType := resp.MimeType
	if mimeType == "" {
		mimeType = headers["Content-Type"]
	}
	if mimeType == "" {
		mimeType = defaultMIMEType
	}
	headers["Content-Type"] = mimeType
	headers["Accept-Ranges"] = "bytes"
	headers["Content-Range"] = fmt.Sprintf("bytes %d-%d/%d", start, end, total)
	headers["Content-Length"] = strconv.FormatInt(chunkLen, 10)

	return &SchemeResponse{
		Data:       chunk,
		MimeType:   mimeType,
		StatusCode: http.StatusPartialContent,
		Headers:    headers,
	}
}

func cloneHeaderMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func readLocalFileRangeBuffered(f *os.File, start, length int64, bufSize int) ([]byte, error) {
	if length <= 0 {
		return []byte{}, nil
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	if bufSize <= 0 {
		bufSize = DefaultRangeReadBuffer
	}
	out := make([]byte, 0, length)
	remaining := length
	scratchSize := bufSize
	if int64(scratchSize) > remaining {
		scratchSize = int(remaining)
	}
	scratch := make([]byte, scratchSize)
	for remaining > 0 {
		toRead := len(scratch)
		if int64(toRead) > remaining {
			toRead = int(remaining)
		}
		n, readErr := f.Read(scratch[:toRead])
		if n > 0 {
			out = append(out, scratch[:n]...)
			remaining -= int64(n)
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return nil, readErr
		}
	}
	return out, nil
}

// ServeLocalFileRange serves a local regular file with RFC 7233 byte-range
// support, bounded chunk allocation, and automatic 206 partial-content
// fallback when a non-ranged GET exceeds cfg.MaxFullBodyBytes.
func ServeLocalFileRange(filePath string, totalSize int64, method string, reqHeaders map[string]string, cfg RangeConfig) *SchemeResponse {
	if filePath != "" && !filepath.IsAbs(filePath) {
		// scopedfile follows no links. Those that lead to the working directory,
		// such as /var on macOS, are not part of what the caller named.
		dir, err := os.Getwd()
		if err == nil {
			dir, err = filepath.EvalSymlinks(dir)
		}
		if err != nil {
			return errorResponse(err)
		}
		filePath = filepath.Join(dir, filePath)
	}
	f, err := scopedfile.Open(filePath, os.O_RDONLY, 0)
	if err != nil {
		return errorResponse(err)
	}
	defer f.Close()
	return serveOpenFileRange(f, totalSize, method, reqHeaders, cfg)
}

func serveOpenFileRange(f *os.File, totalSize int64, method string, reqHeaders map[string]string, cfg RangeConfig) *SchemeResponse {
	n := cfg.normalized()
	mimeType := detectLocalFileMIME(f)
	isHead := strings.EqualFold(method, http.MethodHead)

	if rangeHeader, hasRange := findRangeHeader(reqHeaders); hasRange {
		start, end, ok := parseByteRange(rangeHeader, totalSize)
		if !ok {
			return rangeUnsatisfiableResponse(totalSize)
		}
		start, end = ApplyRangeWindow(start, end, totalSize, n)
		return buildLocalPartialResponse(f, mimeType, start, end, totalSize, isHead, n.ReadBufferBytes)
	}

	if !isHead && n.MaxFullBodyBytes > 0 && totalSize > n.MaxFullBodyBytes {
		start, end := ApplyRangeWindow(0, totalSize-1, totalSize, n)
		return buildLocalPartialResponse(f, mimeType, start, end, totalSize, false, n.ReadBufferBytes)
	}

	var data []byte
	if !isHead {
		var err error
		data, err = io.ReadAll(f)
		if err != nil {
			return errorResponse(err)
		}
		totalSize = int64(len(data))
	}

	return &SchemeResponse{
		Data:       data,
		MimeType:   mimeType,
		StatusCode: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":           mimeType,
			"Accept-Ranges":          "bytes",
			"Content-Length":         strconv.FormatInt(totalSize, 10),
			"Cache-Control":          defaultCacheControl,
			"X-Content-Type-Options": "nosniff",
		},
	}
}

func buildLocalPartialResponse(f *os.File, mimeType string, start, end, totalSize int64, isHead bool, readBuf int) *SchemeResponse {
	chunkLen := end - start + 1
	var data []byte
	if !isHead {
		var err error
		data, err = readLocalFileRangeBuffered(f, start, chunkLen, readBuf)
		if err != nil {
			return errorResponse(err)
		}
		chunkLen = int64(len(data))
		end = start + chunkLen - 1
	}
	return &SchemeResponse{
		Data:       data,
		MimeType:   mimeType,
		StatusCode: http.StatusPartialContent,
		Headers: map[string]string{
			"Content-Type":           mimeType,
			"Accept-Ranges":          "bytes",
			"Content-Range":          fmt.Sprintf("bytes %d-%d/%d", start, end, totalSize),
			"Content-Length":         strconv.FormatInt(chunkLen, 10),
			"Cache-Control":          defaultCacheControl,
			"X-Content-Type-Options": "nosniff",
		},
	}
}
