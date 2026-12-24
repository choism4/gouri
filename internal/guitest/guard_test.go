package guitest

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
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
//   - running an app: exec.Command of a binary a test in the package built
//     with "go build -o <var>" (or "go test -c -o <var>"), and any call with
//     a "--smoke-test" argument (exec.Command, CLI dispatch) except parse*
//     helpers;
//   - posting OS input: any call into package osinput, and any call or symbol
//     name (string literal, for NewProc/Dlsym lookups) that mentions SendInput,
//     keybd_event, mouse_event, XTestFake* or CGEventPost*.
//
// An if statement whose condition calls guitest.Enabled is treated as gated,
// and so is the rest of a block after `if !guitest.Enabled() { ...; return }`.
// A test whose first statement is guitest.Headless(t, "reason") may call NewApp and
// CreateWindow of a fake and re-execute the test binary. It must not reach anything else
// from the list, nor guitest.Require, also not behind guitest.Enabled. In a package of
// windowPackages, or with a test file that imports one, the mark is refused. The exception is
// fakePackage and the packages whose tests import it, where it must not reach the real system either.
//
// TestMain is checked too, except inside an if/switch whose condition calls
// os.Getenv or guitest.Enabled: that is the re-executed child dispatch, which
// only runs when a guarded parent test set the variable.
func TestGUITestsAreGuarded(t *testing.T) {
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string][]source{}
	if sources[fakePackage], err = parseSources(filepath.Join(root, filepath.FromSlash(fakePackage))); err != nil {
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
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			t.Fatal(err)
		}
		rel = filepath.ToSlash(rel)
		if rel != fakePackage && importsFake(files) {
			if sources[rel], err = parseSources(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
				t.Fatal(err)
			}
		}
		for _, v := range checkPackage(rel, files, sources) {
			violations = append(violations, path.Join(rel, filepath.Base(fset.Position(v.fn.Pos()).Filename))+": "+v.fn.Name.Name+" "+v.what)
		}
	}
	sort.Strings(violations)
	if len(violations) > 0 {
		t.Fatalf("tests that open windows or send OS input must call guitest.Require(t) first, those that only use a fake guitest.Headless(t, reason) (see CONTRIBUTING.md):\n  %s", strings.Join(violations, "\n  "))
	}
}

// violation is what is wrong with a test function.
type violation struct {
	fn   *ast.FuncDecl
	what string
}

// checkPackage checks the test files of the package in dir, relative to the module. The sources
// are the other files of fakePackage, and those of dir if its tests import that.
func checkPackage(dir string, files []*ast.File, sources map[string][]source) (found []violation) {
	c, marked := newChecker(files), newChecker(files)
	marked.headless = true
	imports := dir != fakePackage && importsFake(files)
	var names *realNames
	if imports {
		names = importedNames(sources[fakePackage], sources[dir], files)
	} else {
		names = newRealNames(sources[dir], files)
	}
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			add := func(what string) { found = append(found, violation{fn, what}) }
			calls, valid := headlessCalls(fn)
			if calls > 0 && !valid {
				add(`calls guitest.Headless other than once, as the first statement of a test function, with a reason in a string literal`)
				continue
			}
			var why string
			switch {
			case fn.Recv != nil:
				continue
			case fn.Name.Name == "TestMain":
				why = c.reach(fn.Body, true)
			case !isTestRoot(fn):
				continue
			case valid:
				if real := realWindows(dir, files); real != "" {
					add("calls guitest.Headless in a package that can open real windows: " + real)
				} else if why := marked.reach(fn.Body, false); why != "" {
					add("reaches " + why + " after guitest.Headless")
				} else if dir != fakePackage && !imports {
					continue
				} else if len(sources[fakePackage]) == 0 {
					add("calls guitest.Headless in a package whose files the guard has not read")
				} else if why := realFile("", file); why != "" && !imports {
					add("calls guitest.Headless in a file that " + why)
				} else if why := names.reach(fn.Body); why != "" {
					add("reaches the real system after guitest.Headless: " + why)
				}
				continue
			case c.guarded(fn.Body):
				continue
			default:
				why = c.reach(fn.Body, false)
			}
			if why != "" {
				add("reaches " + why + " without guitest.Require")
			}
		}
	}
	return found
}

// windowPackages open real windows or send real input, with everything below them.
var windowPackages = []string{
	"pkg/runtime/darwin", "pkg/runtime/windows", "pkg/runtime/linux",
	"e2e/gate4",
	"internal/port/tao/platform_impl", "internal/port/wry", "internal/port/tauriruntimewry",
}

// realWindows names the package of windowPackages that dir belongs to or that one of its
// test files imports, or "".
func realWindows(dir string, files []*ast.File) string {
	pkgs := []string{dir}
	closer := dir == fakePackage || importsFake(files) // checkPackage looks closer
	if dir == fakePackage {
		pkgs = nil
	}
	for _, file := range files {
		for _, spec := range file.Imports {
			if p, err := strconv.Unquote(spec.Path.Value); err == nil {
				p, ok := strings.CutPrefix(p, "github.com/choism4/gouri/")
				if ok && !(closer && slices.Contains(harmless, p)) && !(dir != fakePackage && p == fakePackage) {
					pkgs = append(pkgs, p)
				}
			}
		}
	}
	for _, p := range pkgs {
		for _, real := range windowPackages {
			if p == real || strings.HasPrefix(p, real+"/") {
				return p
			}
		}
	}
	return ""
}

// headlessCalls counts the calls of guitest.Headless in fn. They are valid if there is
// one, as the first statement of a test function, with a reason.
func headlessCalls(fn *ast.FuncDecl) (calls int, valid bool) {
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if sel, ok := n.(ast.Expr); ok && isSelector(sel, "guitest", "Headless") {
			calls++
		}
		return true
	})
	if calls != 1 || fn.Recv != nil || !isTestRoot(fn) {
		return calls, false
	}
	stmt, ok := fn.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return calls, false
	}
	call, ok := stmt.X.(*ast.CallExpr)
	if !ok || !isSelector(call.Fun, "guitest", "Headless") || len(call.Args) != 2 {
		return calls, false
	}
	lit, ok := call.Args[1].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return calls, false
	}
	reason, err := strconv.Unquote(lit.Value)
	return calls, err == nil && strings.TrimSpace(reason) != ""
}

// TestGuardChecksHeadless shows what guitest.Headless excuses and what it does not.
func TestGuardChecksHeadless(t *testing.T) {
	const mark = `guitest.Headless(t, "a fake runtime")` + "\n"
	const helpers = `
func fakeWindow(r *Fake) { r.CreateWindow(o) }
func gui(t *testing.T) { guitest.Require(t); app.CreateWindow(o) }
func press() { osinput.New() }
`
	for _, tc := range []struct {
		name, dir, imports, body string
		want                     string // part of the message, "" for none
	}{
		{"fake window", "", "", mark + `r.CreateWindow(o); fakeWindow(r)`, ""},
		{"fake app", "", "", mark + `NewApp()`, ""},
		{"own binary", "", "", mark + `exe, _ := os.Executable(); exec.Command(exe).Run()`, ""},
		{"nothing to excuse", "", "", mark, ""},
		{"no mark", "", "", `r.CreateWindow(o)`, "without guitest.Require"},
		{"empty reason", "", "", `guitest.Headless(t, ""); r.CreateWindow(o)`, "with a reason"},
		{"blank reason", "", "", "guitest.Headless(t, ` `); r.CreateWindow(o)", "with a reason"},
		{"computed reason", "", "", `guitest.Headless(t, why); r.CreateWindow(o)`, "with a reason"},
		{"not first", "", "", `r.CreateWindow(o); ` + mark, "first statement"},
		{"in a branch", "", "", `if fake { ` + mark + ` }; r.CreateWindow(o)`, "first statement"},
		{"twice", "", "", mark + mark, "once"},
		{"as a value", "", "", `f := guitest.Headless; f(t, "")`, "first statement"},
		{"native window", "", "", mark + `procCreateWindowExW.Call(0)`, "after guitest.Headless"},
		{"native window by name", "", "", mark + `createWindowEx(0)`, "after guitest.Headless"},
		{"input", "", "", mark + `procSendInput.Call(1, 0, 40)`, "after guitest.Headless"},
		{"input symbol", "", "", mark + `user32.NewProc("SendInput")`, "after guitest.Headless"},
		{"osinput in a helper", "", "", mark + `press()`, "after guitest.Headless"},
		{"smoke test", "", "", mark + `exec.Command(path, "--smoke-test").Run()`, "after guitest.Headless"},
		{"built program", "", "", mark + `exec.Command("go", "build", "-o", bin, ".").Run(); exec.Command(bin).Run()`, "after guitest.Headless"},
		{"Require too", "", "", mark + `guitest.Require(t)`, "guitest.Require after guitest.Headless"},
		{"Require in a helper", "", "", mark + `gui(t)`, "guitest.Require via gui after guitest.Headless"},
		{"input if enabled", "", "", mark + `if guitest.Enabled() { press() }`, "after guitest.Headless"},
		{"input unless disabled", "", "", mark + `if !guitest.Enabled() { return }; press()`, "after guitest.Headless"},
		{"package with windows", "pkg/runtime/windows", "", mark, "pkg/runtime/windows"},
		{"package below one", "internal/port/tao/platform_impl/macos", "", mark, "platform_impl/macos"},
		{"imports a runtime", "", `import rt "github.com/choism4/gouri/pkg/runtime/linux"`, mark, "pkg/runtime/linux"},
		{"imports osinput", "", `import "github.com/choism4/gouri/e2e/gate4/osinput"`, mark, "osinput"},
		{"imports the contract", "internal/port/tauriruntime/runtimetest", `import rt "github.com/choism4/gouri/internal/port/tauriruntime"`, mark + `r.CreateWindow(o)`, ""},
	} {
		dir := tc.dir
		if dir == "" {
			dir = "internal/port/tauri"
		}
		src := "package p\n" + tc.imports + "\nfunc TestX(t *testing.T) {\n" + tc.body + "\n}\n" + helpers
		file, err := parser.ParseFile(token.NewFileSet(), "x_test.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got := ""
		for _, v := range checkPackage(dir, []*ast.File{file}, nil) {
			got += v.fn.Name.Name + " " + v.what + "\n"
		}
		if (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	src := "package p\nfunc fake(t *testing.T) {\n" + mark + "}\nfunc TestX(t *testing.T) { fake(t); r.CreateWindow(o) }\n"
	file, err := parser.ParseFile(token.NewFileSet(), "x_test.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if got := checkPackage("p", []*ast.File{file}, nil); len(got) != 2 {
		t.Errorf("the mark in a helper: %d violations, want one for the helper and one for the test", len(got))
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
		"built binary":     `bin := "x"; exec.Command("go", "build", "-o", bin, ".").Run(); exec.Command(bin).Run()`,
		"built in helper":  `exec.Command(appBin, "-workdir", dir).Start()`,
		"smoke-test arg":   `exec.Command(path, "--smoke-test").Run()`,
		"smoke ctx":        `exec.CommandContext(ctx, path, "--smoke-test=5s").Run()`,
		"smoke dispatch":   `dispatch([]string{"dev", "--smoke-test"}, &out, &errOut)`,
	}
	for name, body := range cases {
		src := "package p\nfunc build() { exec.Command(\"go\", \"build\", \"-o\", appBin, \"./app\").Run() }\nfunc openSomething() { app.CreateWindow(o) }\ntype helper struct{}\nfunc (helper) open() { procSendInput.Call() }\nfunc TestX(t *testing.T) {\n" + body + "\n}\n"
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
	gatedSrc := "package p\nfunc TestX(t *testing.T) {\nif !guitest.Enabled() { t.Log(\"skip\") } else { exec.Command(bin, \"--smoke-test\").Run() }\n}\n"
	gfile, err := parser.ParseFile(token.NewFileSet(), "gated_test.go", gatedSrc, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if why := newChecker([]*ast.File{gfile}).reach(gfile.Decls[0].(*ast.FuncDecl).Body, false); why != "" {
		t.Errorf("run behind guitest.Enabled flagged: %s", why)
	}
	for name, body := range map[string]string{
		"early return": "if !guitest.Enabled() { t.Log(\"skip\"); return }\nexec.Command(bin, \"--smoke-test\").Run()",
		"early skip":   "if !guitest.Enabled() { t.Skip(\"skip\") }\nexec.Command(bin, \"--smoke-test\").Run()",
		"parse flags":  "parseSmokeTestConfig([]string{\"--smoke-test\"}, \"\", \"\")",
	} {
		src := "package p\nfunc TestX(t *testing.T) {\n" + body + "\n}\n"
		f, err := parser.ParseFile(token.NewFileSet(), "x_test.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if why := newChecker([]*ast.File{f}).reach(f.Decls[0].(*ast.FuncDecl).Body, false); why != "" {
			t.Errorf("%s flagged: %s", name, why)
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
	// builtBins names variables that hold a binary built by a test in this
	// package (go build -o <var>); running one starts an app.
	builtBins map[string]bool
	memo      map[*ast.FuncDecl]string
	active    map[*ast.FuncDecl]bool
	// headless is for tests marked with guitest.Headless.
	headless bool
}

func newChecker(files []*ast.File) *checker {
	c := &checker{funcs: map[string][]*ast.FuncDecl{}, methods: map[string][]*ast.FuncDecl{}, builtBins: map[string]bool{}, memo: map[*ast.FuncDecl]string{}, active: map[*ast.FuncDecl]bool{}}
	for _, file := range files {
		// Every variable passed as the value of "-o" to an exec.Command(…"build"…)
		// in this package names a binary the tests build.
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !(isSelector(call.Fun, "exec", "Command") || isSelector(call.Fun, "exec", "CommandContext")) {
				return true
			}
			building := false
			for i, arg := range call.Args {
				lit, ok := arg.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				s, _ := strconv.Unquote(lit.Value)
				if s == "build" || s == "-c" {
					building = true
				}
				if s == "-o" && building && i+1 < len(call.Args) {
					if name := exprName(call.Args[i+1]); name != "" {
						c.builtBins[name] = true
					}
				}
			}
			return true
		})
	}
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
	if c.headless || !c.guarded(fn.Body) {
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
		case *ast.BlockStmt:
			// `if !guitest.Enabled() { ...; return }` gates the rest of the block.
			for _, stmt := range node.List {
				if why = c.reach(stmt, childGate); why != "" || !c.headless && isEnabledReturnGate(stmt) {
					break
				}
			}
			return false
		case *ast.IfStmt:
			if !c.headless && callsEnabled(node.Cond) || (childGate && callsEnvGate(node.Cond)) {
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
			if why == "" && hasSmokeTestArg(node) {
				why = "a call with a --smoke-test argument"
			}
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
			case c.headless && id.Name == "guitest" && name == "Require":
				return "guitest.Require"
			case !c.headless && id.Name == "os" && name == "Executable":
				return "os.Executable (re-exec as a GUI child)"
			case id.Name == "osinput":
				return "osinput." + name
			case id.Name == "exec" && (name == "Command" || name == "CommandContext"):
				if why := c.execOpens(call, name == "CommandContext"); why != "" {
					return why
				}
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
		case !c.headless && n == "NewApp":
			return "NewApp"
		case !c.headless && strings.HasPrefix(n, "CreateWindow"), strings.HasPrefix(strings.ToLower(n), "proccreatewindow"), strings.Contains(strings.ToLower(n), "createwindowex"):
			return n
		case mentionsInput(n):
			return n
		}
	}
	return ""
}

// execOpens flags running a binary that a test in this package built with
// "go build -o <var>", and any process started with a --smoke-test argument
// (the runtime's flag for opening a window and self-checking).
func (c *checker) execOpens(call *ast.CallExpr, withContext bool) string {
	args := call.Args
	if withContext && len(args) > 0 {
		args = args[1:]
	}
	if len(args) == 0 {
		return ""
	}
	if name := exprName(args[0]); name != "" && c.builtBins[name] {
		return "exec.Command of the built binary " + name
	}
	return ""
}

// hasSmokeTestArg reports a "--smoke-test" string literal anywhere in the
// call's arguments (exec.Command args, a CLI dispatch []string). Callees named
// parse*/Parse* only parse flags and are exempt.
func hasSmokeTestArg(call *ast.CallExpr) bool {
	if name := exprName(call.Fun); strings.HasPrefix(strings.ToLower(name), "parse") {
		return false
	}
	found := false
	for _, arg := range call.Args {
		ast.Inspect(arg, func(n ast.Node) bool {
			if _, nested := n.(*ast.CallExpr); nested {
				return false // nested calls are visited on their own
			}
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, err := strconv.Unquote(lit.Value); err == nil && (s == "--smoke-test" || strings.HasPrefix(s, "--smoke-test=")) {
					found = true
				}
			}
			return !found
		})
	}
	return found
}

// isEnabledReturnGate matches `if <guitest.Enabled() condition> { ...; return }`
// (or a body ending in t.Skip*), which gates the statements after it.
func isEnabledReturnGate(stmt ast.Stmt) bool {
	ifs, ok := stmt.(*ast.IfStmt)
	if !ok || !callsEnabled(ifs.Cond) || len(ifs.Body.List) == 0 {
		return false
	}
	switch last := ifs.Body.List[len(ifs.Body.List)-1].(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.ExprStmt:
		if call, ok := last.X.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && strings.HasPrefix(sel.Sel.Name, "Skip") {
				return true
			}
		}
	}
	return false
}

// exprName names an identifier or a selector's final field (a, x.a -> "a").
func exprName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

func callsEnabled(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && isSelector(call.Fun, "guitest", "Enabled") {
			found = true
		}
		return !found
	})
	return found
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
