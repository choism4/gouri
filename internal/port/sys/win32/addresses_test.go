package win32

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// fixed are the callees that may get an address although they do not keep the memory:
// it cannot move or be freed for the reason that is given.
var fixed = map[string]string{
	"internal/desktopadapter setAssociatedObject":               "the address of a package variable",
	"internal/port/muda/platform_impl/windows taskDialogConfig": "the caller has pinned it",
	"internal/port/tao/platform_impl/windows PostMessage":       "as upstream: the window only looks at the number",
	"internal/port/tauriruntimewry hook":                        "a function in Go, for a message that the caller has on the heap",
}

// TestAddressesAreKept looks at every call in the module that gets uintptr(unsafe.Pointer(&x)). By then
// x is no longer in use for Go: it can be freed, and on the stack it can move, while the callee still has the
// number. Only the functions of syscall and those declared with go:uintptrescapes prevent that, and go vet
// does not notice the others.
func TestAddressesAreKept(t *testing.T) {
	const root = "../../../.."
	type call struct{ dir, callee, at string }
	var calls []call
	keeps := map[string]bool{} // "dir name", and " Name" for an exported one
	files := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && (entry.Name() == "node_modules" || strings.HasPrefix(entry.Name(), ".") && path != root) {
			return filepath.SkipDir
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(files, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		dir, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		dir = filepath.ToSlash(dir)
		for _, decl := range file.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if !ok || f.Doc == nil {
				continue
			}
			for _, line := range f.Doc.List {
				if line.Text == "//go:uintptrescapes" {
					keeps[dir+" "+f.Name.Name] = true
					if f.Name.IsExported() {
						keeps[" "+f.Name.Name] = true
					}
				}
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || isName(c.Fun, "uintptr") {
				return true
			}
			for _, arg := range c.Args {
				if number, ok := arg.(*ast.CallExpr); ok && isName(number.Fun, "uintptr") && len(number.Args) == 1 && isPointer(number.Args[0]) {
					calls = append(calls, call{dir, callee(c.Fun), files.Position(arg.Pos()).String()})
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) < 500 {
		t.Errorf("only %d calls were found, so this test no longer sees them", len(calls))
	}
	used := map[string]bool{}
	for _, c := range calls {
		name := c.dir + " " + c.callee
		used[name] = true
		if c.callee == "Call" || strings.HasPrefix(c.callee, "Syscall") || strings.HasPrefix(c.callee, "RawSyscall") ||
			keeps[name] || keeps[" "+c.callee] || fixed[name] != "" {
			continue
		}
		t.Errorf("%s: %q gets an address but does not keep the memory: declare it with go:uintptrescapes", c.at, c.callee)
	}
	for name := range fixed {
		if !used[name] {
			t.Errorf("%q is no longer there", name)
		}
	}
}

func isName(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

func isPointer(e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	s, ok := c.Fun.(*ast.SelectorExpr)
	return ok && isName(s.X, "unsafe") && s.Sel.Name == "Pointer"
}

// callee is the last name of what is called.
func callee(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	case *ast.CallExpr: // f()(...)
		return callee(e.Fun)
	}
	return "?"
}
