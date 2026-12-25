package win32

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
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

// stored are the files that keep such a number outside of a call, where nothing in Go holds the memory for it.
var stored = map[string]string{
	"internal/port/notifyrust/winrtnotification/winrt_windows.go":              "a package variable",
	"internal/port/rfd/win_cid_windows.go":                                     "pinned until the dialog is closed",
	"internal/port/sys/webview2/com_windows.go":                                "memory of CoTaskMemAlloc",
	"internal/port/tao/platform_impl/windows/icon_windows.go":                  "on the heap, and KeepAlive comes after the call",
	"internal/port/tao/platform_impl/windows/procedure_win32_windows.go":       "a package variable has it",
	"internal/port/windowvibrancy/macos_appkit_darwin.go":                      "package variables, whose addresses are keys",
	"internal/port/wry/webview2/drop_target_windows.go":                        "a package variable",
	"internal/port/wry/webview2/options_windows.go":                            "package variables, and memory of CoTaskMemAlloc",
	"internal/scopedfile/search_darwin.go":                                     "on the heap, and KeepAlive comes after the call",
	"internal/port/muda/platform_impl/windows/dark_menu_bar_test.go":           "the functions of the test get it back",
	"internal/port/tao/platform_impl/windows/procedure_native_windows_test.go": "the message is handled before the function returns",
	"internal/port/tao/platform_impl/windows/procedure_test.go":                "the test keeps what it passed",
	"internal/port/trayicon/platform_impl/windows/desktop_windows_test.go":     "the functions of the test get it back",
}

// TestAddressesAreKept looks at every call in the module that gets uintptr(unsafe.Pointer(&x)). By then
// x is no longer in use for Go: it can be freed, and on the stack it can move, while the callee still has the
// number. Only the functions of syscall and those declared with go:uintptrescapes prevent that, and go vet
// does not notice the others.
func TestAddressesAreKept(t *testing.T) {
	const root = "../../../.."
	type call struct{ dir, callee, at string }
	var calls []call
	keeps := map[string]bool{}   // "dir name", and " Name" for an exported one
	loose := map[string]string{} // the files that store an address, with the place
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
			if !ok {
				continue
			}
			escapes := f.Doc != nil && slices.ContainsFunc(f.Doc.List, func(line *ast.Comment) bool { return line.Text == "//go:uintptrescapes" })
			if escapes {
				keeps[dir+" "+f.Name.Name] = true
				if f.Name.IsExported() {
					keeps[" "+f.Name.Name] = true
				}
			} else if ofSyscall(f.Name.Name) && takesNumbers(f) {
				t.Errorf("%s: this test takes %s for a function of syscall: declare it with go:uintptrescapes", files.Position(f.Pos()), f.Name.Name)
			}
		}
		var above []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				above = above[:len(above)-1]
				return true
			}
			above = append(above, n)
			if number, ok := n.(*ast.CallExpr); !ok || !isName(number.Fun, "uintptr") || len(number.Args) != 1 || !isPointer(number.Args[0]) {
				return true
			}
			// An offset and parentheses change nothing about who gets the address.
			for i := len(above) - 2; i >= 0; i-- {
				switch outer := above[i].(type) {
				case *ast.ParenExpr, *ast.BinaryExpr:
					continue
				case *ast.CallExpr:
					if isName(outer.Fun, "uintptr") {
						continue
					}
					calls = append(calls, call{dir, callee(outer.Fun), files.Position(n.Pos()).String()})
				default:
					name, _ := filepath.Rel(root, path)
					loose[filepath.ToSlash(name)] = files.Position(n.Pos()).String()
				}
				break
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
		if ofSyscall(c.callee) || keeps[name] || keeps[" "+c.callee] || fixed[name] != "" {
			continue
		}
		t.Errorf("%s: %q gets an address but does not keep the memory: declare it with go:uintptrescapes", c.at, c.callee)
	}
	for name := range fixed {
		if !used[name] {
			t.Errorf("%q is no longer there", name)
		}
	}
	for file, at := range loose {
		if stored[file] == "" {
			t.Errorf("%s: this stores the address as a number, which does not keep the memory: convert it in the call", at)
		}
	}
	for file := range stored {
		if loose[file] == "" {
			t.Errorf("%s no longer stores an address", file)
		}
	}
}

// ofSyscall says whether a function of syscall has that name: they all keep the memory.
func ofSyscall(name string) bool {
	return name == "Call" || strings.HasPrefix(name, "Syscall") || strings.HasPrefix(name, "RawSyscall")
}

func takesNumbers(f *ast.FuncDecl) bool {
	return slices.ContainsFunc(f.Type.Params.List, func(p *ast.Field) bool {
		if many, ok := p.Type.(*ast.Ellipsis); ok {
			return isName(many.Elt, "uintptr")
		}
		return isName(p.Type, "uintptr")
	})
}

func isName(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

func isPointer(e ast.Expr) bool {
	c, ok := ast.Unparen(e).(*ast.CallExpr)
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
