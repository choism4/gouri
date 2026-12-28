package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// buildCapabilities checks imported files even if command removal is off.
// Keep a single snapshot for validation and the registration overlay.
func buildCapabilities(dir string, cfg core.Config) (*ipc.IPCPolicy, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return ipc.LoadProjectCapabilitiesForTarget(root.FS(), "capabilities", cfg, resolveTargetOS(), resolveTargetArch())
}

// trimAppCommands applies tauri-macros' generate_handler! selection only to
// generated registration statements. Keep the methods and their imports
// type-checked: callers elsewhere in the application may still need them.
// Go discards the unreferenced closures and method bodies at link time.
func trimAppCommands(src []byte, policy *ipc.IPCPolicy) ([]byte, bool, error) {
	fs := token.NewFileSet()
	f, err := parser.ParseFile(fs, "backend_migrated.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, false, err
	}
	// A rename changes the IPC wire name but the Rust macro filters on
	// the original function name. The generator writes it above Bind.
	renamed := make(map[int]string)
	for _, group := range f.Comments {
		for _, c := range group.List {
			if raw, ok := strings.CutPrefix(c.Text, "// Tauri function: "); ok {
				if name, err := strconv.Unquote(raw); err == nil {
					renamed[fs.Position(c.End()).Line+1] = name
				}
			}
		}
	}
	var out bytes.Buffer
	last := 0
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "RegisterMigratedCommands" || fn.Recv != nil || fn.Body == nil {
			continue
		}
		for _, stmt := range fn.Body.List {
			name, ok := generatedCommand(stmt)
			if !ok {
				continue
			}
			pos := fs.Position(stmt.Pos())
			if original := renamed[pos.Line]; original != "" {
				name = original
			}
			if policy.RetainsCommand(name) {
				continue
			}
			end := fs.Position(stmt.End()).Offset
			out.Write(src[last:pos.Offset])
			out.WriteString("if false { ")
			out.Write(src[pos.Offset:end])
			out.WriteString(" }")
			last = end
		}
	}
	if last == 0 {
		return src, false, nil
	}
	out.Write(src[last:])
	return out.Bytes(), true, nil
}

func generatedCommand(stmt ast.Stmt) (string, bool) {
	expr, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return "", false
	}
	call, ok := expr.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 2 {
		return "", false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Bind" {
		return "", false
	}
	target, ok := selector.X.(*ast.Ident)
	if !ok || target.Name != "target" {
		return "", false
	}
	lit, ok := call.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	if _, ok := call.Args[1].(*ast.FuncLit); !ok {
		return "", false
	}
	name, err := strconv.Unquote(lit.Value)
	return name, err == nil
}
