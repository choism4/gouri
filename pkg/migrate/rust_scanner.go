package migrate

import (
	"fmt"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/choism4/gouri/internal/port/heck"
)

var reCfgTest = regexp.MustCompile(`^cfg\s*\(\s*(?:test|all\s*\(\s*test\b)`)

// ScanRustDir recursively scans <srcTauriDir>/src for *.rs files (skipping
// #[cfg(test)] blocks and test-only files) and returns deterministically sorted
// structs and #[tauri::command] functions.
func ScanRustDir(srcTauriDir string) ([]RustStruct, []RustCommand, []string, error) {
	res, err := ScanRustProject(srcTauriDir, false)
	if err != nil {
		return nil, nil, nil, err
	}
	return res.Structs, res.Commands, res.Warnings, nil
}

// ScanRustProject recursively scans <srcTauriDir>/src for *.rs files and
// returns structs, enums, type aliases, #[tauri::command] functions, menus, and
// detected injected runtime parameter types.
func ScanRustProject(srcTauriDir string, includeTests bool) (RustScanResult, error) {
	return scanRustProject(srcTauriDir, includeTests, false)
}

func scanRustProject(srcTauriDir string, includeTests, forBackend bool) (RustScanResult, error) {
	return scanRustProjectWithCargo(srcTauriDir, includeTests, forBackend, cargoMember{}, rustFeatures{})
}

func scanRustProjectWithCargo(srcTauriDir string, includeTests, forBackend bool, member cargoMember, features rustFeatures) (RustScanResult, error) {
	files, readWarnings, err := readRustSourceFiles(srcTauriDir, includeTests)
	if err != nil {
		return RustScanResult{}, err
	}
	if len(files) == 0 && len(readWarnings) > 0 {
		return RustScanResult{Warnings: readWarnings}, nil
	}

	var combined rawRustScan
	combined.injectedTypes = make(map[string]bool)
	combined.customSerialize = make(map[string]bool)
	combined.warnings = append(combined.warnings, readWarnings...)

	ready := forBackend && !includeTests && len(readWarnings) == 0
	scans := scanModuleFiles(files, features, includeTests, ready)
	if ready && len(member.pathPlugins) != 0 {
		var appModules []*rustModule
		for _, scan := range scans {
			appModules = append(appModules, scan.modules...)
		}
		if hasAppBuilder(appModules) {
			for _, plugin := range member.pathPlugins {
				if slices.ContainsFunc(appModules, func(m *rustModule) bool { return m.path == "crate::"+plugin.alias }) {
					combined.warnings = append(combined.warnings, "local module shadows plugin crate "+plugin.alias)
					continue
				}
				local, err := plugin.scans()
				if err != nil {
					combined.warnings = append(combined.warnings, fmt.Sprintf("tauri-plugin-%s: %v", plugin.name, err))
					continue
				}
				scans = append(scans, local...)
			}
		}
	}
	for _, fileScan := range scans {
		combined.modules = append(combined.modules, fileScan.modules...)
		combined.structs = append(combined.structs, fileScan.structs...)
		combined.stateRecords = append(combined.stateRecords, fileScan.stateRecords...)
		combined.payloads = append(combined.payloads, fileScan.payloads...)
		combined.enums = append(combined.enums, fileScan.enums...)
		combined.typeAliases = append(combined.typeAliases, fileScan.typeAliases...)
		combined.commands = append(combined.commands, fileScan.commands...)
		combined.handlers = append(combined.handlers, fileScan.handlers...)
		for k := range fileScan.injectedTypes {
			combined.injectedTypes[k] = true
		}
		for k := range fileScan.customSerialize {
			combined.customSerialize[k] = true
		}
	}

	var builders pluginSetups
	var startup desktopSetup
	if ready {
		linkSetupCallbacks(combined.modules)
		resolveSourcePlugins(&combined, srcTauriDir)
		selectRegisteredCommands(&combined)
		aliases := member.pluginAliases()
		for _, m := range combined.modules {
			m.pluginAliases = aliases
		}
		records := indexStateRecords(&combined)
		builders = resolvePluginSetups(combined.modules, srcTauriDir, records)
		startup = resolveDesktopSetup(combined.modules, srcTauriDir, records, builders)
		records.include(&combined)
	}
	for _, s := range combined.records() {
		for i, f := range s.Fields {
			if len(f.Cfg) > 0 {
				s.Fields[i].features = features
			}
		}
	}
	res := finishRustScan(combined, forBackend)
	res.pluginBuilders = builders
	res.sourcePlugins = combined.sourcePlugins
	res.desktop = startup
	res.Menus = scanRustMenusInFiles(files, includeTests)
	return res, nil
}

func isTestRustFile(relSlash string) bool {
	base := path.Base(relSlash)
	if base == "tests.rs" || base == "test.rs" || strings.HasSuffix(base, "_test.rs") || strings.HasSuffix(base, "_tests.rs") {
		return true
	}
	for _, seg := range strings.Split(relSlash, "/") {
		if seg == "tests" {
			return true
		}
	}
	return false
}

type rustAttr struct {
	content string
	line    int
}

type rawRustCommand struct {
	target    commandTarget
	rustName  string // generate_handler! references the Rust function, even for renamed commands.
	scope     *rustModule
	cmd       RustCommand
	rawParams []rawCommandParam
}

type rawCommandParam struct {
	stateType    string
	declared     bool
	injectedKind string
	channel      bool
	rustName     string
	goName       string
	jsonName     string
	rustType     string
	resolved     string
}

type rawRustScan struct {
	sourcePlugins   []*sourcePlugin
	external        []moduleDeclaration
	modules         []*rustModule
	structs         []moduleStruct
	stateRecords    []moduleStruct
	payloads        []moduleStruct
	enums           []moduleEnum
	typeAliases     []moduleAlias
	commands        []rawRustCommand
	handlers        []invokeHandler
	injectedTypes   map[string]bool
	customSerialize map[string]bool
	warnings        []string
}

// Payload fields use module imports and default functions just like
// struct fields. Variants do not introduce new Rust struct names.
func (r *rawRustScan) records() []moduleStruct {
	return append(r.structs[:len(r.structs):len(r.structs)], r.payloads...)
}

// ParseRustSource extracts Serde structs and #[tauri::command] functions from Rust source text.
func ParseRustSource(relFile, src string) ([]RustStruct, []RustCommand) {
	res := ParseRustSourceWithOptions(relFile, src, false)
	return res.Structs, res.Commands
}

// ParseRustSourceWithOptions extracts structs, enums, type aliases, commands, and menus from Rust source text.
func ParseRustSourceWithOptions(relFile, src string, includeTests bool) RustScanResult {
	raw := parseRustSourceRaw(relFile, src, includeTests)
	res := finalizeRustScan(raw)
	res.Menus = ParseRustMenusWithOptions(relFile, src, includeTests)
	return res
}

func parseRustSourceRaw(relFile, src string, includeTests bool) rawRustScan {
	return commandTarget{}.parseRustSource(relFile, src, sourceModule(relFile), includeTests)
}

func (target commandTarget) parseRustSource(relFile, src, moduleName string, includeTests bool) rawRustScan {
	return target.parseCrateSource(relFile, src, moduleName, includeTests, nil)
}

func (target commandTarget) parseCrateSource(relFile, src, moduleName string, includeTests bool, plugin *pathPlugin) rawRustScan {
	cleaned := stripRustCommentsPreserveLines(src)
	out := rawRustScan{
		injectedTypes:   make(map[string]bool),
		customSerialize: make(map[string]bool),
	}

	// Rust imports apply to the entire module, even to earlier functions.
	type candidate struct {
		line, pos int
		attrs     []rustAttr
		scope     *rustModule
	}
	var candidates []candidate
	scopes := []*rustModule{newRustModule(moduleName)}
	scopes[0].dependency = plugin
	scopes[0].commandTarget = target
	scopes[0].conditional = target.unknown || target.guard != ""
	out.modules = append(out.modules, scopes[0])
	var pendingAttrs []rustAttr
	line := 1
	i := 0
	n := len(cleaned)

	for i < n {
		ch := cleaned[i]
		if ch == '\n' {
			line++
			i++
			continue
		}
		if isSpace(ch) {
			i++
			continue
		}

		// String / char literals: skip cleanly without disturbing attribute matching.
		if ch == '"' || (ch == 'r' && isRawStringStart(cleaned, i)) || (ch == 'b' && i+1 < n && (cleaned[i+1] == '"' || (cleaned[i+1] == 'r' && isRawStringStart(cleaned, i+1)))) {
			nextI, addedLines := skipRustString(cleaned, i)
			i = nextI
			line += addedLines
			pendingAttrs = nil
			continue
		}

		// Attributes: #[...] or #![...]
		if ch == '#' {
			if i+1 < n && cleaned[i+1] == '!' && i+2 < n && cleaned[i+2] == '[' {
				endIdx, addedLines := matchBalanced(cleaned, i+2, '[', ']')
				i = endIdx
				line += addedLines
				pendingAttrs = nil
				continue
			}
			if i+1 < n && cleaned[i+1] == '[' {
				attrLine := line
				endIdx, addedLines := matchBalanced(cleaned, i+1, '[', ']')
				attrBody := strings.TrimSpace(cleaned[i+2 : endIdx-1])
				pendingAttrs = append(pendingAttrs, rustAttr{content: attrBody, line: attrLine})
				i = endIdx
				line += addedLines
				continue
			}
			i++
			pendingAttrs = nil
			continue
		}

		// Identifier / keyword at current position.
		if isIdentStart(ch) {
			word, wordEnd := readIdent(cleaned, i)

			// Handle visibility modifiers and function qualifiers before items.
			if word == "pub" {
				i = wordEnd
				// Skip optional visibility restriction: pub(crate), pub(super), pub(in ...)
				j := skipSpacesNoNewline(cleaned, i)
				if j < n && cleaned[j] == '(' {
					endParen, addedLines := matchBalanced(cleaned, j, '(', ')')
					i = endParen
					line += addedLines
				}
				continue
			}
			if word == "async" || word == "unsafe" {
				if word == "async" {
					pendingAttrs = append(pendingAttrs, rustAttr{content: "__internal_async__", line: line})
				}
				i = wordEnd
				continue
			}
			if word == "const" {
				nextWord, _ := peekNextIdent(cleaned, wordEnd)
				if nextWord == "fn" || nextWord == "unsafe" || nextWord == "extern" {
					i = wordEnd
					continue
				}
				// Constants used by field defaults can be defined in another module.
				endIdx, addedLines := skipRustSemicolonItem(cleaned, wordEnd)
				scopes[len(scopes)-1].recordDefault(cleaned[wordEnd:endIdx], pendingAttrs, true, relFile)
				i = endIdx
				line += addedLines
				pendingAttrs = nil
				continue
			}
			if word == "extern" {
				j, nl := skipSpaceAndCountLines(cleaned, wordEnd)
				line += nl
				if j < n && cleaned[j] == '"' {
					nextI, nl2 := skipRustString(cleaned, j)
					j = nextI
					line += nl2
				}
				nextWord, _ := peekNextIdent(cleaned, j)
				if nextWord == "fn" || nextWord == "crate" {
					i = j
					if nextWord == "crate" {
						endIdx, nl3 := skipRustSemicolonItem(cleaned, j)
						i = endIdx
						line += nl3
						pendingAttrs = nil
					}
					continue
				}
				// extern "C" { ... } block
				endIdx, nl3 := skipRustBraceOrSemiItem(cleaned, j)
				i = endIdx
				line += nl3
				pendingAttrs = nil
				continue
			}

			// Skip #[cfg(test)] annotated items (mod tests { ... }, use ..., fn ..., struct ..., etc.)
			// unless IncludeTests is enabled.
			if !includeTests && hasCfgTest(pendingAttrs) {
				var endIdx, addedLines int
				if word == "mod" {
					name, end := readIdent(cleaned, skipSpacesAndNewlines(cleaned, wordEnd))
					end = skipSpacesAndNewlines(cleaned, end)
					if name != "" && end < n && cleaned[end] == ';' {
						out.external = append(out.external, scopes[len(scopes)-1].externalModules(name, pendingAttrs)...)
					}
				}
				if word == "use" || word == "type" || word == "static" {
					endIdx, addedLines = skipRustSemicolonItem(cleaned, wordEnd)
				} else {
					endIdx, addedLines = skipRustBraceOrSemiItem(cleaned, wordEnd)
				}
				i = endIdx
				line += addedLines
				pendingAttrs = nil
				continue
			}

			if word == "use" || word == "static" {
				endIdx, addedLines := skipRustSemicolonItem(cleaned, wordEnd)
				if word == "use" {
					scopes[len(scopes)-1].recordUse(cleaned[wordEnd:endIdx])
				}
				i = endIdx
				line += addedLines
				pendingAttrs = nil
				continue
			}

			if word == "macro_rules" {
				endIdx, addedLines := skipRustMacroItem(cleaned, wordEnd)
				i = endIdx
				line += addedLines
				pendingAttrs = nil
				continue
			}

			if word == "trait" {
				endIdx, addedLines := skipRustBraceOrSemiItem(cleaned, wordEnd)
				i = endIdx
				line += addedLines
				pendingAttrs = nil
				continue
			}

			if word == "impl" {
				targetType, serTarget, endIdx, addedLines := parseImplHeaderAndSkipBody(cleaned, wordEnd)
				if targetType != "" {
					out.injectedTypes[targetType] = true
					out.injectedTypes[rustIdentToGoPascal(targetType)] = true
				}
				if serTarget != "" {
					out.customSerialize[serTarget] = true
				}
				i = endIdx
				line += addedLines
				pendingAttrs = nil
				continue
			}

			if word == "enum" {
				enumLine := line
				parsed, endIdx, addedLines, ok := parseRustEnum(relFile, enumLine, cleaned, wordEnd, pendingAttrs)
				if ok {
					scope := scopes[len(scopes)-1]
					parsed.scope = scope
					out.enums = append(out.enums, parsed)
					scope.enumNames = append(scope.enumNames, parsed.RustName)
					scope.recordVariants(parsed.RustEnum)
					if parsed.Tagged != nil {
						for _, v := range parsed.Tagged.Variants {
							if v.Payload != nil {
								out.payloads = append(out.payloads, moduleStruct{scope: scope, generics: parsed.generics, rustName: v.Payload.SerdeName, RustStruct: *v.Payload})
							}
						}
					}
				}
				i = endIdx
				line += addedLines
				pendingAttrs = nil
				continue
			}

			if word == "type" {
				typeLine := line
				alias, endIdx, addedLines, ok := parseRustTypeAlias(relFile, typeLine, cleaned, wordEnd)
				if ok {
					alias.scope = scopes[len(scopes)-1]
					out.typeAliases = append(out.typeAliases, alias)
				}
				i = endIdx
				line += addedLines
				pendingAttrs = nil
				continue
			}

			if word == "struct" {
				structLine := line
				serializable := hasSerdeDerive(pendingAttrs)
				if serializable || !conditionalPlugin(pendingAttrs) {
					parsed, endIdx, addedLines, ok := parseRustStruct(relFile, structLine, cleaned, wordEnd, pendingAttrs)
					if ok {
						parsed.scope = scopes[len(scopes)-1]
						if serializable {
							collectSerdeStructOptions(&parsed, pendingAttrs)
							out.structs = append(out.structs, parsed)
						} else {
							out.stateRecords = append(out.stateRecords, parsed)
						}
					}
					i = endIdx
					line += addedLines
				} else {
					endIdx, addedLines := skipRustBraceOrSemiItem(cleaned, wordEnd)
					i = endIdx
					line += addedLines
				}
				pendingAttrs = nil
				continue
			}

			if word == "fn" {
				scope := scopes[len(scopes)-1]
				if len(pendingAttrs) != 0 {
					candidates = append(candidates, candidate{line, wordEnd, pendingAttrs, scope})
				}
				endIdx, addedLines := skipRustBraceOrSemiItem(cleaned, wordEnd)
				scope.recordDefault(cleaned[wordEnd:endIdx], pendingAttrs, false, relFile)
				body := cleaned[wordEnd:endIdx]
				handler := strings.Contains(body, "invoke_handler")
				builder := strings.Contains(body, "build") && strings.Contains(body, "::")
				if handler || builder || setupSignature.MatchString(body) || protocolSignature.MatchString(body) || strings.Contains(body, "plugin") || strings.Contains(body, "generate_context") {
					fn := pluginFunction{body: body, file: relFile, target: scope.commandTarget.restrict(pendingAttrs), conditional: scope.conditional || conditionalPlugin(pendingAttrs)}
					if handler || builder {
						out.handlers = append(out.handlers, findInvokeHandlers(&fn, scope, line)...)
					}
					scope.pluginFunctions = append(scope.pluginFunctions, fn)
				}
				i = endIdx
				line += addedLines
				pendingAttrs = nil
				continue
			}

			if word == "mod" {
				// Out-of-line modules are read separately. Carry the same cfg
				// predicates into foo.rs and foo/mod.rs as into an inline mod.
				p, nl := skipSpaceAndCountLines(cleaned, wordEnd)
				line += nl
				name, p := readIdent(cleaned, p)
				p, nl = skipSpaceAndCountLines(cleaned, p)
				line += nl
				parent := scopes[len(scopes)-1]
				modulePath := parent.path + "::" + name
				if p < n && cleaned[p] == ';' {
					out.external = append(out.external, parent.externalModules(name, pendingAttrs)...)
					p++
				} else if p < n && cleaned[p] == '{' {
					module := newRustModule(modulePath)
					module.dependency = plugin
					module.conditional = parent.conditional || conditionalPlugin(pendingAttrs)
					module.commandTarget = parent.commandTarget.restrict(pendingAttrs)
					scopes = append(scopes, module)
					out.modules = append(out.modules, module)
					p++
				}
				i = p
				pendingAttrs = nil
				continue
			}

			// Any other identifier resets pending attributes.
			i = wordEnd
			pendingAttrs = nil
			continue
		}

		if ch == '}' && len(scopes) > 1 {
			scopes = scopes[:len(scopes)-1]
		}
		// Any punctuation/operator resets pending attributes.
		pendingAttrs = nil
		i++
	}

	for _, fn := range candidates {
		if attr, ok := tauriCommandAttr(fn.attrs, fn.scope); ok {
			cmd, params, _, _, parsed := parseRustCommand(relFile, fn.line, cleaned, fn.pos, attr.async, attr.renameAll)
			if parsed {
				rustName := cmd.Name
				if name, ok := extractRustStringLiteral(attr.wire); ok && name != "" {
					cmd.Name = name
					// tauri-macros passes stringify!(rename) to CommandItem.
					cmd.RenameLiteral = attr.wire
					cmd.RustFunction = rustName
				}
				out.commands = append(out.commands, rawRustCommand{rustName: rustName, cmd: cmd, rawParams: params, scope: fn.scope, target: fn.scope.commandTarget.restrict(fn.attrs)})
			}
		}
	}
	return out
}

func hasCfgTest(attrs []rustAttr) bool {
	for _, a := range attrs {
		trimmed := strings.TrimSpace(a.content)
		if reCfgTest.MatchString(trimmed) {
			return true
		}
	}
	return false
}

func hasSerdeDerive(attrs []rustAttr) bool {
	for _, a := range attrs {
		trimmed := strings.TrimSpace(a.content)
		if !strings.HasPrefix(trimmed, "derive") {
			continue
		}
		if strings.Contains(trimmed, "Serialize") || strings.Contains(trimmed, "Deserialize") {
			return true
		}
	}
	return false
}

func extractDerives(attrs []rustAttr) []string {
	var out []string
	for _, a := range attrs {
		trimmed := strings.TrimSpace(a.content)
		if !strings.HasPrefix(trimmed, "derive") {
			continue
		}
		start := strings.IndexByte(trimmed, '(')
		end := strings.LastIndexByte(trimmed, ')')
		if start < 0 || end <= start {
			continue
		}
		parts := splitTopLevel(trimmed[start+1:end], ',')
		for _, p := range parts {
			if t := strings.TrimSpace(p); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

type commandAttr struct {
	renameAll, wire string
	async           bool
}

func tauriCommandAttr(attrs []rustAttr, scope *rustModule) (commandAttr, bool) {
	for _, a := range attrs {
		name, options, _ := strings.Cut(strings.TrimSpace(a.content), "(")
		name = strings.TrimSpace(name)
		path := scope.importedPath(name)
		if strings.HasPrefix(name, "::") {
			path = strings.TrimPrefix(pathSeparator.ReplaceAllString(name, "::"), "::")
		}
		if path != "tauri::command" {
			continue
		}
		attr := commandAttr{async: hasInternalAsync(attrs)}
		for _, part := range splitTopLevel(strings.TrimSuffix(options, ")"), ',') {
			if strings.TrimSpace(part) == "async" {
				attr.async = true
				continue
			}
			key, value, ok := strings.Cut(part, "=")
			if !ok {
				continue
			}
			switch strings.TrimSpace(key) {
			case "rename_all":
				attr.renameAll, _ = extractRustStringLiteral(value)
			case "rename":
				attr.wire = strings.TrimSpace(value)
			}
		}
		return attr, true
	}
	return commandAttr{}, false
}

func hasInternalAsync(attrs []rustAttr) bool {
	for _, a := range attrs {
		if a.content == "__internal_async__" {
			return true
		}
	}
	return false
}

func parseRustStruct(relFile string, structLine int, src string, pos int, attrs []rustAttr) (moduleStruct, int, int, bool) {
	addedLines := 0
	p, nl := skipSpaceAndCountLines(src, pos)
	addedLines += nl

	name, p := readIdent(src, p)
	if name == "" {
		return moduleStruct{}, p, addedLines, false
	}

	p, nl = skipSpaceAndCountLines(src, p)
	addedLines += nl
	parameters, genericParams, p, nl := genericParameters(src, p)
	addedLines += nl

	// Array lengths and function bounds in a where clause are not
	// semicolons of unit structs or fields of tuple structs.
	bodyStart := skipSpacesAndNewlines(src, p)
	for p < len(src) {
		ch := src[p]
		if ch == '\n' {
			addedLines++
			p++
			continue
		}
		if ch == '[' || ch == '<' || (ch == '(' && p != bodyStart) {
			close := byte(']')
			if ch == '<' {
				close = '>'
			} else if ch == '(' {
				close = ')'
			}
			end, nl := matchBalanced(src, p, ch, close)
			addedLines += nl
			p = end
			continue
		}
		if ch == '{' || ch == '(' || ch == ';' {
			shape, body, endIdx, nl2 := "", "", p+1, 0
			if ch == ';' {
				shape = "unit"
			} else {
				close := byte('}')
				if ch == '(' {
					close, shape = ')', "tuple"
				}
				endIdx, nl2 = matchBalanced(src, p, ch, close)
				if endIdx <= p+1 || endIdx > len(src) || src[endIdx-1] != close {
					return moduleStruct{}, endIdx, addedLines + nl2, false
				}
				body = src[p+1 : endIdx-1]
			}
			renameAll := extractSerdeRenameAll(attrs)
			skipNone := false
			for _, attr := range attrs {
				switch strings.TrimSpace(attr.content) {
				case "skip_serializing_none", "serde_with::skip_serializing_none":
					skipNone = true
				}
			}
			fields := parseStructFields(body, renameAll, skipNone, shape == "tuple")
			if shape == "tuple" && len(fields) == 1 {
				shape = "newtype"
				fields[0].GoName = "Value"
			}
			goName := sanitizeGoIdent(rustIdentToGoPascal(strings.TrimPrefix(name, "r#")), "MigratedStruct")
			return moduleStruct{
				rustName: name,
				generics: genericParams, parameters: parameters,
				RustStruct: RustStruct{
					Shape:      shape,
					Name:       goName,
					SourceFile: relFile,
					Line:       structLine,
					Derives:    extractDerives(attrs),
					RenameAll:  spelling(renameAll.serialize, ""),
					Fields:     fields,
				},
			}, endIdx, addedLines + nl2, true
		}
		p++
	}

	return moduleStruct{}, p, addedLines, false
}

func parseStructFields(body string, structRenameAll serdeRename, skipNone, positional bool) []RustField {
	chunks := splitStructItems(body)
	fields := make([]RustField, 0, len(chunks))
	seenFieldNames := make(map[string]int)

	for _, rawChunk := range chunks {
		chunk := strings.TrimSpace(rawChunk)
		if chunk == "" {
			continue
		}

		// Extract leading #[...] attributes on the field.
		var fieldAttrs []string
		for strings.HasPrefix(chunk, "#[") {
			endIdx, _ := matchBalanced(chunk, 1, '[', ']')
			fieldAttrs = append(fieldAttrs, strings.TrimSpace(chunk[2:endIdx-1]))
			chunk = strings.TrimSpace(chunk[endIdx:])
		}

		// Strip optional visibility (`pub`, `pub(crate)`, etc.)
		if strings.HasPrefix(chunk, "pub") {
			rest := strings.TrimPrefix(chunk, "pub")
			if rest == "" || isSpace(rest[0]) || rest[0] == '(' {
				rest = strings.TrimSpace(rest)
				if strings.HasPrefix(rest, "(") {
					endIdx, _ := matchBalanced(rest, 0, '(', ')')
					// In an unnamed field, `pub (T, U)` is a public tuple.
					if endIdx > 1 && endIdx <= len(rest) {
						scope := strings.TrimSpace(rest[1 : endIdx-1])
						if scope == "crate" || scope == "super" || scope == "self" || strings.HasPrefix(scope, "in ") {
							rest = strings.TrimSpace(rest[endIdx:])
						}
					}
				}
				chunk = rest
			}
		}

		rustName, rustType := "", chunk
		if positional {
			rustName = fmt.Sprintf("%d", len(fields))
		} else {
			colonIdx := strings.IndexByte(chunk, ':')
			if colonIdx <= 0 {
				continue
			}
			rustName = strings.TrimPrefix(strings.TrimSpace(chunk[:colonIdx]), "r#")
			rustType = strings.TrimSpace(chunk[colonIdx+1:])
		}
		if rustName == "" || rustType == "" {
			continue
		}

		var renameOverride serdeRename
		var skipIf, defaultFunc string
		var aliases, cfg []string
		var hasDefault bool
		var skipped, always, skipOut, skipIn, flatten, customOutput bool
		var customOutputAttr string
		for _, fa := range fieldAttrs {
			if fa == "serialize_always" {
				always = true
				continue
			}
			cfg = append(cfg, cfgPredicates(fa)...)
			attr, params, ok := strings.Cut(fa, "(")
			if !ok || strings.TrimSpace(attr) != "serde" {
				continue
			}
			// Parse individual parameters. A renamed field may itself be
			// called "skip", and a quoted value may contain commas.
			for _, part := range splitTopLevel(strings.TrimSuffix(params, ")"), ',') {
				if renameOverride.read(part, "rename") {
					continue
				}
				key, value, _ := strings.Cut(part, "=")
				if literal, ok := extractRustStringLiteral(value); ok {
					value = literal
				} else {
					value = strings.TrimSpace(value)
				}
				switch strings.TrimSpace(key) {
				case "alias":
					aliases = append(aliases, value)
				case "default":
					hasDefault = true
					defaultFunc = value
				case "skip":
					skipped = true
				case "skip_serializing":
					skipOut = true
				case "skip_deserializing":
					skipIn = true
				case "with", "serialize_with":
					customOutput = true
					customOutputAttr = fmt.Sprintf("%s = %q", strings.TrimSpace(key), value)
				case "flatten":
					flatten = true
				case "skip_serializing_if":
					skipIf = value
				}
			}
		}
		if skipNone && !always && skipIf == "" && isRustOptionType(rustType) {
			skipIf = "Option::is_none"
		}

		jsonName, inputName := renameOverride.names(rustName, structRenameAll, serdeFieldName)
		if skipped {
			jsonName = "-"
		}

		goFieldName := uniqueGoIdent(sanitizeGoIdent(rustIdentToGoPascal(rustName), "Field"), seenFieldNames)
		if positional {
			goFieldName = fmt.Sprintf("Item%d", len(fields))
		}
		fields = append(fields, RustField{
			Cfg:               cfg,
			RustName:          rustName,
			GoName:            goFieldName,
			RustType:          collapseSpaces(rustType),
			JSONName:          jsonName,
			InputName:         inputName,
			Aliases:           append(aliases, renameOverride.aliases...),
			Default:           hasDefault,
			DefaultFunc:       defaultFunc,
			Skipped:           skipped,
			SkipSerializingIf: skipIf,
			SkipSerializing:   skipOut,
			SkipDeserializing: skipIn,
			Flatten:           flatten,
			customOutput:      customOutput,
			customOutputAttr:  customOutputAttr,
		})
	}

	return fields
}

func parseRustEnum(relFile string, enumLine int, src string, pos int, attrs []rustAttr) (moduleEnum, int, int, bool) {
	addedLines := 0
	p, nl := skipSpaceAndCountLines(src, pos)
	addedLines += nl

	name, p := readIdent(src, p)
	if name == "" {
		return moduleEnum{}, p, addedLines, false
	}
	rawName := strings.TrimPrefix(name, "r#")
	endIdx, nl2 := skipRustBraceOrSemiItem(src, p)
	addedLines += nl2

	goName := sanitizeGoIdent(rustIdentToGoPascal(rawName), "MigratedEnum")
	e := RustEnum{
		Name:       goName,
		RustName:   rawName,
		SourceFile: relFile,
		Line:       enumLine,
	}
	params, names, body, _ := genericParameters(src, skipSpacesAndNewlines(src, p))
	if body > endIdx {
		return moduleEnum{}, endIdx, addedLines, false
	}
	decl := strings.TrimSpace(src[body:endIdx])
	if strings.HasPrefix(decl, "where ") || strings.HasPrefix(decl, "where\n") {
		if start := strings.IndexByte(decl, '{'); start >= 0 {
			decl = decl[start:]
		}
	}
	e.Variants = parseSerdeVariants(&e, decl, attrs)
	if len(e.Variants) == 0 && e.Tagged == nil {
		e.rawMeta = parseFallbackEnumMeta(decl, attrs)
	} else if e.serializeOnly {
		// Preserve raw metadata so later safety checks (e.g. custom impl Serialize
		// or unknown internally tagged newtype targets) can fall back with comments.
		e.rawMeta = parseFallbackEnumMeta(decl, attrs)
	}
	return moduleEnum{RustEnum: e, parameters: params, generics: names}, endIdx, addedLines, true
}

func parseRustTypeAlias(relFile string, typeLine int, src string, pos int) (alias moduleAlias, endIdx int, addedLines int, ok bool) {
	p, nl := skipSpaceAndCountLines(src, pos)
	addedLines += nl

	name, p := readIdent(src, p)
	if name == "" {
		end, nl2 := skipRustSemicolonItem(src, p)
		return moduleAlias{}, end, addedLines + nl2, false
	}
	rawName := strings.TrimPrefix(name, "r#")

	p, nl = skipSpaceAndCountLines(src, p)
	addedLines += nl

	parameters, params, p, nl := genericParameters(src, p)
	addedLines += nl
	p, nl = skipSpaceAndCountLines(src, p)
	addedLines += nl

	if p >= len(src) || src[p] != '=' {
		end, nl2 := skipRustSemicolonItem(src, p)
		return moduleAlias{}, end, addedLines + nl2, false
	}
	p++ // consume '='

	targetStart := p
	depthAngle, depthParen, depthBracket, depthBrace := 0, 0, 0, 0
	for p < len(src) {
		ch := src[p]
		if ch == '\n' {
			addedLines++
			p++
			continue
		}
		if ch == '"' || (ch == 'r' && isRawStringStart(src, p)) {
			nextI, nl2 := skipRustString(src, p)
			p = nextI
			addedLines += nl2
			continue
		}
		if nextI, okChar := skipCharLiteral(src, p); okChar {
			p = nextI
			continue
		}
		switch ch {
		case '<':
			depthAngle++
		case '>':
			if depthAngle > 0 {
				depthAngle--
			}
		case '(':
			depthParen++
		case ')':
			if depthParen > 0 {
				depthParen--
			}
		case '[':
			depthBracket++
		case ']':
			if depthBracket > 0 {
				depthBracket--
			}
		case '{':
			depthBrace++
		case '}':
			if depthBrace > 0 {
				depthBrace--
			}
		case ';':
			if depthAngle == 0 && depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				target := collapseSpaces(src[targetStart:p])
				p++
				if target == "" {
					return moduleAlias{}, p, addedLines, false
				}
				goName := sanitizeGoIdent(rustIdentToGoPascal(rawName), "MigratedAlias")
				return moduleAlias{parameters: parameters, generics: params, RustTypeAlias: RustTypeAlias{
					Name:       goName,
					RustName:   rawName,
					RustTarget: target,
					SourceFile: relFile,
					Line:       typeLine,
				}}, p, addedLines, true
			}
		}
		p++
	}
	return moduleAlias{}, p, addedLines, false
}

func parseImplAndSkipBody(src string, pos int) (commandArgTarget string, endIdx int, addedLines int) {
	cmdTarget, _, end, nl := parseImplHeaderAndSkipBody(src, pos)
	return cmdTarget, end, nl
}

func parseImplHeaderAndSkipBody(src string, pos int) (commandArgTarget, serializeTarget string, endIdx int, addedLines int) {
	p := pos
	n := len(src)
	headerStart := p
	depthAngle, depthParen, depthBracket := 0, 0, 0

	for p < n {
		ch := src[p]
		if ch == '\n' {
			addedLines++
			p++
			continue
		}
		if ch == '"' || (ch == 'r' && isRawStringStart(src, p)) {
			nextI, nl2 := skipRustString(src, p)
			p = nextI
			addedLines += nl2
			continue
		}
		if nextI, okChar := skipCharLiteral(src, p); okChar {
			p = nextI
			continue
		}
		switch ch {
		case '<':
			depthAngle++
		case '>':
			if depthAngle > 0 {
				depthAngle--
			}
		case '(':
			depthParen++
		case ')':
			if depthParen > 0 {
				depthParen--
			}
		case '[':
			depthBracket++
		case ']':
			if depthBracket > 0 {
				depthBracket--
			}
		case ';':
			if depthParen == 0 && depthBracket == 0 {
				header := src[headerStart:p]
				return extractCommandArgTarget(header), extractSerializeImplTarget(header), p + 1, addedLines
			}
		case '{':
			if depthParen == 0 && depthBracket == 0 {
				header := src[headerStart:p]
				bodyEnd, nl2 := matchBalanced(src, p, '{', '}')
				return extractCommandArgTarget(header), extractSerializeImplTarget(header), bodyEnd, addedLines + nl2
			}
		}
		p++
	}
	return "", "", n, addedLines
}

func extractImplTarget(header string) string {
	forPos := findTopLevelKeyword(header, "for")
	if forPos < 0 {
		return ""
	}
	afterFor := strings.TrimSpace(header[forPos+len("for"):])
	if wherePos := findTopLevelKeyword(afterFor, "where"); wherePos >= 0 {
		afterFor = strings.TrimSpace(afterFor[:wherePos])
	}
	target := stripRustRefAndLifetime(collapseSpaces(afterFor))
	if idx := strings.IndexByte(target, '<'); idx >= 0 {
		target = strings.TrimSpace(target[:idx])
	}
	if idx := strings.LastIndex(target, "::"); idx >= 0 {
		target = strings.TrimSpace(target[idx+2:])
	}
	target = strings.TrimPrefix(target, "r#")
	ident, _ := readIdent(target, 0)
	return strings.TrimPrefix(ident, "r#")
}

func extractSerializeImplTarget(header string) string {
	forPos := findTopLevelKeyword(header, "for")
	if forPos < 0 {
		return ""
	}
	traitPart := strings.TrimSpace(header[:forPos])
	// Strip leading generic parameter list `<...>` from `impl<T> serde::Serialize`.
	if strings.HasPrefix(traitPart, "<") {
		if end, _ := matchBalanced(traitPart, 0, '<', '>'); end > 0 && end <= len(traitPart) {
			traitPart = strings.TrimSpace(traitPart[end:])
		}
	}
	if idx := strings.IndexByte(traitPart, '<'); idx >= 0 {
		traitPart = strings.TrimSpace(traitPart[:idx])
	}
	if lastRustName(traitPart) != "Serialize" {
		return ""
	}
	return extractImplTarget(header)
}

func extractCommandArgTarget(header string) string {
	// Look for `impl<...> [path::]CommandArg<...> for <TargetType> [where ...]`
	forPos := findTopLevelKeyword(header, "for")
	if forPos < 0 {
		return ""
	}
	traitPart := header[:forPos]
	if !containsWord(traitPart, "CommandArg") {
		return ""
	}
	afterFor := strings.TrimSpace(header[forPos+len("for"):])
	if wherePos := findTopLevelKeyword(afterFor, "where"); wherePos >= 0 {
		afterFor = strings.TrimSpace(afterFor[:wherePos])
	}
	target := stripRustRefAndLifetime(collapseSpaces(afterFor))
	if idx := strings.IndexByte(target, '<'); idx >= 0 {
		target = strings.TrimSpace(target[:idx])
	}
	if idx := strings.LastIndex(target, "::"); idx >= 0 {
		target = strings.TrimSpace(target[idx+2:])
	}
	target = strings.TrimPrefix(target, "r#")
	ident, _ := readIdent(target, 0)
	return strings.TrimPrefix(ident, "r#")
}

func findTopLevelKeyword(s, kw string) int {
	depthAngle, depthParen, depthBracket, depthBrace := 0, 0, 0, 0
	for i := 0; i < len(s); {
		ch := s[i]
		switch ch {
		case '<':
			depthAngle++
			i++
		case '>':
			if depthAngle > 0 {
				depthAngle--
			}
			i++
		case '(':
			depthParen++
			i++
		case ')':
			if depthParen > 0 {
				depthParen--
			}
			i++
		case '[':
			depthBracket++
			i++
		case ']':
			if depthBracket > 0 {
				depthBracket--
			}
			i++
		case '{':
			depthBrace++
			i++
		case '}':
			if depthBrace > 0 {
				depthBrace--
			}
			i++
		default:
			if isIdentStart(ch) {
				word, end := readIdent(s, i)
				if word == kw && depthAngle == 0 && depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
					return i
				}
				i = end
				continue
			}
			i++
		}
	}
	return -1
}

func containsWord(s, target string) bool {
	for i := 0; i < len(s); {
		if isIdentStart(s[i]) {
			w, end := readIdent(s, i)
			if w == target {
				return true
			}
			i = end
			continue
		}
		i++
	}
	return false
}

func parseRustCommand(relFile string, fnLine int, src string, pos int, isAsync bool, renameAll string) (RustCommand, []rawCommandParam, int, int, bool) {
	addedLines := 0
	p, nl := skipSpaceAndCountLines(src, pos)
	addedLines += nl

	fnName, p := readIdent(src, p)
	if fnName == "" {
		return RustCommand{}, nil, p, addedLines, false
	}
	fnName = strings.TrimPrefix(fnName, "r#")

	p, nl = skipSpaceAndCountLines(src, p)
	addedLines += nl

	// Optional generic parameters <...>
	if p < len(src) && src[p] == '<' {
		endIdx, nl2 := matchBalanced(src, p, '<', '>')
		p = endIdx
		addedLines += nl2
		p, nl = skipSpaceAndCountLines(src, p)
		addedLines += nl
	}

	if p >= len(src) || src[p] != '(' {
		return RustCommand{}, nil, p, addedLines, false
	}

	paramsEnd, nl2 := matchBalanced(src, p, '(', ')')
	paramsBody := src[p+1 : paramsEnd-1]
	p = paramsEnd
	addedLines += nl2

	// Parse optional return type `-> ...` until `{` or `where` or `;`.
	p, nl = skipSpaceAndCountLines(src, p)
	addedLines += nl

	retType := "()"
	if p+1 < len(src) && src[p] == '-' && src[p+1] == '>' {
		p += 2
		retStart := p
		depthAngle := 0
		depthParen := 0
		depthBracket := 0
		for p < len(src) {
			ch := src[p]
			if ch == '\n' {
				addedLines++
				p++
				continue
			}
			if (ch == '-' || ch == '=') && p+1 < len(src) && src[p+1] == '>' {
				p += 2
				continue
			}
			switch ch {
			case '<':
				depthAngle++
			case '>':
				if depthAngle > 0 {
					depthAngle--
				}
			case '(':
				depthParen++
			case ')':
				if depthParen > 0 {
					depthParen--
				}
			case '[':
				depthBracket++
			case ']':
				if depthBracket > 0 {
					depthBracket--
				}
			case '{', ';':
				if depthAngle == 0 && depthParen == 0 && depthBracket == 0 {
					goto doneRet
				}
			}
			// Stop before top-level `where` clause.
			if depthAngle == 0 && depthParen == 0 && depthBracket == 0 && strings.HasPrefix(src[p:], "where") && (p == retStart || isSpace(src[p-1])) && (p+5 >= len(src) || isSpace(src[p+5])) {
				break
			}
			p++
		}
	doneRet:
		retType = collapseSpaces(src[retStart:p])
		if retType == "" {
			retType = "()"
		}
	}

	// Advance to and capture function body `{ ... }` or `;`.
	var fnBody string
	for p < len(src) {
		ch := src[p]
		if ch == '\n' {
			addedLines++
			p++
			continue
		}
		if ch == ';' {
			p++
			break
		}
		if ch == '{' {
			endIdx, nl3 := matchBalanced(src, p, '{', '}')
			if endIdx > p+1 && endIdx <= len(src) {
				fnBody = src[p+1 : endIdx-1]
			}
			p = endIdx
			addedLines += nl3
			break
		}
		p++
	}

	rawParams := parseRawCommandParams(paramsBody, renameAll)
	goMethod := sanitizeGoIdent(rustIdentToGoPascal(fnName), "Command")

	return RustCommand{
		body:         fnBody,
		Name:         fnName,
		GoMethodName: goMethod,
		SourceFile:   relFile,
		Line:         fnLine,
		IsAsync:      isAsync,
		RenameAll:    renameAll,
		RustReturn:   retType,
	}, rawParams, p, addedLines, true
}

func parseRawCommandParams(body, renameAll string) []rawCommandParam {
	parts := splitTopLevel(body, ',')
	// Tauri v2 defaults command parameter names on JS wire to camelCase unless
	// #[tauri::command(rename_all = "snake_case")] is specified.
	argumentName := heck.ToLowerCamelCase
	if renameAll == "snake_case" {
		argumentName = heck.ToSnakeCase
	}

	var out []rawCommandParam
	for _, raw := range parts {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		// Strip any leading #[...] parameter attributes.
		for strings.HasPrefix(item, "#[") {
			endIdx, _ := matchBalanced(item, 1, '[', ']')
			item = strings.TrimSpace(item[endIdx:])
		}
		colonIdx := strings.IndexByte(item, ':')
		if colonIdx <= 0 {
			continue
		}
		paramPat := strings.TrimSpace(item[:colonIdx])
		paramPat = strings.TrimPrefix(paramPat, "mut ")
		paramPat = strings.TrimSpace(paramPat)
		paramPat = strings.TrimPrefix(paramPat, "r#")
		rustType := collapseSpaces(item[colonIdx+1:])
		if paramPat == "" || rustType == "" {
			continue
		}

		goName := sanitizeGoIdent(rustIdentToGoPascal(paramPat), "Arg")
		out = append(out, rawCommandParam{
			rustName: paramPat,
			goName:   goName,
			jsonName: argumentName(paramPat),
			rustType: rustType,
		})
	}
	return out
}

func finalizeRustScan(raw rawRustScan) RustScanResult {
	return finishRustScan(raw, false)
}

func finishRustScan(raw rawRustScan, forBackend bool) RustScanResult {
	injected := make(map[string]bool, len(raw.injectedTypes))
	for k, v := range raw.injectedTypes {
		if v {
			injected[k] = true
		}
	}

	resolveSerdeDefaults(&raw)
	resolver := indexModuleTypes(&raw)
	resolver.resolve(&raw)
	// Keep the project-wide fallback for unqualified names from other files.
	// A declaration resolved in the command's own scope takes precedence.
	for _, a := range raw.typeAliases {
		switch a.kind {
		case "Request", "AppHandle", "State", "Window", "Webview", "WebviewWindow", "CommandArg", "CommandScope", "GlobalScope":
			injected[a.RustName], injected[a.Name] = true, true
		}
	}
	warnings := append([]string(nil), raw.warnings...)
	sortedStructs := raw.structs
	declaredTypes := map[string]bool{
		"MigratedBackend":       true,
		"MigratedCommandTarget": true,
	}
	var structs []RustStruct
	// Scans describe the source declarations. An app backend only needs
	// their concrete bindings. Emitting the open forms too would invent
	// external Go types for parameters such as T and E.
	for _, s := range sortedStructs {
		if forBackend && len(s.parameters) > 0 {
			continue
		}
		if declaredTypes[s.Name] {
			warnings = append(warnings, fmt.Sprintf("duplicate struct %q at %s:%d skipped", s.Name, s.SourceFile, s.Line))
			continue
		}
		if raw.customSerialize[s.Name] || (s.SerdeName != "" && raw.customSerialize[s.SerdeName]) {
			s.customSerialize = true
		}
		declaredTypes[s.Name] = true
		structs = append(structs, s.RustStruct)
	}

	// Deduplicate enums deterministically.
	sortedEnums := make([]RustEnum, 0, len(raw.enums))
	for _, e := range raw.enums {
		if forBackend && len(e.parameters) > 0 {
			continue
		}
		if raw.customSerialize[e.RustName] {
			e.customSerialize = true
			if e.serializeOnly {
				e.Variants = nil
				e.Tagged = nil
			}
		}
		sortedEnums = append(sortedEnums, e.RustEnum)
	}
	sort.Slice(sortedEnums, func(i, j int) bool {
		if sortedEnums[i].Name != sortedEnums[j].Name {
			return sortedEnums[i].Name < sortedEnums[j].Name
		}
		if sortedEnums[i].SourceFile != sortedEnums[j].SourceFile {
			return sortedEnums[i].SourceFile < sortedEnums[j].SourceFile
		}
		return sortedEnums[i].Line < sortedEnums[j].Line
	})
	var enums []RustEnum
	for i, e := range sortedEnums {
		// Unreferenced or ambiguous declarations with the same Go name
		// cannot safely share a strict decoder.
		if i+1 < len(sortedEnums) && sortedEnums[i+1].Name == e.Name {
			e.Variants = nil
			e.Tagged = nil
		}
		if declaredTypes[e.Name] {
			warnings = append(warnings, fmt.Sprintf("duplicate type %q (enum at %s:%d) skipped", e.Name, e.SourceFile, e.Line))
			continue
		}
		declaredTypes[e.Name] = true
		enums = append(enums, e)
	}

	// Deduplicate and resolve type aliases deterministically.
	sortedAliases := raw.typeAliases
	sort.Slice(sortedAliases, func(i, j int) bool {
		if sortedAliases[i].Name != sortedAliases[j].Name {
			return sortedAliases[i].Name < sortedAliases[j].Name
		}
		if sortedAliases[i].SourceFile != sortedAliases[j].SourceFile {
			return sortedAliases[i].SourceFile < sortedAliases[j].SourceFile
		}
		return sortedAliases[i].Line < sortedAliases[j].Line
	})
	var typeAliases []RustTypeAlias
	aliasTargetMap := make(map[string]string)
	for _, a := range sortedAliases {
		if forBackend && len(a.parameters) > 0 {
			continue
		}
		if a.kind != "" || raw.injectedTypes[a.RustName] || raw.injectedTypes[a.Name] {
			continue
		}
		if declaredTypes[a.Name] {
			warnings = append(warnings, fmt.Sprintf("duplicate type %q (type alias at %s:%d) skipped", a.Name, a.SourceFile, a.Line))
			continue
		}
		goTarget := a.GoTarget
		if goTarget == "" || !IsValidGoType(goTarget) {
			goTarget = "any"
		}
		if goTarget == a.Name {
			// Self-referential module re-export (`pub type Foo = inner::Foo;`).
			goTarget = "any"
		}
		a.GoTarget = goTarget
		declaredTypes[a.Name] = true
		aliasTargetMap[a.Name] = goTarget
		typeAliases = append(typeAliases, a.RustTypeAlias)
	}

	// Break any cyclic type alias definitions (e.g., type A = B; type B = A;).
	for i := range typeAliases {
		if hasAliasCycle(typeAliases[i].Name, aliasTargetMap) {
			typeAliases[i].GoTarget = "any"
			aliasTargetMap[typeAliases[i].Name] = "any"
		}
	}

	// Resolve command parameters against project-wide injectedTypes and deduplicate commands.
	sortedCmds := append([]rawRustCommand(nil), raw.commands...)
	sort.Slice(sortedCmds, func(i, j int) bool {
		if sortedCmds[i].cmd.Name != sortedCmds[j].cmd.Name {
			return sortedCmds[i].cmd.Name < sortedCmds[j].cmd.Name
		}
		if sortedCmds[i].cmd.SourceFile != sortedCmds[j].cmd.SourceFile {
			return sortedCmds[i].cmd.SourceFile < sortedCmds[j].cmd.SourceFile
		}
		return sortedCmds[i].cmd.Line < sortedCmds[j].cmd.Line
	})

	seenCmdNames := make(map[string]bool)
	methods := make(commandMethods)
	for _, rc := range sortedCmds {
		methods.reserve(rc.cmd.GoMethodName)
	}
	var commands []RustCommand

	for _, rc := range sortedCmds {
		cmd := rc.cmd
		// Distinct guarded arms produced by selectRegisteredCommands
		// are mutually exclusive on the build target.
		if seenCmdNames[cmd.Name] && cmd.platform == "" {
			warnings = append(warnings, fmt.Sprintf("duplicate command %q (%s:%d) skipped", cmd.Name, cmd.SourceFile, cmd.Line))
			continue
		}
		seenCmdNames[cmd.Name] = true
		cmd.GoMethodName = methods.take(cmd.GoMethodName)
		cmd.Params = make([]RustParam, 0, len(rc.rawParams))

		seenParamNames := make(map[string]int)
		for _, rp := range rc.rawParams {
			known := injected
			if rp.declared {
				known = raw.injectedTypes
			}
			kind := rp.injectedKind
			if kind == "" {
				kind = injectedParamKind(rp.rustType, known, !rp.declared)
			}
			if kind != "" {
				var typ string
				if kind == "Request" {
					typ = "tauricmd.Request"
				}
				key := rp.rustName
				if kind == "State" {
					key = rp.jsonName
				}
				cmd.InjectedParams = append(cmd.InjectedParams, RustParam{
					bindingExpr:  rp.stateType,
					injectedKind: kind,
					beforeArg:    len(cmd.Params),
					GoType:       typ,
					RustName:     rp.rustName,
					GoName:       rp.goName,
					JSONName:     key,
					RustType:     rp.rustType,
				})
				continue
			}
			goType, optional := MapRustType(rp.resolved)
			if rp.channel || !rp.declared && isCommandChannel(rp.rustType) {
				goType, optional = "string", false
			}
			if goType == "" || !IsValidGoType(goType) {
				goType = "any"
			}
			cmd.Params = append(cmd.Params, RustParam{
				RustName:    rp.rustName,
				GoName:      uniqueGoIdent(rp.goName, seenParamNames),
				JSONName:    rp.jsonName,
				RustType:    rp.rustType,
				bindingExpr: resolvedBindingExpr(rp.resolved),
				Channel:     rp.channel,
				GoType:      goType,
				Optional:    optional,
			})
		}
		commands = append(commands, cmd)
	}

	var injectedList []string
	for k := range injected {
		injectedList = append(injectedList, k)
	}
	sort.Strings(injectedList)

	customSer := make(map[string]bool, len(raw.customSerialize))
	for k, v := range raw.customSerialize {
		if v {
			customSer[k] = true
			customSer[rustIdentToGoPascal(k)] = true
		}
	}

	return RustScanResult{
		customSerializeTypes: customSer,
		Structs:              structs,
		Enums:                enums,
		TypeAliases:          typeAliases,
		Commands:             commands,
		InjectedTypes:        injectedList,
		Warnings:             warnings,
	}
}

func hasAliasCycle(start string, aliases map[string]string) bool {
	visited := map[string]bool{start: true}
	cur := aliases[start]
	for cur != "" {
		next, ok := aliases[cur]
		if !ok {
			return false
		}
		if visited[cur] {
			return true
		}
		visited[cur] = true
		cur = next
	}
	return false
}

// A Channel is supplied by the page as a callback token, unlike a Window or State.
func isCommandChannel(t string) bool {
	t = strings.TrimPrefix(stripRustRefAndLifetime(collapseSpaces(t)), "::")
	name, _, _ := strings.Cut(t, "<")
	switch strings.TrimSpace(name) {
	case "Channel", "ipc::Channel", "tauri::ipc::Channel":
		return true
	}
	return false
}

func isInjectedTauriParam(rustType string) bool {
	return injectedParamKind(rustType, nil, true) != ""
}

func injectedParamKind(rustType string, injectedTypes map[string]bool, allowBuiltin bool) string {
	base := stripRustRefAndLifetime(collapseSpaces(rustType))
	hadAngle := strings.ContainsRune(base, '<')
	if idx := strings.IndexByte(base, '<'); idx >= 0 {
		base = strings.TrimSpace(base[:idx])
	}
	shortBase := base
	if idx := strings.LastIndex(base, "::"); idx >= 0 {
		shortBase = strings.TrimSpace(base[idx+2:])
	}
	shortBase = strings.TrimPrefix(shortBase, "r#")

	if injectedTypes != nil {
		if injectedTypes[base] || injectedTypes[shortBase] || injectedTypes[rustIdentToGoPascal(shortBase)] {
			return "CommandArg"
		}
	}

	// A type defined by the application can have the same final name
	// as a framework handle. Honor an explicit CommandArg impl above.
	if !allowBuiltin {
		return ""
	}
	switch shortBase {
	case "State", "Window", "AppHandle", "WebviewWindow", "Webview":
		return shortBase
	}
	if hadAngle && isScopeKind(shortBase) {
		path := strings.TrimPrefix(base, "::")
		if path == shortBase || path == "tauri::ipc::"+shortBase || path == "ipc::"+shortBase {
			return shortBase
		}
	}
	if isRequestParam(base, hadAngle) {
		return "Request"
	}
	return ""
}

func isRequestParam(base string, hadAngle bool) bool {
	switch strings.TrimPrefix(base, "::") {
	case "tauri::ipc::Request", "ipc::Request":
		return true
	case "Request":
		// Request<'_> (with lifetime/generic) is tauri::ipc::Request; plain Request may be a user JSON struct.
		return hadAngle
	default:
		return false
	}
}

func commandSuccessType(rustRet string) (string, bool) {
	t := strings.TrimSpace(rustRet)
	if inner, ok := unwrapGenericType(t, "Result", "tauri::Result", "anyhow::Result", "std::result::Result"); ok {
		args := splitTopLevel(inner, ',')
		if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
			return "()", true
		}
		return strings.TrimSpace(args[0]), true
	}
	return t, false
}

func mapCommandReturnType(okType string, returnsResult bool) string {
	if okType == "" || okType == "()" {
		return ""
	}
	mapped, _ := MapRustType(okType)
	if mapped == "" || !IsValidGoType(mapped) {
		if returnsResult {
			return "any"
		}
		return ""
	}
	return mapped
}

// MapRustType maps a Rust type expression to an idiomatic Go type and reports
// whether it originated from an Option<T>.
func MapRustType(rustType string) (goType string, isOptional bool) {
	return mapRustTypeWithGenerics(rustType, nil)
}

func mapRustTypeWithGenerics(rustType string, genericParams map[string]bool) (goType string, isOptional bool) {
	return rustTypeMapper{generics: genericParams}.mapType(rustType)
}

type rustTypeMapper struct {
	generics map[string]bool
	tuple    func([]string) string
}

func (m rustTypeMapper) mapType(rustType string) (goType string, isOptional bool) {
	t := stripRustRefAndLifetime(collapseSpaces(rustType))
	if t == "" || t == "()" {
		return "", false
	}

	if m.generics[t] {
		return "any", false
	}
	if binding := windowBinding(t, nil); binding != "" {
		if binding == "string" {
			return "string", false
		}
		// Application command types are qualified after name resolution.
		return "any", false
	}

	// Trait objects, impl Trait, raw pointers, and function pointers map cleanly to any.
	if t == "impl" || t == "dyn" || strings.HasPrefix(t, "impl ") || strings.HasPrefix(t, "dyn ") ||
		strings.HasPrefix(t, "*mut ") || strings.HasPrefix(t, "*const ") ||
		strings.HasPrefix(t, "fn(") || strings.HasPrefix(t, "fn (") ||
		strings.HasPrefix(t, "unsafe ") || strings.HasPrefix(t, "extern ") ||
		strings.Contains(t, " fn(") || strings.Contains(t, " fn (") ||
		strings.Contains(t, "->") {
		return "any", false
	}

	// Rust tuple types `(T1, T2, ...)` -> `[]any` (or parenthesized `(T)` -> MapRustType(T)).
	if strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")") && matchesOuterDelim(t, '(', ')') {
		inner := strings.TrimSpace(t[1 : len(t)-1])
		if inner == "" {
			return "", false
		}
		parts := splitTopLevel(inner, ',')
		if len(parts) == 1 && !strings.HasSuffix(inner, ",") {
			return m.mapType(parts[0])
		}
		if m.tuple != nil && len(parts) > 0 {
			return m.tuple(parts), false
		}
		return "[]any", false
	}

	// Fixed-size arrays `[T; N]` and slices `[T]`.
	if t == "[u8]" {
		return "[]byte", false
	}
	if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") && matchesOuterDelim(t, '[', ']') {
		inner := strings.TrimSpace(t[1 : len(t)-1])
		semiParts := splitTopLevel(inner, ';')
		elemRust := strings.TrimSpace(semiParts[0])
		if stripRustRefAndLifetime(elemRust) == "u8" {
			return "[]byte", false
		}
		elem, _ := m.mapType(elemRust)
		if elem == "" || elem == "byte" {
			if elem == "byte" {
				return "[]byte", false
			}
			return "[]any", false
		}
		if !IsValidGoType("[]" + elem) {
			return "[]any", false
		}
		return "[]" + elem, false
	}

	if inner, ok := unwrapGenericType(t, "Option", "std::option::Option"); ok {
		mapped, _ := m.mapType(inner)
		if mapped == "" || !IsValidGoType("*"+mapped) {
			return "*any", true
		}
		return "*" + mapped, true
	}

	if inner, ok := unwrapGenericType(t, "Vec", "std::vec::Vec", "VecDeque", "std::collections::VecDeque", "HashSet", "std::collections::HashSet", "BTreeSet", "std::collections::BTreeSet", "IndexSet"); ok {
		if stripRustRefAndLifetime(inner) == "u8" {
			return "[]byte", false
		}
		mapped, _ := m.mapType(inner)
		if mapped == "" || !IsValidGoType("[]"+mapped) {
			return "[]any", false
		}
		return "[]" + mapped, false
	}

	if inner, ok := unwrapGenericType(t, "SmallVec", "ThinVec"); ok {
		trimmed := strings.TrimSpace(inner)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			return m.mapType(trimmed)
		}
		mapped, _ := m.mapType(trimmed)
		if mapped == "" {
			return "[]any", false
		}
		return "[]" + mapped, false
	}

	if inner, ok := unwrapGenericType(t, "HashMap", "BTreeMap", "IndexMap", "FxHashMap", "AHashMap", "std::collections::HashMap", "std::collections::BTreeMap"); ok {
		args := splitTopLevel(inner, ',')
		if len(args) >= 2 {
			k, _ := m.mapType(args[0])
			v, _ := m.mapType(args[1])
			if k == "" || k == "any" || strings.HasPrefix(k, "[]") || strings.HasPrefix(k, "map[") || strings.HasPrefix(k, "*") || !IsValidGoType(k) {
				k = "string"
			}
			if v == "" || !IsValidGoType(v) {
				v = "any"
			}
			res := fmt.Sprintf("map[%s]%s", k, v)
			if IsValidGoType(res) {
				return res, false
			}
		}
		return "map[string]any", false
	}

	if _, ok := unwrapGenericType(t, "serde_json::Map", "serde_json::map::Map", "Map"); ok {
		return "map[string]any", false
	}

	if _, ok := unwrapGenericType(t, "DateTime", "chrono::DateTime"); ok {
		return "string", false
	}

	if _, ok := unwrapGenericType(t, "PhantomData", "std::marker::PhantomData"); ok {
		return "any", false
	}

	if inner, ok := unwrapGenericType(t,
		"Box", "std::boxed::Box",
		"Arc", "std::sync::Arc",
		"Rc", "std::rc::Rc",
		"Mutex", "std::sync::Mutex", "tokio::sync::Mutex", "parking_lot::Mutex",
		"RwLock", "std::sync::RwLock", "tokio::sync::RwLock", "parking_lot::RwLock",
		"Cow", "std::borrow::Cow",
		"Pin", "std::pin::Pin",
		"Cell", "RefCell", "OnceLock", "ManuallyDrop",
	); ok {
		// Handle Cow<'a, str> by selecting the last non-lifetime argument.
		args := splitTopLevel(inner, ',')
		for idx := len(args) - 1; idx >= 0; idx-- {
			cand := strings.TrimSpace(args[idx])
			if cand != "" && !strings.HasPrefix(cand, "'") {
				return m.mapType(cand)
			}
		}
		return "any", false
	}

	// Check both full type path and short type name after `::`.
	shortName := t
	if idx := strings.LastIndex(shortName, "::"); idx >= 0 {
		shortName = shortName[idx+2:]
	}

	switch t {
	case "serde_json::Value", "Value", "serde_json::Number":
		return "any", false
	case "serde_json::Map":
		return "map[string]any", false
	}

	if name := nonZeroHint(t); name != "" {
		shortName = name
	}
	switch shortName {
	case "String", "str", "PathBuf", "Path", "OsString", "OsStr", "CString", "CStr", "char",
		"Uuid", "NaiveDateTime", "NaiveDate", "NaiveTime", "SystemTime", "DateTime",
		"Url", "Decimal", "IpAddr", "Ipv4Addr", "Ipv6Addr", "SocketAddr", "SocketAddrV4", "SocketAddrV6":
		return "string", false
	case "bool", "AtomicBool":
		return "bool", false
	case "i8", "i16", "i32", "isize", "NonZeroI8", "NonZeroI16", "NonZeroI32", "NonZeroIsize", "AtomicI32", "AtomicIsize":
		return "int", false
	case "i64", "i128", "Duration", "NonZeroI64", "NonZeroI128", "AtomicI64":
		return "int64", false
	case "u8", "u16", "u32", "usize", "NonZeroU8", "NonZeroU16", "NonZeroU32", "NonZeroUsize", "AtomicU32", "AtomicUsize":
		return "uint", false
	case "u64", "u128", "NonZeroU64", "NonZeroU128", "AtomicU64":
		return "uint64", false
	case "f32":
		return "float32", false
	case "f64":
		return "float64", false
	case "Bytes":
		return "[]byte", false
	}

	// If unexpected trait bounds or syntax remains (`Foo + Bar`, associated types `<T as X>::Y`), degrade cleanly.
	if strings.Contains(t, "+") || strings.Contains(t, ";") || strings.Contains(t, "'") {
		return "any", false
	}

	// Custom or module-qualified struct/enum name (e.g., crate::models::ProjectSummary<T>).
	base := t
	if idx := strings.IndexByte(base, '<'); idx >= 0 {
		base = strings.TrimSpace(base[:idx])
	}
	if idx := strings.LastIndex(base, "::"); idx >= 0 {
		base = base[idx+2:]
	}
	base = strings.TrimPrefix(base, "r#")
	if !isCleanRustIdent(base) {
		return "any", false
	}
	goType = sanitizeGoIdent(rustIdentToGoPascal(base), "")
	if goType == "" || !IsValidGoType(goType) {
		return "any", false
	}
	return goType, false
}

func isCleanRustIdent(s string) bool {
	if s == "" || !isIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isIdentContinue(s[i]) {
			return false
		}
	}
	return true
}

// IsValidGoType reports whether goType is a syntactically valid Go type expression
// without unexpected Rust syntax remnants (lifetimes, '::', ';', parens, etc.).
func IsValidGoType(goType string) bool {
	t := strings.TrimSpace(goType)
	if t == "" || strings.ContainsAny(t, "';()<>+&:!\n\r\t") {
		return false
	}
	if strings.Contains(t, "::") {
		return false
	}
	fset := token.NewFileSet()
	_, err := parser.ParseFile(fset, "", "package p\ntype _ "+t, 0)
	return err == nil
}

func matchesOuterDelim(s string, openCh, closeCh byte) bool {
	if len(s) < 2 || s[0] != openCh || s[len(s)-1] != closeCh {
		return false
	}
	endIdx, _ := matchBalanced(s, 0, openCh, closeCh)
	return endIdx == len(s)
}

func stripRustRefAndLifetime(t string) string {
	s := strings.TrimSpace(t)
	for {
		switch {
		case strings.HasPrefix(s, "&"):
			s = strings.TrimSpace(s[1:])
			if strings.HasPrefix(s, "'") {
				j := 1
				for j < len(s) && isIdentContinue(s[j]) {
					j++
				}
				s = strings.TrimSpace(s[j:])
			}
			if strings.HasPrefix(s, "mut ") {
				s = strings.TrimSpace(s[4:])
			}
		case strings.HasPrefix(s, "mut "):
			s = strings.TrimSpace(s[4:])
		default:
			return s
		}
	}
}

// NonZero<T> and the standard aliases use the same Serde visitor.
func nonZeroHint(t string) string {
	t = strings.TrimPrefix(strings.TrimSpace(t), "::")
	t = strings.TrimPrefix(strings.TrimPrefix(t, "std::num::"), "core::num::")
	if !strings.HasPrefix(t, "NonZero") {
		return ""
	}
	if arg, ok := unwrapGenericType(t, "NonZero"); ok {
		arg = strings.TrimPrefix(strings.TrimPrefix(arg, "std::primitive::"), "core::primitive::")
		if arg == "" {
			return ""
		}
		t = "NonZero" + strings.ToUpper(arg[:1]) + arg[1:]
	}
	switch t {
	case "NonZeroI8", "NonZeroI16", "NonZeroI32", "NonZeroI64", "NonZeroI128", "NonZeroIsize",
		"NonZeroU8", "NonZeroU16", "NonZeroU32", "NonZeroU64", "NonZeroU128", "NonZeroUsize":
		return t
	}
	return ""
}

func unwrapGenericType(t string, names ...string) (string, bool) {
	s := strings.TrimSpace(t)
	lt := strings.IndexByte(s, '<')
	if lt <= 0 || !strings.HasSuffix(s, ">") {
		return "", false
	}
	// Ensure the '<' at lt matches the final '>' at len(s)-1.
	endAngle, _ := matchBalanced(s, lt, '<', '>')
	if endAngle != len(s) {
		return "", false
	}
	prefix := strings.TrimSpace(s[:lt])
	shortPrefix := prefix
	if idx := strings.LastIndex(prefix, "::"); idx >= 0 {
		shortPrefix = strings.TrimSpace(prefix[idx+2:])
	}
	for _, name := range names {
		if prefix == name || (!strings.Contains(name, "::") && shortPrefix == name) {
			return strings.TrimSpace(s[lt+1 : len(s)-1]), true
		}
	}
	return "", false
}

func sanitizeGoIdent(ident, fallback string) string {
	var b strings.Builder
	for i := 0; i < len(ident); i++ {
		ch := ident[i]
		isLetter := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		isDigit := ch >= '0' && ch <= '9'
		if b.Len() == 0 {
			if isLetter {
				if ch >= 'a' && ch <= 'z' {
					ch = ch - 'a' + 'A'
				}
				b.WriteByte(ch)
			}
			continue
		}
		if isLetter || isDigit || ch == '_' {
			b.WriteByte(ch)
		}
	}
	if b.Len() == 0 {
		return fallback
	}
	return b.String()
}

func uniqueGoIdent(base string, seen map[string]int) string {
	if seen[base] == 0 {
		seen[base] = 1
		return base
	}
	n := seen[base] + 1
	for {
		cand := fmt.Sprintf("%s%d", base, n)
		if seen[cand] == 0 {
			seen[base] = n
			seen[cand] = 1
			return cand
		}
		n++
	}
}

func peekNextIdent(src string, pos int) (string, int) {
	p, _ := skipSpaceAndCountLines(src, pos)
	return readIdent(src, p)
}

func skipRustSemicolonItem(src string, pos int) (int, int) {
	i := pos
	n := len(src)
	addedLines := 0
	depthParen, depthBracket, depthBrace := 0, 0, 0
	for i < n {
		ch := src[i]
		if ch == '\n' {
			addedLines++
			i++
			continue
		}
		if ch == '"' || (ch == 'r' && isRawStringStart(src, i)) {
			nextI, nl := skipRustString(src, i)
			i = nextI
			addedLines += nl
			continue
		}
		if nextI, ok := skipCharLiteral(src, i); ok {
			i = nextI
			continue
		}
		switch ch {
		case '(':
			depthParen++
		case ')':
			if depthParen > 0 {
				depthParen--
			}
		case '[':
			depthBracket++
		case ']':
			if depthBracket > 0 {
				depthBracket--
			}
		case '{':
			depthBrace++
		case '}':
			if depthBrace > 0 {
				depthBrace--
			}
		case ';':
			if depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				return i + 1, addedLines
			}
		}
		i++
	}
	return n, addedLines
}

func skipRustBraceOrSemiItem(src string, pos int) (int, int) {
	i := pos
	n := len(src)
	addedLines := 0
	depthParen, depthBracket := 0, 0
	for i < n {
		ch := src[i]
		if ch == '\n' {
			addedLines++
			i++
			continue
		}
		if ch == '"' || (ch == 'r' && isRawStringStart(src, i)) {
			nextI, nl := skipRustString(src, i)
			i = nextI
			addedLines += nl
			continue
		}
		if nextI, ok := skipCharLiteral(src, i); ok {
			i = nextI
			continue
		}
		switch ch {
		case '(':
			depthParen++
		case ')':
			if depthParen > 0 {
				depthParen--
			}
		case '[':
			depthBracket++
		case ']':
			if depthBracket > 0 {
				depthBracket--
			}
		case ';':
			if depthParen == 0 && depthBracket == 0 {
				return i + 1, addedLines
			}
		case '{':
			if depthParen == 0 && depthBracket == 0 {
				endIdx, nl := matchBalanced(src, i, '{', '}')
				addedLines += nl
				j, nl2 := skipSpaceAndCountLines(src, endIdx)
				if j < n && src[j] == ';' {
					addedLines += nl2
					return j + 1, addedLines
				}
				return endIdx, addedLines
			}
		}
		i++
	}
	return n, addedLines
}

func skipRustMacroItem(src string, pos int) (int, int) {
	i := pos
	n := len(src)
	addedLines := 0
	for i < n {
		ch := src[i]
		if ch == '\n' {
			addedLines++
			i++
			continue
		}
		switch ch {
		case '{':
			endIdx, nl := matchBalanced(src, i, '{', '}')
			return endIdx, addedLines + nl
		case '(':
			endIdx, nl := matchBalanced(src, i, '(', ')')
			addedLines += nl
			j, nl2 := skipSpaceAndCountLines(src, endIdx)
			if j < n && src[j] == ';' {
				return j + 1, addedLines + nl2
			}
			return endIdx, addedLines
		case '[':
			endIdx, nl := matchBalanced(src, i, '[', ']')
			addedLines += nl
			j, nl2 := skipSpaceAndCountLines(src, endIdx)
			if j < n && src[j] == ';' {
				return j + 1, addedLines + nl2
			}
			return endIdx, addedLines
		case ';':
			return i + 1, addedLines
		}
		i++
	}
	return n, addedLines
}

func snakeToCamel(s string) string {
	parts := strings.Split(s, "_")
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		if b.Len() == 0 {
			b.WriteString(strings.ToLower(p))
			continue
		}
		b.WriteString(strings.ToUpper(p[:1]) + strings.ToLower(p[1:]))
	}
	if b.Len() == 0 {
		return s
	}
	return b.String()
}

func rustIdentToGoPascal(s string) string {
	if s == "" {
		return ""
	}
	// If already CamelCase/PascalCase without underscores, just capitalize first rune.
	if !strings.Contains(s, "_") {
		runes := []rune(s)
		runes[0] = unicode.ToUpper(runes[0])
		return string(runes)
	}
	parts := strings.Split(s, "_")
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		b.WriteString(capitalizeSegment(p))
	}
	if b.Len() == 0 {
		return s
	}
	return b.String()
}

func capitalizeSegment(p string) string {
	switch strings.ToLower(p) {
	case "id":
		return "ID"
	case "url":
		return "URL"
	case "api":
		return "API"
	case "ipc":
		return "IPC"
	case "json":
		return "JSON"
	case "csp":
		return "CSP"
	default:
		runes := []rune(p)
		runes[0] = unicode.ToUpper(runes[0])
		return string(runes)
	}
}

func stripRustCommentsPreserveLines(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	i := 0
	n := len(src)

	for i < n {
		ch := src[i]

		// Raw strings: r"...", r#"..."#, br#"..."#
		if (ch == 'r' && isRawStringStart(src, i)) || (ch == 'b' && i+1 < n && src[i+1] == 'r' && isRawStringStart(src, i+1)) {
			endIdx, _ := skipRustString(src, i)
			b.WriteString(src[i:endIdx])
			i = endIdx
			continue
		}

		// Normal string / byte string.
		if ch == '"' || (ch == 'b' && i+1 < n && src[i+1] == '"') {
			endIdx, _ := skipRustString(src, i)
			b.WriteString(src[i:endIdx])
			i = endIdx
			continue
		}

		// Char literal (distinguished from Rust lifetimes like 'a or 'static).
		if nextI, ok := skipCharLiteral(src, i); ok {
			b.WriteString(src[i:nextI])
			i = nextI
			continue
		}

		// Line comment `//...`
		if ch == '/' && i+1 < n && src[i+1] == '/' {
			b.WriteString("  ")
			i += 2
			for i < n && src[i] != '\n' {
				b.WriteByte(' ')
				i++
			}
			continue
		}

		// Nested block comment `/* ... */`
		if ch == '/' && i+1 < n && src[i+1] == '*' {
			b.WriteString("  ")
			i += 2
			depth := 1
			for i < n && depth > 0 {
				if src[i] == '/' && i+1 < n && src[i+1] == '*' {
					b.WriteString("  ")
					i += 2
					depth++
					continue
				}
				if src[i] == '*' && i+1 < n && src[i+1] == '/' {
					b.WriteString("  ")
					i += 2
					depth--
					continue
				}
				if src[i] == '\n' {
					b.WriteByte('\n')
				} else {
					b.WriteByte(' ')
				}
				i++
			}
			continue
		}

		b.WriteByte(ch)
		i++
	}
	return b.String()
}

func skipCharLiteral(src string, start int) (int, bool) {
	i := start
	n := len(src)
	if i < n && src[i] == 'b' {
		i++
	}
	if i >= n || src[i] != '\'' {
		return start, false
	}
	if i+1 >= n {
		return start, false
	}
	if src[i+1] == '\\' {
		// Escaped char literal like '\'', '\\', '\n', '\x7f', '\u{1234}'.
		j := i + 2
		for j < n && j < i+12 {
			if src[j] == '\'' {
				return j + 1, true
			}
			if src[j] == '\n' {
				return start, false
			}
			j++
		}
		return start, false
	}
	if i+2 < n && src[i+2] == '\'' && src[i+1] != '\n' {
		return i + 3, true
	}
	return start, false
}

func isRawStringStart(src string, i int) bool {
	if i >= len(src) || src[i] != 'r' {
		return false
	}
	j := i + 1
	for j < len(src) && src[j] == '#' {
		j++
	}
	return j < len(src) && src[j] == '"'
}

func skipRustString(src string, start int) (int, int) {
	i := start
	n := len(src)
	addedLines := 0

	if i < n && src[i] == 'b' {
		i++
	}
	if i < n && src[i] == 'r' {
		i++
		hashes := 0
		for i < n && src[i] == '#' {
			hashes++
			i++
		}
		if i < n && src[i] == '"' {
			i++
			for i < n {
				if src[i] == '\n' {
					addedLines++
				}
				if src[i] == '"' {
					matched := true
					for h := 1; h <= hashes; h++ {
						if i+h >= n || src[i+h] != '#' {
							matched = false
							break
						}
					}
					if matched {
						return i + 1 + hashes, addedLines
					}
				}
				i++
			}
		}
		return i, addedLines
	}

	if i < n && src[i] == '"' {
		i++
		for i < n {
			if src[i] == '\n' {
				addedLines++
			}
			if src[i] == '\\' && i+1 < n {
				if src[i+1] == '\n' {
					addedLines++
				}
				i += 2
				continue
			}
			if src[i] == '"' {
				return i + 1, addedLines
			}
			i++
		}
	}
	return i, addedLines
}

func matchBalanced(src string, openIdx int, openCh, closeCh byte) (int, int) {
	i := openIdx
	n := len(src)
	depth := 0
	addedLines := 0

	for i < n {
		ch := src[i]
		if ch == '\n' {
			addedLines++
			i++
			continue
		}
		if ch == '"' || (ch == 'r' && isRawStringStart(src, i)) {
			nextI, nl := skipRustString(src, i)
			i = nextI
			addedLines += nl
			continue
		}
		if nextI, ok := skipCharLiteral(src, i); ok {
			i = nextI
			continue
		}
		if openCh == '<' && (ch == '-' || ch == '=') && i+1 < n && src[i+1] == '>' {
			i += 2
			continue
		}
		if ch == openCh {
			depth++
		} else if ch == closeCh {
			depth--
			if depth == 0 {
				return i + 1, addedLines
			}
		}
		i++
	}
	return n, addedLines
}

func splitStructItems(body string) []string {
	return splitTopLevel(body, ',')
}

func splitTopLevel(s string, sep byte) []string {
	var parts []string
	start := 0
	depthAngle := 0
	depthParen := 0
	depthBracket := 0
	depthBrace := 0

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '"' || (ch == 'r' && isRawStringStart(s, i)) {
			nextI, _ := skipRustString(s, i)
			i = nextI - 1
			continue
		}
		if (ch == '-' || ch == '=') && i+1 < len(s) && s[i+1] == '>' {
			i++
			continue
		}
		switch ch {
		case '<':
			depthAngle++
		case '>':
			if depthAngle > 0 {
				depthAngle--
			}
		case '(':
			depthParen++
		case ')':
			if depthParen > 0 {
				depthParen--
			}
		case '[':
			depthBracket++
		case ']':
			if depthBracket > 0 {
				depthBracket--
			}
		case '{':
			depthBrace++
		case '}':
			if depthBrace > 0 {
				depthBrace--
			}
		default:
			if ch == sep && depthAngle == 0 && depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	if start < len(s) {
		parts = append(parts, s[start:])
	}
	return parts
}

func skipSpaceAndCountLines(s string, pos int) (int, int) {
	nl := 0
	for pos < len(s) && isSpace(s[pos]) {
		if s[pos] == '\n' {
			nl++
		}
		pos++
	}
	return pos, nl
}

func skipSpacesNoNewline(s string, pos int) int {
	for pos < len(s) && (s[pos] == ' ' || s[pos] == '\t') {
		pos++
	}
	return pos
}

func readIdent(s string, pos int) (string, int) {
	if pos+2 <= len(s) && s[pos:pos+2] == "r#" {
		j := pos + 2
		for j < len(s) && isIdentContinue(s[j]) {
			j++
		}
		if j > pos+2 {
			return s[pos:j], j
		}
	}
	if pos >= len(s) || !isIdentStart(s[pos]) {
		return "", pos
	}
	j := pos + 1
	for j < len(s) && isIdentContinue(s[j]) {
		j++
	}
	return s[pos:j], j
}

func isSpace(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r'
}

func isIdentStart(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isIdentContinue(ch byte) bool {
	return isIdentStart(ch) || (ch >= '0' && ch <= '9')
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
