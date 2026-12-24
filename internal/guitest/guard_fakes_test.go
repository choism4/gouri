package guitest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fakePackage is the one package of windowPackages in which a test may be marked with
// guitest.Headless. The runtime there gets its windows from a System, which is NativeSystem or a fake of
// the tests. In exchange a marked test must not reach a real name: one that is declared in a real file.
// The same goes for the packages whose tests import it, and names that they take from it.
const fakePackage = "internal/port/tauriruntimewry"

// harmless are the packages of this module that a file of fakePackage may import without being a real
// file. They declare what a system has to do and open nothing.
var harmless = []string{
	"internal/guitest",
	"internal/port/dpi", "internal/port/http", "internal/port/serdejson", "internal/port/tao", "internal/port/tauriruntime",
	"internal/port/tauriruntime/runtimetest", "internal/port/tauriutils", "internal/port/tauriutils/acl", "internal/port/url",
	"internal/port/tauri/ipc", // the messages, not the application in internal/port/tauri
	"internal/port/wry",
	// These two are below windowPackages. TestHarmlessBelowWindows checks that they are plain Go.
	"internal/port/tao/platform_impl/android", "internal/port/wry/android",
}

// source is a file of fakePackage that is not a test.
type source struct {
	name string
	file *ast.File
}

// realFile says why a file can reach the system, or "". A file that the guard does not know is a real
// one: whatever is named system_*.go, and whatever imports something that is not known to be harmless.
// Only system_unsupported.go goes by its imports alone: it is what the fake of the tests is built on, and
// returns errors.
func realFile(name string, file *ast.File) string {
	if strings.HasPrefix(name, "system_") && name != "system_unsupported.go" {
		return "is " + name
	}
	for _, spec := range file.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return "has an unreadable import"
		}
		inModule, ok := strings.CutPrefix(p, "github.com/choism4/gouri/")
		first, _, _ := strings.Cut(p, "/")
		switch {
		case ok && slices.Contains(harmless, inModule), first == "golang.org" && strings.HasPrefix(p, "golang.org/x/net/html"):
		case p == "C", p == "unsafe", p == "syscall", p == "plugin", p == "os/exec", strings.Contains(first, "."):
			return "imports " + p
		}
	}
	return ""
}

// realNames knows what the names declared in fakePackage lead to.
type realNames struct {
	real    map[string]string        // the names declared in real files, with the file
	methods map[string]string        // the same for methods of types that are not real themselves
	uses    map[string][]ast.Node    // what is behind the other names
	calls   map[string][]methodOfAny // the methods of the other types, by name

	imported bool // the names are of a package that imports fakePackage, see importedNames
}

type methodOfAny struct {
	receiver string
	body     ast.Node
}

func newRealNames(sources []source, tests []*ast.File) *realNames {
	return collectNames(sources, tests, realFile)
}

// importedNames is newRealNames for a package whose tests import fakePackage. What is real there are
// the names of fakePackage that lead to a real one, under the name of each import.
func importedNames(fake, sources []source, tests []*ast.File) *realNames {
	r := collectNames(sources, tests, func(string, *ast.File) string { return "" })
	r.imported = true
	names := newRealNames(fake, nil)
	files := slices.Clone(tests)
	for _, s := range sources {
		files = append(files, s.file)
	}
	for _, file := range files {
		as, ok := importedAs(file, fakePackage)
		if !ok {
			continue
		}
		for _, s := range fake {
			for name, node := range declared(s.file) {
				if why := names.reach(node); names.real[name] != "" || why != "" {
					if why = names.real[name]; why == "" {
						why = "leads to a real one"
					}
					if as == "." {
						r.real[name] = why
					} else {
						r.real[as+"."+name] = why
					}
				}
			}
		}
	}
	return r
}

// importedAs is the name under which file imports the package dir of this module.
func importedAs(file *ast.File, dir string) (name string, ok bool) {
	for _, spec := range file.Imports {
		if p, err := strconv.Unquote(spec.Path.Value); err == nil && p == "github.com/choism4/gouri/"+dir {
			if spec.Name != nil {
				return spec.Name.Name, true
			}
			return path.Base(dir), true
		}
	}
	return "", false
}

func importsFake(files []*ast.File) bool {
	return slices.ContainsFunc(files, func(f *ast.File) bool { _, ok := importedAs(f, fakePackage); return ok })
}

func collectNames(sources []source, tests []*ast.File, realFile func(string, *ast.File) string) *realNames {
	r := &realNames{real: map[string]string{}, methods: map[string]string{}, uses: map[string][]ast.Node{}, calls: map[string][]methodOfAny{}}
	files := slices.Clone(sources)
	for _, file := range tests {
		files = append(files, source{"", file})
	}
	for _, f := range files {
		if why := realFile(f.name, f.file); why != "" {
			for name := range declared(f.file) {
				r.real[name] = why
			}
		}
	}
	for _, f := range files {
		why := realFile(f.name, f.file)
		if why == "" {
			for name, node := range declared(f.file) {
				r.uses[name] = append(r.uses[name], node)
			}
		}
		for _, decl := range f.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || len(fn.Recv.List) == 0 {
				continue
			}
			receiver := receiverName(fn.Recv.List[0].Type)
			switch {
			case r.real[receiver] != "": // nothing gets a value of it without the name of the type
			case why != "":
				r.methods[fn.Name.Name] = why
			case fn.Body != nil:
				r.calls[fn.Name.Name] = append(r.calls[fn.Name.Name], methodOfAny{receiver, fn})
			}
		}
	}
	return r
}

// declared are the names a file declares, without methods.
func declared(file *ast.File) map[string]ast.Node {
	out := map[string]ast.Node{}
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if decl.Recv == nil && decl.Name.Name != "init" {
				out[decl.Name.Name] = decl
			}
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					out[spec.Name.Name] = spec
				case *ast.ValueSpec:
					for _, name := range spec.Names {
						out[name.Name] = spec
					}
				}
			}
		}
	}
	delete(out, "_")
	return out
}

func receiverName(expr ast.Expr) string {
	for {
		switch e := expr.(type) {
		case *ast.StarExpr:
			expr = e.X
		case *ast.ParenExpr:
			expr = e.X
		case *ast.IndexExpr:
			expr = e.X
		case *ast.IndexListExpr:
			expr = e.X
		case *ast.Ident:
			return e.Name
		default:
			return ""
		}
	}
}

// reach returns the first real name that node leads to, or "". It goes by names: a local variable with the
// name of something real counts, and a method counts for every type that has one of its name.
func (r *realNames) reach(node ast.Node) string { return r.follow(node, map[ast.Node]bool{}) }

func (r *realNames) follow(node ast.Node, seen map[ast.Node]bool) (found string) {
	if seen[node] {
		return ""
	}
	seen[node] = true
	name := func(name string) {
		if why := r.real[name]; why != "" {
			found = name + ", whose file " + why
			return
		}
		for _, next := range r.uses[name] {
			if why := r.follow(next, seen); why != "" && found == "" {
				found = why + ", via " + name
			}
		}
	}
	ast.Inspect(node, func(n ast.Node) bool {
		if found != "" {
			return false
		}
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if r.imported {
				if x, ok := n.X.(*ast.Ident); ok {
					name(x.Name + "." + n.Sel.Name)
				}
				if found == "" {
					name(n.Sel.Name) // an external test names the functions of its package like this
				}
				if found != "" {
					return false
				}
			}
			if why := r.methods[n.Sel.Name]; why != "" {
				found = "the method " + n.Sel.Name + ", whose file " + why
				return false
			}
			for _, method := range r.calls[n.Sel.Name] {
				if why := r.follow(method.body, seen); why != "" && found == "" {
					found = why + ", via " + method.receiver + "." + n.Sel.Name
				}
			}
			if found == "" {
				ast.Inspect(n.X, func(x ast.Node) bool { // not n.Sel, which is no name of the package
					if x == nil || found != "" {
						return false
					}
					if why := r.follow(x, seen); why != "" {
						found = why
					}
					return false
				})
			}
			return false
		case *ast.Ident:
			name(n.Name)
		}
		return found == ""
	})
	return found
}

// parseSources reads the files of a directory that are not tests, for every system.
func parseSources(dir string) ([]source, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	var out []source
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		out = append(out, source{filepath.Base(name), file})
	}
	return out, nil
}

// TestHarmlessBelowWindows: a package that is harmless although it is below one of windowPackages has no file
// that can reach the system. If that changes, it has to leave the list.
func TestHarmlessBelowWindows(t *testing.T) {
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, dir := range harmless {
		if !slices.ContainsFunc(windowPackages, func(real string) bool { return strings.HasPrefix(dir, real+"/") }) {
			continue
		}
		sources, err := parseSources(filepath.Join(root, filepath.FromSlash(dir)))
		if err != nil || len(sources) == 0 {
			t.Fatalf("%s: %d files, %v", dir, len(sources), err)
		}
		for _, s := range sources {
			checked++
			if why := realFile("", s.file); why != "" {
				t.Errorf("%s/%s %s", dir, s.name, why)
			}
		}
	}
	if checked == 0 {
		t.Error("nothing checked")
	}
}

// TestOnlyNativeSystemIsReal: in fakePackage there is no way to a real system but NativeSystem. The files
// that are not real themselves lead to no real name, and NativeSystem is the only function or variable that
// a system exports.
func TestOnlyNativeSystemIsReal(t *testing.T) {
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	sources, err := parseSources(filepath.Join(root, filepath.FromSlash(fakePackage)))
	if err != nil {
		t.Fatal(err)
	}
	names, systems := newRealNames(sources, nil), 0
	for _, s := range sources {
		if realFile(s.name, s.file) == "" {
			for name, node := range declared(s.file) {
				if why := names.reach(node); why != "" {
					t.Errorf("%s: %s reaches %s", s.name, name, why)
				}
			}
			continue
		}
		if !strings.HasPrefix(s.name, "system_") { // a real file, but of use only to a system
			continue
		}
		systems++
		found := false
		for name, node := range declared(s.file) {
			found = found || name == "NativeSystem"
			if _, isType := node.(*ast.TypeSpec); !isType && ast.IsExported(name) && name != "NativeSystem" {
				t.Errorf("%s exports %s", s.name, name)
			}
		}
		if !found {
			t.Errorf("%s has no NativeSystem", s.name)
		}
	}
	if systems < 2 || names.real["NativeSystem"] == "" {
		t.Errorf("%d systems, NativeSystem %q", systems, names.real["NativeSystem"])
	}
}

// TestGuardChecksHeadlessWithSystems shows what a marked test in fakePackage may use.
func TestGuardChecksHeadlessWithSystems(t *testing.T) {
	const (
		module = "github.com/choism4/gouri/"
		mark   = `guitest.Headless(t, "a fake system")` + "\n"
		plain  = `package p
import "github.com/choism4/gouri/internal/port/tao"
type System interface { Windows() tao.Backend }
type Runtime struct { system System }
func (r *Runtime) CreateWindow() { r.system.Windows() }
func New(s System) *Runtime { return &Runtime{s} }
`
		mac = `package p
type systemMacOS struct{}
func (systemMacOS) Windows() {}
func (r *Runtime) realWindow() {}
func NativeSystem() System { return systemMacOS{} }
`
		tests = `
type fakeSystem struct{}
func (fakeSystem) Windows() {}
func helper() System { return NativeSystem() }
var shared = helper()
type wrapper struct{ systemMacOS }
type holder struct{}
func (holder) open() { helper() }
`
	)
	for _, tc := range []struct {
		name, imports  string
		file, contents string // one more file of the package
		body           string
		want           string
	}{
		{"fake system", "", "", "", mark + `New(fakeSystem{}).CreateWindow()`, ""},
		{"wry itself", `import "` + module + `internal/port/wry"`, "", "", mark + `New(fakeSystem{}).CreateWindow()`, ""},
		{"Android's Go half", `import "` + module + `internal/port/wry/android"`, "", "", mark + `New(fakeSystem{}).CreateWindow()`, ""},
		{"the messages of the application", `import "` + module + `internal/port/tauri/ipc"`, "", "", mark + `New(fakeSystem{}).CreateWindow()`, ""},
		{"the application", `import "` + module + `internal/port/tauri"`, "", "", mark, "internal/port/tauri"},
		{"below it", `import "` + module + `internal/port/wry/android/jni"`, "", "", mark, "wry/android/jni"},
		{"no mark", "", "", "", `New(fakeSystem{}).CreateWindow()`, "without guitest.Require"},
		{"NativeSystem", "", "", "", mark + `New(NativeSystem()).CreateWindow()`, "NativeSystem"},
		{"NativeSystem as a value", "", "", "", mark + `f := NativeSystem; New(f())`, "NativeSystem"},
		{"through a helper", "", "", "", mark + `New(helper())`, "via helper"},
		{"through a variable", "", "", "", mark + `New(shared)`, "via shared"},
		{"through a method", "", "", "", mark + `holder{}.open()`, "holder.open"},
		{"through a type", "", "", "", mark + `New(wrapper{})`, "systemMacOS"},
		{"the type", "", "", "", mark + `New(systemMacOS{})`, "systemMacOS"},
		{"a method in a real file", "", "", "", mark + `New(fakeSystem{}).realWindow()`, "realWindow"},
		{"input", "", "", "", mark + `procSendInput.Call()`, "after guitest.Headless"},
		{"imports tao's windows", `import "` + module + `internal/port/tao/platform_impl/macos"`, "", "", mark, "platform_impl/macos"},
		{"imports wry's webviews", `import "` + module + `internal/port/wry/webview2"`, "", "", mark, "wry/webview2"},
		{"imports a runtime", `import "` + module + `pkg/runtime/linux"`, "", "", mark, "pkg/runtime/linux"},
		{"imports itself", `import wry "` + module + fakePackage + `"`, "", "", mark, fakePackage},
		{"in a file with system calls", `import "` + module + `internal/port/sys/win32"`, "", "", mark, "sys/win32"},
		{"with unsafe", `import "unsafe"`, "", "", mark, "unsafe"},
		// Files that nobody told the guard about.
		{"a new system", "", "system_linux.go", "package p\nfunc gtkWindows() {}", mark + `gtkWindows()`, "whose file is system_linux.go"},
		{"a new real file", "", "gtk.go", "package p\nimport \"" + module + "internal/port/gtk\"\nfunc open() { gtk.Init() }", mark + `open()`, "internal/port/gtk"},
		{"a new module", "", "gtk.go", "package p\nimport \"example.com/gtk\"\nfunc open() { gtk.Init() }", mark + `open()`, "example.com/gtk"},
		{"behind a new file", "", "open.go", "package p\nfunc open() { New(NativeSystem()) }", mark + `open()`, "via open"},
		{"a new harmless file", "", "more.go", "package p\nimport \"strings\"\nfunc more() { strings.ToUpper(``) }", mark + `more()`, ""},
	} {
		parse := func(src string) *ast.File {
			file, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			return file
		}
		sources := []source{{"lib.go", parse(plain)}, {"system_macos.go", parse(mac)}}
		if tc.file != "" {
			sources = append(sources, source{tc.file, parse(tc.contents)})
		}
		test := parse("package p\n" + tc.imports + "\nfunc TestX(t *testing.T) {\n" + tc.body + "\n}\n" + tests)
		got := ""
		for _, v := range checkPackage(fakePackage, []*ast.File{test}, map[string][]source{fakePackage: sources}) {
			got += v.fn.Name.Name + " " + v.what + "\n"
		}
		if (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	// Without the files of the package the guard knows no real name, and allows nothing.
	test, err := parser.ParseFile(token.NewFileSet(), "x_test.go", "package p\nfunc TestX(t *testing.T) {\n"+mark+"}\n", parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if len(checkPackage(fakePackage, []*ast.File{test}, nil)) != 1 || len(checkPackage(fakePackage+"/below", []*ast.File{test}, nil)) != 1 {
		t.Error("the mark is accepted without the files of the package, or below it")
	}
}

// TestGuardChecksHeadlessWithImportedSystems shows the same for a package whose tests import fakePackage.
func TestGuardChecksHeadlessWithImportedSystems(t *testing.T) {
	const (
		module = "github.com/choism4/gouri/"
		wry    = `import wry "` + module + fakePackage + `"`
		mark   = `guitest.Headless(t, "a fake system")` + "\n"
		tests  = `
type fakeSystem struct{}
func helper() any { return wry.NativeSystem() }
var shared = helper()
type holder struct{}
func (holder) open() { helper() }
func unused() { helper() }
`
	)
	parse := func(src string) *ast.File {
		file, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	fake := []source{
		{"lib.go", parse("package tauriruntimewry\ntype System interface{}\nfunc New(System) {}\nfunc Default() { New(NativeSystem()) }")},
		{"system_macos.go", parse("package tauriruntimewry\nfunc NativeSystem() System { return nil }")},
	}
	for _, tc := range []struct {
		name, imports, own, body, want string
	}{
		{"fake system", wry, "", mark + `wry.New(fakeSystem{}).CreateWindow()`, ""},
		{"with wry itself", wry + "\n" + `import "` + module + `internal/port/wry"`, "", mark, ""},
		{"no mark", wry, "", `wry.New(fakeSystem{}).CreateWindow()`, "without guitest.Require"},
		{"NativeSystem", wry, "", mark + `wry.New(wry.NativeSystem())`, "wry.NativeSystem"},
		{"as a value", wry, "", mark + `f := wry.NativeSystem; wry.New(f())`, "wry.NativeSystem"},
		{"through a helper", wry, "", mark + `wry.New(helper())`, "via helper"},
		{"through a variable", wry, "", mark + `wry.New(shared)`, "via shared"},
		{"through a method", wry, "", mark + `holder{}.open()`, "holder.open"},
		{"through fakePackage", wry, "", mark + `wry.Default()`, "wry.Default"},
		{"without a name", `import "` + module + fakePackage + `"`, "", mark + `tauriruntimewry.NativeSystem()`, "tauriruntimewry.NativeSystem"},
		{"with a dot", `import . "` + module + fakePackage + `"`, "", mark + `NativeSystem()`, "NativeSystem"},
		{"through the package itself", wry, "package p\n" + wry + "\nfunc Start() { wry.New(wry.NativeSystem()) }", mark + `p.Start()`, "via Start"},
		{"unused in the package itself", wry, "package p\n" + wry + "\nfunc Start() { wry.New(wry.NativeSystem()) }", mark, ""},
		{"input", wry, "", mark + `procSendInput.Call()`, "after guitest.Headless"},
		{"another window package", wry + "\n" + `import "` + module + `internal/port/tao/platform_impl/macos"`, "", mark, "platform_impl/macos"},
		{"below fakePackage", `import "` + module + fakePackage + `/below"`, "", mark, "below"},
	} {
		test := parse("package p\n" + tc.imports + "\nfunc TestX(t *testing.T) {\n" + tc.body + "\n}\n" + tests)
		sources := map[string][]source{fakePackage: fake}
		if tc.own != "" {
			sources["p"] = []source{{"p.go", parse(tc.own)}}
		}
		got := ""
		for _, v := range checkPackage("p", []*ast.File{test}, sources) {
			got += v.fn.Name.Name + " " + v.what + "\n"
		}
		if (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
		if tc.want == "" && len(checkPackage("p", []*ast.File{test}, nil)) != 1 {
			t.Errorf("%s: the mark is accepted without the files of fakePackage", tc.name)
		}
	}
}
