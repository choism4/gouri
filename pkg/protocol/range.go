package protocol

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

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
			"Content-Type":                "text/plain; charset=utf-8",
			"Accept-Ranges":               "bytes",
			"Content-Range":               fmt.Sprintf("bytes */%d", total),
			"Content-Length":              "0",
			"Access-Control-Allow-Origin": "*",
			"Cache-Control":               "no-store",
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
	if _, exists := resp.Headers["Access-Control-Allow-Origin"]; !exists {
		resp.Headers["Access-Control-Allow-Origin"] = "*"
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
	headers["Access-Control-Allow-Origin"] = "*"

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
