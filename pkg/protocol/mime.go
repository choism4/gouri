package protocol

import (
	"mime"
	"net/http"
	"path"
	"strings"
)

const defaultMIMEType = "application/octet-stream"

var mimeTable = map[string]string{
	".bin":   defaultMIMEType,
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
	".eot":   "application/vnd.ms-fontobject",
	".ico":   "image/x-icon",
	".txt":   "text/plain; charset=utf-8",
	".xml":   "application/xml; charset=utf-8",
	".pdf":   "application/pdf",
	".mp4":   "video/mp4",
	".m4v":   "video/mp4",
	".mov":   "video/quicktime",
	".webm":  "video/webm",
	".mkv":   "video/x-matroska",
	".ogv":   "video/ogg",
	".mp3":   "audio/mpeg",
	".m4a":   "audio/mp4",
	".aac":   "audio/aac",
	".ogg":   "audio/ogg",
	".oga":   "audio/ogg",
	".flac":  "audio/flac",
	".wav":   "audio/wav",
}

// DetectMIME determines the Content-Type for an asset from its extension, falling
// back to stdlib mime, http.DetectContentType on data, and application/octet-stream.
func DetectMIME(filename string, data []byte) string {
	ext := strings.ToLower(path.Ext(filename))
	if ext != "" {
		if mt, ok := mimeTable[ext]; ok {
			return mt
		}
		if mt := mime.TypeByExtension(ext); mt != "" {
			return mt
		}
	}
	if len(data) > 0 {
		if mt := http.DetectContentType(data); mt != "" {
			return mt
		}
	}
	return defaultMIMEType
}
