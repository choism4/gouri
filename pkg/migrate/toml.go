package migrate

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// parseTOML decodes a TOML v1.0.0 document into generic values: tables become
// map[string]any, arrays []any, integers and floats json.Number, booleans bool, strings and
// date-times string. It is the stdlib-only stand-in for the `toml` crate Tauri uses for
// Tauri.toml (tauri-utils config-toml feature), and enforces TOML's redefinition rules so a
// document the crate rejects is rejected here too.
func parseTOML(src []byte) (map[string]any, error) {
	if !utf8.Valid(src) {
		return nil, fmt.Errorf("toml: document is not valid UTF-8")
	}
	p := &tomlParser{src: []rune(string(src)), line: 1}
	root := &tomlTable{values: map[string]any{}, kind: tomlTableExplicit}
	p.root = root
	p.current = root
	if err := p.parse(); err != nil {
		return nil, err
	}
	return root.export(), nil
}

type tomlTableKind int

const (
	tomlTableImplicit  tomlTableKind = iota // created as a parent of a [header] or dotted key
	tomlTableExplicit                       // defined by a [header]
	tomlTableDotted                         // created by a dotted key inside a table body
	tomlTableInline                         // an inline table; sealed once closed
	tomlTableArrayElem                      // an element of an array of tables
)

type tomlTable struct {
	values map[string]any // *tomlTable, *tomlArray, or a scalar/[]any value
	kind   tomlTableKind
}

// tomlArray is an array of tables ([[header]]); static arrays are plain []any.
type tomlArray struct {
	tables []*tomlTable
}

func (t *tomlTable) export() map[string]any {
	out := make(map[string]any, len(t.values))
	for k, v := range t.values {
		out[k] = exportTOMLValue(v)
	}
	return out
}

func exportTOMLValue(v any) any {
	switch x := v.(type) {
	case *tomlTable:
		return x.export()
	case *tomlArray:
		arr := make([]any, len(x.tables))
		for i, t := range x.tables {
			arr[i] = t.export()
		}
		return arr
	case []any:
		arr := make([]any, len(x))
		for i, e := range x {
			arr[i] = exportTOMLValue(e)
		}
		return arr
	default:
		return v
	}
}

type tomlParser struct {
	src     []rune
	pos     int
	line    int
	root    *tomlTable
	current *tomlTable
}

func (p *tomlParser) errorf(format string, args ...any) error {
	return fmt.Errorf("toml: line %d: %s", p.line, fmt.Sprintf(format, args...))
}

func (p *tomlParser) eof() bool { return p.pos >= len(p.src) }

func (p *tomlParser) peek() rune {
	if p.eof() {
		return 0
	}
	return p.src[p.pos]
}

func (p *tomlParser) peekAt(off int) rune {
	if p.pos+off >= len(p.src) {
		return 0
	}
	return p.src[p.pos+off]
}

func (p *tomlParser) next() rune {
	r := p.src[p.pos]
	p.pos++
	if r == '\n' {
		p.line++
	}
	return r
}

func (p *tomlParser) skipWhitespace() {
	for !p.eof() && (p.peek() == ' ' || p.peek() == '\t') {
		p.pos++
	}
}

// skipComment consumes a comment up to (not including) the newline.
func (p *tomlParser) skipComment() error {
	if p.peek() != '#' {
		return nil
	}
	for !p.eof() && p.peek() != '\n' {
		r := p.peek()
		if r == '\r' && p.peekAt(1) == '\n' {
			return nil
		}
		if isTOMLControl(r) {
			return p.errorf("control character %U in comment", r)
		}
		p.pos++
	}
	return nil
}

func isTOMLControl(r rune) bool {
	return (r < 0x20 && r != '\t') || r == 0x7f
}

// expectLineEnd requires optional whitespace/comment then a newline or EOF.
func (p *tomlParser) expectLineEnd() error {
	p.skipWhitespace()
	if err := p.skipComment(); err != nil {
		return err
	}
	if p.eof() {
		return nil
	}
	if p.peek() == '\n' {
		p.next()
		return nil
	}
	if p.peek() == '\r' && p.peekAt(1) == '\n' {
		p.pos++
		p.next()
		return nil
	}
	return p.errorf("expected end of line, found %q", p.peek())
}

// skipBlank skips whitespace, comments and newlines (used between statements and inside
// arrays).
func (p *tomlParser) skipBlank() error {
	for !p.eof() {
		switch r := p.peek(); {
		case r == ' ' || r == '\t' || r == '\n':
			p.next()
		case r == '\r' && p.peekAt(1) == '\n':
			p.pos++
		case r == '#':
			if err := p.skipComment(); err != nil {
				return err
			}
		default:
			return nil
		}
	}
	return nil
}

func (p *tomlParser) parse() error {
	for {
		if err := p.skipBlank(); err != nil {
			return err
		}
		if p.eof() {
			return nil
		}
		var err error
		if p.peek() == '[' {
			if p.peekAt(1) == '[' {
				err = p.parseArrayTableHeader()
			} else {
				err = p.parseTableHeader()
			}
		} else {
			err = p.parseKeyValue(p.current)
		}
		if err != nil {
			return err
		}
		if err := p.expectLineEnd(); err != nil {
			return err
		}
	}
}

func (p *tomlParser) parseTableHeader() error {
	p.next() // [
	p.skipWhitespace()
	keys, err := p.parseKey()
	if err != nil {
		return err
	}
	p.skipWhitespace()
	if p.eof() || p.peek() != ']' {
		return p.errorf("expected ] to close table header")
	}
	p.next()
	parent, err := p.descendHeader(keys[:len(keys)-1])
	if err != nil {
		return err
	}
	last := keys[len(keys)-1]
	switch existing := parent.values[last].(type) {
	case nil:
		t := &tomlTable{values: map[string]any{}, kind: tomlTableExplicit}
		parent.values[last] = t
		p.current = t
	case *tomlTable:
		if existing.kind != tomlTableImplicit {
			return p.errorf("table [%s] defined more than once", strings.Join(keys, "."))
		}
		existing.kind = tomlTableExplicit
		p.current = existing
	default:
		return p.errorf("key %q is already defined and is not a table", strings.Join(keys, "."))
	}
	return nil
}

func (p *tomlParser) parseArrayTableHeader() error {
	p.next()
	p.next() // [[
	p.skipWhitespace()
	keys, err := p.parseKey()
	if err != nil {
		return err
	}
	p.skipWhitespace()
	if p.peek() != ']' || p.peekAt(1) != ']' {
		return p.errorf("expected ]] to close array-of-tables header")
	}
	p.next()
	p.next()
	parent, err := p.descendHeader(keys[:len(keys)-1])
	if err != nil {
		return err
	}
	last := keys[len(keys)-1]
	elem := &tomlTable{values: map[string]any{}, kind: tomlTableArrayElem}
	switch existing := parent.values[last].(type) {
	case nil:
		parent.values[last] = &tomlArray{tables: []*tomlTable{elem}}
	case *tomlArray:
		existing.tables = append(existing.tables, elem)
	default:
		return p.errorf("key %q is already defined and is not an array of tables", strings.Join(keys, "."))
	}
	p.current = elem
	return nil
}

// descendHeader walks (creating implicit tables) to the parent of a header key. Arrays of
// tables resolve to their last element, as TOML specifies.
func (p *tomlParser) descendHeader(keys []string) (*tomlTable, error) {
	t := p.root
	for i, k := range keys {
		switch v := t.values[k].(type) {
		case nil:
			nt := &tomlTable{values: map[string]any{}, kind: tomlTableImplicit}
			t.values[k] = nt
			t = nt
		case *tomlTable:
			if v.kind == tomlTableInline {
				return nil, p.errorf("cannot extend inline table %q", strings.Join(keys[:i+1], "."))
			}
			t = v
		case *tomlArray:
			t = v.tables[len(v.tables)-1]
		default:
			return nil, p.errorf("key %q is already defined and is not a table", strings.Join(keys[:i+1], "."))
		}
	}
	return t, nil
}

// parseKeyValue parses `key = value` into t, creating dotted-key tables.
func (p *tomlParser) parseKeyValue(t *tomlTable) error {
	keys, err := p.parseKey()
	if err != nil {
		return err
	}
	p.skipWhitespace()
	if p.eof() || p.peek() != '=' {
		return p.errorf("expected = after key %q", strings.Join(keys, "."))
	}
	p.next()
	p.skipWhitespace()
	val, err := p.parseValue()
	if err != nil {
		return err
	}
	for i, k := range keys[:len(keys)-1] {
		switch v := t.values[k].(type) {
		case nil:
			nt := &tomlTable{values: map[string]any{}, kind: tomlTableDotted}
			t.values[k] = nt
			t = nt
		case *tomlTable:
			if v.kind != tomlTableDotted && v.kind != tomlTableImplicit {
				return p.errorf("cannot add key %q to table defined elsewhere", strings.Join(keys[:i+1], "."))
			}
			v.kind = tomlTableDotted
			t = v
		default:
			return p.errorf("key %q is already defined and is not a table", strings.Join(keys[:i+1], "."))
		}
	}
	last := keys[len(keys)-1]
	if _, exists := t.values[last]; exists {
		return p.errorf("duplicate key %q", strings.Join(keys, "."))
	}
	t.values[last] = val
	return nil
}

// parseKey parses a possibly dotted key into its parts.
func (p *tomlParser) parseKey() ([]string, error) {
	var parts []string
	for {
		p.skipWhitespace()
		if p.eof() {
			return nil, p.errorf("expected a key")
		}
		var part string
		var err error
		switch r := p.peek(); {
		case r == '"':
			if p.peekAt(1) == '"' && p.peekAt(2) == '"' {
				return nil, p.errorf("multi-line strings cannot be keys")
			}
			part, err = p.parseBasicString()
		case r == '\'':
			if p.peekAt(1) == '\'' && p.peekAt(2) == '\'' {
				return nil, p.errorf("multi-line strings cannot be keys")
			}
			part, err = p.parseLiteralString()
		case isBareKeyRune(r):
			start := p.pos
			for !p.eof() && isBareKeyRune(p.peek()) {
				p.pos++
			}
			part = string(p.src[start:p.pos])
		default:
			return nil, p.errorf("invalid key character %q", r)
		}
		if err != nil {
			return nil, err
		}
		parts = append(parts, part)
		p.skipWhitespace()
		if p.peek() != '.' {
			return parts, nil
		}
		p.next()
	}
}

func isBareKeyRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-'
}

func (p *tomlParser) parseValue() (any, error) {
	if p.eof() {
		return nil, p.errorf("expected a value")
	}
	switch r := p.peek(); {
	case r == '"':
		if p.peekAt(1) == '"' && p.peekAt(2) == '"' {
			return p.parseMultilineBasicString()
		}
		return p.parseBasicString()
	case r == '\'':
		if p.peekAt(1) == '\'' && p.peekAt(2) == '\'' {
			return p.parseMultilineLiteralString()
		}
		return p.parseLiteralString()
	case r == '[':
		return p.parseArray()
	case r == '{':
		return p.parseInlineTable()
	case r == 't' || r == 'f':
		word := p.readToken()
		switch word {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		return nil, p.errorf("invalid value %q", word)
	default:
		return p.parseNumberOrDate()
	}
}

// readToken reads a run of characters that can belong to a number, boolean or date-time.
func (p *tomlParser) readToken() string {
	start := p.pos
	for !p.eof() {
		r := p.peek()
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '_' || r == '-' || r == '+' || r == '.' || r == ':' {
			p.pos++
			continue
		}
		// A single space may separate the date and time of a date-time.
		if r == ' ' && p.pos-start == 10 && isDigit(p.peekAt(1)) && isTOMLDate(string(p.src[start:p.pos])) {
			p.pos++
			continue
		}
		break
	}
	return string(p.src[start:p.pos])
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

func isTOMLDate(s string) bool {
	return len(s) == 10 && isDigit(rune(s[0])) && s[4] == '-' && s[7] == '-'
}

func (p *tomlParser) parseNumberOrDate() (any, error) {
	tok := p.readToken()
	if tok == "" {
		return nil, p.errorf("expected a value, found %q", p.peek())
	}
	if v, ok := parseTOMLDateTime(tok); ok {
		return v, nil
	}
	n, err := parseTOMLNumber(tok)
	if err != nil {
		return nil, p.errorf("%v", err)
	}
	return n, nil
}

// parseTOMLDateTime validates the four TOML date-time forms; values are kept as their
// RFC 3339 text, which is how they serialise through serde_json in Tauri.
func parseTOMLDateTime(tok string) (string, bool) {
	s := tok
	if len(s) >= 10 && isTOMLDate(s[:10]) {
		if !digitsAt(s, 0, 4) || !digitsAt(s, 5, 2) || !digitsAt(s, 8, 2) {
			return "", false
		}
		if !validTOMLDate(s[:10]) {
			return "", false
		}
		if len(s) == 10 {
			return s, true
		}
		if s[10] != 'T' && s[10] != 't' && s[10] != ' ' {
			return "", false
		}
		rest := s[11:]
		n, ok := tomlTimeLen(rest)
		if !ok {
			return "", false
		}
		zone := rest[n:]
		switch {
		case zone == "":
		case zone == "Z" || zone == "z":
		case len(zone) == 6 && (zone[0] == '+' || zone[0] == '-') && digitsAt(zone, 1, 2) && zone[3] == ':' && digitsAt(zone, 4, 2) &&
			atoi2(zone[1:3]) < 24 && atoi2(zone[4:6]) < 60:
		default:
			return "", false
		}
		return s[:10] + "T" + rest, true
	}
	if n, ok := tomlTimeLen(s); ok && n == len(s) {
		return s, true
	}
	return "", false
}

func tomlTimeLen(s string) (int, bool) {
	if len(s) < 8 || !digitsAt(s, 0, 2) || s[2] != ':' || !digitsAt(s, 3, 2) || s[5] != ':' || !digitsAt(s, 6, 2) {
		return 0, false
	}
	// RFC 3339 ranges; second 60 is a leap second.
	if atoi2(s[0:2]) > 23 || atoi2(s[3:5]) > 59 || atoi2(s[6:8]) > 60 {
		return 0, false
	}
	n := 8
	if n < len(s) && s[n] == '.' {
		n++
		start := n
		for n < len(s) && isDigit(rune(s[n])) {
			n++
		}
		if n == start {
			return 0, false
		}
	}
	return n, true
}

func atoi2(s string) int { return int(s[0]-'0')*10 + int(s[1]-'0') }

// validTOMLDate checks a YYYY-MM-DD date against the calendar, including leap years.
func validTOMLDate(s string) bool {
	year, _ := strconv.Atoi(s[0:4])
	month, day := atoi2(s[5:7]), atoi2(s[8:10])
	if month < 1 || month > 12 || day < 1 {
		return false
	}
	days := [...]int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}[month-1]
	if month == 2 && year%4 == 0 && (year%100 != 0 || year%400 == 0) {
		days = 29
	}
	return day <= days
}

func digitsAt(s string, off, n int) bool {
	if off+n > len(s) {
		return false
	}
	for i := off; i < off+n; i++ {
		if !isDigit(rune(s[i])) {
			return false
		}
	}
	return true
}

func parseTOMLNumber(tok string) (any, error) {
	switch tok {
	case "inf", "+inf", "-inf", "nan", "+nan", "-nan":
		// serde_json::Value has no non-finite numbers; deserializing one yields null.
		return nil, nil
	}
	if strings.HasPrefix(tok, "0x") || strings.HasPrefix(tok, "0o") || strings.HasPrefix(tok, "0b") {
		base := map[byte]int{'x': 16, 'o': 8, 'b': 2}[tok[1]]
		if strings.ContainsAny(tok[2:], "+-") {
			return nil, fmt.Errorf("invalid integer %q", tok)
		}
		digits, err := checkTOMLUnderscores(tok[2:], isHexDigit)
		if err != nil || digits == "" {
			return nil, fmt.Errorf("invalid integer %q", tok)
		}
		v, err := strconv.ParseInt(digits, base, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid integer %q: %v", tok, err)
		}
		return json.Number(strconv.FormatInt(v, 10)), nil
	}
	clean, err := checkTOMLUnderscores(tok, func(c byte) bool { return c >= '0' && c <= '9' })
	if err != nil {
		return nil, fmt.Errorf("invalid number %q", tok)
	}
	body := strings.TrimLeft(clean, "+-")
	if body == "" || !isDigit(rune(body[0])) {
		return nil, fmt.Errorf("invalid value %q", tok)
	}
	intPart := body
	if i := strings.IndexAny(body, ".eE"); i >= 0 {
		intPart = body[:i]
	}
	if len(intPart) > 1 && intPart[0] == '0' {
		return nil, fmt.Errorf("leading zeros are not allowed in %q", tok)
	}
	if strings.ContainsAny(body, ".eE") {
		if i := strings.IndexByte(body, '.'); i >= 0 && (i+1 >= len(body) || !isDigit(rune(body[i+1]))) {
			return nil, fmt.Errorf("invalid float %q", tok)
		}
		f, err := strconv.ParseFloat(clean, 64)
		if err != nil || math.IsInf(f, 0) {
			return nil, fmt.Errorf("invalid float %q", tok)
		}
		return json.Number(strings.TrimPrefix(clean, "+")), nil
	}
	v, err := strconv.ParseInt(clean, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid integer %q: %v", tok, err)
	}
	return json.Number(strconv.FormatInt(v, 10)), nil
}

// checkTOMLUnderscores removes digit-separating underscores, rejecting leading, trailing
// or doubled ones and underscores not between two digits.
func checkTOMLUnderscores(s string, digit func(byte) bool) (string, error) {
	if !strings.Contains(s, "_") {
		return s, nil
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '_' {
			if i == 0 || i == len(s)-1 || !digit(s[i-1]) || !digit(s[i+1]) {
				return "", fmt.Errorf("misplaced underscore")
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String(), nil
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func (p *tomlParser) parseBasicString() (string, error) {
	p.next() // "
	var b strings.Builder
	for {
		if p.eof() {
			return "", p.errorf("unterminated string")
		}
		r := p.next()
		switch {
		case r == '"':
			return b.String(), nil
		case r == '\\':
			if err := p.parseEscape(&b); err != nil {
				return "", err
			}
		case r == '\n' || isTOMLControl(r):
			return "", p.errorf("control character %U in string", r)
		default:
			b.WriteRune(r)
		}
	}
}

func (p *tomlParser) parseEscape(b *strings.Builder) error {
	if p.eof() {
		return p.errorf("unterminated escape")
	}
	switch r := p.next(); r {
	case 'b':
		b.WriteByte('\b')
	case 't':
		b.WriteByte('\t')
	case 'n':
		b.WriteByte('\n')
	case 'f':
		b.WriteByte('\f')
	case 'r':
		b.WriteByte('\r')
	case 'e':
		b.WriteByte(0x1b)
	case '"':
		b.WriteByte('"')
	case '\\':
		b.WriteByte('\\')
	case 'u', 'U':
		n := 4
		if r == 'U' {
			n = 8
		}
		if p.pos+n > len(p.src) {
			return p.errorf("short unicode escape")
		}
		v, err := strconv.ParseUint(string(p.src[p.pos:p.pos+n]), 16, 32)
		if err != nil || !utf8.ValidRune(rune(v)) {
			return p.errorf("invalid unicode escape \\%c%s", r, string(p.src[p.pos:p.pos+n]))
		}
		p.pos += n
		b.WriteRune(rune(v))
	default:
		return p.errorf("invalid escape \\%c", r)
	}
	return nil
}

func (p *tomlParser) parseLiteralString() (string, error) {
	p.next() // '
	start := p.pos
	for {
		if p.eof() {
			return "", p.errorf("unterminated literal string")
		}
		r := p.next()
		if r == '\'' {
			return string(p.src[start : p.pos-1]), nil
		}
		if r == '\n' || isTOMLControl(r) {
			return "", p.errorf("control character %U in literal string", r)
		}
	}
}

// skipFirstNewline drops a newline immediately after an opening multi-line delimiter.
func (p *tomlParser) skipFirstNewline() {
	if p.peek() == '\n' {
		p.next()
	} else if p.peek() == '\r' && p.peekAt(1) == '\n' {
		p.pos++
		p.next()
	}
}

func (p *tomlParser) parseMultilineBasicString() (string, error) {
	p.pos += 3
	p.skipFirstNewline()
	var b strings.Builder
	for {
		if p.eof() {
			return "", p.errorf("unterminated multi-line string")
		}
		if p.peek() == '"' && p.peekAt(1) == '"' && p.peekAt(2) == '"' {
			// Up to two quotes may directly precede the closing delimiter.
			extra := 0
			for extra < 2 && p.peekAt(3+extra) == '"' {
				extra++
			}
			for i := 0; i < extra; i++ {
				b.WriteByte('"')
			}
			p.pos += 3 + extra
			return b.String(), nil
		}
		r := p.next()
		switch {
		case r == '\\':
			// Line-ending backslash trims the newline and following whitespace.
			save, saveLine := p.pos, p.line
			for !p.eof() && (p.peek() == ' ' || p.peek() == '\t') {
				p.pos++
			}
			if p.peek() == '\n' || (p.peek() == '\r' && p.peekAt(1) == '\n') {
				for !p.eof() && (p.peek() == ' ' || p.peek() == '\t' || p.peek() == '\n' || p.peek() == '\r') {
					if p.peek() == '\r' && p.peekAt(1) != '\n' {
						return "", p.errorf("bare carriage return in string")
					}
					p.next()
				}
				continue
			}
			p.pos, p.line = save, saveLine
			if err := p.parseEscape(&b); err != nil {
				return "", err
			}
		case r == '\r' && p.peek() == '\n':
			p.next()
			b.WriteByte('\n')
		case r == '\n':
			b.WriteByte('\n')
		case isTOMLControl(r):
			return "", p.errorf("control character %U in string", r)
		default:
			b.WriteRune(r)
		}
	}
}

func (p *tomlParser) parseMultilineLiteralString() (string, error) {
	p.pos += 3
	p.skipFirstNewline()
	var b strings.Builder
	for {
		if p.eof() {
			return "", p.errorf("unterminated multi-line literal string")
		}
		if p.peek() == '\'' && p.peekAt(1) == '\'' && p.peekAt(2) == '\'' {
			extra := 0
			for extra < 2 && p.peekAt(3+extra) == '\'' {
				extra++
			}
			for i := 0; i < extra; i++ {
				b.WriteByte('\'')
			}
			p.pos += 3 + extra
			return b.String(), nil
		}
		r := p.next()
		switch {
		case r == '\r' && p.peek() == '\n':
			p.next()
			b.WriteByte('\n')
		case r == '\n':
			b.WriteByte('\n')
		case isTOMLControl(r):
			return "", p.errorf("control character %U in literal string", r)
		default:
			b.WriteRune(r)
		}
	}
}

func (p *tomlParser) parseArray() ([]any, error) {
	p.next() // [
	arr := []any{}
	for {
		if err := p.skipBlank(); err != nil {
			return nil, err
		}
		if p.eof() {
			return nil, p.errorf("unterminated array")
		}
		if p.peek() == ']' {
			p.next()
			return arr, nil
		}
		v, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		if t, ok := v.(*tomlTable); ok {
			arr = append(arr, t)
		} else {
			arr = append(arr, v)
		}
		if err := p.skipBlank(); err != nil {
			return nil, err
		}
		switch {
		case p.peek() == ',':
			p.next()
		case p.peek() == ']':
			p.next()
			return arr, nil
		default:
			return nil, p.errorf("expected , or ] in array")
		}
	}
}

func (p *tomlParser) parseInlineTable() (*tomlTable, error) {
	p.next() // {
	t := &tomlTable{values: map[string]any{}, kind: tomlTableInline}
	p.skipWhitespace()
	if p.peek() == '}' {
		p.next()
		return t, nil
	}
	for {
		p.skipWhitespace()
		if err := p.parseKeyValue(t); err != nil {
			return nil, err
		}
		p.skipWhitespace()
		switch {
		case p.peek() == ',':
			p.next()
			p.skipWhitespace()
			if p.peek() == '}' {
				return nil, p.errorf("trailing comma in inline table")
			}
		case p.peek() == '}':
			p.next()
			sealInline(t)
			return t, nil
		default:
			return nil, p.errorf("expected , or } in inline table")
		}
	}
}

// sealInline marks every table inside an inline table as inline so neither headers nor
// dotted keys can extend it later.
func sealInline(t *tomlTable) {
	t.kind = tomlTableInline
	for _, v := range t.values {
		if sub, ok := v.(*tomlTable); ok {
			sealInline(sub)
		}
	}
}
