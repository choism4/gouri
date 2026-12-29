package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func pluginApp(t *testing.T, conf, cargo, rust string) (Report, string) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "src-tauri")
	for name, text := range map[string]string{"tauri.conf.json": conf, "Cargo.toml": cargo, "src/lib.rs": rust} {
		file := filepath.Join(src, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	report, err := Run(Options{SourcePath: dir, OutputDir: filepath.Join(dir, "out"), GouriRepoReplace: repo})
	if err != nil {
		t.Fatal(err)
	}
	main, err := os.ReadFile(filepath.Join(dir, "out", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	return report, string(main)
}

// vetGenerated compiles what migrate has written.
func vetGenerated(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("go", "vet", ".")
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("go vet: %v\n%s", err, out)
	}
}

func TestPositionerCargoFeatures(t *testing.T) {
	for _, tc := range []struct{ dep, features, want string }{
		{`"2"`, "", "tauriplugin.PositionerWithoutTray()"},
		{`{version="2", features=["tray-icon"]}`, "", "tauriplugin.Positioner()"},
		{`"2"`, "[features]\ndefault = [\"tauri-plugin-positioner/tray-icon\"]\n", "tauriplugin.Positioner()"},
	} {
		_, main := pluginApp(t, `{"productName":"App","identifier":"com.example.app"}`, `[package]
name="app"
[dependencies]
tauri={version="2",features=["tray-icon"]}
tauri-plugin-positioner=`+tc.dep+"\n"+tc.features, `fn main(){tauri::Builder::default().plugin(tauri_plugin_positioner::init());}`)
		if !strings.Contains(main, tc.want) {
			t.Fatalf("%s %s: missing %s", tc.dep, tc.features, tc.want)
		}
	}
}

func TestMigrateAddsTheTranslatedPlugins(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"com.example.app","productName":"App","plugins":{
		"updater":{"pubkey":"a2V5","endpoints":["https://example.com/u"]},"shell":{"open":"^https://"},"opener":{"requireLiteralLeadingDot":false}}}`, `
[package]
name = "app"

[dependencies]
tauri = "2"
tauri-plugin-autostart = "2"
tauri-plugin-dialog = "2"
tauri-plugin-fs = "2"
tauri-plugin-global-shortcut = "2"
tauri-plugin-localhost = "2"
tauri-plugin-log = "2"
tauri-plugin-persisted-scope = { version = "2", features = ["protocol-asset"] }
tauri-plugin-os = "2"
tauri-plugin-store = "2"
tauri-plugin-sql = { version = "2", features = ["mysql"] }
state = { package = "tauri-plugin-window-state", version = "2" }

[dependencies.tauri-plugin-shell]
version = "2"

[target.'cfg(not(any(target_os = "android", target_os = "ios")))'.dependencies]
tauri-plugin-updater = "2"
tauri-plugin-single-instance = "2"
`, `fn run() { b.plugin(tauri_plugin_window_state::Builder::new().with_denylist(&["x"]).build()); app.global_shortcut().register("F1"); log::info!("x"); b.plugin(tauri_plugin_autostart::init(MacosLauncher::LaunchAgent, Some(vec!["--quiet"]))); use tauri_plugin_store::StoreExt; }`)
	want := []string{"single-instance", "window-state", "autostart", "dialog", "fs", "persisted-scope", "shell", "global-shortcut", "log", "os", "store", "sql", "updater"}
	if !slices.Equal(report.TauriPlugins, want) {
		t.Errorf("%q, want %q", report.TauriPlugins, want)
	}
	if len(report.Plugins) != 0 || !strings.Contains(main, "tauriplugin.SQL(tauriplugin.SQLDrivers(sqlmysql.Driver()))") || strings.Contains(main, "sqlpostgres") || strings.Contains(main, "sql.New(") {
		t.Errorf("%q", report.Plugins)
	}
	last := -1
	for _, call := range []string{"gourirt.WithTauriPlugins(", "tauriplugin.SingleInstance(", `tauriplugin.WindowState(tauriplugin.WithoutWindows("x"))`, "tauriplugin.Autostart()", "tauriplugin.Dialog()", "tauriplugin.FSWithOptions(tauriplugin.FSOptions{})", "tauriplugin.PersistedScope(tauriplugin.PersistedAssetScope())", "tauriplugin.ShellWithDecoder(shellencoding.Lookup)", "tauriplugin.GlobalShortcut()", "tauriplugin.Log()", "tauriplugin.OS()", "tauriplugin.Store()", "tauriplugin.Updater()"} {
		at := strings.Index(main, call)
		if at <= last {
			t.Errorf("%s is missing or in the wrong place", call)
		}
		last = at
	}
	for _, no := range []string{"tauriplugin.Opener()", "tauriplugin.Process()", "tauriplugin.Notification()"} {
		if strings.Contains(main, no) {
			t.Errorf("%s is not in Cargo.toml", no)
		}
	}
	all := strings.Join(report.Warnings, "\n")
	for _, w := range []string{"callback of tauri_plugin_single_instance", "plugins.opener has an effect only when", "tauriplugin.Shortcuts and", "tauriplugin.AutostartArgs", "tauriplugin.OpenStore", "for example slog.Info", "tauriplugin.Localhost(port)"} {
		if !strings.Contains(all, w) {
			t.Errorf("no warning about %q in %s", w, all)
		}
	}
	if strings.Contains(all, "plugins.shell") || strings.Contains(all, "plugins.updater") || strings.Contains(all, "tauri_plugin_updater") {
		t.Error(all)
	}
	conf, err := os.ReadFile(filepath.Join(report.OutputDir, "gouri.conf.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(conf)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(strings.Fields(string(cfg.PluginConfig("shell"))+string(cfg.PluginConfig("opener"))), ""); got != `{"open":"^https://"}{"requireLiteralLeadingDot":false}` {
		t.Error(got)
	}
	vetGenerated(t, report.OutputDir)
	if got := TranslatedPluginModules(report.TauriPlugins); !slices.Equal(got, []string{"@tauri-apps/plugin-window-state", "@tauri-apps/plugin-autostart", "@tauri-apps/plugin-dialog", "@tauri-apps/plugin-fs", "@tauri-apps/plugin-shell", "@tauri-apps/plugin-global-shortcut", "@tauri-apps/plugin-log", "@tauri-apps/plugin-os", "@tauri-apps/plugin-store", "@tauri-apps/plugin-sql", "@tauri-apps/plugin-updater"}) {
		t.Error(got)
	}
}

func TestMigrateDesktopGeolocationAndHaptics(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"com.example.example","app":{"withGlobalTauri":true}}`, `
[dependencies]
tauri="2"
tauri-plugin-geolocation="2"
tauri-plugin-haptics="2"`, `fn main(){
 tauri::Builder::default().plugin(tauri_plugin_geolocation::init()).plugin(tauri_plugin_haptics::init());
}`)
	for _, call := range []string{"tauriplugin.Geolocation()", "tauriplugin.Haptics()"} {
		if strings.Count(main, call) != 1 {
			t.Errorf("missing or repeated %s in %s", call, main)
		}
	}
	if got := TranslatedPluginModules(report.TauriPlugins); !slices.Equal(got, []string{"@tauri-apps/plugin-geolocation", "@tauri-apps/plugin-haptics"}) {
		t.Error(got)
	}
}

func TestMigrateAddsTheOtherPlugins(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"com.example.app","productName":"App","plugins":{
		"deep-link":{"desktop":{"schemes":["one","t\"wo"]}},"cli":{"args":[]}}}`, `
[dependencies]
tauri = "2"
tauri-plugin-single-instance = { version = "2", features = ["deep-link"] }
tauri-plugin-cli = "2"
tauri-plugin-clipboard-manager = "2"
tauri-plugin-deep-link = "2"
tauri-plugin-http = { version = "2", default-features = false, features = ["rustls-tls", "unsafe-headers"] }
tauri-plugin-sql = { version = "2", features = ["sqlite", "postgres"] }
tauri-plugin-store = "2"
tauri-plugin-upload = "2"
tauri-plugin-websocket = "2"
tauri-plugin-stronghold = "2"
`, "let m = app.cli().matches()?; tauri_plugin_sql::Builder::default().add_migrations(\"sqlite:a.db\", steps).build()")
	if len(report.Plugins) != 0 {
		t.Errorf("%q", report.Plugins)
	}
	if want := []string{"single-instance", "deep-link", "store", "sql", "cli", "clipboard-manager", "upload", "websocket", "http"}; !slices.Equal(report.TauriPlugins, want) {
		t.Errorf("%q, want %q", report.TauriPlugins, want)
	}
	for _, want := range []string{"}, tauriplugin.ForwardDeepLinks()),", "tauriplugin.DeepLink(),", "tauriplugin.SQL(tauriplugin.SQLDrivers(tauriplugin.SQLite(), sqlpostgres.Driver())),", "tauriplugin.CLI(),", "tauriplugin.HTTP(tauriplugin.HTTPUnsafeHeaders(), tauriplugin.HTTPNoCookies()),"} {
		if !strings.Contains(main, want) {
			t.Errorf("main.go has no %s", want)
		}
	}
	all := strings.Join(report.Warnings, "\n")
	if !strings.Contains(all, "tauriplugin.SQLMigrations") || strings.Contains(all, "tauriplugin.SQL has SQLite only") {
		t.Error(all)
	}
	if !strings.Contains(all, "tauri-plugin-stronghold has no counterpart") || !strings.Contains(all, "tauriplugin.CommandLine") || strings.Contains(all, "clipboard-manager has no") || strings.Contains(all, "is not supported") {
		t.Error(all)
	}
	vetGenerated(t, report.OutputDir)
}

func TestFeaturesOfCrates(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte(`
[dependencies]
a = { version = "1", default-features = false }
b = { version = "1", default-features = false, features = ["cookies"] }
c = { version = "1", features = ["x"] }
d = "1"
e = { version = "1", default-features = false }
f = { version = "1", default-features = false, features = ["default"] }

[target.'cfg(windows)'.dependencies]
a = { version = "1", default-features = false, features = ["x"] }
e = "1"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	crates := cratesOf(dir)
	for name, want := range map[string][2]bool{"a": {true, true}, "b": {false, false}, "c": {true, false}, "d": {}, "e": {}, "f": {}, "none": {}} {
		if got := [2]bool{crates[name].has("x"), crates[name].has("-cookies")}; got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

func TestMigrateCLINeedsItsSettings(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"com.example.app"}`, "[dependencies]\ntauri-plugin-cli = \"2\"\n", "")
	if len(report.Plugins) != 0 || strings.Contains(main, "cli.") || !strings.Contains(strings.Join(report.Warnings, "\n"), "needs plugins.cli") {
		t.Error(report.Plugins, report.Warnings)
	}
}

func TestMigrateWithoutPlugins(t *testing.T) {
	// The updater without settings would keep the application from starting.
	report, main := pluginApp(t, `{"identifier":"com.example.app","plugins":{"shell":{"open":true}}}`, "[dependencies]\ntauri = \"2\"\ntauri-plugin-updater = \"2\"\n", "")
	if len(report.TauriPlugins) != 0 || strings.Contains(main, "tauriplugin") {
		t.Error(report.TauriPlugins, main)
	}
	if !strings.Contains(strings.Join(report.Warnings, "\n"), "plugins.shell has an effect only when") {
		t.Error(report.Warnings)
	}
}

func TestMigrateStaticOpenerAndLoginArgs(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.tools"}`, `[package]
name="tools"
version="1.0.0"
[dependencies]
tauri-plugin-opener="2"
tauri-plugin-autostart="2"
tauri-plugin-store="2"
tauri-plugin-global-shortcut="2"
`, `
    use tauri_plugin_autostart::MacosLauncher;
    use tauri_plugin_opener::Builder as LinkBuilder;
    const LOGIN:&str="--from-login";
    const APP_NAME:&str="Tools";
    fn run(){
        b.plugin(LinkBuilder::new().open_js_links_on_click(false).build())
            .plugin(tauri_plugin_store::Builder::default().build())
            .plugin(tauri_plugin_global_shortcut::Builder::new().build())
            .plugin({
                let opts=tauri_plugin_autostart::Builder::new()
                    .args([LOGIN,"--hidden"])
                    .arg("a,b").app_name(APP_NAME);
                #[cfg(target_os="macos")]
                let opts=opts.macos_launcher(MacosLauncher::LaunchAgent);
                opts.build()
            });
    }`)
	for _, want := range []string{
		"tauriplugin.Opener(tauriplugin.OpenLinksOnClick(false))",
		`tauriplugin.AutostartArgs("--from-login", "--hidden")`,
		`tauriplugin.AutostartArgs("a,b")`,
		`tauriplugin.AutostartName("Tools")`,
		"tauriplugin.Store()", "tauriplugin.GlobalShortcut()",
	} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(strings.Join(report.Warnings, "\n"), "with a Builder") || strings.Contains(main, "AutostartAppleScript") {
		t.Error(report.Warnings)
	}
	vetGenerated(t, report.OutputDir)
}

func TestMigrateConditionalLauncher(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.login"}`, `[package]
name="login"
version="1.0.0"
[dependencies]
tauri-plugin-autostart="2"
`, `fn run() {
        let launcher=tauri_plugin_autostart::Builder::new().arg("--wait");
        #[cfg(target_os="macos")]
        let launcher=launcher.macos_launcher(tauri_plugin_autostart::MacosLauncher::AppleScript);
        let launcher=launcher.arg("start");
        b.plugin(launcher.build());
    }`)
	last := -1
	for _, want := range []string{`tauriplugin.AutostartArgs("--wait")`, `if runtime.GOOS == "darwin"`, "tauriplugin.AutostartAppleScript()", `tauriplugin.AutostartArgs("start")`, "tauriplugin.Autostart(loginOpts...)"} {
		i := strings.Index(main, want)
		if i <= last {
			t.Errorf("missing or out of order: %s", want)
		}
		last = i
	}
	vetGenerated(t, report.OutputDir)
}

func TestMigrateAppDependentOptionsWarn(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.tools"}`, `[package]
name="tools"
version="1.0.0"
[dependencies]
tauri-plugin-opener="2"
tauri-plugin-autostart="2"
tauri-plugin-store="2"
`, `fn run(){
        b.plugin(tauri_plugin_opener::Builder::default().open_js_links_on_click(settings.open).build())
         .plugin(tauri_plugin_store::Builder::new().register_serialize_fn("save", save).build())
         .plugin(tauri_plugin_autostart::Builder::new().args(["one",args.extra]).build());
    }`)
	for _, name := range []string{"opener", "autostart", "store"} {
		if !strings.Contains(strings.Join(report.Warnings, "\n"), "tauri_plugin_"+name+" with a Builder") {
			t.Errorf("missing warning for %s", name)
		}
	}
	if strings.Contains(main, "tauriplugin.AutostartArgs(") || strings.Contains(main, "OpenLinksOnClick(") {
		t.Error("partial options")
	}
}

func TestShellEncodingDependency(t *testing.T) {
	for _, plugin := range []string{"shell", "store"} {
		t.Run(plugin, func(t *testing.T) {
			report, main := pluginApp(t, `{"identifier":"org.example.app","productName":"App"}`, "[dependencies]\ntauri-plugin-"+plugin+"=\"2\"\n", "")
			mod, err := os.ReadFile(filepath.Join(report.OutputDir, "go.mod"))
			if err != nil {
				t.Fatal(err)
			}
			want := plugin == "shell"
			if strings.Contains(string(mod), "golang.org/x/text ") != want || strings.Contains(main, "pkg/tauriplugin/shellencoding") != want || strings.Contains(main, "tauriplugin.ShellWithDecoder(shellencoding.Lookup)") != want {
				t.Errorf("decoder import and dependencies do not match plugin %s", plugin)
			}
		})
	}
}

func TestSQLFeatureMatrix(t *testing.T) {
	for mask := 0; mask < 8; mask++ {
		var features []string
		for i, name := range []string{"sqlite", "mysql", "postgres"} {
			if mask&(1<<i) != 0 {
				features = append(features, `"`+name+`"`)
			}
		}
		t.Run(strings.Join(features, "+"), func(t *testing.T) {
			report, main := pluginApp(t, `{"identifier":"org.example.app","productName":"App","plugins":{"sql":{"preload":[]}}}`,
				"[dependencies]\ntauri-plugin-sql={version=\"2\", features=["+strings.Join(features, ",")+"]}\n", "")
			if !slices.Equal(report.TauriPlugins, []string{"sql"}) || len(report.Plugins) != 0 {
				t.Fatalf("plugins %v, %v", report.TauriPlugins, report.Plugins)
			}
			data, err := os.ReadFile(filepath.Join(report.OutputDir, "go.mod"))
			if err != nil {
				t.Fatal(err)
			}
			got := string(data)
			for needle, want := range map[string]bool{
				"tauriplugin.SQL(),":          mask == 1,
				"tauriplugin.SQLDrivers()":    mask == 0,
				"tauriplugin.SQLite()":        mask&1 != 0 && mask != 1,
				"sqlmysql.Driver()":           mask&2 != 0,
				"sqlpostgres.Driver()":        mask&4 != 0,
				"pkg/tauriplugin/sqlmysql":    mask&2 != 0,
				"pkg/tauriplugin/sqlpostgres": mask&4 != 0,
			} {
				if strings.Contains(main, needle) != want {
					t.Errorf("main.go contains %q, want %v", needle, want)
				}
			}
			for needle, want := range map[string]bool{
				"github.com/go-mysql-org/go-mysql ": mask&2 != 0,
				"github.com/pingcap/errors ":        mask&2 != 0,
				"github.com/jackc/pgx/v5 ":          mask&4 != 0,
				"github.com/jackc/puddle/v2 ":       mask&4 != 0,
				"golang.org/x/text ":                mask&6 != 0,
				"github.com/ebitengine/purego ":     true,
				"golang.org/x/net ":                 true,
			} {
				if strings.Contains(got, needle) != want {
					t.Errorf("go.mod contains %q, want %v", needle, want)
				}
			}
		})
	}
}

func TestMigrateUpdaterZip(t *testing.T) {
	const conf = `{"identifier":"org.example.updates","plugins":{"updater":{"pubkey":"a2V5"}}}`
	const opt = "tauriplugin.Updater(tauriplugin.UpdateWithoutZip())"
	for _, tc := range []struct {
		dependency string
		noZip      bool
	}{
		{`"2"`, false},
		{`{ version="2",default-features=false,features=["rustls-tls"] }`, true},
		{`{ version="2",default-features=false,features=["zip"] }`, false},
		{`{ version="2",default-features=false,features=["default"] }`, false},
	} {
		_, main := pluginApp(t, conf, `[dependencies]
tauri="2"
tauri-plugin-updater=`+tc.dependency, "")
		if strings.Contains(main, opt) != tc.noZip || strings.Contains(main, "tauriplugin.Updater()") == tc.noZip {
			t.Errorf("updater %s: unexpected zip option", tc.dependency)
		}
	}
	report, main := pluginApp(t, conf, `[package]
name="updates"
version="0.1.0"
edition="2021"
[dependencies]
tauri="2"
up={package="tauri-plugin-updater",version="2",default-features=false}
[target.'cfg(windows)'.dependencies]
up={package="tauri-plugin-updater",version="2",default-features=false,features=["zip"]}`, "")
	if strings.Count(main, opt) != 1 || strings.Count(main, "tauriplugin.Updater()") != 1 || !strings.Contains(main, `runtime.GOOS == "windows"`) {
		t.Errorf("wrong target-specific updater calls: %s", main)
	}
	vetGenerated(t, report.OutputDir)
}

func TestMigrateTargetPlugins(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.notes"}`, `[dependencies]
tauri="2"
tauri-plugin-store="2"
tauri-plugin-sql={version="2",features=["postgres"]}
[target.'cfg(windows)'.dependencies]
tauri-plugin-shell="2"
tauri-plugin-sql={version="2",features=["sqlite"]}
[target.aarch64-apple-darwin.dependencies]
tauri-plugin-process="2"`, "")
	if !slices.Contains(report.TauriPlugins, "shell") || !slices.Contains(report.TauriPlugins, "process") {
		t.Fatal(report.TauriPlugins)
	}
	for _, fragment := range []string{
		`if runtime.GOOS == "windows" {`, `if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {`,
		`tauriplugin.SQLDrivers(tauriplugin.SQLite(), sqlpostgres.Driver())`,
		`tauriplugin.SQLDrivers(sqlpostgres.Driver())`, `tauriplugin.ShellWithDecoder(shellencoding.Lookup)`, `tauriplugin.Process()`,
	} {
		if !strings.Contains(main, fragment) {
			t.Errorf("missing %q in generated main", fragment)
		}
	}
	if strings.Count(main, "tauriplugin.Store(") != 1 || strings.Count(main, "tauriplugin.SQL(") != 2 || strings.Contains(main, "sqlmysql") {
		t.Error("incorrect plugin variants")
	}
	vetGenerated(t, report.OutputDir)
}

func TestMigrateOverlayPluginSelections(t *testing.T) {
	_, _, _, out := migrated(t, map[string]string{
		"src-tauri/tauri.conf.json":       `{"identifier":"org.example.notes"}`,
		"src-tauri/tauri.linux.conf.json": `{"build":{"features":["data"]}}`,
		"src-tauri/Cargo.toml": `[dependencies]
tauri="2"
store={package="tauri-plugin-store",optional=true,version="2"}
[features]
data=["dep:store"]`,
	})
	data, err := os.ReadFile(filepath.Join(out, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	main := string(data)
	if !strings.Contains(main, `if runtime.GOOS == "linux" {`) || strings.Count(main, "tauriplugin.Store(") != 1 {
		t.Errorf("plugin does not follow platform's build.features")
	}
}

func TestStoreBuilderCodecWarning(t *testing.T) {
	report, source := pluginApp(t, `{"identifier":"org.example.file"}`, "[dependencies]\ntauri-plugin-store=\"2\"\n", `
	fn main() {
		tauri::Builder::default().plugin(tauri_plugin_store::Builder::default()
			.default_serialize_fn(encode)
			.register_deserialize_fn("compact".into(), decode)
			.build());
	}
	`)
	if !strings.Contains(strings.Join(report.Warnings, "\n"), "tauriplugin.StoreWithCodecs") || !strings.Contains(source, "tauriplugin.Store(") {
		t.Fatalf("custom store: warnings %v\n%s", report.Warnings, source)
	}
}

func TestSingleInstanceBuilderOptions(t *testing.T) {
	const conf = `{"productName":"Reader","identifier":"org.example.reader"}`
	const cargo = `[package]
name="reader"
version="1.0.0"
[dependencies]
tauri-plugin-single-instance={version="2",features=["deep-link","semver"]}
`
	const callback = `.callback(|_app,args,cwd| { println!("{:?} {}", args,cwd); }).build()`
	tests := []struct {
		name, rust, want string
		unresolved       bool
	}{
		{"direct", `const ID:&str="org.example.shared"; fn run(){
			tauri::Builder::default().plugin(tauri_plugin_single_instance::Builder::new().dbus_id(ID)` + callback + `);
		}`, `tauriplugin.DBusID("org.example.shared")`, false},
		{"linux", `use tauri_plugin_single_instance::Builder as Single;
		fn run(){
			let single=Single::new();
			#[cfg(target_os="linux")]
			let single=single.dbus_id("org.example.shared");
			tauri::Builder::default().plugin(single.build());
		}`, `instanceID = tauriplugin.DBusID("org.example.shared")`, false},
		{"dynamic", `fn run(){tauri::Builder::default().plugin(tauri_plugin_single_instance::Builder::new().dbus_id(based_on_env())` + callback + `);}`, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, main := pluginApp(t, conf, cargo, tc.rust)
			warnings := strings.Join(report.Warnings, "\n")
			if !strings.Contains(warnings, "callback of tauri_plugin_single_instance") || strings.Contains(warnings, "tauriplugin.DBusID") != tc.unresolved {
				t.Fatalf("warnings %s", warnings)
			}
			for _, part := range []string{tc.want, "tauriplugin.ForwardDeepLinks()", "tauriplugin.SingleInstanceSemver()"} {
				if part != "" && strings.Count(main, part) != 1 {
					t.Errorf("expected one %s", part)
				}
			}
			if tc.unresolved && strings.Contains(main, "tauriplugin.DBusID(") {
				t.Fatal("invented a D-Bus identifier")
			}
			if tc.name == "linux" {
				if !strings.Contains(main, `runtime.GOOS == "linux"`) {
					t.Error("missing platform guard")
				}
				vetGenerated(t, report.OutputDir)
			}
		})
	}
}

func TestHTTPCompressionFeatures(t *testing.T) {
	for bits := 0; bits < 16; bits++ {
		var features []string
		for i, name := range []string{"gzip", "deflate", "brotli", "zstd"} {
			if bits&(1<<i) != 0 {
				features = append(features, `"`+name+`"`)
			}
		}
		t.Run(strings.Join(features, "+"), func(t *testing.T) {
			report, main := pluginApp(t, `{"identifier":"org.example.app","productName":"App"}`,
				"[dependencies]\ntauri-plugin-http={version=\"2.10\",features=["+strings.Join(features, ",")+"]}\n", "")
			raw, err := os.ReadFile(filepath.Join(report.OutputDir, "go.mod"))
			if err != nil {
				t.Fatal(err)
			}
			for name, want := range map[string]bool{
				"tauriplugin.HTTP()":     bits == 0,
				"tauriplugin.HTTPGzip()": bits&1 != 0, "tauriplugin.HTTPDeflate()": bits&2 != 0,
				"tauriplugin.HTTPBrotli(httpbrotli.Open)": bits&4 != 0, "tauriplugin.HTTPZstd(httpzstd.Open)": bits&8 != 0,
				"pkg/tauriplugin/httpbrotli": bits&4 != 0, "pkg/tauriplugin/httpzstd": bits&8 != 0,
			} {
				if strings.Contains(main, name) != want {
					t.Errorf("main.go contains %q, want %t", name, want)
				}
			}
			for module, want := range map[string]bool{"github.com/andybalholm/brotli ": bits&4 != 0, "github.com/klauspost/compress ": bits&8 != 0} {
				if strings.Contains(string(raw), module) != want {
					t.Errorf("go.mod contains %q, want %t", module, want)
				}
			}
		})
	}
}

func TestHTTPSharedClientFeatures(t *testing.T) {
	const conf = `{"identifier":"org.example.app","productName":"App"}`
	const header = `[package]
name="http-example"
version="0.1.0"
edition="2021"
resolver="`
	for _, tc := range []struct {
		name, resolver, other string
		deflate, brotli       bool
	}{
		{"direct", "2", `reqwest={version="0.12",features=["deflate"]}`, true, false},
		{"separate", "2", `reqwest={version="0.13",features=["deflate"]}`, false, false},
		{"aliased", "2", `client={package="reqwest",version="=0.12.28"}
[features]
default=["client/brotli"]`, false, true},
		{"disabled", "2", `reqwest={optional=true,version="0.12",features=["deflate"]}`, false, false},
		{"build", "1", `[build-dependencies]
reqwest={version="0.12",features=["deflate"]}`, true, false},
		{"separate-build", "2", `[build-dependencies]
reqwest={version="0.12",features=["deflate"]}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, main := pluginApp(t, conf, header+tc.resolver+`"
[dependencies]
tauri-plugin-http="2"
`+tc.other, "")
			if strings.Contains(main, "HTTPDeflate()") != tc.deflate || strings.Contains(main, "HTTPBrotli(") != tc.brotli {
				t.Errorf("wrong client decoders: %s", tc.other)
			}
		})
	}
}
