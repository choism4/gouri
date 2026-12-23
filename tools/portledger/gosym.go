package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"path/filepath"
	"strings"
)

// goSymbols resolves ledger references to file:line. It parses single files,
// so build tags do not matter and every OS is checked on every OS.
type goSymbols struct {
	root  string
	files map[string]map[string]symbol
	errs  map[string]error
}

type symbol struct {
	line   int
	tokens map[string]int // identifiers and string literals inside, with first line
}

func newGoSymbols(root string) *goSymbols {
	return &goSymbols{root: root, files: map[string]map[string]symbol{}, errs: map[string]error{}}
}

// resolve takes "pkg/x/y.go#Type.Method", "pkg/x/y.go#Func" or either with
// "@TOKEN", which must occur inside the declaration (a case label, a selector).
func (g *goSymbols) resolve(ref string) (string, error) {
	file, sym, ok := strings.Cut(ref, "#")
	if !ok || !strings.HasSuffix(file, ".go") {
		return "", fmt.Errorf("Go reference %q must look like path/file.go#Symbol", ref)
	}
	sym, tok, hasTok := strings.Cut(sym, "@")
	if _, done := g.files[file]; !done {
		g.files[file], g.errs[file] = parseSymbols(filepath.Join(g.root, filepath.FromSlash(file)))
	}
	if err := g.errs[file]; err != nil {
		return "", fmt.Errorf("Go reference %q: %w", ref, err)
	}
	s, ok := g.files[file][sym]
	if !ok {
		return "", fmt.Errorf("Go reference %q: %s has no symbol %s", ref, file, sym)
	}
	line := s.line
	if hasTok {
		if line, ok = s.tokens[tok]; !ok {
			return "", fmt.Errorf("Go reference %q: %s does not mention %s", ref, sym, tok)
		}
	}
	return fmt.Sprintf("%s:%d", file, line), nil
}

func parseSymbols(path string) (map[string]symbol, error) {
	fset := gotoken.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	out := map[string]symbol{}
	add := func(name string, n ast.Node) {
		s := symbol{line: fset.Position(n.Pos()).Line, tokens: map[string]int{}}
		ast.Inspect(n, func(n ast.Node) bool {
			var t string
			switch x := n.(type) {
			case *ast.Ident:
				t = x.Name
			case *ast.BasicLit:
				t = strings.Trim(x.Value, "\"`")
			}
			if t != "" {
				if _, ok := s.tokens[t]; !ok {
					s.tokens[t] = fset.Position(n.Pos()).Line
				}
			}
			return true
		})
		out[name] = s
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) == 1 {
				name = recvName(d.Recv.List[0].Type) + "." + name
			}
			add(name, d)
		case *ast.GenDecl:
			for _, sp := range d.Specs {
				switch sp := sp.(type) {
				case *ast.TypeSpec:
					add(sp.Name.Name, sp)
				case *ast.ValueSpec:
					for _, n := range sp.Names {
						add(n.Name, sp)
					}
				}
			}
		}
	}
	return out, nil
}

func recvName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr:
		return recvName(e.X)
	case *ast.IndexExpr:
		return recvName(e.X)
	case *ast.IndexListExpr:
		return recvName(e.X)
	case *ast.Ident:
		return e.Name
	}
	return ""
}
