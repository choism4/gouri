package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	registration  = regexp.MustCompile(`\.\s*plugin\s*\(\s*$`)
	entryFunction = regexp.MustCompile(`^\s*(?:run|main)\s*\(`)
)

// Only port direct registrations in the outer body of main or run. Running
// migrations from a disabled branch can change a user's database at startup.
func directSQLPlugin(prefix string) bool {
	if !entryFunction.MatchString(prefix) || !registration.MatchString(prefix) || cfgAttribute.MatchString(prefix) {
		return false
	}
	return strings.Count(prefix, "{")-strings.Count(prefix, "}") == 1
}

// A partially translated list would run against the application's existing
// database. Reject the whole builder when even one step is uncertain.
func (b *pluginBuilder) sqlMigrations(arg string) string {
	args := splitTopLevel(arg, ',')
	if len(args) != 2 {
		return ""
	}
	db := b.sqlText(args[0])
	if db == "" {
		return ""
	}
	source := strings.TrimSpace(args[1])
	if name, n := readIdent(source, 0); n == len(source) && name != "" {
		source = b.migrationBinding(name)
	}
	list, ok := strings.CutPrefix(source, "vec!")
	list = strings.TrimSpace(list)
	if !ok || !strings.HasPrefix(list, "[") || !strings.HasSuffix(list, "]") {
		return ""
	}
	options := []string{db}
	for _, part := range splitTopLevel(strings.TrimSpace(list[1:len(list)-1]), ',') {
		step := b.sqlStep(strings.TrimSpace(part))
		if step == "" {
			return ""
		}
		options = append(options, step)
	}
	return "tauriplugin.SQLMigrations(" + strings.Join(options, ", ") + ")"
}

// Resolve a single immutable local vector in this scope. Never follow a
// reassignment, macro expansion, helper call or shadowed local.
func (b *pluginBuilder) migrationBinding(name string) string {
	masked := maskRustLiterals(b.prefix)
	id := regexp.QuoteMeta(name)
	decl := regexp.MustCompile(`\blet\s+` + id + `\s*(?::\s*Vec\s*<[\w:\s]+>\s*)?=`)
	indices := decl.FindAllStringIndex(masked, -1)
	if len(indices) != 1 {
		return ""
	}
	rest := masked[indices[0][1]:]
	i := strings.IndexByte(rest, ';')
	if i < 0 {
		return ""
	}
	tail := rest[i+1:]
	if strings.Count(tail, "{") != strings.Count(tail, "}") ||
		regexp.MustCompile(`\b`+id+`\b`).MatchString(tail) {
		return ""
	}
	return strings.TrimSpace(b.prefix[indices[0][1] : indices[0][1]+i])
}

func (b *pluginBuilder) sqlText(expr string) string {
	// rustc normalizes CRLF in source literals. SQLx records a checksum of
	// the resulting bytes, including every space and trailing newline.
	text := strings.TrimSpace(strings.ReplaceAll(expr, "\r\n", "\n"))
	if strings.HasPrefix(text, `"`) {
		if strings.Contains(text, "\\\n") {
			return ""
		}
		text = strings.ReplaceAll(text, "\n", `\n`)
	}
	return b.label(text)
}

// include_str! uses paths relative to the Rust file and preserves the
// original UTF-8 bytes, including CRLF and an optional byte order mark.
func (b *pluginBuilder) sqlScript(expr string) string {
	text, include := strings.CutPrefix(expr, "include_str!")
	if !include {
		return b.sqlText(expr)
	}
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "(") || !strings.HasSuffix(text, ")") {
		return ""
	}
	name, ok := extractRustStringLiteral(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text[1:len(text)-1]), ",")))
	if !ok || filepath.IsAbs(name) || filepath.VolumeName(name) != "" || !strings.EqualFold(filepath.Ext(name), ".sql") {
		return ""
	}
	root, err := os.OpenRoot(b.project)
	if err != nil {
		return ""
	}
	defer root.Close()
	script := filepath.Dir(filepath.FromSlash(b.file)) + string(filepath.Separator) + filepath.FromSlash(name)
	info, err := root.Stat(script)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	data, err := root.ReadFile(script)
	if err != nil || !utf8.Valid(data) {
		return ""
	}
	return strconv.Quote(string(data))
}

func (b *pluginBuilder) sqlStep(expr string) string {
	name, fields, ok := strings.Cut(expr, "{")
	if !ok || b.scope.pluginPath(strings.TrimSpace(name)) != "tauri_plugin_sql::Migration" || !strings.HasSuffix(fields, "}") {
		return ""
	}
	values := map[string]string{}
	for _, entry := range splitTopLevel(strings.TrimSpace(strings.TrimSuffix(fields, "}")), ',') {
		key, value, ok := strings.Cut(entry, ":")
		key = strings.TrimSpace(key)
		if !ok || values[key] != "" {
			return ""
		}
		values[key] = strings.TrimSpace(value)
	}
	if len(values) != 4 {
		return ""
	}
	value := strings.TrimSuffix(values["version"], "i64")
	if !decimalDefault.MatchString(strings.TrimSuffix(value, "_")) {
		return ""
	}
	version, err := strconv.ParseInt(strings.ReplaceAll(value, "_", ""), 10, 64)
	desc, sql := b.sqlText(values["description"]), b.sqlScript(values["sql"])
	if err != nil || desc == "" || sql == "" {
		return ""
	}
	var down string
	switch b.scope.pluginPath(values["kind"]) {
	case "tauri_plugin_sql::MigrationKind::Up":
	case "tauri_plugin_sql::MigrationKind::Down":
		down = ", Down: true"
	default:
		return ""
	}
	return fmt.Sprintf("tauriplugin.SQLMigration{Version: %d, Description: %s, SQL: %s%s}", version, desc, sql, down)
}
