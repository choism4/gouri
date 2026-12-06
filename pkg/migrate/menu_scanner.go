package migrate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type rustSourceFile struct {
	relPath string
	src     string
}

// ScanRustMenus recursively scans <srcTauriDir>/src for *.rs files and extracts
// Tauri v2 menu builder definitions (SubmenuBuilder, MenuItemBuilder,
// PredefinedMenuItem, Menu::with_items, MenuBuilder).
func ScanRustMenus(srcTauriDir string, includeTests bool) ([]MigratedMenu, error) {
	files, _, err := readRustSourceFiles(srcTauriDir, includeTests)
	if err != nil {
		return nil, err
	}
	return scanRustMenusInFiles(files, includeTests), nil
}

// ParseRustMenus extracts Tauri v2 menu definitions from a single Rust source string.
func ParseRustMenus(relFile, src string) []MigratedMenu {
	return ParseRustMenusWithOptions(relFile, src, false)
}

// ParseRustMenusWithOptions extracts Tauri v2 menu definitions from a single Rust
// source string, optionally including #[cfg(test)] blocks.
func ParseRustMenusWithOptions(relFile, src string, includeTests bool) []MigratedMenu {
	return scanRustMenusInFiles([]rustSourceFile{{relPath: relFile, src: src}}, includeTests)
}

func readRustSourceFiles(srcTauriDir string, includeTests bool) ([]rustSourceFile, []string, error) {
	srcDir := filepath.Join(srcTauriDir, "src")
	info, err := os.Stat(srcDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, []string{fmt.Sprintf("Rust source directory not found at %s", srcDir)}, nil
		}
		return nil, nil, fmt.Errorf("stat rust src dir: %w", err)
	}
	if !info.IsDir() {
		return nil, nil, fmt.Errorf("expected directory at %s", srcDir)
	}

	var relFiles []string
	err = filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == "target" || strings.HasPrefix(d.Name(), ".") || (!includeTests && d.Name() == "tests") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".rs") {
			rel, relErr := filepath.Rel(srcTauriDir, p)
			if relErr != nil {
				return relErr
			}
			relSlash := filepath.ToSlash(rel)
			if !includeTests && isTestRustFile(relSlash) {
				return nil
			}
			relFiles = append(relFiles, relSlash)
		}
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("walk rust src dir: %w", err)
	}

	sort.Strings(relFiles)

	files := make([]rustSourceFile, 0, len(relFiles))
	var warnings []string
	for _, rel := range relFiles {
		fullPath := filepath.Join(srcTauriDir, filepath.FromSlash(rel))
		data, readErr := os.ReadFile(fullPath)
		if readErr != nil {
			warnings = append(warnings, fmt.Sprintf("failed to read %s: %v", rel, readErr))
			continue
		}
		files = append(files, rustSourceFile{
			relPath: rel,
			src:     string(data),
		})
	}
	return files, warnings, nil
}

type parsedMenuEntry struct {
	item      *MigratedMenuItem
	refVar    string
	inlineSub *parsedSubmenu
}

type parsedSubmenu struct {
	menu       MigratedMenu
	varName    string
	entries    []parsedMenuEntry
	nestedOnly bool
}

type menuScanState struct {
	itemVars      map[string]MigratedMenuItem
	submenuVars   map[string]*parsedSubmenu
	submenus      []*parsedSubmenu
	topMenuOrder  []parsedMenuEntry
	standalone    []MigratedMenuItem
	referencedVar map[string]bool
}

func scanRustMenusInFiles(files []rustSourceFile, includeTests bool) []MigratedMenu {
	state := &menuScanState{
		itemVars:      make(map[string]MigratedMenuItem),
		submenuVars:   make(map[string]*parsedSubmenu),
		referencedVar: make(map[string]bool),
	}

	for _, f := range files {
		cleaned := stripRustCommentsPreserveLines(f.src)
		if !includeTests {
			cleaned = stripCfgTestBlocksPreserveLines(cleaned)
		}
		scanMenuFile(f.relPath, cleaned, state)
	}

	return finalizeDiscoveredMenus(state)
}

func scanMenuFile(relFile, src string, state *menuScanState) {
	lines := buildLineOffsets(src)
	n := len(src)
	var pendingLetVar string
	letDepth := 0
	depth := 0

	i := 0
	for i < n {
		ch := src[i]
		if isSpace(ch) {
			i++
			continue
		}
		if ch == '"' || (ch == 'r' && isRawStringStart(src, i)) || (ch == 'b' && i+1 < n && (src[i+1] == '"' || (src[i+1] == 'r' && isRawStringStart(src, i+1)))) {
			nextI, _ := skipRustString(src, i)
			i = nextI
			continue
		}
		if ch == '\'' {
			if nextI, ok := skipCharLiteral(src, i); ok {
				i = nextI
				continue
			}
		}
		if ch == '{' || ch == '(' || ch == '[' {
			depth++
			i++
			continue
		}
		if ch == '}' || ch == ')' || ch == ']' {
			if depth > 0 {
				depth--
			}
			if pendingLetVar != "" && depth < letDepth {
				pendingLetVar = ""
			}
			i++
			continue
		}
		if ch == ';' {
			pendingLetVar = ""
			i++
			continue
		}

		if isIdentStart(ch) {
			word, wordEnd := readIdent(src, i)

			if word == "let" {
				if varName, eqPos, ok := parseLetBindingPrefix(src, wordEnd); ok {
					pendingLetVar = varName
					letDepth = depth
					i = eqPos + 1
					continue
				}
			}

			// Check for <type>::<method>(...)
			j := skipSpacesAndNewlines(src, wordEnd)
			if j+1 < n && src[j] == ':' && src[j+1] == ':' {
				methodStart := skipSpacesAndNewlines(src, j+2)
				if methodStart < n && isIdentStart(src[methodStart]) {
					methodName, methodEnd := readIdent(src, methodStart)
					callParen := skipSpacesAndNewlines(src, methodEnd)
					if callParen < n && src[callParen] == '(' {
						line := lineAtOffset(lines, i)
						switch word {
						case "SubmenuBuilder", "Submenu":
							if sub, endIdx, ok := parseSubmenuExpr(relFile, lines, src, i, word, methodName, callParen); ok {
								if pendingLetVar != "" {
									sub.varName = pendingLetVar
									state.submenuVars[pendingLetVar] = sub
									pendingLetVar = ""
								}
								state.submenus = append(state.submenus, sub)
								i = endIdx
								continue
							}
						case "MenuItemBuilder", "CheckMenuItemBuilder", "IconMenuItemBuilder", "MenuItem", "CheckMenuItem", "IconMenuItem":
							if item, endIdx, ok := parseMenuItemExpr(relFile, line, src, word, methodName, callParen); ok {
								if pendingLetVar != "" {
									state.itemVars[pendingLetVar] = item
									pendingLetVar = ""
								} else {
									state.standalone = append(state.standalone, item)
								}
								i = endIdx
								continue
							}
						case "PredefinedMenuItem":
							if item, endIdx, ok := parsePredefinedMenuItemExpr(relFile, line, src, methodName, callParen); ok {
								if pendingLetVar != "" {
									state.itemVars[pendingLetVar] = item
									pendingLetVar = ""
								}
								i = endIdx
								continue
							}
						case "Menu", "MenuBuilder":
							if entries, endIdx, ok := parseTopMenuExpr(relFile, lines, src, word, methodName, callParen, state); ok {
								pendingLetVar = ""
								state.topMenuOrder = append(state.topMenuOrder, entries...)
								i = endIdx
								continue
							}
						}
					}
				}
			}

			// Imperative append on an existing submenu variable: `file_menu.append(&item)` or `file_menu.append_items(&[...])`
			if sub, exists := state.submenuVars[word]; exists && j < n && src[j] == '.' {
				mStart := skipSpacesAndNewlines(src, j+1)
				if mStart < n && isIdentStart(src[mStart]) {
					mName, mEnd := readIdent(src, mStart)
					pIdx := skipSpacesAndNewlines(src, mEnd)
					if (mName == "append" || mName == "append_items") && pIdx < n && src[pIdx] == '(' {
						endParen, _ := matchBalanced(src, pIdx, '(', ')')
						argsRaw := src[pIdx+1 : endParen-1]
						entries := parseMenuArgList(relFile, lines, src, pIdx+1, argsRaw, mName == "append_items", state)
						sub.entries = append(sub.entries, entries...)
						i = endParen
						continue
					}
				}
			}

			i = wordEnd
			continue
		}

		i++
	}
}

func parseLetBindingPrefix(src string, afterLet int) (varName string, eqPos int, ok bool) {
	p := skipSpacesAndNewlines(src, afterLet)
	ident, nextP := readIdent(src, p)
	if ident == "" {
		return "", 0, false
	}
	if ident == "mut" {
		p = skipSpacesAndNewlines(src, nextP)
		ident, nextP = readIdent(src, p)
		if ident == "" {
			return "", 0, false
		}
	}
	// Allow optional type annotation `: Type` before `=`.
	p = skipSpacesAndNewlines(src, nextP)
	if p < len(src) && src[p] == ':' {
		p++
		depth := 0
		for p < len(src) {
			ch := src[p]
			if ch == '"' {
				p, _ = skipRustString(src, p)
				continue
			}
			if ch == '<' || ch == '(' || ch == '[' {
				depth++
			} else if ch == '>' || ch == ')' || ch == ']' {
				if depth > 0 {
					depth--
				}
			} else if depth == 0 && (ch == '=' || ch == ';') {
				break
			}
			p++
		}
	}
	p = skipSpacesAndNewlines(src, p)
	if p < len(src) && src[p] == '=' && (p+1 >= len(src) || src[p+1] != '=') {
		return ident, p, true
	}
	return "", 0, false
}

func parseSubmenuExpr(relFile string, lines []int, src string, startIdx int, kind, methodName string, callParen int) (*parsedSubmenu, int, bool) {
	endParen, _ := matchBalanced(src, callParen, '(', ')')
	argsRaw := src[callParen+1 : endParen-1]
	args := splitTopLevel(argsRaw, ',')
	line := lineAtOffset(lines, startIdx)

	sub := &parsedSubmenu{
		menu: MigratedMenu{
			SourceFile: relFile,
			Line:       line,
		},
	}

	switch {
	case kind == "SubmenuBuilder" && methodName == "new":
		if len(args) >= 2 {
			if title, ok := extractRustStringLiteral(args[1]); ok {
				sub.menu.Title = title
			}
		}
	case kind == "SubmenuBuilder" && methodName == "with_id":
		if len(args) >= 3 {
			if id, ok := extractRustStringLiteral(args[1]); ok {
				sub.menu.ID = id
			}
			if title, ok := extractRustStringLiteral(args[2]); ok {
				sub.menu.Title = title
			}
		}
	case kind == "Submenu" && methodName == "with_items":
		if len(args) >= 2 {
			if title, ok := extractRustStringLiteral(args[1]); ok {
				sub.menu.Title = title
			}
		}
		if len(args) >= 4 {
			sub.entries = append(sub.entries, parseSliceEntries(relFile, lines, args[3], line)...)
		}
	case kind == "Submenu" && methodName == "with_id_and_items":
		if len(args) >= 3 {
			if id, ok := extractRustStringLiteral(args[1]); ok {
				sub.menu.ID = id
			}
			if title, ok := extractRustStringLiteral(args[2]); ok {
				sub.menu.Title = title
			}
		}
		if len(args) >= 5 {
			sub.entries = append(sub.entries, parseSliceEntries(relFile, lines, args[4], line)...)
		}
	default:
		return nil, endParen, false
	}

	// Follow chained builder calls: .item(...), .items(&[...]), .text(...), .separator(), .quit(), .build()...
	cur := endParen
	cur = skipChainSuffixes(src, cur)
	for {
		dotPos := skipSpacesAndNewlines(src, cur)
		if dotPos >= len(src) || src[dotPos] != '.' {
			break
		}
		mStart := skipSpacesAndNewlines(src, dotPos+1)
		if mStart >= len(src) || !isIdentStart(src[mStart]) {
			break
		}
		mName, mEnd := readIdent(src, mStart)
		if mName == "await" {
			cur = skipChainSuffixes(src, mEnd)
			continue
		}
		pIdx := skipSpacesAndNewlines(src, mEnd)
		if pIdx >= len(src) || src[pIdx] != '(' {
			break
		}
		mParenEnd, _ := matchBalanced(src, pIdx, '(', ')')
		mArgsRaw := src[pIdx+1 : mParenEnd-1]
		mLine := lineAtOffset(lines, mStart)

		switch mName {
		case "item":
			if entry, ok := parseSingleMenuArg(relFile, lines, mArgsRaw, mLine); ok {
				sub.entries = append(sub.entries, entry)
			}
		case "items":
			sub.entries = append(sub.entries, parseSliceEntries(relFile, lines, mArgsRaw, mLine)...)
		case "text", "check":
			mArgs := splitTopLevel(mArgsRaw, ',')
			if len(mArgs) >= 2 {
				id, _ := extractRustStringLiteral(mArgs[0])
				label, _ := extractRustStringLiteral(mArgs[1])
				if label != "" || id != "" {
					sub.entries = append(sub.entries, parsedMenuEntry{
						item: &MigratedMenuItem{
							ID:         id,
							Label:      label,
							Kind:       "item",
							SourceFile: relFile,
							Line:       mLine,
						},
					})
				}
			}
		case "icon":
			mArgs := splitTopLevel(mArgsRaw, ',')
			if len(mArgs) >= 2 {
				id, _ := extractRustStringLiteral(mArgs[0])
				label, _ := extractRustStringLiteral(mArgs[1])
				if label != "" || id != "" {
					sub.entries = append(sub.entries, parsedMenuEntry{
						item: &MigratedMenuItem{
							ID:         id,
							Label:      label,
							Kind:       "item",
							SourceFile: relFile,
							Line:       mLine,
						},
					})
				}
			}
		case "separator":
			sub.entries = append(sub.entries, parsedMenuEntry{
				item: &MigratedMenuItem{
					Kind:       "separator",
					Predefined: "separator",
					SourceFile: relFile,
					Line:       mLine,
				},
			})
		case "id":
			if id, ok := extractRustStringLiteral(mArgsRaw); ok {
				sub.menu.ID = id
			}
		case "title", "label":
			if title, ok := extractRustStringLiteral(mArgsRaw); ok {
				sub.menu.Title = title
			}
		default:
			if item, ok := parseSubmenuPredefinedMethod(relFile, mLine, mName, mArgsRaw); ok {
				sub.entries = append(sub.entries, parsedMenuEntry{item: &item})
			}
		}

		cur = skipChainSuffixes(src, mParenEnd)
	}

	if sub.menu.Title == "" && sub.menu.ID == "" {
		return nil, cur, false
	}
	if sub.menu.Title == "" {
		sub.menu.Title = sub.menu.ID
	}
	return sub, cur, true
}

func parseMenuItemExpr(relFile string, line int, src, kind, methodName string, callParen int) (MigratedMenuItem, int, bool) {
	endParen, _ := matchBalanced(src, callParen, '(', ')')
	argsRaw := src[callParen+1 : endParen-1]
	args := splitTopLevel(argsRaw, ',')

	item := MigratedMenuItem{
		Kind:       "item",
		SourceFile: relFile,
		Line:       line,
	}

	isBuilder := strings.HasSuffix(kind, "Builder")
	switch {
	case isBuilder && methodName == "with_id":
		if len(args) >= 2 {
			item.ID, _ = extractRustStringLiteral(args[0])
			item.Label, _ = extractRustStringLiteral(args[1])
		}
	case isBuilder && methodName == "new":
		if len(args) >= 1 {
			item.Label, _ = extractRustStringLiteral(args[0])
		}
	case !isBuilder && methodName == "with_id":
		// MenuItem::with_id(manager, id, text, enabled, accelerator)
		if len(args) >= 3 {
			item.ID, _ = extractRustStringLiteral(args[1])
			item.Label, _ = extractRustStringLiteral(args[2])
		}
		if len(args) >= 5 {
			item.Accelerator, _ = extractRustOptStringLiteral(args[4])
		}
	case !isBuilder && methodName == "new":
		// MenuItem::new(manager, text, enabled, accelerator)
		if len(args) >= 2 {
			item.Label, _ = extractRustStringLiteral(args[1])
		}
		if len(args) >= 4 {
			item.Accelerator, _ = extractRustOptStringLiteral(args[3])
		}
	default:
		return MigratedMenuItem{}, endParen, false
	}

	// Follow chained methods such as .accelerator("CmdOrCtrl+S"), .id(...), .text(...), .build(app)?
	cur := skipChainSuffixes(src, endParen)
	for {
		dotPos := skipSpacesAndNewlines(src, cur)
		if dotPos >= len(src) || src[dotPos] != '.' {
			break
		}
		mStart := skipSpacesAndNewlines(src, dotPos+1)
		if mStart >= len(src) || !isIdentStart(src[mStart]) {
			break
		}
		mName, mEnd := readIdent(src, mStart)
		if mName == "await" {
			cur = skipChainSuffixes(src, mEnd)
			continue
		}
		pIdx := skipSpacesAndNewlines(src, mEnd)
		if pIdx >= len(src) || src[pIdx] != '(' {
			break
		}
		mParenEnd, _ := matchBalanced(src, pIdx, '(', ')')
		mArgsRaw := src[pIdx+1 : mParenEnd-1]

		switch mName {
		case "accelerator":
			if acc, ok := extractRustOptStringLiteral(mArgsRaw); ok {
				item.Accelerator = acc
			}
		case "id":
			if id, ok := extractRustStringLiteral(mArgsRaw); ok {
				item.ID = id
			}
		case "text":
			if label, ok := extractRustStringLiteral(mArgsRaw); ok {
				item.Label = label
			}
		}

		cur = skipChainSuffixes(src, mParenEnd)
	}

	if item.Label == "" && item.ID == "" {
		return MigratedMenuItem{}, cur, false
	}
	return item, cur, true
}

func parsePredefinedMenuItemExpr(relFile string, line int, src, methodName string, callParen int) (MigratedMenuItem, int, bool) {
	endParen, _ := matchBalanced(src, callParen, '(', ')')
	argsRaw := src[callParen+1 : endParen-1]
	args := splitTopLevel(argsRaw, ',')
	cur := skipChainSuffixes(src, endParen)

	if methodName == "separator" {
		return MigratedMenuItem{
			Kind:       "separator",
			Predefined: "separator",
			SourceFile: relFile,
			Line:       line,
		}, cur, true
	}

	if !isKnownPredefinedMethod(methodName) {
		return MigratedMenuItem{}, cur, false
	}

	label := ""
	if len(args) >= 2 {
		label, _ = extractRustOptStringLiteral(args[1])
	}
	if label == "" {
		label = predefinedDefaultLabel(methodName)
	}

	return MigratedMenuItem{
		Kind:       "predefined",
		Predefined: methodName,
		Label:      label,
		SourceFile: relFile,
		Line:       line,
	}, cur, true
}

func parseTopMenuExpr(relFile string, lines []int, src, kind, methodName string, callParen int, state *menuScanState) ([]parsedMenuEntry, int, bool) {
	endParen, _ := matchBalanced(src, callParen, '(', ')')
	argsRaw := src[callParen+1 : endParen-1]
	args := splitTopLevel(argsRaw, ',')
	line := lineAtOffset(lines, callParen)

	var entries []parsedMenuEntry
	if kind == "Menu" && methodName == "with_items" {
		if len(args) >= 2 {
			entries = append(entries, parseSliceEntriesWithSubmenus(relFile, lines, args[1], line, state)...)
		}
		return entries, skipChainSuffixes(src, endParen), true
	}
	if kind != "MenuBuilder" || methodName != "new" {
		return nil, endParen, false
	}

	cur := skipChainSuffixes(src, endParen)
	for {
		dotPos := skipSpacesAndNewlines(src, cur)
		if dotPos >= len(src) || src[dotPos] != '.' {
			break
		}
		mStart := skipSpacesAndNewlines(src, dotPos+1)
		if mStart >= len(src) || !isIdentStart(src[mStart]) {
			break
		}
		mName, mEnd := readIdent(src, mStart)
		if mName == "await" {
			cur = skipChainSuffixes(src, mEnd)
			continue
		}
		pIdx := skipSpacesAndNewlines(src, mEnd)
		if pIdx >= len(src) || src[pIdx] != '(' {
			break
		}
		mParenEnd, _ := matchBalanced(src, pIdx, '(', ')')
		mArgsRaw := src[pIdx+1 : mParenEnd-1]
		mLine := lineAtOffset(lines, mStart)

		switch mName {
		case "item":
			entries = append(entries, parseSliceEntriesWithSubmenus(relFile, lines, mArgsRaw, mLine, state)...)
		case "items":
			entries = append(entries, parseSliceEntriesWithSubmenus(relFile, lines, mArgsRaw, mLine, state)...)
		}
		cur = skipChainSuffixes(src, mParenEnd)
	}
	return entries, cur, true
}

func parseMenuArgList(relFile string, lines []int, _ string, _ int, raw string, isSlice bool, state *menuScanState) []parsedMenuEntry {
	_ = state
	if isSlice {
		return parseSliceEntries(relFile, lines, raw, 0)
	}
	if entry, ok := parseSingleMenuArg(relFile, lines, raw, 0); ok {
		return []parsedMenuEntry{entry}
	}
	return nil
}

func parseSliceEntries(relFile string, lines []int, expr string, fallbackLine int) []parsedMenuEntry {
	inner := unwrapSliceExpr(expr)
	parts := splitTopLevel(inner, ',')
	var out []parsedMenuEntry
	for _, p := range parts {
		if entry, ok := parseSingleMenuArg(relFile, lines, p, fallbackLine); ok {
			out = append(out, entry)
		}
	}
	return out
}

func parseSliceEntriesWithSubmenus(relFile string, lines []int, expr string, fallbackLine int, state *menuScanState) []parsedMenuEntry {
	inner := unwrapSliceExpr(expr)
	parts := splitTopLevel(inner, ',')
	var out []parsedMenuEntry
	for _, p := range parts {
		entry, ok := parseSingleMenuArg(relFile, lines, p, fallbackLine)
		if !ok {
			continue
		}
		if entry.inlineSub != nil {
			state.submenus = append(state.submenus, entry.inlineSub)
			out = append(out, parsedMenuEntry{inlineSub: entry.inlineSub})
			continue
		}
		out = append(out, entry)
	}
	return out
}

func unwrapSliceExpr(expr string) string {
	trimmed := strings.TrimSpace(expr)
	trimmed = strings.TrimPrefix(trimmed, "&")
	trimmed = strings.TrimSpace(trimmed)
	if strings.HasPrefix(trimmed, "vec!") {
		trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "vec!"))
	}
	if len(trimmed) >= 2 && trimmed[0] == '[' && trimmed[len(trimmed)-1] == ']' {
		return trimmed[1 : len(trimmed)-1]
	}
	if len(trimmed) >= 2 && trimmed[0] == '(' && trimmed[len(trimmed)-1] == ')' {
		return trimmed[1 : len(trimmed)-1]
	}
	return trimmed
}

func parseSingleMenuArg(relFile string, lines []int, raw string, fallbackLine int) (parsedMenuEntry, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return parsedMenuEntry{}, false
	}

	// Check for inline builder expressions inside the argument.
	if idx, kind, method, parenPos, ok := findInlineBuilderCall(trimmed, "SubmenuBuilder", "Submenu"); ok {
		if sub, _, parsedOK := parseSubmenuExpr(relFile, buildLineOffsets(trimmed), trimmed, idx, kind, method, parenPos); parsedOK {
			sub.menu.Line = fallbackLine
			sub.nestedOnly = true
			return parsedMenuEntry{inlineSub: sub}, true
		}
	}
	if _, kind, method, parenPos, ok := findInlineBuilderCall(trimmed, "MenuItemBuilder", "CheckMenuItemBuilder", "IconMenuItemBuilder", "MenuItem", "CheckMenuItem", "IconMenuItem"); ok {
		if item, _, parsedOK := parseMenuItemExpr(relFile, fallbackLine, trimmed, kind, method, parenPos); parsedOK {
			return parsedMenuEntry{item: &item}, true
		}
	}
	if _, _, method, parenPos, ok := findInlineBuilderCall(trimmed, "PredefinedMenuItem"); ok {
		if item, _, parsedOK := parsePredefinedMenuItemExpr(relFile, fallbackLine, trimmed, method, parenPos); parsedOK {
			return parsedMenuEntry{item: &item}, true
		}
	}

	// Otherwise extract variable reference such as `&save_item` or `save_item.clone()`.
	ref := strings.TrimSpace(strings.TrimPrefix(trimmed, "&"))
	if ref == "" {
		return parsedMenuEntry{}, false
	}
	if ident, _ := readIdent(ref, 0); ident != "" {
		return parsedMenuEntry{refVar: ident}, true
	}
	_ = lines
	return parsedMenuEntry{}, false
}

func findInlineBuilderCall(expr string, targets ...string) (idx int, kind string, method string, parenPos int, ok bool) {
	targetSet := make(map[string]bool, len(targets))
	for _, t := range targets {
		targetSet[t] = true
	}

	n := len(expr)
	for i := 0; i < n; {
		ch := expr[i]
		if ch == '"' || (ch == 'r' && isRawStringStart(expr, i)) {
			nextI, _ := skipRustString(expr, i)
			i = nextI
			continue
		}
		if isIdentStart(ch) {
			word, wordEnd := readIdent(expr, i)
			j := skipSpacesAndNewlines(expr, wordEnd)
			if targetSet[word] && j+1 < n && expr[j] == ':' && expr[j+1] == ':' {
				mStart := skipSpacesAndNewlines(expr, j+2)
				if mStart < n && isIdentStart(expr[mStart]) {
					mName, mEnd := readIdent(expr, mStart)
					pIdx := skipSpacesAndNewlines(expr, mEnd)
					if pIdx < n && expr[pIdx] == '(' {
						return i, word, mName, pIdx, true
					}
				}
			}
			i = wordEnd
			continue
		}
		i++
	}
	return 0, "", "", 0, false
}

func parseSubmenuPredefinedMethod(relFile string, line int, method, argsRaw string) (MigratedMenuItem, bool) {
	base := method
	withText := false
	if strings.HasSuffix(method, "_with_text") {
		base = strings.TrimSuffix(method, "_with_text")
		withText = true
	}
	if !isKnownPredefinedMethod(base) {
		return MigratedMenuItem{}, false
	}
	label := ""
	if withText {
		args := splitTopLevel(argsRaw, ',')
		if len(args) >= 1 {
			label, _ = extractRustStringLiteral(args[0])
		}
	}
	if label == "" {
		label = predefinedDefaultLabel(base)
	}
	return MigratedMenuItem{
		Kind:       "predefined",
		Predefined: base,
		Label:      label,
		SourceFile: relFile,
		Line:       line,
	}, true
}

func isKnownPredefinedMethod(method string) bool {
	switch method {
	case "about", "services", "hide", "hide_others", "show_all",
		"quit", "close_window", "minimize", "maximize", "fullscreen",
		"undo", "redo", "cut", "copy", "paste", "select_all":
		return true
	default:
		return false
	}
}

func predefinedDefaultLabel(method string) string {
	switch method {
	case "about":
		return "About"
	case "services":
		return "Services"
	case "hide":
		return "Hide"
	case "hide_others":
		return "Hide Others"
	case "show_all":
		return "Show All"
	case "quit":
		return "Quit"
	case "close_window":
		return "Close Window"
	case "minimize":
		return "Minimize"
	case "maximize":
		return "Maximize"
	case "fullscreen":
		return "Fullscreen"
	case "undo":
		return "Undo"
	case "redo":
		return "Redo"
	case "cut":
		return "Cut"
	case "copy":
		return "Copy"
	case "paste":
		return "Paste"
	case "select_all":
		return "Select All"
	default:
		return method
	}
}

func finalizeDiscoveredMenus(state *menuScanState) []MigratedMenu {
	resolveSubmenu := func(sub *parsedSubmenu) MigratedMenu {
		resolved := sub.menu
		resolved.Items = make([]MigratedMenuItem, 0, len(sub.entries))
		for _, entry := range sub.entries {
			switch {
			case entry.item != nil:
				resolved.Items = append(resolved.Items, *entry.item)
			case entry.inlineSub != nil:
				resolved.Items = append(resolved.Items, MigratedMenuItem{
					ID:         entry.inlineSub.menu.ID,
					Label:      entry.inlineSub.menu.Title,
					Kind:       "submenu",
					SourceFile: entry.inlineSub.menu.SourceFile,
					Line:       entry.inlineSub.menu.Line,
				})
			case entry.refVar != "":
				state.referencedVar[entry.refVar] = true
				if item, ok := state.itemVars[entry.refVar]; ok {
					resolved.Items = append(resolved.Items, item)
				} else if nestedSub, ok := state.submenuVars[entry.refVar]; ok {
					nestedSub.nestedOnly = true
					resolved.Items = append(resolved.Items, MigratedMenuItem{
						ID:         nestedSub.menu.ID,
						Label:      nestedSub.menu.Title,
						Kind:       "submenu",
						SourceFile: nestedSub.menu.SourceFile,
						Line:       nestedSub.menu.Line,
					})
				}
			}
		}
		return resolved
	}

	// Mark nested submenus first so they are not emitted as top-level menus.
	for _, sub := range state.submenus {
		for _, entry := range sub.entries {
			if entry.refVar != "" {
				if nestedSub, ok := state.submenuVars[entry.refVar]; ok {
					nestedSub.nestedOnly = true
				}
			}
		}
	}

	var out []MigratedMenu
	emitted := make(map[*parsedSubmenu]bool)
	var directTopItems []MigratedMenuItem

	// Preserve explicit Menu::with_items / MenuBuilder order when present.
	for _, topEntry := range state.topMenuOrder {
		switch {
		case topEntry.inlineSub != nil:
			if !emitted[topEntry.inlineSub] {
				emitted[topEntry.inlineSub] = true
				out = append(out, resolveSubmenu(topEntry.inlineSub))
			}
		case topEntry.item != nil:
			directTopItems = append(directTopItems, *topEntry.item)
		case topEntry.refVar != "":
			state.referencedVar[topEntry.refVar] = true
			if sub, ok := state.submenuVars[topEntry.refVar]; ok {
				if !emitted[sub] {
					emitted[sub] = true
					out = append(out, resolveSubmenu(sub))
				}
			} else if item, ok := state.itemVars[topEntry.refVar]; ok {
				directTopItems = append(directTopItems, item)
			}
		}
	}

	for _, sub := range state.submenus {
		if emitted[sub] || sub.nestedOnly {
			continue
		}
		emitted[sub] = true
		out = append(out, resolveSubmenu(sub))
	}

	if len(directTopItems) > 0 {
		out = append(out, MigratedMenu{
			Title: "Menu",
			Items: directTopItems,
		})
	} else if len(out) == 0 && len(state.standalone) > 0 {
		out = append(out, MigratedMenu{
			Title: "Menu",
			Items: append([]MigratedMenuItem(nil), state.standalone...),
		})
	}

	return out
}

func skipChainSuffixes(src string, pos int) int {
	cur := pos
	for cur < len(src) {
		next := skipSpacesAndNewlines(src, cur)
		if next < len(src) && src[next] == '?' {
			cur = next + 1
			continue
		}
		return cur
	}
	return cur
}

func skipSpacesAndNewlines(src string, pos int) int {
	for pos < len(src) && isSpace(src[pos]) {
		pos++
	}
	return pos
}

func extractRustOptStringLiteral(expr string) (string, bool) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" || trimmed == "None" || strings.HasPrefix(trimmed, "None::") {
		return "", false
	}
	if strings.HasPrefix(trimmed, "Some(") && strings.HasSuffix(trimmed, ")") {
		inner := strings.TrimSpace(trimmed[len("Some(") : len(trimmed)-1])
		return extractRustStringLiteral(inner)
	}
	return extractRustStringLiteral(trimmed)
}

func extractRustStringLiteral(expr string) (string, bool) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return "", false
	}
	if strings.HasPrefix(trimmed, "String::from(") && strings.HasSuffix(trimmed, ")") {
		trimmed = strings.TrimSpace(trimmed[len("String::from(") : len(trimmed)-1])
	}
	for _, suffix := range []string{".to_string()", ".to_owned()", ".into()"} {
		if strings.HasSuffix(trimmed, suffix) {
			trimmed = strings.TrimSpace(strings.TrimSuffix(trimmed, suffix))
		}
	}
	trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "&"))

	if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		if unquoted, err := strconv.Unquote(trimmed); err == nil {
			return unquoted, true
		}
		return trimmed[1 : len(trimmed)-1], true
	}

	// Handle Rust raw strings: r"...", r#"..."#, r##"..."##
	if len(trimmed) >= 3 && trimmed[0] == 'r' {
		hashes := 0
		k := 1
		for k < len(trimmed) && trimmed[k] == '#' {
			hashes++
			k++
		}
		if k < len(trimmed) && trimmed[k] == '"' {
			closing := `"` + strings.Repeat("#", hashes)
			if strings.HasSuffix(trimmed[k+1:], closing) {
				return trimmed[k+1 : len(trimmed)-len(closing)], true
			}
		}
	}

	return "", false
}

func buildLineOffsets(src string) []int {
	lines := []int{0}
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			lines = append(lines, i+1)
		}
	}
	return lines
}

func lineAtOffset(lines []int, pos int) int {
	idx := sort.Search(len(lines), func(i int) bool {
		return lines[i] > pos
	})
	if idx <= 0 {
		return 1
	}
	return idx
}

func stripCfgTestBlocksPreserveLines(cleaned string) string {
	buf := []byte(cleaned)
	var pendingAttrs []struct {
		content string
		start   int
	}
	i := 0
	n := len(cleaned)
	for i < n {
		ch := cleaned[i]
		if isSpace(ch) {
			i++
			continue
		}
		if ch == '"' || (ch == 'r' && isRawStringStart(cleaned, i)) || (ch == 'b' && i+1 < n && (cleaned[i+1] == '"' || (cleaned[i+1] == 'r' && isRawStringStart(cleaned, i+1)))) {
			nextI, _ := skipRustString(cleaned, i)
			i = nextI
			pendingAttrs = nil
			continue
		}
		if ch == '#' {
			if i+1 < n && cleaned[i+1] == '!' && i+2 < n && cleaned[i+2] == '[' {
				endIdx, _ := matchBalanced(cleaned, i+2, '[', ']')
				i = endIdx
				pendingAttrs = nil
				continue
			}
			if i+1 < n && cleaned[i+1] == '[' {
				endIdx, _ := matchBalanced(cleaned, i+1, '[', ']')
				pendingAttrs = append(pendingAttrs, struct {
					content string
					start   int
				}{
					content: strings.TrimSpace(cleaned[i+2 : endIdx-1]),
					start:   i,
				})
				i = endIdx
				continue
			}
			i++
			pendingAttrs = nil
			continue
		}
		if isIdentStart(ch) {
			word, wordEnd := readIdent(cleaned, i)
			if word == "pub" {
				i = wordEnd
				j := skipSpacesNoNewline(cleaned, i)
				if j < n && cleaned[j] == '(' {
					endParen, _ := matchBalanced(cleaned, j, '(', ')')
					i = endParen
				}
				continue
			}
			if word == "async" || word == "unsafe" {
				i = wordEnd
				continue
			}

			isTestAttr := false
			attrStart := i
			for _, a := range pendingAttrs {
				if reCfgTest.MatchString(strings.TrimSpace(a.content)) {
					isTestAttr = true
					attrStart = pendingAttrs[0].start
					break
				}
			}
			if isTestAttr {
				var endIdx int
				if word == "use" || word == "type" || word == "static" {
					endIdx, _ = skipRustSemicolonItem(cleaned, wordEnd)
				} else {
					endIdx, _ = skipRustBraceOrSemiItem(cleaned, wordEnd)
				}
				for k := attrStart; k < endIdx && k < len(buf); k++ {
					if buf[k] != '\n' {
						buf[k] = ' '
					}
				}
				i = endIdx
				pendingAttrs = nil
				continue
			}

			pendingAttrs = nil
			i = wordEnd
			continue
		}
		pendingAttrs = nil
		i++
	}
	return string(buf)
}
