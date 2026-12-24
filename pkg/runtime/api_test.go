package runtime_test

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// gone is what v0.5.0 had in pkg/runtime/<system> and the window code of today does not have, by the name of the
// function, type or value. CHANGELOG.md says what to use instead.
var gone = map[string][]string{
	"windows": {
		// The hooks into the old window code, which nothing but its own menus and tray icons used.
		"AddMenuCommandHandler", "MenuCommandHandler", "AddWindowCreatedHandler", "AddWindowDestroyedHandler", "WindowLifecycleHandler",
		"SetWindowMenuBar", "AttachedMenuBar", "SetWindowAccelerators", "WindowAcceleratorCount", "WindowAccelerator",
		"RunOnWindowThread", "WindowHWNDs", "ErrNotGouriWindow", "WM_COMMAND",
		"CoreMenuLabel", "NormalizeMenuRole", "EditRoleShortcut",
		// The styles of a window are those of tao now.
		"WindowChrome", "ComputeChromeStyle", "ComputeWindowStyle", "ComputeFullscreenStyle", "RestoreStyleAfterFullscreen",
	},
}

// TestAPIOfV050 compares the exported names of the packages with testdata/v0.5.0-<system>.txt, which is what publicAPI
// lists for that tag. Names of parameters do not count, and new things are welcome.
//
// For the lists of another tree: GOURI_API_TREE=<folder> go test -run TestAPIOfV050 ./pkg/runtime
func TestAPIOfV050(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the packages for every system")
	}
	for _, goos := range []string{"darwin", "linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			golden := "testdata/v0.5.0-" + goos + ".txt"
			if tree := os.Getenv("GOURI_API_TREE"); tree != "" {
				if err := os.WriteFile(golden, []byte(strings.Join(publicAPI(t, tree, goos), "\n")+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			data, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			now := publicAPI(t, "../..", goos)
			used := map[string]bool{}
			for _, line := range strings.Split(strings.TrimSpace(strings.ReplaceAll(string(data), "\r", "")), "\n") {
				if slices.Contains(now, line) {
					continue
				}
				_, name, _ := strings.Cut(line, " ")
				if i := strings.IndexAny(name, " .("); i >= 0 {
					name = name[:i]
				}
				if used[name] = true; !slices.Contains(gone[goos], name) {
					t.Errorf("missing or changed: %s", line)
				}
			}
			for _, name := range gone[goos] {
				if !used[name] {
					t.Errorf("%s is still there, or v0.5.0 did not have it", name)
				}
			}
		})
	}
}

// publicAPI has a line for every exported function, value, type, field and method of the runtime package of a system
// and of pkg/runtime itself.
func publicAPI(t *testing.T, tree, goos string) (lines []string) {
	t.Helper()
	cmd := exec.Command("go", "list", "-export", "-deps", "-json=Dir,ImportPath,Export,GoFiles", "./pkg/runtime", "./pkg/runtime/"+goos)
	cmd.Dir = tree
	cmd.Env = append(os.Environ(), "GOOS="+goos, "CGO_ENABLED=0")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	type pkg struct {
		Dir, ImportPath, Export string
		GoFiles                 []string
	}
	exports, targets := map[string]string{}, []pkg{}
	for dec := json.NewDecoder(strings.NewReader(string(out))); dec.More(); {
		var p pkg
		if err := dec.Decode(&p); err != nil {
			t.Fatal(err)
		}
		exports[p.ImportPath] = p.Export
		if strings.HasSuffix(p.ImportPath, "/gouri/pkg/runtime") || strings.HasSuffix(p.ImportPath, "/gouri/pkg/runtime/"+goos) {
			targets = append(targets, p)
		}
	}
	for _, target := range targets {
		set := token.NewFileSet()
		var files []*ast.File
		for _, f := range target.GoFiles {
			a, err := parser.ParseFile(set, filepath.Join(target.Dir, f), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, a)
		}
		conf := types.Config{Importer: importer.ForCompiler(set, "gc", func(path string) (io.ReadCloser, error) { return os.Open(exports[path]) })}
		p, err := conf.Check(target.ImportPath, set, files, nil)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, exported(p)...)
	}
	return lines
}

func exported(p *types.Package) (lines []string) {
	// A type that came from an internal package counts as the package's own.
	name := func(o *types.Package) string {
		if o == p || strings.Contains(o.Path(), "/gouri/internal/") {
			return ""
		}
		return o.Path()
	}
	write := func(t types.Type) string { return types.TypeString(nameless(t), name) }
	add := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	for _, n := range p.Scope().Names() {
		o := p.Scope().Lookup(n)
		if !o.Exported() {
			continue
		}
		switch o := o.(type) {
		case *types.Const:
			add("const %s %s = %s", n, write(o.Type()), o.Val())
		case *types.Var:
			add("var %s %s", n, write(o.Type()))
		case *types.Func:
			add("func %s%s", n, strings.TrimPrefix(write(o.Type()), "func"))
		case *types.TypeName:
			typ := types.Unalias(o.Type())
			if named, ok := typ.(*types.Named); ok && o.IsAlias() && name(named.Obj().Pkg()) != "" {
				add("type %s = %s", n, write(typ))
				continue
			}
			switch under := typ.Underlying().(type) {
			case *types.Struct:
				add("type %s struct", n)
				for i := range under.NumFields() {
					if f := under.Field(i); f.Exported() && !f.Embedded() {
						add("field %s.%s %s", n, f.Name(), write(f.Type()))
					}
				}
			case *types.Interface:
				add("type %s interface", n)
				for i := range under.NumMethods() {
					if m := under.Method(i); m.Exported() {
						add("method %s.%s%s", n, m.Name(), strings.TrimPrefix(write(m.Type()), "func"))
					}
				}
				continue
			default:
				add("type %s %s", n, write(under))
			}
			methods := types.NewMethodSet(types.NewPointer(typ))
			for i := range methods.Len() {
				if m := methods.At(i).Obj(); m.Exported() {
					add("method %s.%s%s", n, m.Name(), strings.TrimPrefix(write(m.Type()), "func"))
				}
			}
		}
	}
	return lines
}

// nameless drops the names of parameters and results.
func nameless(t types.Type) types.Type {
	s, ok := t.(*types.Signature)
	if !ok {
		return t
	}
	strip := func(in *types.Tuple) *types.Tuple {
		var out []*types.Var
		for i := range in.Len() {
			out = append(out, types.NewParam(token.NoPos, nil, "", nameless(in.At(i).Type())))
		}
		return types.NewTuple(out...)
	}
	return types.NewSignatureType(nil, nil, nil, strip(s.Params()), strip(s.Results()), s.Variadic())
}
