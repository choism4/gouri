package migrate

import (
	"maps"
	"regexp"
	"slices"
	"strings"
)

// A Rust use item is visible throughout its block, including before the
// declaration. Collect only unconditional imports, from outer to inner.
// The scanner passes a function body with comments and literals masked.
type blockImports []importBlock

type importBlock struct {
	start, end int
	items      []string
}

func scanBlockImports(masked string) blockImports {
	if !strings.Contains(masked, "use") {
		return nil
	}
	var blocks blockImports
	var stack []int
	var prev byte
	for i := 0; i < len(masked); i++ {
		ch := masked[i]
		if isSpace(ch) {
			continue
		}
		switch ch {
		case '{':
			stack = append(stack, len(blocks))
			blocks = append(blocks, importBlock{start: i, end: len(masked)})
		case '}':
			if n := len(stack); n != 0 {
				blocks[stack[n-1]].end = i
				stack = stack[:n-1]
			}
		case 'u':
			if len(stack) == 0 || (prev != ';' && prev != '{' && prev != '}') {
				break
			}
			if i+3 >= len(masked) || !isSpace(masked[i+3]) || !strings.HasPrefix(masked[i:], "use") {
				break
			}
			end, _ := skipRustSemicolonItem(masked, i+3)
			if masked[end-1] != ';' {
				break
			}
			block := &blocks[stack[len(stack)-1]]
			block.items = append(block.items, masked[i+3:end])
			i = end - 1
			ch = ';'
		}
		prev = ch
	}
	return blocks
}

func (blocks blockImports) at(pos int) []string {
	var items []string
	for _, b := range blocks {
		if b.start < pos && pos < b.end {
			items = append(items, b.items...)
		}
	}
	return items
}

// Merge only when resolving an item. Module imports can be declared after
// the function, and a local alias must never leak into another registration.
func (m *rustModule) withImports(items []string) *rustModule {
	if len(items) == 0 {
		return m
	}
	local := *m
	local.imports = maps.Clone(m.imports)
	local.globs = slices.Clip(m.globs)
	for _, item := range items {
		local.recordUse(item)
	}
	return &local
}

// Locate an immutable local's initializer at its first use. Use byte
// offsets so callers can recover string literals in cfg! and macro bodies.
// Skip closed sibling blocks. Multiple possible definitions (including
// cfg-gated alternatives) and intervening uses require runtime context.
func localInitializer(prefix, name string) (int, int, bool) {
	id := regexp.QuoteMeta(name)
	decl := regexp.MustCompile(`\blet\s+` + id + `\b`)
	var start, end int
	for _, match := range decl.FindAllStringIndex(prefix, -1) {
		_, eq, ok := parseLetBindingPrefix(prefix, match[0]+len("let"))
		if !ok {
			continue
		}
		stop, _ := skipRustSemicolonItem(prefix, eq+1)
		if stop <= eq+1 || prefix[stop-1] != ';' {
			continue
		}
		depth := 0
		for _, c := range prefix[stop:] {
			switch c {
			case '{':
				depth++
			case '}':
				depth--
			}
			if depth < 0 {
				break
			}
		}
		if depth < 0 {
			continue
		}
		if start != 0 {
			return 0, 0, false
		}
		start, end = eq+1, stop-1
	}
	if start == 0 {
		return 0, 0, false
	}
	tail := prefix[end+1:]
	for _, use := range regexp.MustCompile(`\b`+id+`\b`).FindAllStringIndex(tail, -1) {
		if !strings.HasSuffix(strings.TrimSpace(tail[:use[0]]), ".") {
			return 0, 0, false
		}
	}
	return start, end, true
}
