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

type coverSpan struct{ from, to coverPos }

type symbol struct {
	from, to   coverPos
	isFunc     bool                   // with a body
	isTest     bool                   // that go test runs
	tokens     map[string]coverPos    // identifiers and string literals inside, where they are first
	tokenFuncs map[string][]coverSpan // function literal bodies inside a KeyValueExpr value keyed by token
}

func newGoSymbols(root string) *goSymbols {
	return &goSymbols{root: root, files: map[string]map[string]symbol{}, errs: map[string]error{}}
}

// resolve takes "pkg/x/y.go#Type.Method", "pkg/x/y.go#Func" or either with
// "@TOKEN", which must occur inside the declaration (a case label, a selector).
func (g *goSymbols) resolve(ref string) (string, error) {
	file, s, tok, err := g.lookup(ref)
	if err != nil {
		return "", err
	}
	line := s.from.line
	if tok != "" {
		line = s.tokens[tok].line
	}
	return fmt.Sprintf("%s:%d", file, line), nil
}

// lookup is resolve in parts. token is "" if ref has none.
func (g *goSymbols) lookup(ref string) (file string, s symbol, token string, err error) {
	file, sym, ok := strings.Cut(ref, "#")
	if !ok || !strings.HasSuffix(file, ".go") {
		return "", s, "", fmt.Errorf("Go reference %q must look like path/file.go#Symbol", ref)
	}
	sym, token, hasTok := strings.Cut(sym, "@")
	if _, done := g.files[file]; !done {
		g.files[file], g.errs[file] = parseSymbols(filepath.Join(g.root, filepath.FromSlash(file)))
	}
	if err := g.errs[file]; err != nil {
		return "", s, "", fmt.Errorf("Go reference %q: %w", ref, err)
	}
	s, ok = g.files[file][sym]
	if !ok {
		return "", s, "", fmt.Errorf("Go reference %q: %s has no symbol %s", ref, file, sym)
	}
	if hasTok {
		if _, ok = s.tokens[token]; !ok {
			return "", s, "", fmt.Errorf("Go reference %q: %s does not mention %s", ref, sym, token)
		}
	}
	return file, s, token, nil
}

func parseSymbols(path string) (map[string]symbol, error) {
	fset := gotoken.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	out := map[string]symbol{}
	pos := func(p gotoken.Pos) coverPos {
		at := fset.Position(p)
		return coverPos{at.Line, at.Column}
	}
	add := func(name string, n ast.Node) {
		s := symbol{
			from:       pos(n.Pos()),
			to:         pos(n.End()),
			tokens:     map[string]coverPos{},
			tokenFuncs: map[string][]coverSpan{},
		}
		if f, ok := n.(*ast.FuncDecl); ok {
			s.isFunc = f.Body != nil
			s.isTest = s.isFunc && f.Recv == nil && strings.HasPrefix(name, "Test")
		}
		tokenName := func(n ast.Node) string {
			switch x := n.(type) {
			case *ast.Ident:
				return x.Name
			case *ast.BasicLit:
				return strings.Trim(x.Value, "\"`")
			}
			return ""
		}
		ast.Inspect(n, func(n ast.Node) bool {
			if kv, ok := n.(*ast.KeyValueExpr); ok {
				if key := tokenName(kv.Key); key != "" {
					ast.Inspect(kv.Value, func(v ast.Node) bool {
						if lit, ok := v.(*ast.FuncLit); ok && lit.Body != nil {
							s.tokenFuncs[key] = append(s.tokenFuncs[key], coverSpan{pos(lit.Body.Pos()), pos(lit.Body.End())})
						}
						return true
					})
				}
			}
			if t := tokenName(n); t != "" {
				if _, ok := s.tokens[t]; !ok {
					s.tokens[t] = pos(n.Pos())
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
