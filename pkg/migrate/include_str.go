package migrate

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// include_str! resolves against the file containing the macro (which may
// declare a constant in another module). Preserve the BOM, CRLF and trailing
// newline exactly, including for SQLx migrations with recorded checksums.
func (b *pluginBuilder) script(expr string, extensions ...string) string {
	expr = strings.TrimSpace(expr)
	file := b.file
	if rustTypePath.FindString(expr) == expr {
		if item := b.symbols.lookup(b.scope, expr); item != nil && item.constant && item.include != "" && !item.scope.conditional {
			expr, file = item.include, item.file
		}
	}
	text, include := strings.CutPrefix(expr, "include_str!")
	if !include {
		return b.label(expr)
	}
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "(") || !strings.HasSuffix(text, ")") {
		return ""
	}
	arg := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text[1:len(text)-1]), ","))
	name, ok := decodeRustString(arg)
	if !ok || filepath.IsAbs(name) || filepath.VolumeName(name) != "" || !slices.Contains(extensions, strings.ToLower(filepath.Ext(name))) {
		return ""
	}
	root, err := os.OpenRoot(b.project)
	if err != nil {
		return ""
	}
	defer root.Close()
	path := filepath.Dir(filepath.FromSlash(file)) + string(filepath.Separator) + filepath.FromSlash(name)
	info, err := root.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	data, err := root.ReadFile(path)
	if err != nil || !utf8.Valid(data) {
		return ""
	}
	return strconv.Quote(string(data))
}
