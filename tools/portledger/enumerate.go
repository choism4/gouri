package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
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
	Hash string // of the entry's own source tokens with its attributes and the cfg around it, without comments
	src  string // while scanning: the hash without the cfg around it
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
	kindStatic   = "static"   // module-level value computed by a closure
	kindMacro    = "macro"    // macro_rules!, which can generate any of these
	kindTest     = "test"     // upstream #[test]
)

type crateScan struct {
	root    string
	entries []upstreamEntry
	files   map[string]*sourceFile
	order   []string // of files
	errs    []error
}

// sourceFile collects the entries of a file over all modules that include it.
type sourceFile struct {
	visits  []visit
	open    bool // being scanned
	entries []upstreamEntry
	hashes  [][]string // per entry, one for each different cfg around it
}

// visit is one way to reach a file. The same source can be compiled for several
// modules (#[path]) under a different cfg.
type visit struct {
	s   scope // os and cfg only
	dir string
}

type scope struct {
	path   []string
	os     osSet
	inTest bool
	inFn   bool
	cfg    string // the cfg attributes of everything around, part of every hash
	arm    [2]int // while in the guard of a match arm: the tokens of the arm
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
	macros  map[string][]macroRule // macros of this file that define functions
	used    map[string]bool        // those of them expanded outside tests
	defs    []macroDef             // where they are defined
	depth   int                    // macro expansion depth
	owned   map[int]bool           // Box, Arc, Rc and Some tokens that belong to a listed call
}

type macroDef struct {
	name     string
	from, to int
	s        scope
}

// scanCrate walks the module tree from src/lib.rs, so that cfg attributes on
// `mod x;` and #[path] decide which systems a file belongs to.
func scanCrate(root string) ([]upstreamEntry, []error) {
	c := &crateScan{root: root, files: map[string]*sourceFile{}}
	c.scanFile("src/lib.rs", "src", scope{os: osAll})
	_ = filepath.WalkDir(filepath.Join(root, "src"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".rs") {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if c.files[filepath.ToSlash(rel)] == nil {
			c.errs = append(c.errs, fmt.Errorf("%s: not reached from src/lib.rs", rel))
		}
		return nil
	})
	for _, name := range c.order {
		c.entries = append(c.entries, c.files[name].finish()...)
	}
	return c.entries, c.errs
}

// scanFile scans a file for a module that sits in s.
func (c *crateScan) scanFile(file, childDir string, s scope) {
	sf := c.files[file]
	if sf == nil {
		sf = &sourceFile{}
		c.files[file] = sf
	}
	for _, v := range sf.visits {
		if v.s.os == s.os && v.s.cfg == s.cfg && v.dir == childDir {
			return
		}
	}
	if sf.open {
		c.errs = append(c.errs, fmt.Errorf("%s: includes itself", file))
		return
	}
	first := len(sf.visits) == 0
	sf.visits = append(sf.visits, visit{s, childDir})
	sf.open = true
	defer func() { sf.open = false }()
	b, err := os.ReadFile(filepath.Join(c.root, filepath.FromSlash(file)))
	if err != nil {
		c.errs = append(c.errs, err)
		return
	}
	f := &fileScan{c: c, file: file, t: lexRust(string(b)), seen: map[int]bool{}, owned: map[int]bool{}, macros: map[string][]macroRule{}, used: map[string]bool{}}
	if err := balanced(f.t); err != nil {
		c.errs = append(c.errs, fmt.Errorf("%s: %w", file, err))
		return
	}
	for name, rules := range macroRules(f.t) {
		if definesFn(rules) {
			f.macros[name] = rules
		}
	}
	f.items(0, len(f.t), s, childDir)
	for _, d := range f.defs {
		if f.used[d.name] { // its functions are listed where it is called
			for k := d.from; k < d.to; k++ {
				f.seen[k] = true
			}
		} else {
			f.body(d.from, d.to, d.s)
		}
	}
	f.unaccounted()
	sf.add(f.entries)
	if first {
		c.order = append(c.order, file)
	}
}

// add merges the entries of one visit into those of the earlier ones.
func (sf *sourceFile) add(entries []upstreamEntry) {
	have := map[upstreamEntry][]int{}
	key := func(e upstreamEntry) upstreamEntry { e.OS, e.Hash = 0, ""; return e }
	for i, e := range sf.entries {
		have[key(e)] = append(have[key(e)], i)
	}
	for _, e := range entries {
		k := key(e)
		if at := have[k]; len(at) > 0 {
			i := at[0]
			have[k] = at[1:]
			sf.entries[i].OS |= e.OS
			if !slices.Contains(sf.hashes[i], e.Hash) {
				sf.hashes[i] = append(sf.hashes[i], e.Hash)
			}
			continue
		}
		sf.entries = append(sf.entries, e)
		sf.hashes = append(sf.hashes, []string{e.Hash})
	}
}

// finish returns the entries by line, with unique ids. An entry compiled under
// several cfg has one hash over all of them, whatever their order.
func (sf *sourceFile) finish() []upstreamEntry {
	for i, h := range sf.hashes {
		if len(h) > 1 {
			sort.Strings(h)
			sf.entries[i].Hash = hashTokens(strings.Join(h, " "), nil)
		}
		sf.entries[i].src = ""
	}
	sort.SliceStable(sf.entries, func(i, j int) bool { return sf.entries[i].Line < sf.entries[j].Line })
	// Repeated ids (cfg variants, several matches over one enum) get #2, #3...
	n := map[string]int{}
	for i := range sf.entries {
		e := &sf.entries[i]
		n[e.ID]++
		if k := n[e.ID]; k > 1 {
			e.ID = fmt.Sprintf("%s#%d", e.ID, k)
		}
	}
	return sf.entries
}

// unaccounted reports every fn the scan did not reach.
func (f *fileScan) unaccounted() {
	for i := 0; i+1 < len(f.t); i++ {
		if f.t[i].kind == tIdent && f.t[i].text == "fn" && f.t[i+1].kind == tIdent && !f.seen[i] {
			f.c.errs = append(f.c.errs, fmt.Errorf("%s:%d: fn %s not accounted for", f.file, f.t[i].line, f.t[i+1].text))
		}
	}
}

// call handles name!(...) at i. A macro of this file that defines functions is
// expanded; false means the caller scans the arguments as usual.
func (f *fileScan) call(i int, s scope, dir string) bool {
	rules := f.macros[f.t[i].text]
	if rules == nil {
		return false
	}
	args := f.t[i+3 : f.t[i+2].match]
	for _, k := range args {
		if k.text == "$" { // inside the definition of another macro
			return false
		}
	}
	at := fmt.Sprintf("%s:%d: %s!", f.file, f.t[i].line, f.t[i].text)
	out, ok := expandMacro(rules, args)
	if !ok || f.depth > 8 {
		f.c.errs = append(f.c.errs, fmt.Errorf("%s cannot be expanded", at))
		return true
	}
	x := &fileScan{c: f.c, file: f.file, t: relex(out, f.t[i].line), seen: map[int]bool{}, owned: map[int]bool{}, macros: f.macros, used: f.used, depth: f.depth + 1}
	if err := balanced(x.t); err != nil {
		f.c.errs = append(f.c.errs, fmt.Errorf("%s: %w", at, err))
		return true
	}
	if s.inFn {
		x.body(0, len(x.t), s)
	} else {
		x.items(0, len(x.t), s, dir)
	}
	x.unaccounted()
	if !s.inTest && s.os != 0 {
		f.used[f.t[i].text] = true
	}
	f.entries = append(f.entries, x.entries...)
	return true
}

// emit adds the entry whose source is the tokens [i, end).
func (f *fileScan) emit(i, end int, s scope, kind, name string) {
	f.emitAt(i, i, end, s, kind, name)
}

// emitAt is emit for an entry that is found at token at, inside its source.
func (f *fileScan) emitAt(at, from, end int, s scope, kind, name string) {
	if s.os == 0 || (s.inTest && kind != kindTest) {
		return
	}
	f.entries = append(f.entries, upstreamEntry{File: f.file, Line: f.t[at].line, OS: s.os, Kind: kind, ID: s.id(name), Hash: hashTokens(s.cfg, f.t[from:end]), src: hashTokens("", f.t[from:end])})
}

func hashTokens(cfg string, t []token) string {
	h := sha256.New()
	h.Write([]byte(cfg))
	for _, k := range t {
		h.Write([]byte(k.text))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// callEnd is the end of the call expression that starts at i.
func (f *fileScan) callEnd(i, end int) int {
	for k := i; k < end; k++ {
		if f.t[k].text == "(" {
			return f.t[k].match + 1
		}
	}
	return end
}

// thenEnd is the end of the block that a condition at i guards, or of the statement.
func (f *fileScan) thenEnd(i, end int) int {
	for k := i; k < end; k++ {
		switch f.t[k].text {
		case "{":
			return f.t[k].match + 1
		case ";", "}":
			return k
		}
		if f.t[k].match > k {
			k = f.t[k].match
		}
	}
	return end
}

type attrs struct {
	at       int // the first of its tokens
	os       osSet
	cfg      string // the cfg attributes as written
	test     bool   // #[test]
	cfgTest  bool   // #[cfg(test)]
	path     string
	selector string
}

func (f *fileScan) attrs(i, end int) (attrs, int) {
	a := attrs{at: i, os: osAll}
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
			if body[0].text == "cfg" || body[0].text == "cfg_attr" {
				a.cfg += strings.Join(texts(body), " ") + "\n"
			}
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
	s.cfg += a.cfg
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
		i = f.item(i, end, s, attrs{at: i, os: osAll}, dir)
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
				f.emitAt(j, a.at, f.t[k].match+1, s, kindImpl, name)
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
			f.emitAt(j, a.at, f.t[j+3].match+1, s, kindMacro, name)
			f.defs = append(f.defs, macroDef{f.t[j+2].text, j + 4, f.t[j+3].match, s.push(name)})
			return f.t[j+3].match + 1
		}
	case "static":
		// Inside a function it belongs to that function's entry.
		e := f.plain(j, end, s)
		if k := j + 1; !s.inFn && k+1 < e {
			if f.t[k].text == "mut" {
				k++
			}
			if f.hasClosure(k, min(e, end)) {
				f.emitAt(j, a.at, min(e, end), s, kindStatic, f.t[k].text)
			}
		}
		return e
	case "struct", "enum", "union", "use", "type":
		return f.plain(j, end, s)
	}
	// name! { ... } at item position: descend, it may contain items.
	if f.t[j].kind == tIdent && j+2 < end && f.t[j+1].text == "!" && f.t[j+2].match > j {
		m := f.t[j+2].match
		if f.call(j, s, dir) {
			return m + 1
		}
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
			f.c.scanFile(p, child, scope{os: s.os, cfg: s.cfg})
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
	fnEnd := k
	if k < end && f.t[k].text == "{" {
		fnEnd = f.t[k].match + 1
	}
	f.emitAt(i, a.at, fnEnd, s, kind, name)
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
	// laterCall names calls that take a closure and run it later, on an event, on
	// another thread or on the main thread.
	laterCall = regexp.MustCompile(`^(exec_async|idle_add\w*|timeout_add\w*|register_uri_scheme\w*|\w+_async|\w+_future|` +
		`with_\w+_(handler|hook|builder|protocol)|with_msg_hook|set_event_handler|on_[a-z]\w*|` +
		// executors
		`spawn\w*|dispatch_on_main_thread|execute_in_thread|get_on_main|run_on_main\w*|run_on_android_context|dispatch_handler|exec|invoke|update|with_webview|` +
		// listeners, event loops and completions
		`listen\w*|once|attach|add_match|run|run_return|run_iteration|\w*cookies?|fetch_data_store_identifiers|remove_data_store)$`)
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
			i = f.fn(i, end, s, attrs{at: i, os: osAll})
			continue
		case k.kind == tIdent && stmt && f.isItemAt(i, end):
			if j := f.item(i, end, s, attrs{at: i, os: osAll}, ""); j > i {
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
				from, to := i, f.thenEnd(i, end)
				if s.arm[1] > 0 { // the guard of an arm: what it guards is the arm
					from, to = s.arm[0], s.arm[1]
				}
				f.emitAt(i, from, to, s, kindBranch, "on "+n[len(n)-1])
			}
		case k.kind == tIdent && i+2 < end && f.t[i+1].text == "!" && f.t[i+2].match > i && f.macros[k.text] != nil:
			f.call(i, s, "")
			i = f.t[i+2].match + 1
			continue
		case k.text == "." && i+2 < end && f.t[i+2].text == "(":
			n := f.t[i+1].text
			switch {
			case strings.HasPrefix(n, "connect_") && n != "connect_":
				f.own(i+3, f.t[i+2].match)
				f.emit(i, f.callEnd(i, end), s, kindSignal, n)
			case webviewEv.MatchString(n):
				f.own(i+3, f.t[i+2].match)
				f.emit(i, f.callEnd(i, end), s, kindHandler, n)
			case strings.HasPrefix(n, "addObserver"):
				f.emit(i, f.callEnd(i, end), s, kindBlock, n)
			case laterCall.MatchString(n) && f.closureArg(i+3, f.t[i+2].match):
				f.emit(i, f.callEnd(i, end), s, kindHandler, n)
			case n == "add_method":
				f.emit(i, f.callEnd(i, end), s, kindSelector, "["+selArg(f.t[i+3:f.t[i+2].match])+"]")
			}
		case strings.HasSuffix(k.text, "CompletedHandler") && i+2 < end && f.t[i+1].text == "::" && (f.t[i+2].text == "create" || f.t[i+2].text == "wait_for_async_operation"):
			f.own(i+3, f.callEnd(i, end))
			f.emit(i, f.callEnd(i, end), s, kindHandler, k.text)
		case k.kind == tIdent && i > 0 && f.t[i-1].text != "." && f.t[i-1].text != "fn" && i+1 < end && f.t[i+1].text == "(" && laterCall.MatchString(k.text) && f.closureArg(i+2, f.t[i+1].match):
			f.emit(i, f.callEnd(i, end), s, kindHandler, k.text)
		case (k.text == "Box" || k.text == "Arc" || k.text == "Rc") && !f.owned[i] && i+3 < end && f.t[i+1].text == "::" && f.t[i+2].text == "new" && f.t[i+3].text == "(" && f.closureArg(i+4, f.t[i+3].match):
			f.emit(i, f.callEnd(i, end), s, kindHandler, k.text+"::new")
		case k.text == "Some" && !f.owned[i] && i+1 < end && f.t[i+1].text == "(" && !f.wrapsBlock(i+2, f.t[i+1].match) && f.closureArg(i+2, f.t[i+1].match):
			f.emit(i, f.callEnd(i, end), s, kindHandler, k.text)
		case k.text == "RcBlock" && i+2 < end && f.t[i+1].text == "::" && f.t[i+2].text == "new":
			f.emit(i, f.callEnd(i, end), s, kindBlock, "RcBlock")
		}
		i++
	}
}

// hasClosure reports whether one of the arguments in [i, end) is a closure.
func (f *fileScan) hasClosure(i, end int) bool {
	for k := i; k < end; k++ {
		if (f.t[k].text == "|" || f.t[k].text == "||") && (k == i || f.t[k-1].text == "," || f.t[k-1].text == "move" || f.t[k-1].text == "(") {
			return true
		}
	}
	return false
}

// closureArg reports whether an argument in [i, end) is a closure or an async block,
// possibly wrapped as in Some(Box::new(..)). The wrappers then belong to the call.
func (f *fileScan) closureArg(i, end int) bool {
	found := false
	for k := i; k < end; k++ {
		j := k // the argument starts here
		for j < end && (f.t[j].kind == tIdent || f.t[j].text == "::" || f.t[j].text == "(" || f.t[j].text == "&") {
			if f.t[j].text == "async" {
				found = true
			}
			if f.t[j].text == "move" {
				break
			}
			if f.t[j].text == "(" && !wrappers[f.t[j-1].text] {
				break
			}
			j++
		}
		if j < end {
			switch f.t[j].text {
			case "|", "||", "move":
				found = true
			case "{": // { let x = x.clone(); move || .. }
				found = found || f.hasClosure(j+1, f.t[j].match)
			}
		}
		for k < end && f.t[k].text != "," {
			if f.t[k].text == "|" { // the commas between the parameters of a closure
				for k++; k < end && f.t[k].text != "|"; k++ {
				}
			}
			if k < end && f.t[k].match > k {
				k = f.t[k].match
			}
			k++
		}
	}
	if found {
		f.own(i, end)
	}
	return found
}

// wrapsBlock reports whether the value in [i, end) is a new Objective-C block, which
// is listed as such.
func (f *fileScan) wrapsBlock(i, end int) bool {
	for ; i < end && (f.t[i].kind == tIdent || f.t[i].text == "::" || f.t[i].text == "&"); i++ {
		if f.t[i].text == "RcBlock" {
			return true
		}
	}
	return false
}

var wrappers = map[string]bool{"Some": true, "new": true}

// own marks the Box, Arc, Rc and Some in the arguments [i, end) of a listed call, except
// those inside the bodies of its closures.
func (f *fileScan) own(i, end int) {
	for k := i; k < end; k++ {
		switch f.t[k].text {
		case "{":
			k = f.t[k].match
		case "Box", "Arc", "Rc", "Some":
			f.owned[k] = true
		}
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
	s.arm = [2]int{}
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
		armEnd := i + 1
		if armEnd < end && f.t[armEnd].text == "{" {
			armEnd = f.t[armEnd].match + 1
		} else {
			for armEnd < end && f.t[armEnd].text != "," {
				armEnd = max(armEnd, f.t[armEnd].match) + 1
			}
		}
		f.pattern(pat, i, min(armEnd, end), as)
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

// pattern lists the events in the pattern [i, end) of the arm that ends at armEnd,
// also inside tuples, structs and wrappers such as Some(..).
func (f *fileScan) pattern(i, end, armEnd int, s scope) {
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
	for k := i; k < guard; k++ {
		p := f.pathAt(k, guard)
		if len(p) == 0 {
			continue
		}
		last := p[len(p)-1]
		name := ""
		if eventName.MatchString(last) {
			name = "on " + last
		} else if len(p) > 1 && eventEnum.MatchString(p[len(p)-2]) {
			name = "on " + p[len(p)-2] + "::" + last
		}
		if name != "" {
			// The hash covers the whole arm, also when several events share it.
			f.emitAt(k, i, armEnd, s, kindBranch, name)
		}
		k += 2 * (len(p) - 1)
	}
	s.arm = [2]int{i, armEnd}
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

// flatten lists all entries by crate file and line, with the crate in File.
func flatten(up map[string][]upstreamEntry) []upstreamEntry {
	var out []upstreamEntry
	for k, entries := range up {
		for _, e := range entries {
			e.File = k
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return out
}
