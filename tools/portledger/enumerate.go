package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// upstreamEntry is one unit of upstream behaviour.
type upstreamEntry struct {
	File string // path inside the crate
	Line int
	OS   osSet
	Kind string
	ID   string // unique within File
}

// Entry kinds.
const (
	kindFn       = "fn"       // free or nested function
	kindMethod   = "method"   // method of an inherent or trait impl
	kindTrait    = "trait-fn" // method declared by a trait
	kindImpl     = "impl"     // a trait implementation as a whole
	kindSelector = "selector" // Objective-C method registered with the runtime
	kindBranch   = "branch"   // event-handler match arm or message comparison
	kindSignal   = "signal"   // GTK signal connection
	kindHandler  = "handler"  // WebView2 event or completion handler
	kindBlock    = "block"    // Objective-C block or notification observer
	kindMacro    = "macro"    // macro_rules!, which can generate any of these
	kindTest     = "test"     // upstream #[test]
)

type crateScan struct {
	root    string
	entries []upstreamEntry
	visited map[string]osSet
	errs    []error
}

type scope struct {
	path   []string
	os     osSet
	inTest bool
	inFn   bool
	class  string // objc class being defined, for selectors
}

func (s scope) push(seg string) scope {
	s.path = append(append([]string(nil), s.path...), seg)
	return s
}

func (s scope) id(name string) string {
	return strings.Join(append(append([]string(nil), s.path...), name), "::")
}

type fileScan struct {
	c       *crateScan
	file    string
	t       []token
	seen    map[int]bool // token index of every accounted "fn"
	entries []upstreamEntry
}

// scanCrate walks the module tree from src/lib.rs, so that cfg attributes on
// `mod x;` and #[path] decide which systems a file belongs to.
func scanCrate(root string) ([]upstreamEntry, []error) {
	c := &crateScan{root: root, visited: map[string]osSet{}}
	c.scanFile("src/lib.rs", "src", osAll)
	_ = filepath.WalkDir(filepath.Join(root, "src"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".rs") {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if _, ok := c.visited[filepath.ToSlash(rel)]; !ok {
			c.errs = append(c.errs, fmt.Errorf("%s: not reached from src/lib.rs", rel))
		}
		return nil
	})
	return c.entries, c.errs
}

func (c *crateScan) scanFile(file, childDir string, set osSet) {
	if prev, ok := c.visited[file]; ok {
		if prev != set {
			c.errs = append(c.errs, fmt.Errorf("%s: included twice with different cfg", file))
		}
		return
	}
	c.visited[file] = set
	b, err := os.ReadFile(filepath.Join(c.root, filepath.FromSlash(file)))
	if err != nil {
		c.errs = append(c.errs, err)
		return
	}
	f := &fileScan{c: c, file: file, t: lexRust(string(b)), seen: map[int]bool{}}
	if err := balanced(f.t); err != nil {
		c.errs = append(c.errs, fmt.Errorf("%s: %w", file, err))
		return
	}
	f.items(0, len(f.t), scope{os: set}, childDir)
	for i := 0; i+1 < len(f.t); i++ {
		if f.t[i].kind == tIdent && f.t[i].text == "fn" && f.t[i+1].kind == tIdent && !f.seen[i] {
			c.errs = append(c.errs, fmt.Errorf("%s:%d: fn %s not accounted for", file, f.t[i].line, f.t[i+1].text))
		}
	}
	// Repeated ids (cfg variants, several matches over one enum) get #2, #3...
	n := map[string]int{}
	for i := range f.entries {
		e := &f.entries[i]
		n[e.ID]++
		if k := n[e.ID]; k > 1 {
			e.ID = fmt.Sprintf("%s#%d", e.ID, k)
		}
	}
	c.entries = append(c.entries, f.entries...)
}

func (f *fileScan) emit(line int, s scope, kind, name string) {
	if s.os == 0 || (s.inTest && kind != kindTest) {
		return
	}
	f.entries = append(f.entries, upstreamEntry{File: f.file, Line: line, OS: s.os, Kind: kind, ID: s.id(name)})
}

type attrs struct {
	os       osSet
	test     bool // #[test]
	cfgTest  bool // #[cfg(test)]
	path     string
	selector string
}

func (f *fileScan) attrs(i, end int) (attrs, int) {
	a := attrs{os: osAll}
	for i+1 < end && f.t[i].text == "#" {
		j := i + 1
		if f.t[j].text == "!" {
			j++
		}
		if j >= end || f.t[j].text != "[" || f.t[j].match < 0 {
			break
		}
		body := f.t[j+1 : f.t[j].match]
		if len(body) > 0 {
			switch {
			case body[0].text == "cfg" && len(body) > 2:
				inner := f.t[j+3 : f.t[j+2].match]
				v := evalCfg(inner, false).can
				if t := evalCfg(inner, true).can; v == 0 && t != 0 {
					a.cfgTest = true // only compiled for tests
					v = t
				}
				a.os &= v
			case len(body) == 1 && (body[0].text == "test" || body[0].text == "quickcheck"):
				a.test = true
			case body[0].text == "path" && len(body) == 3:
				a.path = strings.Trim(body[2].text, `"`)
			default:
				if s := selectorIn(body); s != "" {
					a.selector = s
				}
			}
		}
		i = f.t[j].match + 1
	}
	return a, i
}

// selectorIn reads #[unsafe(method(a:b:))] and #[method_id(a:)].
func selectorIn(body []token) string {
	for i := 0; i+1 < len(body); i++ {
		if (body[i].text == "method" || body[i].text == "method_id") && body[i+1].text == "(" {
			var sb strings.Builder
			for _, k := range body[i+2:] {
				if k.text == ")" {
					break
				}
				sb.WriteString(k.text)
			}
			return sb.String()
		}
	}
	return ""
}

func (s scope) with(a attrs) scope {
	s.os &= a.os
	s.inTest = s.inTest || a.cfgTest
	return s
}

// items scans [i, end) as a sequence of items.
func (f *fileScan) items(i, end int, s scope, dir string) {
	for i < end {
		if f.t[i].text == "#" {
			inner := i+1 < end && f.t[i+1].text == "!"
			a, j := f.attrs(i, end)
			if inner && j > i {
				// #![cfg(...)] restricts everything that follows.
				a, j = f.attrs(i, i+1+1+1+f.t[i+2].match-(i+2))
				s = s.with(a)
				i = j
				continue
			}
			if j == i {
				i++
				continue
			}
			i = f.item(j, end, s, a, dir)
			continue
		}
		i = f.item(i, end, s, attrs{os: osAll}, dir)
	}
}

var qualifiers = map[string]bool{"pub": true, "unsafe": true, "async": true, "const": true, "default": true, "extern": true}

// item handles one item (or one stray token) at i and returns the next index.
func (f *fileScan) item(i, end int, s scope, a attrs, dir string) int {
	s = s.with(a)
	start := i
	// Skip qualifiers when they lead to fn/impl/trait/mod/unsafe impl.
	j := i
	for j < end && f.t[j].kind == tIdent && qualifiers[f.t[j].text] {
		if f.t[j].text == "extern" && j+1 < end && f.t[j+1].text == "{" {
			return f.foreign(j+1, s)
		}
		j++
		if j < end && f.t[j].text == "(" && f.t[j-1].text == "pub" {
			j = f.t[j].match + 1
		}
		if j < end && f.t[j].kind == tLit && f.t[j-1].text == "extern" {
			j++
			if j < end && f.t[j].text == "{" {
				return f.foreign(j, s)
			}
		}
	}
	if j >= end {
		return end
	}
	switch f.t[j].text {
	case "fn":
		if j+1 < end && f.t[j+1].kind == tIdent {
			return f.fn(j, end, s, a)
		}
	case "mod":
		if j+2 < end && f.t[j+1].kind == tIdent {
			name := f.t[j+1].text
			if f.t[j+2].text == "{" {
				f.items(j+3, f.t[j+2].match, s.push(name), path.Join(dir, name))
				return f.t[j+2].match + 1
			}
			if f.t[j+2].text == ";" {
				f.modFile(name, s, a, dir)
				return j + 3
			}
		}
	case "impl":
		if k := f.openBrace(j, end); k > 0 {
			name, isTrait := implName(f.t[j+1 : k])
			if isTrait {
				f.emit(f.t[j].line, s, kindImpl, name)
			}
			cs := s.push(name)
			f.items(k+1, f.t[k].match, cs, dir)
			return f.t[k].match + 1
		}
	case "trait":
		if k := f.openBrace(j, end); k > 0 {
			f.items(k+1, f.t[k].match, s.push("trait "+f.t[j+1].text), dir)
			return f.t[k].match + 1
		}
	case "macro_rules":
		if j+3 < end && f.t[j+3].match > 0 {
			name := f.t[j+2].text + "!"
			f.emit(f.t[j].line, s, kindMacro, name)
			f.body(j+4, f.t[j+3].match, s.push(name))
			return f.t[j+3].match + 1
		}
	case "struct", "enum", "union", "use", "type", "static":
		return f.plain(j, end, s)
	}
	// name! { ... } at item position: descend, it may contain items.
	if f.t[j].kind == tIdent && j+2 < end && f.t[j+1].text == "!" && f.t[j+2].match > j {
		m := f.t[j+2].match
		if f.t[j].text == "define_class" || f.t[j].text == "extern_methods" {
			f.items(j+3, m, s, dir)
		} else {
			f.body(j+3, m, s)
		}
		return m + 1
	}
	if start < j && f.t[start].text != "pub" { // const/static items and the like
		return f.plain(start, end, s)
	}
	if f.t[i].match > i {
		f.body(i+1, f.t[i].match, s)
		return f.t[i].match + 1
	}
	return max(j, i) + 1
}

func (f *fileScan) foreign(brace int, _ scope) int {
	// extern "C" { fn x(); } declares imports, not upstream behaviour.
	for k := brace; k < f.t[brace].match; k++ {
		if f.t[k].text == "fn" {
			f.seen[k] = true
		}
	}
	return f.t[brace].match + 1
}

// plain skips a struct, use, const... but still looks for functions and
// handlers in initialisers.
func (f *fileScan) plain(i, end int, s scope) int {
	j := i
	for j < end {
		if f.t[j].text == ";" {
			break
		}
		if f.t[j].match > j {
			brace := f.t[j].text == "{"
			f.body(j+1, f.t[j].match, s)
			j = f.t[j].match
			if brace && (j+1 >= end || f.t[j+1].text != ";") && (f.t[i].text == "struct" || f.t[i].text == "enum" || f.t[i].text == "union") {
				break
			}
		}
		j++
	}
	return j + 1
}

func (f *fileScan) modFile(name string, s scope, a attrs, dir string) {
	if s.os == 0 || s.inTest {
		return
	}
	try := []string{path.Join(dir, name+".rs"), path.Join(dir, name, "mod.rs")}
	if a.path != "" {
		try = []string{path.Join(path.Dir(f.file), a.path)}
	}
	for _, p := range try {
		if _, err := os.Stat(filepath.Join(f.c.root, filepath.FromSlash(p))); err == nil {
			child := path.Join(dir, name)
			if a.path != "" || strings.HasSuffix(p, "/mod.rs") {
				child = path.Dir(p)
			}
			f.c.scanFile(p, child, s.os)
			return
		}
	}
	f.c.errs = append(f.c.errs, fmt.Errorf("%s: mod %s: file not found", f.file, name))
}

// openBrace finds the { that opens the item whose keyword is at i.
func (f *fileScan) openBrace(i, end int) int {
	for k := i; k < end; k++ {
		switch f.t[k].text {
		case "{":
			return k
		case ";":
			return -1
		case "(", "[":
			if f.t[k].match > k {
				k = f.t[k].match
			}
		}
	}
	return -1
}

func (f *fileScan) fn(i, end int, s scope, a attrs) int {
	f.seen[i] = true
	name := f.t[i+1].text
	k := i + 2
	for k < end && f.t[k].text != "{" && f.t[k].text != ";" {
		if f.t[k].match > k {
			k = f.t[k].match
		}
		k++
	}
	parent := ""
	if len(s.path) > 0 {
		parent = s.path[len(s.path)-1]
	}
	kind := kindFn
	switch {
	case a.test:
		kind = kindTest
	case a.selector != "":
		kind = kindSelector
		name = "[" + a.selector + "]"
	case strings.HasPrefix(parent, "trait "):
		kind = kindTrait
	case !s.inFn && len(s.path) > 0 && isTypeSeg(parent):
		kind = kindMethod
	}
	f.emit(f.t[i].line, s, kind, name)
	if k < end && f.t[k].text == "{" {
		b := s.push(name)
		b.inFn = true
		f.body(k+1, f.t[k].match, b)
		return f.t[k].match + 1
	}
	return k + 1
}

func isTypeSeg(s string) bool { return s != "" && (s[0] == '<' || (s[0] >= 'A' && s[0] <= 'Z')) }

var (
	eventEnum = regexp.MustCompile(`(Message|Event|Request|EventType)$`)
	eventName = regexp.MustCompile(`^(WM_[A-Z0-9_]+|TDN_[A-Z_]+|[A-Z_]+_MSG_ID|S_U_TASKBAR_RESTART)$`)
	webviewEv = regexp.MustCompile(`^add_[A-Z]`)
)

// body scans function bodies and macro arguments for nested items, event
// branches and callback registrations.
func (f *fileScan) body(i, end int, s scope) {
	for i < end {
		k := f.t[i]
		stmt := i == 0 || isStmtStart(f.t[i-1].text)
		switch {
		case k.text == "#" && i+1 < end && f.t[i+1].text == "[":
			a, j := f.attrs(i, end)
			if j == i {
				i++
				continue
			}
			if j < end && f.isItemAt(j, end) {
				i = f.item(j, end, s, a, "")
				continue
			}
			e := f.stmtEnd(j, end)
			f.body(j, e, s.with(a))
			i = e
			continue
		case k.kind == tIdent && k.text == "fn" && i+1 < end && f.t[i+1].kind == tIdent:
			i = f.fn(i, end, s, attrs{os: osAll})
			continue
		case k.kind == tIdent && stmt && f.isItemAt(i, end):
			if j := f.item(i, end, s, attrs{os: osAll}, ""); j > i {
				i = j
				continue
			}
		case k.kind == tIdent && k.text == "match" && (i == 0 || f.t[i-1].text != "."):
			if b := f.matchBrace(i+1, end); b > 0 {
				f.body(i+1, b, s)
				f.arms(b+1, f.t[b].match, s)
				i = f.t[b].match + 1
				continue
			}
		case k.text == "msg" && i+2 < end && f.t[i+1].text == "==":
			j := i + 2
			if f.t[j].text == "*" {
				j++
			}
			if n := f.pathAt(j, end); len(n) > 0 && eventName.MatchString(n[len(n)-1]) {
				f.emit(k.line, s, kindBranch, "on "+n[len(n)-1])
			}
		case k.text == "." && i+2 < end && f.t[i+2].text == "(":
			n := f.t[i+1].text
			switch {
			case strings.HasPrefix(n, "connect_") && n != "connect_":
				f.emit(k.line, s, kindSignal, n)
			case webviewEv.MatchString(n):
				f.emit(k.line, s, kindHandler, n)
			case strings.HasPrefix(n, "addObserver"):
				f.emit(k.line, s, kindBlock, n)
			case n == "add_method":
				f.emit(k.line, s, kindSelector, "["+selArg(f.t[i+3:f.t[i+2].match])+"]")
			}
		case strings.HasSuffix(k.text, "CompletedHandler") && i+2 < end && f.t[i+1].text == "::" && f.t[i+2].text == "create":
			f.emit(k.line, s, kindHandler, k.text)
		case k.text == "RcBlock" && i+2 < end && f.t[i+1].text == "::" && f.t[i+2].text == "new":
			f.emit(k.line, s, kindBlock, "RcBlock")
		}
		i++
	}
}

func selArg(t []token) string {
	for i := 0; i+2 < len(t); i++ {
		if t[i].text == "sel" && t[i+1].text == "!" {
			var sb strings.Builder
			for _, k := range t[i+3:] {
				if k.text == ")" {
					break
				}
				sb.WriteString(k.text)
			}
			return sb.String()
		}
	}
	return "?"
}

func isStmtStart(prev string) bool { return prev == "{" || prev == "}" || prev == ";" || prev == "]" }

func (f *fileScan) isItemAt(i, end int) bool {
	for i < end && f.t[i].kind == tIdent && qualifiers[f.t[i].text] {
		i++
		if i < end && (f.t[i].kind == tLit) {
			i++
		}
		if i < end && f.t[i].text == "(" && f.t[i-1].text == "pub" {
			i = f.t[i].match + 1
		}
	}
	if i+1 >= end {
		return false
	}
	switch f.t[i].text {
	case "impl", "trait", "macro_rules", "define_class":
		return true
	case "fn", "mod":
		return f.t[i+1].kind == tIdent
	}
	return false
}

// matchBrace finds the { of a match after its scrutinee. A brace right after
// an identifier or ) opens the arms; struct literals are not legal there.
func (f *fileScan) matchBrace(i, end int) int {
	for ; i < end; i++ {
		switch f.t[i].text {
		case "{":
			if f.t[i-1].text == "unsafe" { // match unsafe { .. } {
				i = f.t[i].match
				continue
			}
			return i
		case "(", "[":
			i = f.t[i].match
		case ";":
			return -1
		}
	}
	return -1
}

// arms scans the arms of a match expression.
func (f *fileScan) arms(i, end int, s scope) {
	for i < end {
		as := s
		if f.t[i].text == "#" {
			a, j := f.attrs(i, end)
			as = s.with(a)
			i = max(j, i+1)
		}
		pat := i
		for i < end && f.t[i].text != "=>" {
			if f.t[i].match > i {
				i = f.t[i].match
			}
			i++
		}
		if i >= end {
			return
		}
		f.pattern(pat, i, as)
		i++
		if i < end && f.t[i].text == "{" {
			m := f.t[i].match
			f.body(i+1, m, as)
			i = m + 1
			if i < end && f.t[i].text == "," {
				i++
			}
			continue
		}
		start := i
		for i < end && f.t[i].text != "," {
			if f.t[i].match > i {
				i = f.t[i].match
			}
			i++
		}
		f.body(start, i, as)
		i++
	}
}

func (f *fileScan) pattern(i, end int, s scope) {
	guard := end
	for k := i; k < end; k++ {
		if f.t[k].text == "if" && f.t[k].kind == tIdent {
			guard = k
			break
		}
		if f.t[k].match > k {
			k = f.t[k].match
		}
	}
	for k := i; k < guard; {
		if f.t[k].text == "|" || f.t[k].text == "&" {
			k++
			continue
		}
		p := f.pathAt(k, guard)
		if len(p) > 0 {
			last := p[len(p)-1]
			if eventName.MatchString(last) {
				f.emit(f.t[k].line, s, kindBranch, "on "+last)
			} else if len(p) > 1 && eventEnum.MatchString(p[len(p)-2]) {
				f.emit(f.t[k].line, s, kindBranch, "on "+p[len(p)-2]+"::"+last)
			}
		}
		for k < guard && f.t[k].text != "|" {
			if f.t[k].match > k {
				k = f.t[k].match
			}
			k++
		}
	}
	f.body(guard, end, s)
}

func (f *fileScan) pathAt(i, end int) []string {
	var p []string
	for i < end && f.t[i].kind == tIdent {
		p = append(p, f.t[i].text)
		if i+1 < end && f.t[i+1].text == "::" {
			i += 2
			continue
		}
		break
	}
	return p
}

// stmtEnd returns the end of the statement, block or expression at i, for the
// extent of a #[cfg] attribute.
func (f *fileScan) stmtEnd(i, end int) int {
	first := f.t[i].text
	blockish := first == "{" || first == "if" || first == "match" || first == "for" || first == "while" || first == "loop" || first == "unsafe"
	for k := i; k < end; k++ {
		switch f.t[k].text {
		case ";", ",":
			return k + 1
		}
		if f.t[k].match > k {
			brace := f.t[k].text == "{"
			k = f.t[k].match
			if brace && blockish && (k+1 >= end || (f.t[k+1].text != "else" && f.t[k+1].text != "." && f.t[k+1].text != "?" && f.t[k+1].text != "{")) {
				return k + 1
			}
		}
	}
	return end
}

// implName renders an impl header as Type or <Type as Trait>, without generic
// parameters, where clauses and lifetimes.
func implName(t []token) (string, bool) {
	if len(t) > 0 && t[0].text == "<" {
		t = t[skipAngles(t):]
	}
	var sides [2]strings.Builder
	side := 0
	for i := 0; i < len(t); i++ {
		k := t[i]
		if k.kind == tIdent && k.text == "where" {
			break
		}
		if k.kind == tIdent && k.text == "for" {
			side = 1
			continue
		}
		if k.kind == tLifetime {
			continue
		}
		if k.text == "<" {
			n := skipAngles(t[i:])
			arg := strings.Join(texts(t[i+1:i+n-1]), "")
			// Keep arguments of the trait side: From<A> and From<B> differ.
			if side == 0 && arg != "" && !strings.HasPrefix(arg, "'") {
				sides[side].WriteString("<" + arg + ">")
			}
			i += n - 1
			continue
		}
		if k.kind == tIdent && sides[side].Len() > 0 && isIdentPart(lastByte(sides[side].String())) {
			sides[side].WriteByte(' ')
		}
		sides[side].WriteString(k.text)
	}
	if side == 0 {
		name := sides[0].String()
		if i := strings.IndexByte(name, '<'); i > 0 {
			name = name[:i]
		}
		return name, false
	}
	return "<" + sides[1].String() + " as " + sides[0].String() + ">", true
}

func lastByte(s string) byte { return s[len(s)-1] }

func texts(t []token) []string {
	out := make([]string, 0, len(t))
	for _, k := range t {
		if k.kind != tLifetime {
			out = append(out, k.text)
		}
	}
	return out
}

func skipAngles(t []token) int {
	d := 0
	for i, k := range t {
		switch k.text {
		case "<":
			d++
		case ">":
			d--
			if d == 0 {
				return i + 1
			}
		}
	}
	return len(t)
}

func sortEntries(e []upstreamEntry) {
	sort.SliceStable(e, func(i, j int) bool {
		if e[i].File != e[j].File {
			return e[i].File < e[j].File
		}
		return e[i].Line < e[j].Line
	})
}
