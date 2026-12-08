package guitest

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGUITestsAreGuarded fails when a test function opens a GUI without
// calling guitest.Require first. A function counts as opening a GUI when it
// takes a *testing.T or testing.TB and it
//   - re-executes the test binary (os.Executable), which is how runtime tests
//     launch a window-owning child process,
//   - creates an OS input injector (osinput.New), or
//   - calls CreateWindow with a composite-literal options value.
//
// Helpers that do this must call Require themselves; callers are then covered.
func TestGUITestsAreGuarded(t *testing.T) {
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	var violations []string
	fset := token.NewFileSet()
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "node_modules" || name == "vendor" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || !takesTestingT(fn) {
				continue
			}
			opener, guarded := scan(fn.Body)
			if opener != "" && !guarded {
				rel, _ := filepath.Rel(root, path)
				violations = append(violations, rel+": "+fn.Name.Name+" calls "+opener+" without guitest.Require")
			}
		}
		return nil
	})
	if walkErr != nil {
		t.Fatal(walkErr)
	}
	if len(violations) > 0 {
		t.Fatalf("GUI tests must call guitest.Require(t) before opening windows or sending input:\n  %s", strings.Join(violations, "\n  "))
	}
}

func takesTestingT(fn *ast.FuncDecl) bool {
	for _, field := range fn.Type.Params.List {
		switch typ := field.Type.(type) {
		case *ast.StarExpr:
			if isSelector(typ.X, "testing", "T") {
				return true
			}
		case *ast.SelectorExpr:
			if isSelector(typ, "testing", "TB") {
				return true
			}
		}
	}
	return false
}

func scan(body *ast.BlockStmt) (opener string, guarded bool) {
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch {
		case isSelector(call.Fun, "guitest", "Require"):
			guarded = true
		case isSelector(call.Fun, "os", "Executable"):
			opener = setOnce(opener, "os.Executable")
		case isSelector(call.Fun, "osinput", "New"):
			opener = setOnce(opener, "osinput.New")
		default:
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "CreateWindow" && len(call.Args) == 1 {
				if _, lit := call.Args[0].(*ast.CompositeLit); lit {
					opener = setOnce(opener, "CreateWindow")
				}
			}
		}
		return true
	})
	return opener, guarded
}

func setOnce(cur, v string) string {
	if cur != "" {
		return cur
	}
	return v
}

func isSelector(expr ast.Expr, pkg, name string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}

func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.mod not found above the test directory")
		}
		dir = parent
	}
}
