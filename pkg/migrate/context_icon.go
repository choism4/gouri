package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri/image"
)

var contextIconSetter = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*\.\s*(set_default_window_icon|set_tray_icon)\s*\(`)

// include_image! is relative to the Cargo manifest. include_bytes! uses
// the Rust source directory. Embed only pixels from a project image.
func (b *pluginBuilder) contextImage(expr string) string {
	if value := b.setupIcon(expr, ""); value != "" {
		return value
	}
	open := strings.IndexByte(expr, '(')
	if open < 1 {
		return ""
	}
	arg, next := setupArguments(expr, open)
	if next == 0 {
		return ""
	}
	base, literal := ".", arg
	callee := strings.TrimSpace(expr[:open])
	if macro, ok := strings.CutSuffix(callee, "!"); ok {
		if next != len(expr) || b.scope.pluginPath(strings.TrimSpace(macro)) != "tauri::include_image" {
			return ""
		}
	} else {
		if b.scope.pluginPath(callee) != "tauri::image::Image::from_bytes" {
			return ""
		}
		end, ok := consumeBuilderResult(expr, next)
		if !ok || end != len(expr) {
			return ""
		}
		name, bytes, ok := b.call(arg)
		if !ok || name != "include_bytes!" {
			return ""
		}
		base, literal = filepath.Dir(filepath.FromSlash(b.file)), bytes
	}
	name, ok := decodeRustString(literal)
	if !ok || filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
		return ""
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".ico", ".bmp":
	default:
		return ""
	}
	root, err := os.OpenRoot(b.project)
	if err != nil {
		return ""
	}
	defer root.Close()
	path := base + string(filepath.Separator) + filepath.FromSlash(name)
	info, err := root.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	data, err := root.ReadFile(path)
	if err != nil {
		return ""
	}
	img, err := image.FromBytes(data)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("gourirt.NewImage([]byte(%s),%d,%d)", strconv.Quote(string(img.RGBA())), img.Width(), img.Height())
}

func (b *pluginBuilder) contextIcon(stmt string, open int, locals map[string]string) string {
	arg, end := setupArguments(stmt, open)
	if end != len(stmt) {
		return ""
	}
	switch b.scope.pluginPath(arg) {
	case "None", "Option::None", "std::option::Option::None":
		return "nil"
	}
	name, value, ok := b.call(arg)
	if !ok || name != "Some" && name != "Option::Some" && name != "std::option::Option::Some" {
		return ""
	}
	if v := locals[value]; v != "" {
		delete(locals, value)
		return v
	}
	return b.contextImage(value)
}
