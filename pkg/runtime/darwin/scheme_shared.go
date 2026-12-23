//go:build darwin

package darwin

import (
	"errors"
	"io/fs"
	"mime"
	"path"
	"strconv"
	"strings"
)

var schemeMIMETable = map[string]string{
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".cjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".map":   "application/json; charset=utf-8",
	".svg":   "image/svg+xml",
	".wasm":  "application/wasm",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".avif":  "image/avif",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".ico":   "image/x-icon",
	".txt":   "text/plain; charset=utf-8",
	".xml":   "application/xml; charset=utf-8",
	".pdf":   "application/pdf",
	".mp4":   "video/mp4",
	".m4v":   "video/mp4",
	".mov":   "video/quicktime",
	".webm":  "video/webm",
	".mp3":   "audio/mpeg",
	".m4a":   "audio/mp4",
	".aac":   "audio/aac",
	".ogg":   "audio/ogg",
	".flac":  "audio/flac",
	".wav":   "audio/wav",
}

func detectSchemeMIME(assetPath, providerMIME string) string {
	if providerMIME != "" {
		return providerMIME
	}
	ext := strings.ToLower(path.Ext(assetPath))
	if ext != "" {
		if mt, ok := schemeMIMETable[ext]; ok {
			return mt
		}
		if mt := mime.TypeByExtension(ext); mt != "" {
			return mt
		}
	}
	return "application/octet-stream"
}

func findSchemeRangeHeader(headers map[string]string) (string, bool) {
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

func parseSchemeByteRange(header string, total int64) (int64, int64, bool) {
	if total <= 0 {
		return 0, 0, false
	}
	trimmed := strings.TrimSpace(header)
	eqIdx := strings.IndexByte(trimmed, '=')
	if eqIdx <= 0 || !strings.EqualFold(strings.TrimSpace(trimmed[:eqIdx]), "bytes") {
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
		suffixLen, valid := parseSchemeNonNegDigits(endStr)
		if !valid || suffixLen <= 0 {
			return 0, 0, false
		}
		if suffixLen >= total {
			return 0, total - 1, true
		}
		return total - suffixLen, total - 1, true
	}
	startVal, valid := parseSchemeNonNegDigits(startStr)
	if !valid || startVal >= total {
		return 0, 0, false
	}
	if endStr == "" {
		return startVal, total - 1, true
	}
	endVal, valid := parseSchemeNonNegDigits(endStr)
	if !valid || endVal < startVal {
		return 0, 0, false
	}
	if endVal >= total {
		endVal = total - 1
	}
	return startVal, endVal, true
}

func parseSchemeNonNegDigits(s string) (int64, bool) {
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

type fsAssetProvider struct {
	fsys fs.FS
}

func (p *fsAssetProvider) ServeAsset(assetPath string) ([]byte, string, error) {
	clean := path.Clean("/" + assetPath)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" {
		clean = "index.html"
	}
	data, err := fs.ReadFile(p.fsys, clean)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && path.Ext(clean) == "" {
			if fallback, ferr := fs.ReadFile(p.fsys, "index.html"); ferr == nil {
				return fallback, "text/html; charset=utf-8", nil
			}
		}
		return nil, "", err
	}
	return data, mime.TypeByExtension(path.Ext(clean)), nil
}

func (p *fsAssetProvider) FS() fs.FS {
	return p.fsys
}
