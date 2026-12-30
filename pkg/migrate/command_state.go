package migrate

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Follow use declarations and aliases before deciding which value a
// command needs. The lifetime belongs to the borrow, not to the type.
func (idx *moduleTypes) commandStateType(m *rustModule, expr string) string {
	return idx.resolveManagedType(m, stripRustRefAndLifetime(expr), true, map[*moduleAlias]bool{})
}

func (idx *moduleTypes) resolveManagedType(m *rustModule, expr string, outer bool, seen map[*moduleAlias]bool) string {
	base, inner, generic := strings.Cut(expr, "<")
	base = strings.TrimSpace(base)
	var args []string
	if generic {
		for _, s := range splitTopLevel(strings.TrimSuffix(inner, ">"), ',') {
			if s = strings.TrimSpace(s); s != "" && !strings.HasPrefix(s, "'") {
				args = append(args, s)
			}
		}
	}
	if a := idx.aliases.lookup(m, base); a != nil && !seen[a] && len(args) == len(a.parameters) && ((outer && (a.kind == "State" || isScopeKind(a.kind))) || (!outer && a.kind == "")) {
		seen[a] = true
		defer delete(seen, a)
		values := map[string]string{}
		for i, param := range a.parameters {
			values[param.name] = idx.resolveManagedType(m, args[i], false, seen)
		}
		return idx.resolveManagedType(a.scope, substituteParams(a.RustTarget, values), outer, seen)
	}
	if outer {
		if len(args) != 1 {
			return ""
		}
		return idx.resolveManagedType(m, args[0], false, seen)
	}
	path := m.pluginPath(base)
	if !generic && path == "tauri_plugin_cli::Matches" && idx.lookup(m, base) == nil && idx.enums.lookup(m, base) == nil {
		return path
	}
	if !generic && (path == "tauri::Env" || path == "tauri::utils::Env" || path == "tauri_utils::Env") && idx.lookup(m, base) == nil && idx.enums.lookup(m, base) == nil {
		return "tauri::Env"
	}
	if len(args) == 1 && standardOption(m, path) && idx.lookup(m, base) == nil && idx.enums.lookup(m, base) == nil {
		return rustOption + "<" + idx.resolveManagedType(m, args[0], false, seen) + ">"
	}
	if len(args) == 2 && standardHashMap(path) {
		key := idx.resolveManagedType(m, args[0], false, seen)
		value := idx.resolveManagedType(m, args[1], false, seen)
		return rustHashMap + "<" + key + "," + value + ">"
	}
	if len(args) == 1 && standardVector(path) && idx.lookup(m, base) == nil {
		return "std::vec::Vec<" + idx.resolveManagedType(m, args[0], false, seen) + ">"
	}
	if len(args) == 1 && stateWrapper(path) != "" {
		return path + "<" + idx.resolveManagedType(m, args[0], false, seen) + ">"
	}
	return idx.expression(m, expr, nil)
}

// Tauri re-exports the Tokio locks. Match either spelling to the same
// registration while keeping std locks with the same payload distinct.
func stateWrapper(path string) string {
	switch strings.TrimPrefix(path, "::") {
	case "std::sync::Mutex":
		return "Mutex"
	case "std::sync::RwLock":
		return "RwLock"
	case "std::sync::Arc", "alloc::sync::Arc":
		return "Arc"
	case "tauri::async_runtime::Mutex", "tokio::sync::Mutex":
		return "AsyncMutex"
	case "tauri::async_runtime::RwLock", "tokio::sync::RwLock":
		return "AsyncRwLock"
	}
	return ""
}

func stateConstructor(path string) string {
	if base, ok := strings.CutSuffix(path, "::new"); ok {
		return stateWrapper(base)
	}
	if base, ok := strings.CutSuffix(path, "::const_new"); ok {
		switch wrapper := stateWrapper(base); wrapper {
		case "AsyncMutex", "AsyncRwLock":
			return wrapper
		}
	}
	return ""
}

func wrapState(wrapper, inner, value string) (string, string) {
	typ := "tauricmd." + wrapper + "[" + inner + "]"
	if wrapper == "Arc" {
		return typ, "tauricmd.NewArc(" + value + ")"
	}
	return typ, typ + "{Value:" + value + "}"
}

// A different concrete Rust type must always get a different registration,
// even when it has no Serde representation or two types map to Go's any.
type managedType struct{ name, rust string }

func managedScalar(s string) string {
	if strings.ReplaceAll(s, " ", "") == "&'staticstr" {
		return "tauricmd.StaticStr"
	}
	switch s {
	case "i8", "i16", "i32", "i64":
		return "int" + s[1:]
	case "u8", "u16", "u32", "u64":
		return "uint" + s[1:]
	case "isize":
		return "int"
	case "usize":
		return "uint"
	case "f32", "f64":
		return "float" + s[1:]
	case "bool":
		return "bool"
	case "String", "std::string::String":
		return "string"
	}
	return ""
}

func bindCommandStates(cmds []RustCommand, declared map[string]bool, structs []RustStruct, enums []RustEnum) ([]managedType, []string) {
	concrete := map[string]bool{}
	for _, s := range structs {
		concrete[s.Name] = true
	}
	for _, e := range enums {
		concrete[e.Name] = true
	}
	var generated []managedType
	var warnings []string
	assigned := map[string]string{}
	var resolve func(string) string
	resolve = func(rust string) string {
		if name := assigned[rust]; name != "" {
			return name
		}
		if rust == "tauri_plugin_cli::Matches" {
			return "tauriplugin.Arguments"
		}
		if rust == "tauri::Env" {
			return "tauricmd.Env"
		}
		if t := managedScalar(rust); t != "" {
			return t
		}
		if concrete[rust] {
			return rust
		}
		if inner, ok := unwrapGenericType(rust, rustOption); ok {
			return "*" + resolve(inner)
		}
		if inner, ok := unwrapGenericType(rust, rustHashMap); ok {
			parts := menuArgs(inner)
			if len(parts) == 2 {
				if key := managedScalar(parts[0]); stateLiteralType(key) {
					return "map[" + key + "]" + resolve(parts[1])
				}
			}
		}
		if inner, ok := unwrapGenericType(rust, "std::vec::Vec"); ok {
			return managedSliceType(resolve(inner))
		}
		if base, _, generic := strings.Cut(rust, "<"); generic {
			if wrapper := stateWrapper(base); wrapper != "" {
				if inner, ok := unwrapGenericType(rust, base); ok {
					return "tauricmd." + wrapper + "[" + resolve(inner) + "]"
				}
			}
		}
		stem := sanitizeGoIdent("Managed"+rustIdentToGoPascal(rust), "ManagedState")
		name := stem
		for i := 2; declared[name]; i++ {
			name = stem + strconv.Itoa(i)
		}
		declared[name] = true
		assigned[rust] = name
		generated = append(generated, managedType{name, rust})
		warnings = append(warnings, fmt.Sprintf("port application state %s to the generated %s type and register its value with gourirt.WithState", rust, name))
		return name
	}
	for i := range cmds {
		used := map[string]int{}
		for j := range cmds[i].InjectedParams {
			p := &cmds[i].InjectedParams[j]
			if isScopeKind(p.injectedKind) {
				p.GoName = uniqueGoIdent("scope"+p.GoName, used)
				name := p.bindingExpr
				switch {
				case concrete[name]:
					p.GoType = name
				case name == "std::vec::Vec<u8>":
					p.GoType = "tauricmd.Bytes"
				case managedScalar(name) != "":
					p.GoType = managedScalar(name)
				default:
					p.GoType = "any"
					if name != "Value" && name != "serde_json::Value" {
						warnings = append(warnings, fmt.Sprintf("command %s: port the custom scope object %s before using the permission entries", cmds[i].Name, p.RustType))
					}
				}
				continue
			}
			if p.injectedKind != "State" {
				continue
			}
			rust := p.bindingExpr
			if rust == "" {
				rust = p.RustType
			}
			p.GoType = resolve(rust)
			p.GoName = uniqueGoIdent("state"+p.GoName, used)
		}
	}
	return generated, warnings
}

func isScopeKind(kind string) bool { return kind == "CommandScope" || kind == "GlobalScope" }

func (p RustParam) backendType() string {
	if p.injectedKind == "State" {
		return "tauricmd.State[" + p.GoType + "]"
	}
	if isScopeKind(p.injectedKind) {
		return "tauricmd.Scope[" + p.GoType + "]"
	}
	return ""
}

// Generated signature checks refer to return types and injected backend
// types directly. Ordinary arguments are fields on the generated Args type.
func commandSignaturesUse(commands []RustCommand, qualifier string) bool {
	for _, c := range commands {
		if strings.Contains(c.GoReturn, qualifier) {
			return true
		}
		for _, p := range c.InjectedParams {
			if strings.Contains(p.backendType(), qualifier) {
				return true
			}
		}
	}
	return false
}

func (c RustCommand) hasBackendArgs() bool {
	for _, p := range c.InjectedParams {
		if p.backendType() != "" {
			return true
		}
	}
	return false
}

func (c RustCommand) diagnosticName() string {
	if c.RenameLiteral != "" {
		return c.RenameLiteral
	}
	return c.localName()
}

// Keep the order of State, WebviewWindow and payload arguments. Each
// extraction can fail and Tauri rejects with the first error.
func (c RustCommand) emitInjected(buf *bytes.Buffer, before int) {
	for _, p := range c.InjectedParams {
		if p.beforeArg != before {
			continue
		}
		switch p.injectedKind {
		case "State":
			fmt.Fprintf(buf, "%s,err:=tauricmd.StateFromContext[%s](ctx,%q,%q)\nif err!=nil{return nil,err}\n", p.GoName, p.GoType, p.JSONName, c.diagnosticName())
		case "CommandScope":
			fmt.Fprintf(buf, "%s,err:=tauricmd.CommandScopeFromContext[%s](ctx)\nif err!=nil{return nil,err}\n", p.GoName, p.GoType)
		case "GlobalScope":
			// The command macro uses the defining crate. An inline plugin
			// belongs to the app even when called with a plugin prefix.
			fmt.Fprintf(buf, "%s,err:=tauricmd.GlobalScopeFromContext[%s](ctx,%q)\nif err!=nil{return nil,err}\n", p.GoName, p.GoType, c.scopePlugin)
		case "WebviewWindow":
			buf.WriteString("if err:=tauricmd.RequireWebviewWindow(ctx);err!=nil{return nil,err}\n")
		}
	}
}

var (
	manageCall    = regexp.MustCompile(`\.\s*manage\s*\(`)
	managedNumber = regexp.MustCompile(`^(-?)([0-9][0-9_]*)([iu](?:8|16|32|64|size))?$`)
)

// Infer only closed, typed values. An unsuffixed integer in Builder::manage
// uses Rust's i32 fallback, regardless of the types requested by commands.
func (b *pluginBuilder) managedValue(expr string) (typ, value string) {
	expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ","))
	if literal, ok := decodeRustString(expr); ok {
		return "tauricmd.StaticStr", "tauricmd.StaticStr(" + strconv.Quote(literal) + ")"
	}
	if expr == "true" || expr == "false" {
		return "bool", expr
	}
	if m := managedNumber.FindStringSubmatch(expr); m != nil {
		rust := m[3]
		if rust == "" {
			rust = "i32"
		}
		typ = managedScalar(rust)
		width := 32
		if !strings.HasSuffix(rust, "size") {
			width, _ = strconv.Atoi(rust[1:])
		}
		digits := m[1] + strings.ReplaceAll(m[2], "_", "")
		if rust[0] == 'i' {
			n, err := strconv.ParseInt(digits, 10, width)
			if err == nil {
				return typ, typ + "(" + strconv.FormatInt(n, 10) + ")"
			}
		} else {
			n, err := strconv.ParseUint(digits, 10, width)
			if err == nil {
				return typ, typ + "(" + strconv.FormatUint(n, 10) + ")"
			}
		}
		return "", ""
	}
	if typ, v := b.managedOption(expr, b.scope, ""); typ != "" {
		return typ, v
	}
	if name, arg, ok := b.call(expr); ok {
		path, annotation := stateTypeArgument(name)
		if wrapper := stateConstructor(path); wrapper != "" {
			var inner, v string
			if annotation != "" {
				inner, v = b.stateField(b.scope, annotation, arg)
			} else {
				inner, v = b.managedValue(arg)
			}
			if inner == "" {
				return "", ""
			}
			return wrapState(wrapper, inner, v)
		}
		switch name {
		case "String::from", "std::string::String::from":
			if literal := b.label(arg); literal != "" {
				return "string", literal
			}
		case "String::new", "std::string::String::new":
			if arg == "" {
				return "string", `""`
			}
		}
	}
	if strings.HasSuffix(expr, ".to_owned()") || strings.HasSuffix(expr, ".to_string()") {
		if literal := b.label(expr); literal != "" {
			return "string", literal
		}
	}
	if typ, value := b.managedVector(expr, ""); typ != "" {
		return typ, value
	}
	if typ, value := b.managedMap(expr, "", ""); typ != "" {
		return typ, value
	}
	return b.managedRecord(expr)
}

// Only a known Arc binding can turn a Rust clone into a shared Go
// handle. Keep the allocation at the declaration, including inside an
// optional window branch, so every registration sees the same lock.
func (p *setupParser) arcReference(expr string) string {
	expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ","))
	if value := p.arcVars[expr]; value != "" {
		return value
	}
	var name string
	if m := setupClone.FindStringSubmatch(expr); m != nil {
		name = m[1]
	} else if path, arg, ok := p.call(expr); ok && (path == "std::sync::Arc::clone" || path == "alloc::sync::Arc::clone") && strings.HasPrefix(arg, "&") {
		name = strings.TrimSpace(arg[1:])
	}
	if value := p.arcVars[name]; value != "" {
		return value + ".Clone()"
	}
	return ""
}

func (p *setupParser) arcBinding(expr string) string {
	if v := p.arcReference(expr); v != "" {
		return v
	}
	if path, _, ok := p.call(expr); ok && (path == "std::sync::Arc::new" || path == "alloc::sync::Arc::new") {
		_, v := p.managedValue(expr)
		return v
	}
	return ""
}

// The builder and its setup closure can share an Arc from main or run.
// Only follow closed initializers and copies. An arbitrary use of a handle
// before registration could change its contents or shadow the binding.
var arcWord = regexp.MustCompile(`[a-zA-Z_]\w*`)

func (b *pluginBuilder) entryArcs(prefix string) (map[string]string, string) {
	masked := maskRustLiterals(prefix)
	start := setupEntry.FindStringIndex(masked)
	if start == nil {
		return nil, ""
	}
	p := setupParser{pluginBuilder: b, arcVars: map[string]string{}}
	var init strings.Builder
	for pos := start[1]; pos < len(masked); {
		kind, _ := readIdent(masked, pos)
		if kind != "let" && kind != "use" {
			break
		}
		stop := setupTerminator(masked[pos:])
		if stop < 0 {
			break
		}
		stmt, plain := prefix[pos:pos+stop], masked[pos:pos+stop]
		pos = skipSpacesAndNewlines(masked, pos+stop+1)
		if kind == "use" {
			continue
		}
		decl := setupLet.FindStringSubmatch(stmt)
		if decl != nil && decl[1] != "_" && strings.Fields(decl[0])[1] != "mut" {
			name := decl[1]
			if p.arcVars[name] != "" {
				return nil, ""
			}
			if expr := p.arcBinding(stmt[len(decl[0]):]); expr != "" {
				init.WriteString(p.defineArc(name, "entryState", len(p.arcVars)+1, expr))
				continue
			}
		}
		if len(p.arcVars) != 0 {
			for _, word := range arcWord.FindAllString(plain, -1) {
				if p.arcVars[word] != "" {
					return nil, ""
				}
			}
		}
	}
	return p.arcVars, init.String()
}

func (p *setupParser) defineArc(name, prefix string, id int, expr string) string {
	local := prefix + strconv.Itoa(id)
	p.arcVars[name] = local
	return fmt.Sprintf("%s:=%s\n_ = %s\n", local, expr, local)
}

// Keep setup registration in the original branch and statement order.
// A bool returned by app.manage can be discarded but not silently consumed
// if the rest of the Rust callback tests it.
var setupManage = regexp.MustCompile(`^(?:let\s+_\s*=\s*)?(\w+)\s*\.\s*(?:handle\s*\(\s*\)\s*\.\s*)?manage\s*\(`)

func (p *setupParser) managedStatement(stmt string, step *setupStep) string {
	m := setupManage.FindStringSubmatch(stmt)
	if m == nil || m[1] != p.app {
		return ""
	}
	arg, end := setupArguments(stmt, len(m[0])-1)
	if end == 0 || end != len(stmt) || arg == "" {
		return ""
	}
	if p.hasCLI {
		if value := p.cliVars[arg]; value != "" {
			return value
		}
		if value := p.cliBinding(arg, step); value != "" {
			return value
		}
	}
	if value := p.arcReference(arg); value != "" {
		return value
	}
	if value := p.fileState(arg); value != "" {
		return value
	}
	if value := p.configValue(arg, "manage"); value != "" {
		return value
	}
	_, value := p.managedValue(arg)
	return value
}

func (s desktopSetup) managedValues() []string {
	values := s.managed[:len(s.managed):len(s.managed)]
	var collect func([]*setupStep)
	collect = func(steps []*setupStep) {
		for _, step := range steps {
			if step.managed != "" {
				values = append(values, step.managed)
			}
			collect(step.present)
			collect(step.absent)
		}
	}
	collect(s.steps)
	return values
}
