package migrate

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
)

// This test sends the original frontend through the desktop bridge. The
// reference replies came from the Rust application in testdata/invoke.
func TestMigratedInvokeWebview(t *testing.T) {
	compareMigratedWebview(t, "invoke", "2.12.7", "math", map[string]string{
		"EchoRgba":           `return args.Value,nil`,
		"EchoRoute":          `return args.Value,nil`,
		"EchoPair":           `return args.Value,nil`,
		"EchoLayers":         `return args.Value,nil`,
		"EchoDocument":       `return args.Value,nil`,
		"EchoDisplayName":    `return args.Value,nil`,
		"EchoMapPoint":       `return args.Value,nil`,
		"EchoMarker":         `return args.Value,nil`,
		"EchoEmptyTuple":     `return args.Value,nil`,
		"EchoSnapshot":       `return args.Value,nil`,
		"EchoCanvasEdit":     `return args.Value,nil`,
		"EchoAction":         `return args.Value,nil`,
		"EchoReply":          `return args.Value,nil`,
		"EchoDisplayAction":  `return args.Value,nil`,
		"EchoStrictReply":    `return args.Value,nil`,
		"EchoInput":          `return args.Value,nil`,
		"EchoSearch":         `return args.Value,nil`,
		"EchoFallback":       `return args.Value,nil`,
		"EchoContent":        `return args.Value,nil`,
		"EchoSource":         `return args.Value,nil`,
		"EchoDirection":      `return args.Value,nil`,
		"EchoBuildData":      `return args.Value,nil`,
		"EchoMetadata":       `return args.Value,nil`,
		"EchoServiceMode":    `return args.Value,nil`,
		"EchoDocumentAction": `return args.Value,nil`,
		"EchoLabels":         `return args.Value,nil`,
		"EchoDirective":      `return args.Value,nil`,
		"EchoScore":          `return args.Value,nil`,
		"EchoPreview":        `return args.Value,nil`,
		"EchoLabel":          `return args.Value,nil`,
		"EchoGlyph":          `return args.Value,nil`,
		"EchoLetters":        `return args.Value,nil`,
		"EchoLetter":         `return args.Value,nil`,
		"EchoGlyphMap":       `return args.Value,nil`,
		"EchoPlainOrder":     `return args.Value,nil`,
		"EchoCheckedOrder":   `return args.Value,nil`,
		"EchoMapOrder":       `return args.Value,nil`,
		"EchoJSONOrder":      `return args.Value,nil`,
		"EchoCounted":        `return args.Value,nil`,
		"EchoNamed":          `return args.Value,nil`,
		"EchoRowList":        `return args.Value,nil`,
		"EchoRowPair":        `return args.Value,nil`,
		"EchoNestedRow":      `return args.Value,nil`,
		"EchoTicket":         `return args.Value,nil`,
		"EchoBucket":         `return args.Value,nil`,
		"EchoBucketSigned":   `return args.Value,nil`,
		"EchoVersioned":      `return args.Value,nil`,
		"EchoColor":          `return args.Value,nil`,
		"EchoColors":         `return args.Value,nil`,
		"EchoSteps":          `return args.Value,nil`,
		"EchoLimits":         `return args.Value,nil`,
		"EchoSpan":           `return args.Value,nil`,
		"EchoEpoch":          `return args.Value,nil`,
		"EchoCharSteps":      `return args.Value,nil`,
		"EchoChanges":        `return args.Value,nil`,
		"EchoRows":           `return args.Value,nil`,
		"EchoFixedBytes":     `return args.Value,nil`,
		"EchoFallible":       `return args.Value,nil`,
		"EchoOutcome":        `return args.Value,nil`,
		"EchoFaultCode":      `return args.Value,nil`,
		"EchoMany":           `return args.Value,nil`,
		"EchoTree":           `return args.Value,nil`,
		"EchoLeftPhase":      `return args.Value,nil`,
		"EchoRightPhase":     `return args.Value,nil`,
		"EchoLeftCode":       `return args.Value,nil`,
		"EchoRightCode":      `return args.Value,nil`,
		"EchoLeftRow":        `return args.Value,nil`,
		"EchoRightRow":       `return args.Value,nil`,
		"EchoViewSpec":       `return args.Value,nil`,
		"EchoWide":           `return args.Value,nil`,
		"WindowRequest":      `return args.Value.Signal+"/"+args.Direct,nil`,
		"EchoWindowConfig":   `return args.Value,nil`,
		"EchoEffects":        `return args.Value,nil`,
		"EchoConfig":         `return args.Value,nil`,
		"EchoAppConfig":      `return args.Value,nil`,
		"EchoBuildConfig":    `return args.Value,nil`,
		"EchoBundleConfig":   `return args.Value,nil`,
		"EchoSecurityConfig": `return args.Value,nil`,
		"EchoPluginConfig":   `return args.Value,nil`,
		"ReadSecurity":       `cfg,err:=tauricmd.CurrentConfig(ctx);return cfg.SecurityConfig(),err`,
		"ReadConfig":         `return tauricmd.CurrentConfig(ctx)`,
		"CurrentScreen":      `return tauricmd.CurrentMonitor(ctx)`,
		"PrimaryScreen":      `return tauricmd.PrimaryMonitor(ctx)`,
		"ScreenAt":           `return tauricmd.MonitorFromPoint(ctx,args.X,args.Y)`,
		"Screens":            `return tauricmd.AvailableMonitors(ctx)`,
		"Selection": `return tauricmd.PhysicalRect[int32,uint32]{
     Position:tauricmd.PhysicalPosition[int32]{X:int32(args.X),Y:-5},
     Size:tauricmd.PhysicalSize[uint32]{Width:3000000000,Height:85}},nil`,
		"ReadIcon": `if args.Value.Kind==tauricmd.JSImagePath{return IconPixels{},fmt.Errorf("paths disabled")}
    img,err:=args.Value.Resolve(ctx)
    if err!=nil{return IconPixels{},err}
    return IconPixels{Width:uint(img.Width),Height:uint(img.Height),Rgba:img.RGBA},nil`,
		"IconInput": `kind:="other"
    switch args.Value.Kind {
    case tauricmd.JSImagePath:kind="path"
    case tauricmd.JSImageBytes:kind="bytes"
    case tauricmd.JSImageResource:kind="resource"
    case tauricmd.JSImageRGBA:kind="rgba"
    }
    var progress uint64
    if args.Task.Progress!=nil{progress=*args.Task.Progress}
    return fmt.Sprintf("%s/%d",kind,progress),nil`,
		"EchoView":        `return args.Value,nil`,
		"EchoTheme":       `return args.Value,nil`,
		"EchoLayout":      `return args.Value,nil`,
		"EchoPalette":     `return args.Value,nil`,
		"EchoPreferences": `return args.Value,nil`,
		"EchoProfiles":    `return args.Value,nil`,
		"EchoFilter":      `value:=args.Value;value.Cached=value.Query=="cached";return value,nil`,
		"EchoDisplay":     `return args.Value,nil`,
		"Ping":            `return "ready",nil`,

		"EchoConditionalPage": `return args.Value,nil`,

		"OpenRecord": `note:=""
            if args.Note!=nil{note=*args.Note}
            return fmt.Sprintf("%d-%s",args.ItemID,note),nil`,
		"SaveItem":      `return fmt.Sprintf("%s-%t-%d",args.FirstName,args.Enabled,args.Count),nil`,
		"EchoRecord":    `return args.Record,nil`,
		"ListBytes":     `return args.Data,nil`,
		"EchoPacket":    `return args.Packet,nil`,
		"EchoParts":     `return args.Parts,nil`,
		"OptionalBytes": `return args.Data,nil`,
		"EchoCounts":    `return args.Counts,nil`,
		"EchoSizes":     `return args.Sizes,nil`,
		"Optional":      `return args.Flag,nil`,
		"InspectRequest": `request,ok:=tauricmd.RequestFromContext(ctx)
    if !ok{return nil,fmt.Errorf("missing request")}
    var header any
    if h,ok:=ipc.HeaderFromContext(ctx,"x-example");ok{header=h}
    kind:="json"
    var value any=json.RawMessage(request.Body)
    if request.Raw {kind="raw";value=tauricmd.Bytes(request.Body)}
    var result ipc.TauriObject
    result.Field("kind",kind)
    result.Field("value",value)
    result.Field("header",header)
    return request.JSONValue(result)`,
		"RawReply": `request,ok:=tauricmd.RequestFromContext(ctx)
    if !ok{return nil,fmt.Errorf("missing request")}
    if request.Raw {return request.Body,nil}
    return []byte{1,0,255},nil`,
		"InspectMixed": `h,_:=ipc.HeaderFromContext(ctx,"x-example")
    return args.Name+":"+h,nil`,
		"RejectValue":    `return tauricmd.Reject(args.Value)`,
		"RejectAsync":    `return "",tauricmd.Reject(map[string]any{"message":"다시 시도","code":3})`,
		"Ratio":          `switch args.Kind{case 0:return math.NaN(),nil;case 1:return math.Inf(1),nil;case 2:return math.Inf(-1),nil};return .125,nil`,
		"Readings":       `return []float64{3.5,math.NaN(),1.25,math.Inf(-1)},nil`,
		"Counts":         `return nil,nil`,
		"Flags":          `return map[bool]string{true:"yes",false:"no"},nil`,
		"OptionalCounts": `if !args.Present{return nil,nil};var v map[string]uint;return &v,nil`,
		"EchoSwitches":   `return args.States,nil`,
		"EchoCodes":      `return args.Codes,nil`,
		"EchoPorts":      `return args.Ports,nil`,
		"Measurements":   `return Measurements{Samples:[]float32{1.5,float32(math.Inf(-1))},Totals:map[bool]float64{false:math.NaN(),true:2.5}},nil`,
		"RejectCounts":   `var v map[string]uint;if !args.Present{return tauricmd.Reject((*map[string]uint)(nil))};return tauricmd.Reject(&v)`,
		"StreamMaps": `out,err:=b.openChannel(ctx,args.Output)
		if err!=nil{return err}
		defer out.Close()
		var empty map[bool]float64
		if err:=out.Send(&empty);err!=nil{return err}
		if err:=out.Send(nil);err!=nil{return err}
		return out.Send(map[bool]float64{true:math.NaN(),false:1.5})`,
		"StreamNested": `out,err:=args.Watch.Output.ChannelOn(ctx)
		if err!=nil{return err}
		defer out.Close()
		return out.Send("ready")`,
		"InspectWindow": `return []string{ipc.NativeWindowLabelFromContext(ctx),ipc.NativeWebviewLabelFromContext(ctx),ipc.NativeWindowLabelFromContext(ctx),stateSession.Inner().Value,args.Input.Caption},nil`,
		"LookupItem":    `return "editor:"+args.Text,nil`,
		"LookupItem2":   `return "numbered",nil`,
		"LookupItem3":   `return fmt.Sprintf("viewer:%d",args.Index),nil`,
		"OnDesktop":     `return "desktop",nil`,
		"OnMobile":      `return "mobile",nil`,
		"OnWindows":     `return "windows",nil`,
		"OnApple":       `return "apple",nil`,
		"OnLinux":       `return "linux",nil`,
		"ViaRequest": `request,ok:=tauricmd.RequestFromContext(ctx)
    if !ok{return nil,fmt.Errorf("missing request")}
    if request.Raw {return request.Body,nil}
    return []byte{1,0,255},nil`,
		"ViaChannel": `out,err:=b.openChannel(ctx,args.Output)
        if err!=nil{return err}
        defer out.Close()
        return out.Send(ipc.NativeWindowLabelFromContext(ctx))`,
		"ViaListener": `out,err:=args.Listener.Id.ChannelOn(ctx)
        if err!=nil{return err}
        defer out.Close()
        return out.Send(args.Input.Caption)`,
		"RegisteredFirst": `return "text:"+args.Text,nil`,
		"DefaultRoute":    `return fmt.Sprintf("other:%d",args.Code),nil`,
		"DesktopRoute":    `return "desktop",nil`,
		"ClientLabel":     `return fmt.Sprintf("mobile:%d",args.Number),nil`,
		"ClientLabel2":    `return "desktop:"+args.Alias,nil`,
	})
}

// These are Linux profile, menu and path results. Native profile tests use
// isolated app directories and their own platform-specific expectations.
func TestMigratedCore13Webview(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Tauri 2.13 Linux profile, menu and sidecar reference")
	}
	compareMigratedWebview(t, "core13", "2.13.1", "path/filepath", map[string]string{
		"ExeDir": `exe,err:=os.Executable();return filepath.Dir(exe),err`,
	})
}

// Tauri 2.13 changed the Linux layout of unstable webviews. Compare both
// versions of the same page, including the viewport reported by each document.
func TestMigratedChildWebviews(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Tauri GTK layout references")
	}
	for _, version := range []string{"2.12.7", "2.13.1"} {
		t.Run(version, func(t *testing.T) {
			compareMigratedWebview(t, "childviews", version, "path/filepath", map[string]string{
				"CallingView": `window,err:=gourirt.WindowFromContext(ctx)
    if err!=nil{return "",err}
    view,err:=gourirt.WebviewFromContext(ctx)
    if err!=nil{return "",err}
    app,err:=gourirt.AppHandleFromContext(ctx)
    if err!=nil{return "",err}
    parent,ok:=app.GetWindow(view.WindowLabel())
    if !ok||parent!=window||view.Window()!=window{return "",fmt.Errorf("wrong webview parent")}
    current,ok:=app.GetWebview(view.Label())
    if !ok||current!=view||app.Webviews()[view.Label()]!=view||app.Windows()[window.Label()]!=window{return "",fmt.Errorf("wrong manager")}
    _,pair:=app.GetWebviewWindow(view.Label())
    if pair!=(app.WebviewWindows()[view.Label()]!=nil){return "",fmt.Errorf("wrong webview window")}
    if err:=view.Eval("window.__commandHits = (window.__commandHits || 0) + 1");err!=nil{return "",err}
    return window.Label()+"/"+view.Label(),nil`,
				"NeedWhole": `window,err:=gourirt.WebviewWindowFromContext(ctx)
    if err!=nil{return "",err}
    return window.Label(),nil`,
				"NeedBefore": `return fmt.Sprintf("%s:%d",ipc.NativeWindowLabelFromContext(ctx),args.Number),nil`,
				"NeedAfter":  `return fmt.Sprintf("%s:%d",ipc.NativeWindowLabelFromContext(ctx),args.Number),nil`,
				"ExeDir":     `exe,err:=os.Executable();return filepath.Dir(exe),err`,
			})
		})
	}
}

func TestMigratedAppMenu(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Tauri GTK menu references")
	}
	for _, version := range []string{"2.12.7", "2.13.1"} {
		t.Run(version, func(t *testing.T) {
			compareMigratedWebview(t, "appmenu", version, "", map[string]string{})
		})
		t.Run("setup-"+version, func(t *testing.T) {
			compareMigratedWebview(t, "appmenu-setup", version, "", map[string]string{})
		})
	}
}

func TestMigratedNativeListeners(t *testing.T) {
	for _, version := range []string{"2.12.7", "2.13.1"} {
		t.Run(version, func(t *testing.T) {
			compareMigratedWebview(t, "listeners", version, "", map[string]string{})
		})
	}
}

func TestMigratedTraySetup(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Tauri GTK tray references")
	}
	for _, version := range []string{"2.12.7", "2.13.1"} {
		t.Run(version, func(t *testing.T) {
			compareMigratedWebview(t, "traysetup", version, "", map[string]string{
				"Share": `view, err := gourirt.WebviewFromContext(ctx)
if err != nil { return 0, err }
table, err := gourirt.ResourcesFor(view)
if err != nil { return 0, err }
image, err := gourirt.GetResource[*gourirt.Image](table, uint32(args.Rid))
if err != nil { return 0, err }
tray, ok := gourirt.TrayByID(view, "page")
if !ok { return 0, fmt.Errorf("missing tray") }
defer tray.Close()
if err := tray.SetIcon(image); err != nil { return 0, err }
removed, ok := gourirt.RemoveTrayByID(tray.AppHandle(), "page")
if !ok { return 0, fmt.Errorf("already removed") }
removed.Close()
title := "Detached"
if err := tray.SetTitle(&title); err != nil { return 0, err }
id := "mirror"
mirror, err := gourirt.NewTrayIcon(b.app, gourirt.TrayIconOptions{ID:&id, Icon:image})
if err != nil { return 0, err }
defer mirror.Close()
innerID, err := gourirt.WithInnerTrayIcon(mirror, func(native gourirt.InnerTrayIcon) string { return native.ID() })
if err != nil || innerID != id { return 0, fmt.Errorf("inner tray ID = %q, %v", innerID, err) }
var borrowed gourirt.InnerTrayIcon
if err := mirror.WithInnerTrayIcon(func(n gourirt.InnerTrayIcon) { borrowed = n }); err != nil { return 0, err }
if _, _, err := borrowed.AppIndicator(); err == nil { return 0, fmt.Errorf("tray borrow escaped callback") }
if templated, err := mirror.IconIsTemplate(); err != nil || templated { return 0, fmt.Errorf("GTK template = %t, %v", templated, err) }
return uint(table.Add(image)), nil`,
			})
		})
	}
}

func TestMigratedDesktopStartup(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Tauri GTK startup and URI references")
	}
	for _, version := range []string{"2.12.7", "2.13.1"} {
		t.Run(version, func(t *testing.T) {
			compareMigratedWebview(t, "desktop-startup", version, "bytes", map[string]string{
				"Stream": `out, err := b.openChannel(ctx, args.Output)
					if err != nil { return err }
					defer out.Close()
					if err := out.Send([]byte{0, 197, 255}); err != nil { return err }
					if err := out.Send([]byte{1, 2, 3}); err != nil { return err }
					return out.Send(bytes.Repeat([]byte{42}, 4096))`,
			})
		})
	}
}

func TestMigratedWindowSetup(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Tauri GTK window references")
	}
	for _, version := range []string{"2.12.7", "2.13.1"} {
		t.Run(version, func(t *testing.T) {
			compareMigratedWebview(t, "setupwindows", version, "", map[string]string{})
		})
	}
}

func compareMigratedWebview(t *testing.T, fixture, version, extraImport string, bodies map[string]string) {
	t.Helper()
	if isWindowsSession0() {
		t.Skip("requires an interactive desktop webview")
	}
	guitest.Require(t)
	root := t.TempDir()
	setupMenu := fixture == "appmenu-setup"
	if setupMenu {
		fixture = "appmenu"
	}
	if err := os.CopyFS(root, os.DirFS(filepath.Join("testdata", fixture))); err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if setupMenu {
		write("src-tauri/src/main.rs", read(filepath.Join(root, "setup.rs")))
	}
	replies := "replies.json"
	if fixture == "setupwindows" {
		// With no window manager (the CI Xvfb session), GTK still reports a
		// resizable window at this point. Select the reference by display,
		// independently of the application's replies.
		wm, _ := exec.Command("xprop", "-root", "_NET_SUPPORTING_WM_CHECK").Output()
		if !bytes.Contains(wm, []byte("window id #")) {
			replies = "replies-xvfb.json"
		}
	}
	if fixture == "childviews" {
		replies = "replies-" + version + ".json"
	}
	if (fixture == "childviews" || fixture == "desktop-startup" || fixture == "setupwindows" || fixture == "appmenu" || fixture == "traysetup" || fixture == "listeners") && version == "2.12.7" {
		cargo := string(read(filepath.Join(root, "src-tauri/Cargo.toml")))
		write("src-tauri/Cargo.toml", []byte(strings.NewReplacer("=2.13.1", "=2.12.7", "=2.8.1", "=2.7.6").Replace(cargo)))
	}
	write("src-tauri/icon.png", read("../../e2e/parity/app/src-tauri/icons/32x32.png"))
	// The Go-only fixture needs just the dependency edge recorded by Cargo
	// when the reference was built, not the entire platform dependency graph.
	write("src-tauri/Cargo.lock", []byte(`version = 4
[[package]]
name = "wireexample"
version = "0.1.0"
dependencies = ["tauri"]
[[package]]
name = "tauri"
version = "`+version+`"
`))
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "backend")
	if _, err = Run(Options{SourcePath: root, OutputDir: dir, NoCompat: true, GouriRepoReplace: repo}); err != nil {
		t.Fatal(err)
	}
	if fixture == "traysetup" {
		main := string(read(filepath.Join(dir, "main.go")))
		if strings.Count(main, "gourirt.AddTrayIcon(") != 2 || strings.Contains(main, "gourirt.WithAppMenu(") {
			t.Fatal("expected two setup trays and no application menu")
		}
		for _, call := range []string{"OnMenuEvent:", "gourirt.WithOnTrayIconEvent(", "OnTrayIconEvent:", "event.ButtonState == gourirt.MouseButtonStateUp", "window.SetFocus()"} {
			if !strings.Contains(main, call) {
				t.Fatalf("missing tray callback code %q", call)
			}
		}
	}
	if fixture == "appmenu" {
		main := string(read(filepath.Join(dir, "main.go")))
		want := []string{"gourirt.WithAppMenu(", "gourirt.WithOnMenuEvent("}
		if setupMenu {
			want = []string{"gourirt.WithAppMenu(", "gourirt.SetAppMenu(", "gourirt.OnMenuEvent("}
		}
		for _, call := range want {
			if !strings.Contains(main, call) {
				t.Fatalf("missing menu call %s", call)
			}
		}
	}
	write("backend/dist/index.html", read(filepath.Join(root, "web/index.html")))
	if fixture == "desktop-startup" {
		write("backend/dist/reader.html", read(filepath.Join(root, "web/reader.html")))
	}

	// Only fill in the generated stubs. Keep registration, decoding, error
	// transport and response encoding identical to a new migration.
	code := string(read(filepath.Join(dir, "backend_migrated.go")))
	if fixture == "childviews" && !strings.Contains(code, `"github.com/choism4/gouri/pkg/ipc"`) {
		code = strings.Replace(code, "import (", "import (\n\"github.com/choism4/gouri/pkg/ipc\"\n", 1)
	}
	imports := "import (\n\"os\"\n"
	if fixture == "childviews" || fixture == "traysetup" {
		imports += "gourirt \"github.com/choism4/gouri/pkg/runtime\"\n"
	}
	if extraImport != "" {
		imports += "\"" + extraImport + "\"\n"
	}
	code = strings.Replace(code, "import (", imports, 1)
	bodies["Finish"] = `fmt.Println("__WIRE__"+args.Text)
            os.Exit(0)
            return nil`
	for method, body := range bodies {
		before, signature, ok := strings.Cut(code, "func (b *MigratedBackend) "+method+"(")
		if !ok {
			t.Fatalf("missing %s", method)
		}
		sig, stub, ok := strings.Cut(signature, "{\n")
		if !ok {
			t.Fatalf("missing %s body", method)
		}
		_, after, ok := strings.Cut(stub, "\n}")
		if !ok {
			t.Fatalf("unterminated %s", method)
		}
		code = before + "func (b *MigratedBackend) " + method + "(" + sig + "{\n" + body + "\n}" + after
	}
	write("backend/backend_migrated.go", []byte(code))
	bin := filepath.Join(root, "wireexample")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-mod=mod", "-o", bin, ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	cmd.Dir = dir
	if runtime.GOOS == "linux" {
		// The two views share localStorage with each other, never with
		// earlier runs or another copy of this fixture.
		home := t.TempDir()
		cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+home+"/config", "XDG_DATA_HOME="+home+"/data", "XDG_CACHE_HOME="+home+"/cache", "GDK_SCALE=1")
	}
	cmd.WaitDelay = 2 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	_, body, found := bytes.Cut(out, []byte("__WIRE__"))
	if err != nil || !found {
		t.Fatalf("run: %v\n%s\n%s", err, out, stderr.Bytes())
	}
	body, _, _ = bytes.Cut(body, []byte("\n"))
	var got, want []map[string]any
	if err = json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	reference := read(filepath.Join(root, replies))
	if err = json.Unmarshal(reference, &want); err != nil {
		t.Fatal(err)
	}
	// The captured Rust replies are for Linux. The three target-specific
	// handlers compile into different match arms on Windows and macOS.
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		target := map[string]string{"windows": "on_windows", "darwin": "on_apple"}[runtime.GOOS]
		for _, r := range want {
			switch r["name"] {
			case "on_linux":
				delete(r, "ok")
				r["err"] = "Command on_linux not found"
			case target:
				delete(r, "err")
				r["ok"] = strings.TrimPrefix(target, "on_")
			}
		}
	}
	if len(got) != len(want) || len(want) == 0 {
		for i := 0; i < min(len(got), len(want)); i++ {
			if !reflect.DeepEqual(got[i], want[i]) {
				t.Fatalf("%d responses, want %d. First difference at call %d: got %v, want %v", len(got), len(want), i, got[i], want[i])
			}
		}
		t.Fatalf("%d responses, want %d", len(got), len(want))
	}
	// Decoding into maps erases the key order seen by Object.keys and
	// JSON.stringify. Check the original serialized results as well.
	type wireResult struct {
		OK json.RawMessage `json:"ok"`
	}
	wireResults := func(data []byte) []wireResult {
		t.Helper()
		var rows []wireResult
		var compact bytes.Buffer
		if err := json.Compact(&compact, data); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(compact.Bytes(), &rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	actual, expected := wireResults(body), wireResults(reference)
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("call %d: got %v, want %v", i, got[i], want[i])
			continue
		}
		switch want[i]["ok"].(type) {
		case map[string]any, []any:
			if !bytes.Equal(actual[i].OK, expected[i].OK) {
				t.Errorf("call %d: %s serialized to %s, want %s", i, want[i]["name"], actual[i].OK, expected[i].OK)
			}
		}
	}
}
