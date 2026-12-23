package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type crateSpec struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	// Paths limits the crate to these files or directories; empty means all.
	Paths []string `json:"paths,omitempty"`
	// Dead lists source files no module declares, so upstream never compiles them.
	Dead []string `json:"dead,omitempty"`
	// Reference crates are pinned and read, but have no ledger rows.
	Reference bool `json:"reference,omitempty"`
}

// Review states. Everything but unreviewed may only be set after reading both the
// upstream entry and the Go side. See port/README.md for the definitions.
const (
	stUnreviewed = "unreviewed"
	stPorted     = "ported"     // translated, used by the runtime, independently checked
	stTranslated = "translated" // translated, but not yet used or not yet checked
	stCovered    = "covered"    // older handwritten code does this and will be replaced
	stDivergent  = "divergent"  // Go code covers it and is known to behave differently
	stMissing    = "missing"
	stNA         = "not-applicable"
)

var statuses = []string{stPorted, stTranslated, stCovered, stDivergent, stMissing, stNA, stUnreviewed}

// portDir holds the translated code; everything else is handwritten.
const portDir = "internal/port/"

// legacyPkgCap lists the remaining ledger files whose legacy covered/divergent
// rows still reference pkg/ without internal/port/. Counts may only decrease;
// once a file reaches 0 its entry must be removed.
// PR 239 (8ba672a3) and PR 227 replace these rows and remove their entries.
var legacyPkgCap = map[string]int{
	"tao/src/platform/macos.rs":                   14,
	"tao/src/platform_impl/macos/app.rs":          1,
	"tao/src/platform_impl/macos/app_delegate.rs": 5,
	"tao/src/platform_impl/macos/app_state.rs":    5,
	"tao/src/platform_impl/macos/event_loop.rs":   8,
	"tauri-runtime-wry/src/lib.rs":                153,
}

func hasPkgWithoutPort(goCol string) bool {
	hasPkg, hasPort := false, false
	for _, ref := range splitRefs(goCol) {
		if strings.HasPrefix(ref, portDir) {
			hasPort = true
		}
		if strings.HasPrefix(ref, "pkg/") {
			hasPkg = true
		}
	}
	return hasPkg && !hasPort
}

// Evidence states how the status is backed, weakest first. A row shared by
// several systems of which only some were compared names them: "read:macos,windows".
var evidences = []string{"read", "unit", "live"}

type row struct {
	Line     int
	OS       osSet
	Kind     string
	ID       string
	Hash     string // of the upstream body the row is about
	Status   string
	Evidence string
	Checker  string // who compared a ported row, other than its translator
	Go       string // comma separated file.go#Symbol or file.go#Symbol@TOKEN
	Note     string
}

type ledger struct {
	root   string
	crates []crateSpec
	rows   map[string][]row // "crate/src/file.rs" -> rows
}

const header = "line\tos\tkind\tid\thash\tstatus\tevidence\tchecker\tgo\tnote"

func openLedger(root string) (*ledger, error) {
	l := &ledger{root: root, rows: map[string][]row{}}
	b, err := os.ReadFile(filepath.Join(root, "port", "upstream.json"))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &l.crates); err != nil {
		return nil, fmt.Errorf("port/upstream.json: %w", err)
	}
	dir := filepath.Join(root, "port", "ledger")
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".tsv") {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		key := strings.TrimSuffix(filepath.ToSlash(rel), ".tsv") + ".rs"
		rows, err := readRows(p)
		if err != nil {
			return fmt.Errorf("port/ledger/%s: %w", filepath.ToSlash(rel), err)
		}
		l.rows[key] = rows
		return nil
	})
	return l, err
}

func readRows(p string) ([]row, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var out []row
	for i, line := range strings.Split(strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), "\n") {
		if i == 0 {
			if line != header {
				return nil, fmt.Errorf("line 1: header must be %q", header)
			}
			continue
		}
		c := strings.Split(line, "\t")
		if len(c) != 10 {
			return nil, fmt.Errorf("line %d: want 10 columns, got %d", i+1, len(c))
		}
		n, err := strconv.Atoi(c[0])
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		out = append(out, row{n, parseOSSet(c[1]), c[2], c[3], c[4], c[5], c[6], c[7], c[8], c[9]})
	}
	return out, nil
}

func (l *ledger) save(key string) error {
	p := filepath.Join(l.root, "port", "ledger", filepath.FromSlash(strings.TrimSuffix(key, ".rs")+".tsv"))
	if len(l.rows[key]) == 0 {
		err := os.Remove(p)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var sb strings.Builder
	sb.WriteString(header + "\n")
	for _, r := range l.rows[key] {
		fmt.Fprintf(&sb, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.Line, r.OS, r.Kind, r.ID, r.Hash, r.Status, r.Evidence, r.Checker, r.Go, r.Note)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(sb.String()), 0o644)
}

func (l *ledger) keys() []string {
	out := make([]string, 0, len(l.rows))
	for k := range l.rows {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (l *ledger) count() int {
	n := 0
	for _, r := range l.rows {
		n += len(r)
	}
	return n
}

// upstream enumerates the pinned crates, keyed like l.rows.
func (l *ledger) upstream(cache string) (map[string][]upstreamEntry, error) {
	out := map[string][]upstreamEntry{}
	for _, c := range l.crates {
		if c.Reference {
			continue
		}
		dir, err := fetchCrate(cache, c)
		if err != nil {
			return nil, err
		}
		entries, errs := scanCrate(dir)
		for _, e := range errs {
			dead := false
			for _, d := range c.Dead {
				dead = dead || e.Error() == filepath.FromSlash(d)+": not reached from src/lib.rs"
			}
			if !dead {
				return nil, fmt.Errorf("%s: %w", c.Name, e)
			}
		}
		for _, e := range entries {
			if c.wants(e.File) {
				k := c.Name + "/" + e.File
				out[k] = append(out[k], e)
			}
		}
	}
	return out, nil
}

func (c crateSpec) wants(file string) bool {
	for _, p := range c.Paths {
		if file == p || (strings.HasSuffix(p, "/") && strings.HasPrefix(file, p)) {
			return true
		}
	}
	return len(c.Paths) == 0
}

// baseID is an id without the #2, #3... that number entries of one name.
func baseID(id string) string { return variant.ReplaceAllString(id, "$1") }

var variant = regexp.MustCompile(`#\d+(::|$)`)

// update brings the rows in line with upstream. A review follows the body it was
// made for: it is kept when an entry of the same name, kind and systems still has
// the same source, wherever that moved to, and is dropped otherwise.
func (l *ledger) update(up map[string][]upstreamEntry) error {
	added, dropped := 0, 0
	drop := func(k string, r row) {
		dropped++
		if r.Status != stUnreviewed {
			fmt.Printf("dropped the review of %s %s (%s): its source is gone or changed\n", k, r.ID, r.Status)
		}
	}
	for _, k := range l.keys() {
		if _, ok := up[k]; !ok {
			for _, r := range l.rows[k] {
				drop(k, r)
			}
			l.rows[k] = nil
			if err := l.save(k); err != nil {
				return err
			}
		}
	}
	type body struct {
		id, kind, hash string
		os             osSet
	}
	for k, entries := range up {
		old := map[body][]row{}
		for _, r := range l.rows[k] {
			b := body{baseID(r.ID), r.Kind, r.Hash, r.OS}
			old[b] = append(old[b], r)
		}
		rows := make([]row, 0, len(entries))
		for _, e := range entries {
			b := body{baseID(e.ID), e.Kind, e.Hash, e.OS}
			r := row{Status: stUnreviewed}
			if have := old[b]; len(have) > 0 {
				r, old[b] = have[0], have[1:]
			} else {
				added++
			}
			r.Line, r.OS, r.Kind, r.ID, r.Hash = e.Line, e.OS, e.Kind, e.ID, e.Hash
			rows = append(rows, r)
		}
		for _, left := range old {
			for _, r := range left {
				drop(k, r)
			}
		}
		l.rows[k] = rows
		if err := l.save(k); err != nil {
			return err
		}
	}
	fmt.Printf("%d rows, %d added, %d dropped\n", l.count(), added, dropped)
	return nil
}

func (l *ledger) checkUpstream(up map[string][]upstreamEntry) []string {
	var out []string
	for k, entries := range up {
		have := map[string]row{}
		for _, r := range l.rows[k] {
			have[r.ID] = r
		}
		for _, e := range entries {
			r, ok := have[e.ID]
			switch {
			case !ok:
				out = append(out, fmt.Sprintf("%s:%d: %s %s is not in the ledger (run portledger update)", k, e.Line, e.Kind, e.ID))
			case r.Hash != e.Hash:
				out = append(out, fmt.Sprintf("%s:%d: the source of %s is not the one its row was reviewed against (run portledger update)", k, e.Line, e.ID))
			case r.Line != e.Line || r.OS != e.OS || r.Kind != e.Kind:
				out = append(out, fmt.Sprintf("%s:%d: row %s is out of date (run portledger update)", k, e.Line, e.ID))
			}
			delete(have, e.ID)
		}
		for id := range have {
			out = append(out, fmt.Sprintf("%s: row %s has no upstream entry", k, id))
		}
	}
	for _, k := range l.keys() {
		if _, ok := up[k]; !ok {
			out = append(out, fmt.Sprintf("%s: ledger file has no upstream source", k))
		}
	}
	sort.Strings(out)
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// problem validates one row on its own; "" means it is fine.
func (r row) problem() string {
	if !contains(statuses, r.Status) {
		return fmt.Sprintf("unknown status %q", r.Status)
	}
	if r.Status == stUnreviewed {
		if r.Evidence != "" {
			return "an unreviewed row cannot have evidence"
		}
		if r.Checker != "" {
			return "an unreviewed row cannot have a checker"
		}
		return ""
	}
	level, systems, partial := strings.Cut(r.Evidence, ":")
	if !contains(evidences, level) {
		return fmt.Sprintf("status %s needs evidence (read, unit or live), got %q", r.Status, r.Evidence)
	}
	if partial {
		if s := parseOSSet(systems); s == 0 || s&r.OS != s || s.String() != systems {
			return fmt.Sprintf("evidence %q must name systems the entry is compiled on", r.Evidence)
		}
	}
	translated := false
	for _, ref := range splitRefs(r.Go) {
		translated = translated || strings.HasPrefix(ref, portDir)
	}
	switch r.Status {
	case stPorted, stTranslated:
		if !translated {
			return "status " + r.Status + " needs a Go reference into " + portDir
		}
	case stCovered, stDivergent:
		if r.Go == "" {
			return "status " + r.Status + " needs a Go reference"
		}
	}
	switch r.Status {
	case stPorted:
		if r.Checker == "" {
			return "a ported row needs a checker other than its translator"
		}
		if r.Note != "" {
			return "a ported row cannot have a note; a difference makes it divergent"
		}
	case stCovered: // the note is optional
	default:
		if r.Note == "" {
			return "status " + r.Status + " needs a note"
		}
	}
	if r.Status != stPorted && r.Checker != "" {
		return "only a ported row has a checker"
	}
	return ""
}

// pkgProblem rejects a row whose Go column names pkg/ without any reference
// into internal/port/ when marking rows.
func (r row) pkgProblem(key string) string {
	if _, capped := legacyPkgCap[key]; capped {
		return ""
	}
	if hasPkgWithoutPort(r.Go) {
		return "Go reference into pkg/ requires a reference into " + portDir + " (no legacy cap for " + key + ")"
	}
	return ""
}

func (l *ledger) checkRows() []string {
	var out []string
	syms := newGoSymbols(l.root)
	pkgCounts := map[string]int{}
	for _, k := range l.keys() {
		seen := map[string]bool{}
		for _, r := range l.rows[k] {
			at := k + ": " + r.ID + ": "
			if seen[r.ID] {
				out = append(out, at+"duplicate row")
			}
			seen[r.ID] = true
			if p := r.problem(); p != "" {
				out = append(out, at+p)
			}
			if hasPkgWithoutPort(r.Go) {
				pkgCounts[k]++
				if _, capped := legacyPkgCap[k]; !capped {
					out = append(out, at+"Go reference into pkg/ requires a reference into "+portDir)
				}
			}
			for _, ref := range splitRefs(r.Go) {
				if _, err := syms.resolve(ref); err != nil {
					out = append(out, at+err.Error())
				}
			}
		}
	}
	caps := make([]string, 0, len(legacyPkgCap))
	for k := range legacyPkgCap {
		caps = append(caps, k)
	}
	sort.Strings(caps)
	for _, k := range caps {
		capVal := legacyPkgCap[k]
		got := pkgCounts[k]
		switch {
		case capVal <= 0:
			out = append(out, fmt.Sprintf("%s: legacy pkg/ cap is %d; remove the entry", k, capVal))
		case got > capVal:
			out = append(out, fmt.Sprintf("%s: has %d Go reference(s) into pkg/ without %s, exceeding legacy cap %d", k, got, portDir, capVal))
		case got < capVal:
			out = append(out, fmt.Sprintf("%s: legacy pkg/ cap is %d, but only %d row(s) remain; lower the cap (or remove it at 0)", k, capVal, got))
		}
	}
	return out
}

func splitRefs(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

// mark applies review rows: file, id, status, evidence, go, note, checker. The id may
// contain * wildcards. Lines starting with # and blank lines are skipped.
func (l *ledger) mark(in io.Reader) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(nil, 1<<20)
	touched := map[string]bool{}
	n := 0
	for ln := 1; sc.Scan(); ln++ {
		line := sc.Text()
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		c := strings.Split(line, "\t")
		for len(c) < 7 {
			c = append(c, "")
		}
		if len(c) != 7 {
			return fmt.Errorf("mark line %d: want at most 7 columns, got %d", ln, len(c))
		}
		rows, ok := l.rows[c[0]]
		if !ok {
			return fmt.Errorf("mark line %d: no ledger file for %s", ln, c[0])
		}
		hit := false
		for i := range rows {
			if !glob(c[1], rows[i].ID) {
				continue
			}
			hit = true
			r := rows[i]
			r.Status, r.Evidence, r.Go, r.Note, r.Checker = c[2], c[3], c[4], c[5], c[6]
			if p := r.problem(); p != "" {
				return fmt.Errorf("mark line %d: %s: %s", ln, r.ID, p)
			}
			if p := r.pkgProblem(c[0]); p != "" {
				return fmt.Errorf("mark line %d: %s: %s", ln, r.ID, p)
			}
			rows[i] = r
			n++
		}
		if !hit {
			return fmt.Errorf("mark line %d: no row in %s matches %q", ln, c[0], c[1])
		}
		touched[c[0]] = true
	}
	if err := sc.Err(); err != nil {
		return err
	}
	for k := range touched {
		if err := l.save(k); err != nil {
			return err
		}
	}
	fmt.Printf("marked %d rows in %d files\n", n, len(touched))
	return nil
}

func glob(pat, s string) bool {
	parts := strings.Split(pat, "*")
	if len(parts) == 1 {
		return pat == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	for _, p := range parts[1 : len(parts)-1] {
		i := strings.Index(s, p)
		if i < 0 {
			return false
		}
		s = s[i+len(p):]
	}
	return strings.HasSuffix(s, parts[len(parts)-1])
}

func (l *ledger) export(w io.Writer) error {
	syms := newGoSymbols(l.root)
	fmt.Fprintln(w, "upstream\tos\tkind\tid\thash\tstatus\tevidence\tchecker\tgo\tnote")
	for _, k := range l.keys() {
		for _, r := range l.rows[k] {
			var refs []string
			for _, ref := range splitRefs(r.Go) {
				at, err := syms.resolve(ref)
				if err != nil {
					return fmt.Errorf("%s: %s: %w", k, r.ID, err)
				}
				refs = append(refs, at)
			}
			fmt.Fprintf(w, "%s:%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", k, r.Line, r.OS, r.Kind, r.ID, r.Hash, r.Status, r.Evidence, r.Checker, strings.Join(refs, ","), r.Note)
		}
	}
	return nil
}

// osGroup is the summary column: an entry shared by several desktop systems is
// counted once, and an entry only mobile systems compile is not desktop at all.
func osGroup(s osSet) (group string, mobile bool) {
	switch d := s & osDesktop; d {
	case 0:
		if s == osIOS|osAndroid {
			return "ios+android", true
		}
		return s.String(), true
	case osMacOS, osWindows, osLinux:
		return d.String(), false
	}
	return "shared", false
}

func (l *ledger) summary() string {
	type key struct{ crate, group string }
	count := map[bool]map[key]map[string]int{false: {}, true: {}}
	for k, rows := range l.rows {
		crate, _, _ := strings.Cut(k, "/")
		for _, r := range rows {
			g, mobile := osGroup(r.OS)
			m := count[mobile]
			if m[key{crate, g}] == nil {
				m[key{crate, g}] = map[string]int{}
			}
			m[key{crate, g}][r.Status]++
		}
	}
	var sb strings.Builder
	sb.WriteString("# Port ledger summary\n\nGenerated by `go run ./tools/portledger summary`. Do not edit.\n\n" +
		"Statuses and evidence levels are defined in [README.md](README.md). Only `ported` is a claim of\n" +
		"equivalence: translated from that upstream function, used by the runtime and checked by someone\n" +
		"other than its translator. `covered` is handwritten code that does the same job and still has to\n" +
		"be replaced; nobody claims that it behaves the same.\n")
	table := func(title string, m map[key]map[string]int, groups []string) {
		fmt.Fprintf(&sb, "\n## %s\n\n| crate | os | entries |", title)
		for _, s := range statuses {
			fmt.Fprintf(&sb, " %s |", s)
		}
		sb.WriteString("\n|---|---|" + strings.Repeat("---:|", len(statuses)+1) + "\n")
		total := map[string]int{}
		all := 0
		for _, c := range l.crates {
			for _, g := range groups {
				n := m[key{c.Name, g}]
				sum := 0
				for _, v := range n {
					sum += v
				}
				if sum == 0 {
					continue
				}
				fmt.Fprintf(&sb, "| %s | %s | %d |", c.Name, g, sum)
				for _, s := range statuses {
					fmt.Fprintf(&sb, " %d |", n[s])
					total[s] += n[s]
				}
				sb.WriteString("\n")
				all += sum
			}
		}
		fmt.Fprintf(&sb, "| **total** | | **%d** |", all)
		for _, s := range statuses {
			fmt.Fprintf(&sb, " **%d** |", total[s])
		}
		sb.WriteString("\n")
	}
	table("Desktop", count[false], []string{"macos", "windows", "linux", "shared"})
	sb.WriteString("\n`shared` entries are compiled on more than one desktop system and counted once.\n")
	table("Mobile only (not part of the desktop counts)", count[true], []string{"ios", "android", "ios+android"})
	return sb.String()
}
