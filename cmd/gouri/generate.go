package main

import (
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// GenerateBindingsReport describes the output of `gouri generate bindings`.
type GenerateBindingsReport struct {
	Dir        string   `json:"dir"`
	Out        string   `json:"out"`
	Commands   []string `json:"commands"`
	Interfaces []string `json:"interfaces"`
}

// RunGenerate executes the `gouri generate` subcommand.
func RunGenerate(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stderr, "Usage: gouri generate bindings [--dir <path>] [--out <file.ts>] [--json]")
		return nil
	}
	switch args[0] {
	case "bindings":
		return runGenerateBindings(args[1:], stdout, stderr)
	default:
		return exitCodeError{code: 2, err: fmt.Errorf("unknown generate target %q (supported: bindings)", args[0])}
	}
}

func runGenerateBindings(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("generate bindings", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dir := fs.String("dir", ".", "Path to the Go package directory to scan for gouri.Handle / ipc.Handle commands")
	out := fs.String("out", "src/gouri.gen.ts", "Output TypeScript file path (use '-' for stdout)")
	jsonOut := fs.Bool("json", false, "Emit structured JSON summary to stdout")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: gouri generate bindings [--dir <path>] [--out <file.ts>] [--json]")
		fs.PrintDefaults()
	}

	reordered := reorderFlagsFirst(args, map[string]bool{
		"dir": true,
		"out": true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if len(fs.Args()) > 0 {
		return fmt.Errorf("unexpected extra arguments: %s", strings.Join(fs.Args(), " "))
	}

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		return fmt.Errorf("resolve dir: %w", err)
	}

	tsCode, cmds, ifaces, err := generateBindingsFromDir(absDir)
	if err != nil {
		return err
	}

	if *out == "-" {
		_, err := io.WriteString(stdout, tsCode)
		return err
	}

	outPath := *out
	if !filepath.IsAbs(outPath) {
		outPath = filepath.Join(absDir, outPath)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	if err := os.WriteFile(outPath, []byte(tsCode), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", outPath, err)
	}

	rep := GenerateBindingsReport{
		Dir:        absDir,
		Out:        outPath,
		Commands:   cmds,
		Interfaces: ifaces,
	}
	if *jsonOut {
		return encodeJSON(stdout, rep)
	}
	fmt.Fprintf(stdout, "Generated TypeScript bindings: %s (%d command(s), %d interface(s))\n", outPath, len(cmds), len(ifaces))
	return nil
}

type astCommand struct {
	name     string
	hasArg   bool
	argExpr  ast.Expr
	respExpr ast.Expr
}

type astFuncSig struct {
	params  []ast.Expr
	results []ast.Expr
}

func generateBindingsFromDir(dir string) (string, []string, []string, error) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nil, nil, fmt.Errorf("read dir %s: %w", dir, err)
	}

	var files []*ast.File
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.ParseComments)
		if err != nil {
			return "", nil, nil, fmt.Errorf("parse %s: %w", e.Name(), err)
		}
		files = append(files, f)
	}

	structs := make(map[string]*ast.StructType)
	aliases := make(map[string]ast.Expr)
	funcs := make(map[string]astFuncSig)

	for _, f := range files {
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					if st, ok := ts.Type.(*ast.StructType); ok {
						structs[ts.Name.Name] = st
					} else {
						aliases[ts.Name.Name] = ts.Type
					}
				}
			case *ast.FuncDecl:
				sig := extractFuncSig(d.Type)
				if d.Recv == nil {
					funcs[d.Name.Name] = sig
				} else {
					funcs["."+d.Name.Name] = sig
				}
			}
		}
	}

	cmdMap := make(map[string]astCommand)
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			cmd, matched := extractHandleCall(call, funcs)
			if matched {
				cmdMap[cmd.name] = cmd
			}
			return true
		})
	}

	cmdNames := make([]string, 0, len(cmdMap))
	for name := range cmdMap {
		cmdNames = append(cmdNames, name)
	}
	sort.Strings(cmdNames)

	neededStructs := make(map[string]bool)
	var collect func(expr ast.Expr)
	collect = func(expr ast.Expr) {
		if expr == nil {
			return
		}
		switch t := expr.(type) {
		case *ast.Ident:
			if st, ok := structs[t.Name]; ok && !neededStructs[t.Name] {
				neededStructs[t.Name] = true
				for _, field := range st.Fields.List {
					collect(field.Type)
				}
			} else if alias, ok := aliases[t.Name]; ok {
				collect(alias)
			}
		case *ast.StarExpr:
			collect(t.X)
		case *ast.ArrayType:
			collect(t.Elt)
		case *ast.MapType:
			collect(t.Key)
			collect(t.Value)
		}
	}
	for _, name := range cmdNames {
		c := cmdMap[name]
		collect(c.argExpr)
		collect(c.respExpr)
	}

	ifaceNames := make([]string, 0, len(neededStructs))
	for name := range neededStructs {
		ifaceNames = append(ifaceNames, name)
	}
	sort.Strings(ifaceNames)

	var b strings.Builder
	b.WriteString("// Code generated by `gouri generate bindings`. DO NOT EDIT.\n\n")

	for _, name := range ifaceNames {
		writeASTStructTS(&b, name, structs[name], structs, aliases)
		b.WriteString("\n")
	}

	b.WriteString("export interface GouriCommands {\n")
	for _, name := range cmdNames {
		c := cmdMap[name]
		argTS := "void"
		if c.hasArg && c.argExpr != nil {
			argTS = astExprToTS(c.argExpr, structs, aliases)
		}
		respTS := "void"
		if c.respExpr != nil {
			respTS = astExprToTS(c.respExpr, structs, aliases)
		}
		fmt.Fprintf(&b, "  %q: { args: %s; result: %s };\n", name, argTS, respTS)
	}
	b.WriteString("}\n\n")

	b.WriteString(`declare global {
  interface Window {
    __GOURI_INVOKE__?: <T = unknown>(cmd: string, args?: unknown) => Promise<T>;
  }
}

export function invoke<K extends keyof GouriCommands>(
  cmd: K,
  ...args: GouriCommands[K]["args"] extends void ? [] : [args: GouriCommands[K]["args"]]
): Promise<GouriCommands[K]["result"]> {
  const fn = window.__GOURI_INVOKE__;
  if (!fn) {
    return Promise.reject(new Error("Gouri IPC bridge (__GOURI_INVOKE__) is not available"));
  }
  return fn<GouriCommands[K]["result"]>(cmd as string, args[0]);
}
`)

	if len(cmdNames) > 0 {
		b.WriteString("\nexport const commands = {\n")
		for _, name := range cmdNames {
			c := cmdMap[name]
			if c.hasArg && c.argExpr != nil {
				argTS := astExprToTS(c.argExpr, structs, aliases)
				fmt.Fprintf(&b, "  %s: (args: %s) => invoke(%q, args),\n", formatTSIdentOrQuoted(name), argTS, name)
			} else {
				fmt.Fprintf(&b, "  %s: () => invoke(%q),\n", formatTSIdentOrQuoted(name), name)
			}
		}
		b.WriteString("} as const;\n")
	}

	return b.String(), cmdNames, ifaceNames, nil
}

func extractHandleCall(call *ast.CallExpr, funcs map[string]astFuncSig) (astCommand, bool) {
	var sel *ast.SelectorExpr
	var typeArgs []ast.Expr

	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		sel = fn
	case *ast.IndexExpr:
		if s, ok := fn.X.(*ast.SelectorExpr); ok {
			sel = s
			typeArgs = []ast.Expr{fn.Index}
		}
	case *ast.IndexListExpr:
		if s, ok := fn.X.(*ast.SelectorExpr); ok {
			sel = s
			typeArgs = fn.Indices
		}
	}
	if sel == nil {
		return astCommand{}, false
	}
	pkgIdent, ok := sel.X.(*ast.Ident)
	if !ok || (pkgIdent.Name != "gouri" && pkgIdent.Name != "ipc") {
		return astCommand{}, false
	}

	helper := sel.Sel.Name
	switch helper {
	case "Handle", "HandleValue", "HandleVoid", "HandleNoArgs", "HandleNoArgsValue", "HandleAction":
	default:
		return astCommand{}, false
	}

	if len(call.Args) < 3 {
		return astCommand{}, false
	}
	lit, ok := call.Args[1].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return astCommand{}, false
	}
	cmdName, err := strconv.Unquote(lit.Value)
	if err != nil || cmdName == "" {
		return astCommand{}, false
	}

	cmd := astCommand{name: cmdName}
	switch helper {
	case "Handle", "HandleValue", "HandleVoid":
		cmd.hasArg = true
	}

	// Prefer explicit generic type arguments when provided.
	switch helper {
	case "Handle", "HandleValue":
		if len(typeArgs) == 2 {
			cmd.argExpr, cmd.respExpr = typeArgs[0], typeArgs[1]
			return cmd, true
		}
	case "HandleVoid":
		if len(typeArgs) == 1 {
			cmd.argExpr = typeArgs[0]
			return cmd, true
		}
	case "HandleNoArgs", "HandleNoArgsValue":
		if len(typeArgs) == 1 {
			cmd.respExpr = typeArgs[0]
			return cmd, true
		}
	case "HandleAction":
		return cmd, true
	}

	// Otherwise infer from the handler function literal or function/method reference.
	var sig astFuncSig
	var found bool
	switch h := call.Args[2].(type) {
	case *ast.FuncLit:
		sig = extractFuncSig(h.Type)
		found = true
	case *ast.Ident:
		sig, found = funcs[h.Name]
	case *ast.SelectorExpr:
		sig, found = funcs["."+h.Sel.Name]
	}
	if !found {
		return cmd, true
	}

	if cmd.hasArg && len(sig.params) >= 2 {
		cmd.argExpr = sig.params[1]
	}
	switch helper {
	case "Handle", "HandleNoArgs":
		if len(sig.results) >= 1 {
			cmd.respExpr = sig.results[0]
		}
	case "HandleValue", "HandleNoArgsValue":
		if len(sig.results) >= 1 {
			cmd.respExpr = sig.results[0]
		}
	}
	return cmd, true
}

func extractFuncSig(ft *ast.FuncType) astFuncSig {
	var sig astFuncSig
	if ft == nil {
		return sig
	}
	if ft.Params != nil {
		for _, f := range ft.Params.List {
			n := len(f.Names)
			if n == 0 {
				n = 1
			}
			for i := 0; i < n; i++ {
				sig.params = append(sig.params, f.Type)
			}
		}
	}
	if ft.Results != nil {
		for _, f := range ft.Results.List {
			n := len(f.Names)
			if n == 0 {
				n = 1
			}
			for i := 0; i < n; i++ {
				sig.results = append(sig.results, f.Type)
			}
		}
	}
	return sig
}

func writeASTStructTS(b *strings.Builder, name string, st *ast.StructType, structs map[string]*ast.StructType, aliases map[string]ast.Expr) {
	fmt.Fprintf(b, "export interface %s {\n", name)
	if st != nil && st.Fields != nil {
		for _, field := range st.Fields.List {
			if len(field.Names) == 0 {
				continue
			}
			tagName, optional, skip := parseASTJSONTag(field.Tag)
			if skip {
				continue
			}
			tsType := astExprToTS(field.Type, structs, aliases)
			for _, ident := range field.Names {
				if !ident.IsExported() {
					continue
				}
				key := ident.Name
				if tagName != "" {
					key = tagName
				}
				opt := ""
				if optional {
					opt = "?"
				}
				fmt.Fprintf(b, "  %s%s: %s;\n", formatTSIdentOrQuoted(key), opt, tsType)
			}
		}
	}
	b.WriteString("}\n")
}

func parseASTJSONTag(tagLit *ast.BasicLit) (name string, optional bool, skip bool) {
	if tagLit == nil {
		return "", false, false
	}
	raw, err := strconv.Unquote(tagLit.Value)
	if err != nil {
		return "", false, false
	}
	jsonTag := reflect.StructTag(raw).Get("json")
	if jsonTag == "-" {
		return "", false, true
	}
	parts := strings.Split(jsonTag, ",")
	if len(parts) > 0 && parts[0] != "" {
		name = parts[0]
	}
	for _, opt := range parts[1:] {
		if opt == "omitempty" || opt == "omitzero" {
			optional = true
		}
	}
	return name, optional, false
}

func astExprToTS(expr ast.Expr, structs map[string]*ast.StructType, aliases map[string]ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		switch t.Name {
		case "string":
			return "string"
		case "bool":
			return "boolean"
		case "int", "int8", "int16", "int32", "int64",
			"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
			"float32", "float64", "byte", "rune":
			return "number"
		case "any":
			return "unknown"
		default:
			if _, ok := structs[t.Name]; ok {
				return t.Name
			}
			if alias, ok := aliases[t.Name]; ok {
				return astExprToTS(alias, structs, aliases)
			}
			return "unknown"
		}
	case *ast.StarExpr:
		return astExprToTS(t.X, structs, aliases) + " | null"
	case *ast.ArrayType:
		if id, ok := t.Elt.(*ast.Ident); ok && id.Name == "byte" {
			return "string"
		}
		return astExprToTS(t.Elt, structs, aliases) + "[]"
	case *ast.MapType:
		return fmt.Sprintf("Record<%s, %s>", astExprToTS(t.Key, structs, aliases), astExprToTS(t.Value, structs, aliases))
	case *ast.SelectorExpr:
		if x, ok := t.X.(*ast.Ident); ok {
			if x.Name == "time" && t.Sel.Name == "Time" {
				return "string"
			}
			if x.Name == "json" && t.Sel.Name == "RawMessage" {
				return "unknown"
			}
		}
		return "unknown"
	case *ast.StructType:
		var b strings.Builder
		b.WriteString("{ ")
		for i, field := range t.Fields.List {
			tagName, optional, skip := parseASTJSONTag(field.Tag)
			if skip || len(field.Names) == 0 {
				continue
			}
			tsType := astExprToTS(field.Type, structs, aliases)
			for _, ident := range field.Names {
				if !ident.IsExported() {
					continue
				}
				if i > 0 {
					b.WriteString("; ")
				}
				key := ident.Name
				if tagName != "" {
					key = tagName
				}
				opt := ""
				if optional {
					opt = "?"
				}
				fmt.Fprintf(&b, "%s%s: %s", formatTSIdentOrQuoted(key), opt, tsType)
			}
		}
		b.WriteString(" }")
		return b.String()
	default:
		return "unknown"
	}
}

func formatTSIdentOrQuoted(s string) string {
	if s == "" {
		return `""`
	}
	for i, r := range s {
		valid := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || r == '$' || (i > 0 && r >= '0' && r <= '9')
		if !valid {
			return strconv.Quote(s)
		}
	}
	return s
}
