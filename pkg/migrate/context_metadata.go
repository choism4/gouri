package migrate

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
)

// Keep edits to the in-memory window declarations and the metadata hook
// together. If either is unresolved, neither part is safe to emit.
type contextEdits struct {
	windows, metadata, icon, tray string
}

func (e contextEdits) empty() bool { return e == contextEdits{} }

var contextVersionParse = regexp.MustCompile(`\.\s*parse\s*(?:::\s*<\s*(?:semver\s*::\s*)?Version\s*>)?\s*\(\s*\)\s*`)

func (b *pluginBuilder) contextVersion(expr string) string {
	m := contextVersionParse.FindStringIndex(maskRustLiterals(expr))
	if m == nil {
		return ""
	}
	end, ok := consumeBuilderResult(expr, m[1])
	if !ok || end != len(expr) {
		return ""
	}
	quoted := b.label(expr[:m[0]])
	version, err := strconv.Unquote(quoted)
	if err != nil {
		return ""
	}
	if _, err = semver.ParseVersion(version); err != nil {
		return ""
	}
	return quoted
}

func (b *pluginBuilder) contextMetadataField(path, expr string) string {
	if field, ok := strings.CutPrefix(path, ".package_info_mut()."); ok {
		switch field {
		case "name", "authors", "description", "crate_name":
			if value := b.label(expr); value != "" {
				return "meta.PackageInfo." + rustIdentToGoPascal(field) + "=" + value
			}
		case "version":
			if value := b.contextVersion(expr); value != "" {
				return "meta.PackageInfo.Version=" + value
			}
		}
		return ""
	}
	switch path {
	case ".config_mut().identifier":
		if value := b.label(expr); value != "" {
			return "meta.Identifier=" + value
		}
	case ".config_mut().product_name", ".config_mut().version":
		field := "meta." + rustIdentToGoPascal(strings.TrimPrefix(path, ".config_mut()."))
		switch b.scope.pluginPath(expr) {
		case "None", "Option::None", "std::option::Option::None":
			return field + "=nil"
		}
		name, arg, ok := b.call(expr)
		if ok && (name == "Some" || name == "Option::Some" || name == "std::option::Option::Some") {
			if value := b.label(arg); value != "" {
				return "v:=" + value + ";" + field + "=&v"
			}
		}
	}
	return ""
}
