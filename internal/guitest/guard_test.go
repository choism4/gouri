package guitest

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// TestGUITestsAreGuarded fails when a test can open a GUI or send OS input
// without calling guitest.Require first.
//
// Every Test, Benchmark and Fuzz function in the module is checked together
// with the package-level functions and methods it reaches in its own package's
// _test.go files (calls are resolved by name, so a method call reaches every
// method of that name in the package). A function that calls guitest.Require
// covers everything it reaches. Anything else that reaches one of these is a
// violation:
//
//   - re-executing the test binary (os.Executable): how runtime tests launch a
//     window-owning child process;
//   - creating a runtime app or window: any call named NewApp or
//     CreateWindow* (CreateWindowExW included), whatever the arguments;
//   - posting OS input: any call into package osinput, and any call or symbol
//     name (string literal, for NewProc/Dlsym lookups) that mentions SendInput,
//     keybd_event, mouse_event, XTestFake* or CGEventPost*.
//
// TestMain is checked too, except inside an if/switch whose condition calls
// os.Getenv or guitest.Enabled: that is the re-executed child dispatch, which
// only runs when a guarded parent test set the variable.
func TestGUITestsAreGuarded(t *testing.T) {
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	pkgs := map[string][]*ast.File{}
	fset := token.NewFileSet()
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path == filepath.Join(root, "internal", "guitest") {
				return filepath.SkipDir // this detector's own fixtures name every marker
			}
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
		dir := filepath.Dir(path)
		pkgs[dir] = append(pkgs[dir], file)
		return nil
	})
	if walkErr != nil {
		t.Fatal(walkErr)
	}

	var violations []string
	for dir, files := range pkgs {
		c := newChecker(files)
		for _, file := range files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil || fn.Recv != nil {
					continue
				}
				name := fn.Name.Name
				var why string
				switch {
				case name == "TestMain":
					why = c.reach(fn.Body, true)
				case isTestRoot(fn):
					if c.guarded(fn.Body) {
						continue
					}
					why = c.reach(fn.Body, false)
				default:
					continue
				}
				if why != "" {
					rel, _ := filepath.Rel(root, filepath.Join(dir, filepath.Base(fset.Position(fn.Pos()).Filename)))
					violations = append(violations, rel+": "+name+" reaches "+why+" without guitest.Require")
				}
			}
		}
	}
	sort.Strings(violations)
	if len(violations) > 0 {
		t.Fatalf("tests that open windows or send OS input must call guitest.Require(t) first (see CONTRIBUTING.md):\n  %s", strings.Join(violations, "\n  "))
	}
}

// TestGuardDetectsOpeners keeps the detector honest: each snippet must be
// reported, and the guarded variant must not be.
func TestGuardDetectsOpeners(t *testing.T) {
	cases := map[string]string{
		"re-exec":          `exe, _ := os.Executable(); _ = exe`,
		"NewApp":           `app, _ := darwin.NewApp(); _ = app`,
		"CreateWindow var": `opts := core.WindowOptions{}; app.CreateWindow(opts)`,
		"CreateWindowExW":  `procCreateWindowExW.Call(0)`,
		"SendInput proc":   `procSendInput.Call(1, 0, 40)`,
		"SendInput lookup": `p := user32.NewProc("SendInput"); _ = p`,
		"keybd_event":      `procKeybdEvent := user32.NewProc("keybd_event"); _ = procKeybdEvent`,
		"mouse_event":      `mouse_event(0, 0, 0, 0, 0)`,
		"XTest":            `xTestFakeKeyEvent(dpy, 38, 1, 0)`,
		"CGEventPost":      `cgEventPost(0, ev)`,
		"osinput":          `in, _ := osinput.New(); _ = in`,
		"via helper":       `openSomething()`,
		"via method":       `var h helper; h.open()`,
	}
	for name, body := range cases {
		src := "package p\nfunc openSomething() { app.CreateWindow(o) }\ntype helper struct{}\nfunc (helper) open() { procSendInput.Call() }\nfunc TestX(t *testing.T) {\n" + body + "\n}\n"
		file, err := parser.ParseFile(token.NewFileSet(), name+"_test.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		c := newChecker([]*ast.File{file})
		fn := file.Decls[len(file.Decls)-1].(*ast.FuncDecl)
		if why := c.reach(fn.Body, false); why == "" {
			t.Errorf("%s: not detected", name)
		}
		guardedSrc := strings.Replace(src, "func TestX(t *testing.T) {\n", "func TestX(t *testing.T) {\nguitest.Require(t)\n", 1)
		gfile, err := parser.ParseFile(token.NewFileSet(), name+"_test.go", guardedSrc, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s guarded: %v", name, err)
		}
		gfn := gfile.Decls[len(gfile.Decls)-1].(*ast.FuncDecl)
		if !newChecker([]*ast.File{gfile}).guarded(gfn.Body) {
			t.Errorf("%s: guitest.Require not recognised", name)
		}
	}
	mainSrc := "package p\nfunc TestMain(m *testing.M) {\nif os.Getenv(\"CHILD\") == \"1\" { app.CreateWindow(o) }\nswitch os.Getenv(\"MODE\") { case \"x\": darwin.NewApp() }\nos.Exit(m.Run())\n}\n"
	file, err := parser.ParseFile(token.NewFileSet(), "main_test.go", mainSrc, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if why := newChecker([]*ast.File{file}).reach(file.Decls[0].(*ast.FuncDecl).Body, true); why != "" {
		t.Errorf("TestMain child dispatch behind os.Getenv flagged: %s", why)
	}
}

var inputSymbols = []string{"sendinput", "keybd_event", "keybdevent", "mouse_event", "mouseevent", "xtestfake", "cgeventpost"}

func mentionsInput(name string) bool {
	lower := strings.ToLower(name)
	for _, s := range inputSymbols {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

type checker struct {
	funcs   map[string][]*ast.FuncDecl // package-level functions by name
	methods map[string][]*ast.FuncDecl // methods by name
	memo    map[*ast.FuncDecl]string
	active  map[*ast.FuncDecl]bool
}

func newChecker(files []*ast.File) *checker {
	c := &checker{funcs: map[string][]*ast.FuncDecl{}, methods: map[string][]*ast.FuncDecl{}, memo: map[*ast.FuncDecl]string{}, active: map[*ast.FuncDecl]bool{}}
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if fn.Recv == nil {
				c.funcs[fn.Name.Name] = append(c.funcs[fn.Name.Name], fn)
			} else {
				c.methods[fn.Name.Name] = append(c.methods[fn.Name.Name], fn)
			}
		}
	}
	return c
}

// guarded reports whether body calls guitest.Require directly.
func (c *checker) guarded(body ast.Node) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && isSelector(call.Fun, "guitest", "Require") {
			found = true
		}
		return !found
	})
	return found
}

// opens returns what fn reaches that opens a GUI or sends input, or "" when
// nothing does or fn is guarded.
func (c *checker) opens(fn *ast.FuncDecl) string {
	if why, ok := c.memo[fn]; ok {
		return why
	}
	if c.active[fn] {
		return "" // recursion: the outer frame decides
	}
	c.active[fn] = true
	why := ""
	if !c.guarded(fn.Body) {
		why = c.reach(fn.Body, false)
		if why != "" && !strings.Contains(why, " via ") {
			why += " via " + fn.Name.Name
		}
	}
	delete(c.active, fn)
	c.memo[fn] = why
	return why
}

// reach returns the first opener reachable from body. With childGate, subtrees
// selected by an os.Getenv or guitest.Enabled condition are not followed.
func (c *checker) reach(body ast.Node, childGate bool) string {
	why := ""
	ast.Inspect(body, func(n ast.Node) bool {
		if why != "" {
			return false
		}
		switch node := n.(type) {
		case *ast.IfStmt:
			if childGate && callsEnvGate(node.Cond) {
				return false
			}
		case *ast.SwitchStmt:
			if childGate && node.Tag != nil && callsEnvGate(node.Tag) {
				return false
			}
		case *ast.BasicLit:
			if node.Kind == token.STRING {
				if s, err := strconv.Unquote(node.Value); err == nil && mentionsInput(s) && len(s) < 40 {
					why = "input symbol " + strconv.Quote(s)
				}
			}
		case *ast.CallExpr:
			why = c.callOpens(node)
		}
		return why == ""
	})
	return why
}

func (c *checker) callOpens(call *ast.CallExpr) string {
	var name string
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		name = fun.Name
		for _, fn := range c.funcs[name] {
			if why := c.opens(fn); why != "" {
				return why
			}
		}
	case *ast.SelectorExpr:
		name = fun.Sel.Name
		if id, ok := fun.X.(*ast.Ident); ok {
			switch {
			case id.Name == "os" && name == "Executable":
				return "os.Executable (re-exec as a GUI child)"
			case id.Name == "osinput":
				return "osinput." + name
			}
		}
		for _, fn := range c.methods[name] {
			if why := c.opens(fn); why != "" {
				return why
			}
		}
	default:
		return ""
	}
	names := []string{name}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		if id, ok := sel.X.(*ast.Ident); ok {
			names = append(names, id.Name) // procSendInput.Call, procCreateWindowExW.Call
		}
	}
	for _, n := range names {
		switch {
		case n == "NewApp":
			return "NewApp"
		case strings.HasPrefix(n, "CreateWindow"), strings.HasPrefix(strings.ToLower(n), "proccreatewindow"), strings.Contains(strings.ToLower(n), "createwindowex"):
			return n
		case mentionsInput(n):
			return n
		}
	}
	return ""
}

func callsEnvGate(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && (isSelector(call.Fun, "os", "Getenv") || isSelector(call.Fun, "os", "LookupEnv") || isSelector(call.Fun, "guitest", "Enabled")) {
			found = true
		}
		return !found
	})
	return found
}

func isTestRoot(fn *ast.FuncDecl) bool {
	name := fn.Name.Name
	if !(strings.HasPrefix(name, "Test") || strings.HasPrefix(name, "Benchmark") || strings.HasPrefix(name, "Fuzz")) {
		return false
	}
	for _, field := range fn.Type.Params.List {
		if star, ok := field.Type.(*ast.StarExpr); ok {
			if sel, ok := star.X.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == "testing" {
					return true
				}
			}
		}
	}
	return false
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
