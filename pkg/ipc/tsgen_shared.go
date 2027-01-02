package ipc

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"
)

// This file holds the shared Go-to-TypeScript conversion engine used by both
// GenerateDTS and GenerateRouterDTS. It intentionally avoids reflect.Type.Method
// and reflect.Value.Method so callers using GenerateRouterDTS keep linker DCE intact.

var (
	jsonRawMessageType = reflect.TypeFor[json.RawMessage]()
	jsonNumberType     = reflect.TypeFor[json.Number]()
	timeType           = reflect.TypeFor[time.Time]()
)

// tsReservedNames are identifiers emitted by the generated .d.ts itself,
// TypeScript built-in/global names, and JS/TS reserved words that cannot be
// used safely as an exported interface name.
var tsReservedNames = map[string]bool{
	// Generated/global names
	"GouriCommands":      true,
	"GouriInvoke":        true,
	"GouriInvokeOptions": true,
	"GouriGlobal":        true,
	"Window":             true,
	"Promise":            true,
	"Record":             true,
	"Headers":            true,
	"AbortSignal":        true,
	"ArrayBuffer":        true,
	// JS keywords & reserved words
	"break":      true,
	"case":       true,
	"catch":      true,
	"class":      true,
	"const":      true,
	"continue":   true,
	"debugger":   true,
	"default":    true,
	"delete":     true,
	"do":         true,
	"else":       true,
	"enum":       true,
	"export":     true,
	"extends":    true,
	"false":      true,
	"finally":    true,
	"for":        true,
	"function":   true,
	"if":         true,
	"import":     true,
	"in":         true,
	"instanceof": true,
	"new":        true,
	"null":       true,
	"return":     true,
	"super":      true,
	"switch":     true,
	"this":       true,
	"throw":      true,
	"true":       true,
	"try":        true,
	"typeof":     true,
	"var":        true,
	"void":       true,
	"while":      true,
	"with":       true,
	// Strict-mode & TS keywords
	"abstract":   true,
	"any":        true,
	"as":         true,
	"asserts":    true,
	"async":      true,
	"await":      true,
	"bigint":     true,
	"boolean":    true,
	"declare":    true,
	"implements": true,
	"infer":      true,
	"interface":  true,
	"intrinsic":  true,
	"is":         true,
	"keyof":      true,
	"let":        true,
	"module":     true,
	"namespace":  true,
	"never":      true,
	"number":     true,
	"object":     true,
	"out":        true,
	"override":   true,
	"package":    true,
	"private":    true,
	"protected":  true,
	"public":     true,
	"readonly":   true,
	"satisfies":  true,
	"static":     true,
	"string":     true,
	"symbol":     true,
	"type":       true,
	"undefined":  true,
	"unique":     true,
	"unknown":    true,
	"yield":      true,
}

type tsGenerator struct {
	collected  map[reflect.Type]bool
	typeToName map[reflect.Type]string
	namedTypes []reflect.Type
	hasInt64   bool
}

func newTSGenerator() *tsGenerator {
	return &tsGenerator{
		collected:  make(map[reflect.Type]bool),
		typeToName: make(map[reflect.Type]string),
	}
}

func (g *tsGenerator) collectStructs(t reflect.Type) {
	g.collectStructsVisited(t, make(map[reflect.Type]bool))
}

func (g *tsGenerator) collectStructsVisited(t reflect.Type, visited map[reflect.Type]bool) {
	if t == nil {
		return
	}
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t == jsonRawMessageType || t == jsonNumberType || t == timeType {
		return
	}
	if hasAnyJSONMarshaler(t) || t.Implements(textMarshalerType) {
		return
	}
	if visited[t] {
		return
	}
	visited[t] = true

	switch t.Kind() {
	case reflect.Slice:
		if isByteSliceType(t) {
			return
		}
		g.collectStructsVisited(t.Elem(), visited)
	case reflect.Array:
		if isByteArrayType(t) {
			return
		}
		g.collectStructsVisited(t.Elem(), visited)
	case reflect.Map:
		if !isSupportedMapKey(t.Key()) {
			return
		}
		g.collectStructsVisited(t.Elem(), visited)
	case reflect.Struct:
		// Pointer-receiver TextMarshaler without value-receiver encodes differently
		// depending on addressability; we emit unknown for values of such types.
		if hasPtrOnlyTextMarshaler(t) {
			return
		}
		if t.Name() != "" {
			g.collected[t] = true
		}
		for _, f := range resolveStructFields(t) {
			g.collectStructsVisited(f.typ, visited)
		}
	}
}

// finalizeStructNames assigns unique, valid, deterministic TypeScript identifiers
// to every collected named struct.
func (g *tsGenerator) finalizeStructNames() {
	types := make([]reflect.Type, 0, len(g.collected))
	for t := range g.collected {
		types = append(types, t)
	}
	sort.Slice(types, func(i, j int) bool {
		if types[i].PkgPath() != types[j].PkgPath() {
			return types[i].PkgPath() < types[j].PkgPath()
		}
		if types[i].Name() != types[j].Name() {
			return types[i].Name() < types[j].Name()
		}
		return types[i].String() < types[j].String()
	})

	// Pass 1: try simple sanitized names (stripping generic arg package paths).
	simpleCount := make(map[string]int, len(types))
	simpleNames := make([]string, len(types))
	for i, t := range types {
		s := sanitizeStructName(t.Name(), false)
		simpleNames[i] = s
		simpleCount[s]++
	}

	// Pass 2: for colliding names, include short package name segments.
	shortNames := make([]string, len(types))
	shortCount := make(map[string]int, len(types))
	for i, t := range types {
		s := simpleNames[i]
		if simpleCount[s] > 1 || tsReservedNames[s] {
			if strings.Contains(t.Name(), "[") {
				s = sanitizeStructNameMode(t.Name(), pkgNameShort)
			} else if pkg := lastPkgSegment(t.PkgPath()); pkg != "" && !strings.HasPrefix(s, sanitizeIdent(pkg)+"_") {
				s = sanitizeIdent(pkg) + "_" + s
			}
		}
		shortNames[i] = s
		shortCount[s]++
	}

	// Pass 3: if still colliding, use full sanitized package path; fallback to numeric suffix.
	used := make(map[string]bool, len(types))
	for i, t := range types {
		name := shortNames[i]
		if shortCount[name] > 1 || tsReservedNames[name] {
			fullPkg := sanitizeIdent(t.PkgPath())
			base := sanitizeStructNameMode(t.Name(), pkgNameFull)
			if fullPkg != "" {
				name = fullPkg + "_" + base
			} else {
				name = base
			}
		}
		if tsReservedNames[name] {
			name = "Type_" + name
		}
		candidate := name
		for suffix := 2; used[candidate] || tsReservedNames[candidate]; suffix++ {
			candidate = fmt.Sprintf("%s_%d", name, suffix)
		}
		used[candidate] = true
		g.typeToName[t] = candidate
	}

	sort.Slice(types, func(i, j int) bool {
		return g.typeToName[types[i]] < g.typeToName[types[j]]
	})
	g.namedTypes = types
}

type pkgNameMode int

const (
	pkgNameStrip pkgNameMode = iota
	pkgNameShort
	pkgNameFull
)

func sanitizeStructName(raw string, keepGenericPkg bool) string {
	if keepGenericPkg {
		return sanitizeStructNameMode(raw, pkgNameFull)
	}
	return sanitizeStructNameMode(raw, pkgNameStrip)
}

func sanitizeStructNameMode(raw string, mode pkgNameMode) string {
	idx := strings.IndexByte(raw, '[')
	if idx < 0 {
		return sanitizeIdent(raw)
	}
	head := sanitizeIdent(raw[:idx])
	tail := raw[idx+1:]
	if strings.HasSuffix(tail, "]") {
		tail = tail[:len(tail)-1]
	}
	parts := splitGenericArgs(tail)
	sanitized := make([]string, 0, len(parts)+1)
	sanitized = append(sanitized, head)
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		switch mode {
		case pkgNameStrip:
			p = transformPackagePaths(p, false)
		case pkgNameShort:
			p = transformPackagePaths(p, true)
		}
		if s := sanitizeIdent(p); s != "" {
			sanitized = append(sanitized, s)
		}
	}
	return sanitizeIdent(strings.Join(sanitized, "_"))
}

func splitGenericArgs(s string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

func transformPackagePaths(s string, keepShortPkg bool) string {
	// Replace each pkg/path.Type segment with Type (or path.Type when keepShortPkg).
	var b strings.Builder
	i := 0
	for i < len(s) {
		switch s[i] {
		case '[', ']', ',', ' ', '*':
			b.WriteByte(s[i])
			i++
		default:
			j := i
			for j < len(s) && s[j] != '[' && s[j] != ']' && s[j] != ',' && s[j] != ' ' && s[j] != '*' {
				j++
			}
			tok := s[i:j]
			if dot := strings.LastIndexByte(tok, '.'); dot >= 0 {
				if keepShortPkg {
					pkg := lastPkgSegment(tok[:dot])
					tok = pkg + "_" + tok[dot+1:]
				} else {
					tok = tok[dot+1:]
				}
			}
			b.WriteString(tok)
			i = j
		}
	}
	return b.String()
}

func lastPkgSegment(pkgPath string) string {
	if pkgPath == "" {
		return ""
	}
	return path.Base(pkgPath)
}

func sanitizeIdent(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	lastUnderscore := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		isValid := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '$'
		if isValid {
			if c == '_' {
				if lastUnderscore {
					continue
				}
				lastUnderscore = true
			} else {
				lastUnderscore = false
			}
			b.WriteByte(c)
		} else if !lastUnderscore && b.Len() > 0 {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "Type"
	}
	if out[0] >= '0' && out[0] <= '9' {
		return "_" + out
	}
	return out
}

func (g *tsGenerator) renderInterfaces(b *strings.Builder) {
	for _, t := range g.namedTypes {
		name := g.typeToName[t]
		fmt.Fprintf(b, "export interface %s {\n", name)
		for _, f := range resolveStructFields(t) {
			tsType := g.fieldTypeToTS(f)
			optMark := ""
			if f.optional {
				optMark = "?"
			}
			fmt.Fprintf(b, "  %s%s: %s;\n", formatTSPropertyName(f.name), optMark, tsType)
		}
		b.WriteString("}\n\n")
	}
}

func (g *tsGenerator) fieldTypeToTS(f resolvedField) string {
	if f.quoted {
		if ts, ok := g.quotedTypeToTS(f.typ); ok {
			return ts
		}
	}
	return g.goTypeToTS(f.typ)
}

// quotedTypeToTS mirrors encoding/json's ",string" tag option, which only
// applies to string, bool, and numeric kinds (and pointers to them), provided
// the type does not implement json.Marshaler or encoding.TextMarshaler.
func (g *tsGenerator) quotedTypeToTS(t reflect.Type) (string, bool) {
	if t == nil {
		return "", false
	}
	isPtr := false
	for t.Kind() == reflect.Ptr {
		isPtr = true
		t = t.Elem()
	}
	if hasAnyJSONMarshaler(t) || t.Implements(textMarshalerType) || hasPtrOnlyTextMarshaler(t) {
		return "", false
	}
	if t == jsonNumberType {
		if isPtr {
			return "string | null", true
		}
		return "string", true
	}
	switch t.Kind() {
	case reflect.Bool, reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		if isPtr {
			return "string | null", true
		}
		return "string", true
	default:
		return "", false
	}
}

func (g *tsGenerator) goTypeToTS(t reflect.Type) string {
	return g.goTypeToTSVisited(t, nil)
}

func (g *tsGenerator) goTypeToTSVisited(t reflect.Type, visiting map[reflect.Type]bool) string {
	if t == nil {
		return "unknown"
	}
	if t == timeType {
		return "string"
	}
	if t == jsonRawMessageType {
		return "unknown"
	}
	if t == jsonNumberType {
		return "number"
	}
	// json.Marshaler takes precedence over encoding.TextMarshaler in encoding/json.
	// Handle pointers before marshaler checks so *time.Time and *TextMarshaler emit string | null.
	if t.Kind() != reflect.Ptr {
		if hasAnyJSONMarshaler(t) {
			return "unknown"
		}
		if t.Implements(textMarshalerType) {
			return "string"
		}
	}

	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int64, reflect.Uint64, reflect.Uintptr:
		g.hasInt64 = true
		return "number"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32,
		reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice:
		if isByteSliceType(t) {
			// NormalizeNilSlices leaves nil []byte untouched, so nil encodes as null
			// and non-nil encodes as base64 string.
			return "string | null"
		}
		if visiting == nil {
			visiting = make(map[reflect.Type]bool)
		}
		if visiting[t] {
			return "unknown"
		}
		visiting[t] = true
		elem := g.goTypeToTSVisited(t.Elem(), visiting)
		delete(visiting, t)
		if strings.Contains(elem, " | ") {
			return "(" + elem + ")[]"
		}
		return elem + "[]"
	case reflect.Array:
		if isByteArrayType(t) {
			// encoding/json encodes [N]byte as a JSON array of numbers, not base64.
			return "number[]"
		}
		if visiting == nil {
			visiting = make(map[reflect.Type]bool)
		}
		if visiting[t] {
			return "unknown"
		}
		visiting[t] = true
		elem := g.goTypeToTSVisited(t.Elem(), visiting)
		delete(visiting, t)
		if strings.Contains(elem, " | ") {
			return "(" + elem + ")[]"
		}
		return elem + "[]"
	case reflect.Map:
		keyTS, ok := mapKeyToTS(t.Key())
		if !ok {
			// Unsupported map keys fail encoding/json.Marshal.
			return "unknown"
		}
		if visiting == nil {
			visiting = make(map[reflect.Type]bool)
		}
		if visiting[t] {
			return "unknown"
		}
		visiting[t] = true
		valTS := g.goTypeToTSVisited(t.Elem(), visiting)
		delete(visiting, t)
		// NormalizeNilSlices leaves nil maps as null.
		return fmt.Sprintf("Record<%s, %s> | null", keyTS, valTS)
	case reflect.Ptr:
		elemT := t.Elem()
		if elemT == timeType {
			return "string | null"
		}
		if hasAnyJSONMarshaler(elemT) {
			return "unknown"
		}
		if elemT.Implements(textMarshalerType) || reflect.PointerTo(elemT).Implements(textMarshalerType) {
			return "string | null"
		}
		if visiting == nil {
			visiting = make(map[reflect.Type]bool)
		}
		if visiting[t] {
			return "unknown"
		}
		visiting[t] = true
		elem := g.goTypeToTSVisited(elemT, visiting)
		delete(visiting, t)
		if elem == "unknown" || strings.HasSuffix(elem, " | null") {
			return elem
		}
		return elem + " | null"
	case reflect.Interface:
		return "unknown"
	case reflect.Struct:
		// Pointer-receiver TextMarshaler on a value type encodes as a string when
		// addressable and as a struct otherwise, so report unknown instead of guessing.
		if hasPtrOnlyTextMarshaler(t) {
			return "unknown"
		}
		if t.Name() != "" {
			if name, ok := g.typeToName[t]; ok {
				return name
			}
			return sanitizeStructName(t.Name(), true)
		}
		fields := resolveStructFields(t)
		if len(fields) == 0 {
			return "{}"
		}
		var b strings.Builder
		b.WriteString("{ ")
		for i, f := range fields {
			if i > 0 {
				b.WriteString("; ")
			}
			optMark := ""
			if f.optional {
				optMark = "?"
			}
			fmt.Fprintf(&b, "%s%s: %s", formatTSPropertyName(f.name), optMark, g.fieldTypeToTS(f))
		}
		b.WriteString(" }")
		return b.String()
	default:
		return "unknown"
	}
}

func hasAnyJSONMarshaler(t reflect.Type) bool {
	if t == nil {
		return false
	}
	if t.Implements(jsonMarshalerType) {
		return true
	}
	if t.Kind() != reflect.Ptr {
		return reflect.PointerTo(t).Implements(jsonMarshalerType)
	}
	return false
}

func hasPtrOnlyTextMarshaler(t reflect.Type) bool {
	if t == nil || t.Kind() == reflect.Ptr {
		return false
	}
	return !t.Implements(textMarshalerType) && reflect.PointerTo(t).Implements(textMarshalerType)
}

func isByteArrayType(t reflect.Type) bool {
	if t.Kind() != reflect.Array {
		return false
	}
	elem := t.Elem()
	return elem.Kind() == reflect.Uint8 &&
		!elem.Implements(jsonMarshalerType) &&
		!elem.Implements(textMarshalerType)
}

func isSupportedMapKey(t reflect.Type) bool {
	_, ok := mapKeyToTS(t)
	return ok
}

func mapKeyToTS(t reflect.Type) (string, bool) {
	if t == nil {
		return "", false
	}
	// encoding/json uses value-receiver TextMarshaler on map keys before numeric kinds.
	if t.Implements(textMarshalerType) {
		return "string", true
	}
	switch t.Kind() {
	case reflect.String:
		return "string", true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return "number", true
	default:
		return "", false
	}
}

type resolvedField struct {
	name     string
	typ      reflect.Type
	optional bool
	quoted   bool
}

type fieldCandidate struct {
	name        string
	explicitTag bool
	depth       int
	multi       int
	index       []int
	typ         reflect.Type
	optional    bool
	quoted      bool
}

// resolveStructFields replicates encoding/json's BFS field discovery and
// dominantField resolution for embedded structs.
func resolveStructFields(t reflect.Type) []resolvedField {
	type embedNode struct {
		typ    reflect.Type
		index  []int
		viaPtr bool
	}

	var candidates []fieldCandidate
	visited := make(map[reflect.Type]bool)
	current := []embedNode{{typ: t}}
	count := map[reflect.Type]int{t: 1}
	viaPtrMap := make(map[reflect.Type]bool)

	for len(current) > 0 {
		var next []embedNode
		nextCount := make(map[reflect.Type]int)
		nextViaPtr := make(map[reflect.Type]bool)

		for _, node := range current {
			if visited[node.typ] {
				continue
			}
			visited[node.typ] = true

			for i := 0; i < node.typ.NumField(); i++ {
				sf := node.typ.Field(i)
				if sf.PkgPath != "" && !sf.Anonymous {
					continue
				}
				tag, ok := sf.Tag.Lookup("json")
				if ok && tag == "-" {
					continue
				}
				tagName, optional, quoted := parseJSONTagOptions(tag, ok)
				if !isValidJSONTagName(tagName) {
					tagName = ""
				}

				ft := sf.Type
				isPtrEmbed := false
				if ft.Kind() == reflect.Ptr && sf.Anonymous {
					ft = ft.Elem()
					isPtrEmbed = true
				}

				index := make([]int, len(node.index)+1)
				copy(index, node.index)
				index[len(node.index)] = i

				// Follow anonymous embedded structs that do not have an explicit JSON name.
				if sf.Anonymous && tagName == "" && ft.Kind() == reflect.Struct {
					nextCount[ft] += count[node.typ]
					if node.viaPtr || isPtrEmbed {
						nextViaPtr[ft] = true
					}
					if nextCount[ft] == count[node.typ] {
						next = append(next, embedNode{
							typ:    ft,
							index:  index,
							viaPtr: node.viaPtr || isPtrEmbed,
						})
					}
					continue
				}

				if !sf.IsExported() {
					continue
				}
				// Unexported anonymous non-struct fields are ignored.
				name := tagName
				explicit := tagName != ""
				if name == "" {
					name = sf.Name
				}
				candidates = append(candidates, fieldCandidate{
					name:        name,
					explicitTag: explicit,
					depth:       len(index),
					multi:       count[node.typ],
					index:       index,
					typ:         sf.Type,
					optional:    optional || node.viaPtr || viaPtrMap[node.typ],
					quoted:      quoted,
				})
			}
		}

		current = next
		count = nextCount
		viaPtrMap = nextViaPtr
	}

	// Group by exact field name (matching encoding/json's dominantField semantics).
	byName := make(map[string][]fieldCandidate, len(candidates))
	var order []string
	for _, c := range candidates {
		if _, exists := byName[c.name]; !exists {
			order = append(order, c.name)
		}
		byName[c.name] = append(byName[c.name], c)
	}

	var out []resolvedField
	for _, name := range order {
		group := byName[name]
		chosen, ok := pickDominantField(group)
		if !ok {
			continue
		}
		out = append(out, resolvedField{
			name:     chosen.name,
			typ:      chosen.typ,
			optional: chosen.optional,
			quoted:   chosen.quoted,
		})
	}
	return out
}

func pickDominantField(group []fieldCandidate) (fieldCandidate, bool) {
	if len(group) == 0 {
		return fieldCandidate{}, false
	}
	if len(group) == 1 {
		if group[0].multi > 1 {
			return fieldCandidate{}, false
		}
		return group[0], true
	}
	minDepth := group[0].depth
	for _, c := range group[1:] {
		if c.depth < minDepth {
			minDepth = c.depth
		}
	}
	var shallow []fieldCandidate
	for _, c := range group {
		if c.depth == minDepth {
			shallow = append(shallow, c)
		}
	}
	if len(shallow) == 1 {
		if shallow[0].multi > 1 {
			return fieldCandidate{}, false
		}
		return shallow[0], true
	}
	var tagged []fieldCandidate
	for _, c := range shallow {
		if c.explicitTag {
			tagged = append(tagged, c)
		}
	}
	if len(tagged) == 1 && tagged[0].multi == 1 {
		return tagged[0], true
	}
	return fieldCandidate{}, false
}

func parseJSONTagOptions(tag string, ok bool) (name string, optional bool, quoted bool) {
	if !ok || tag == "" {
		return "", false, false
	}
	parts := strings.Split(tag, ",")
	name = parts[0]
	for _, opt := range parts[1:] {
		switch opt {
		case "omitempty", "omitzero":
			optional = true
		case "string":
			quoted = true
		}
	}
	return name, optional, quoted
}

func isValidJSONTagName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", r) &&
			!(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') &&
			r < 0x80 {
			return false
		}
	}
	return true
}

func formatTSPropertyName(name string) string {
	if isSimpleJSIdent(name) {
		return name
	}
	return fmt.Sprintf("%q", name)
}

func isSimpleJSIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if i > 0 && !isAlpha && !isDigit {
			return false
		}
	}
	return true
}

func writeDTSFile(path, content string) error {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("%s: create directory %q: %w", ErrCodeInternal, dir, err)
		}
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("%s: write %q: %w", ErrCodeInternal, path, err)
	}
	return nil
}
