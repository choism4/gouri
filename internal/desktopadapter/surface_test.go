package desktopadapter

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// absent are the public methods of the platform packages that the adapter does not have under the
// same name, and why. A step is one of port/ADOPTION.md.
var absent = map[string]string{
	"App.RegisterSchemeHandler":     "step 6",
	"App.RegisterObjCSchemeHandler": "missing: a handler that is an Objective-C object",
	"Window.LoadHTML":               "step 6",
	"App.SetIPCPolicy":              "step 7",
	"App.Bind":                      "step 8",
	"App.BindStruct":                "step 8",

	"App.Emit":                            "step 9",
	"App.EmitTo":                          "step 9",
	"App.SetCloseRequestedListener":       "step 9",
	"App.SetWindowLifecycleHooks":         "step 9",
	"App.SetOnDownload":                   "step 9",
	"App.SetOnExitRequested":              "step 9",
	"App.SetOnNavigation":                 "step 9",
	"App.SetOnOpenURLs":                   "step 9",
	"App.SetOnPageLoad":                   "step 9",
	"App.SetOnReopen":                     "step 9",
	"App.SetOnWebContentProcessTerminate": "step 9",
	"App.SetOnWindowCloseRequested":       "step 9",
	"App.SetOnWindowDPIChanged":           "step 9",
	"App.SetOnWindowDestroyed":            "step 9",
	"App.SetOnWindowFocusChanged":         "step 9",
	"App.SetOnWindowLiveResize":           "step 9",
	"App.SetOnWindowResized":              "step 9",
	"App.HandleReopen":                    "step 9",
	"App.DispatchOpenURLs":                "step 9",

	"App.SetMenu":    "step 11",
	"App.OpenDialog": "step 12",
	"App.SaveDialog": "step 12",
	"App.WebKitABI":  "missing: the port does not say which WebKitGTK it loaded",

	// The facade gives these another name or calls the method of the application.
	"App.AppIdentifier":               "facade: the configuration",
	"App.Logger":                      "facade: Options.Logger",
	"App.GetWindow":                   "facade: WindowByLabel",
	"App.NewWindow":                   "facade: CreateWindow",
	"Window.NSView":                   "facade: NativeHandle",
	"Window.NSWindow":                 "facade: ToplevelHandle",
	"Window.WKWebView":                "facade: WebviewHandle",
	"Window.HWND":                     "facade: ToplevelHandle",
	"Window.WebViewHWND":              "facade: WebviewHandle",
	"Window.WebViewHandle":            "facade: WebviewHandle",
	"Window.XID":                      "facade: LinuxApp.WindowXID",
	"Window.WebViewOffset":            "facade: LinuxApp.WindowWebViewOffset",
	"Window.AttachChildView":          "facade: AttachNativeChildView",
	"Window.DetachChildView":          "facade: DetachNativeChildView",
	"Window.SetZoom":                  "facade: DarwinApp.SetWebviewZoom",
	"Window.SetBackgroundColor":       "facade: SetWindowBackgroundColor",
	"Window.SetTitleBarStyle":         "facade: DarwinApp.SetTitleBarStyle",
	"Window.SetTrafficLightPosition":  "facade: DarwinApp.SetTrafficLightPosition",
	"Window.SetIcon":                  "facade: SetWindowIcon",
	"Window.SetIconBytes":             "facade: SetWindowIconBytes",
	"Window.AttachCompositionVisual":  "facade: WindowsApp.AttachCompositionVisual",
	"Window.CommitComposition":        "facade: WindowsApp.CommitComposition",
	"Window.CompositionDevice":        "facade: WindowsApp.WindowCompositionDevice",
	"Window.CompositionRootVisual":    "facade: WindowsApp.WindowCompositionRootVisual",
	"Window.CompositionWebViewVisual": "facade: WindowsApp.WindowCompositionWebViewVisual",
}

// ownTypes have a named type of their package, which the facade converts.
var ownTypes = []string{"App.CreateWindow", "App.ActivationPolicy", "App.SetActivationPolicy"}

// Every public method of the current backends is connected or has its reason above, and what one
// system does not have today does not appear there with the port.
func TestSurface(t *testing.T) {
	seen := map[string]bool{}
	all := map[string]map[string]string{} // system, method, parameters and results
	adapters := map[string]any{"darwin": DarwinApp{}, "linux": LinuxApp{}, "windows": WindowsApp{}}
	for goos, app := range adapters {
		old := publicMethods(t, "../../pkg/runtime/"+goos)
		all[goos] = old
		if len(old) < 100 {
			t.Fatalf("%s: only %d methods found", goos, len(old))
		}
		types := map[string]reflect.Type{"App": reflect.TypeOf(app), "Window": reflect.TypeFor[*NativeWindow]()}
		for name, shape := range old {
			recv, method, _ := strings.Cut(name, ".")
			m, ok := types[recv].MethodByName(method)
			why, listed := absent[name]
			seen[name] = true
			switch {
			case ok == listed:
				t.Errorf("%s: %s is connected: %t, and absent for the reason %q", goos, name, ok, why)
			case strings.HasPrefix(why, "facade: "):
				// The method it names must be there.
				target := strings.TrimPrefix(why, "facade: ")
				if target == "the configuration" || target == "Options.Logger" {
					continue
				}
				_, target, qualified := strings.Cut(target, ".")
				if !qualified {
					target = strings.TrimPrefix(why, "facade: ")
				}
				_, inApp := types["App"].MethodByName(target)
				_, inWindow := types["Window"].MethodByName(target)
				if !inApp && !inWindow {
					t.Errorf("%s: %s: there is no %s", goos, name, target)
				}
			case ok:
				got := shapeOf(m.Type)
				if recv == "Window" { // the questions, where the facade drops the error
					got = strings.TrimSuffix(got, " error)")
					shape = strings.TrimSuffix(strings.TrimSuffix(shape, " error)"), ")")
					got = strings.TrimSuffix(got, ")")
				}
				if got != shape && !slices.Contains(ownTypes, name) {
					t.Errorf("%s: %s takes and returns %s, today it is %s", goos, name, got, shape)
				}
			}
		}
	}
	for name := range absent {
		if !seen[name] {
			t.Errorf("%s is no public method any more", name)
		}
	}
	// A method in one of the platform types that its backend does not have would change what a type
	// assertion finds.
	common := reflect.TypeFor[*App]()
	for goos, app := range adapters {
		typ := reflect.TypeOf(app)
		for i := range typ.NumMethod() {
			name := typ.Method(i).Name
			if _, ok := common.MethodByName(name); ok {
				continue
			}
			window := []string{"SetTitleBarStyle", "SetTrafficLightPosition"} // take a window, see absent
			if _, ok := all[goos]["App."+name]; !ok && !slices.Contains(window, name) {
				t.Errorf("%s: today's application has no %s", goos, name)
			}
		}
	}
}

// publicMethods reads the sources, as the packages of the other systems do not compile here.
func publicMethods(t *testing.T, dir string) map[string]string {
	t.Helper()
	pkgs, err := parser.ParseDir(token.NewFileSet(), dir, func(f fs.FileInfo) bool { return !strings.HasSuffix(f.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	methods := map[string]string{}
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, d := range file.Decls {
				f, ok := d.(*ast.FuncDecl)
				if !ok || f.Recv == nil || !f.Name.IsExported() {
					continue
				}
				star, ok := f.Recv.List[0].Type.(*ast.StarExpr)
				if !ok {
					continue
				}
				if recv, ok := star.X.(*ast.Ident); ok && (recv.Name == "App" || recv.Name == "Window") {
					methods[recv.Name+"."+f.Name.Name] = fields(f.Type.Params) + " " + fields(f.Type.Results)
				}
			}
		}
	}
	return methods
}

// fields and shapeOf write a signature with the kinds of its types alone: the adapter has its own
// window type and plain numbers for named ones.
func fields(l *ast.FieldList) string {
	var kinds []string
	if l != nil {
		for _, f := range l.List {
			for range max(1, len(f.Names)) {
				kinds = append(kinds, kindOf(f.Type))
			}
		}
	}
	return "(" + strings.Join(kinds, " ") + ")"
}

func kindOf(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		switch e.Name {
		case "string", "int", "bool", "float64", "uintptr", "error", "byte":
			return e.Name
		}
	case *ast.ArrayType:
		return "[]" + kindOf(e.Elt)
	case *ast.StarExpr:
		return "*"
	case *ast.FuncType:
		return "func"
	}
	return "named"
}

func shapeOf(f reflect.Type) string {
	var in, out []string
	for i := 1; i < f.NumIn(); i++ { // without the receiver
		in = append(in, kind(f.In(i)))
	}
	for i := range f.NumOut() {
		out = append(out, kind(f.Out(i)))
	}
	return "(" + strings.Join(in, " ") + ") (" + strings.Join(out, " ") + ")"
}

func kind(t reflect.Type) string {
	switch {
	case t.Kind() == reflect.Slice:
		return "[]" + kind(t.Elem())
	case t.Kind() == reflect.Pointer:
		return "*"
	case t.Kind() == reflect.Func:
		return "func"
	case t == reflect.TypeFor[uint8]():
		return "byte"
	case t.PkgPath() == "" && t.Kind() != reflect.Struct:
		return t.String()
	}
	return "named"
}
