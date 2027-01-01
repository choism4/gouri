package migrate

import (
	"strings"
	"testing"
)

func menuAppSource(body string) string {
	return `use tauri::menu::*;
 fn main() {
   tauri::Builder::default()
   .menu(move |app| {` + body + `})
   .run(tauri::generate_context!()).unwrap();
 }`
}

func TestBuilderMenu(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"builder", `
    let file=tauri::menu::SubmenuBuilder::with_id(app,"file","&File")
    .text("open","열기 🚪").separator().check("flag","Active").quit_with_text("Leave").build()?;
    let edit=SubmenuBuilder::new(app,"Edit").id("edit").enabled(false).copy().paste().build()?;
    MenuBuilder::with_id(app,"root").item(&file).items(&[&edit]).build()
 `, []string{`ID: "root"`, `ID: "file"`, `Label: "&File"`, `ID: "open"`, `Label: "열기 🚪"`, `Role: "Separator"`, `ID: "flag"`, `Checked:`, `Role: "Quit"`, `Label: "Leave"`, `ID: "edit"`, `Enabled:`, `Role: "Copy"`, `Role: "Paste"`}},
		{"constructors", `
    let item=MenuItem::with_id(app,"open","Open",false,Some("CmdOrCtrl+O"))?;
    let check=CheckMenuItem::with_id(app, "dark","Night", true, false,None::<&str>)?;
    let close=PredefinedMenuItem::close_window(app, Some("Close this"))?;
    let nested=Submenu::with_id_and_items(app,"nested","More",true,&[&check])?;
    let file=Submenu::with_items(app, "File",true,&[&item, &nested, &close])?;
    Menu::with_items(app,&[&file])
 `, []string{`Label: "File"`, `ID: "open"`, `Enabled:`, `Accelerator: "CmdOrCtrl+O"`, `ID: "nested"`, `ID: "dark"`, `Checked:`, `Role: "CloseWindow"`}},
		{"owned", `
    let leaf = MenuItemBuilder::with_id("leaf","Leaf").accelerator("Ctrl+L").enabled(false).build(app)?;
    let tick = CheckMenuItemBuilder::with_id("tick","Tick").checked(true).build(app)?;
    let view = SubmenuBuilder::new(app,"&View").items(&[&leaf, &tick]).build()?;
    let menu = MenuBuilder::new(app).item(&view).build()?;
    Ok(menu)
 `, []string{`Label: "&View"`, `ID: "leaf"`, `Accelerator: "Ctrl+L"`, `ID: "tick"`, `Checked:`}},
		{"empty", `Menu::with_id(app,"empty")`, []string{`ID: "empty"`}},
		{"default", `tauri::menu::Menu::default(app)`, []string{"Default: true"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			report, main := pluginApp(t, setupActionsConfig, setupActionsCargo, menuAppSource(tt.body))
			if strings.Count(main, "gourirt.WithAppMenu(") != 1 || strings.Contains(main, "Add gourirt.WithMenu(") || strings.Contains(strings.Join(report.Warnings, " "), "WithAppMenu") {
				t.Fatalf("expected one installed menu, warnings %v", report.Warnings)
			}
			_, tail, _ := strings.Cut(main, "gourirt.WithAppMenu(")
			for _, want := range tt.want {
				_, rest, ok := strings.Cut(tail, want)
				if !ok {
					t.Fatalf("missing %s in %s", want, strings.Split(tail, "if smokeMode")[0])
				}
				tail = rest
			}
		})
	}
}

func TestBuilderMenuNeedsCompleteSource(t *testing.T) {
	const before = `let file=SubmenuBuilder::new(app,"File").text("save","Save").build()?;`
	for _, s := range []string{
		`Menu::with_items(app,&[&file,&unknown])`,
		`if active { return Menu::new(app); } Menu::with_items(app,&[&file])`,
		`MenuBuilder::new(other).item(&file).build()`,
		`let _=report();MenuBuilder::new(app).item(&file).build()`,
		`MenuBuilder::new(app).item(&file).text("id",translate()).build()`,
		`MenuBuilder::new(app).item(&file).item(&file).build()`,
		`MenuBuilder::new(app).item(&file).build().or_else(|_| other())`,
		`let file=external();Menu::with_items(app,&[&file])`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, menuAppSource(before+s))
		if strings.Contains(main, "\topts = append(opts, gourirt.WithAppMenu(") || !strings.Contains(strings.Join(r.Warnings, " "), "WithAppMenu") {
			t.Errorf("lost manual menu warning for %s %v", s, r.Warnings)
		}
	}
}

func TestSetupMenuOrder(t *testing.T) {
	source := `use tauri::menu::*;
` + desktopSetupSource(`
let main=state.get_webview_window("main").unwrap();
main.set_title("before")?;
let root=Menu::with_id(state.handle(),"start")?;
let file=Submenu::with_id(state,"file","File",true)?;
let add=MenuItem::with_id(state,"add","Add",false,Some("CmdOrCtrl+A"))?;
file.append(&add)?;
file.append_items(&[&PredefinedMenuItem::separator(state)?,&PredefinedMenuItem::quit(state,None)?])?;
root.append(&file)?;
state.handle().set_menu(root)?;
main.set_title("after")?;
let root=MenuBuilder::with_id(state,"finish")
 .item(&SubmenuBuilder::new(state,"Colors").check("on","Red").build()?).build()?;
state.set_menu(root).expect("menu");
#[cfg(target_os="macos")]{
 state.set_menu(Menu::default(state.handle())?)?;
}`)
	source = strings.Replace(source, ".setup(", `.menu(|app|Menu::with_id(app,"early")).setup(`, 1)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	if strings.Contains(strings.Join(r.Warnings, " "), "WithSetup") || strings.Contains(main, "Add gourirt.WithMenu(") {
		t.Fatalf("complete setup %v", r.Warnings)
	}
	for _, want := range []string{
		"gourirt.WithAppMenu(", `ID: "early"`,
		"gourirt.WithSetup(", `.SetTitle("before")`,
		"gourirt.SetAppMenu(app,", `ID: "start"`, `ID: "file"`, `ID: "add"`, `Accelerator: "CmdOrCtrl+A"`, `Role: "Separator"`, `Role: "Quit"`,
		`.SetTitle("after")`, "gourirt.SetAppMenu(app,", `ID: "finish"`, `Label: "Colors"`, `ID: "on"`, `Checked:`,
		`if runtime.GOOS == "darwin"`, "gourirt.SetAppMenu(app,", "Default: true",
	} {
		_, rest, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
		main = rest
	}
}

func TestSetupMenuNeedsCompleteTree(t *testing.T) {
	for _, fail := range []string{
		`let f=Submenu::new(state,"File",true)?; f.append(&f)?;state.set_menu(Menu::with_items(state,&[&f])?)?;`,
		`let bar=Menu::new(state)?;bar.append(&unknown)?;state.set_menu(bar)?;`,
		`let x=Submenu::new(state,"X",true)?;state.set_menu(Menu::with_items(state,&[&x,&x])?)?;`,
		`let bar=Menu::new(state)?;main.hide()?;state.set_menu(bar)?;`,
		`let bar=Menu::new(state)?;foreign.set_menu(bar)?;`,
		`let bar=Menu::new(state)?;let previous=main.set_menu(bar)?;`,
		`state.set_menu(Menu::with_id(state,read_id())?)?;`,
		`let old=state.set_menu(Menu::new(state)?)?;`,
		`let x=state.get_webview("view").unwrap();x.set_menu(Menu::new(state)?)?;`,
		`let m=Menu::new(state)?;tauri::window::WindowBuilder::new(state,"frame").build()?;state.set_menu(m)?;`,
		`state.set_menu(Menu::new(state)?)?;record_state();`,
	} {
		source := `use tauri::menu::*;
` + desktopSetupSource(`let main=state.get_webview_window("main").unwrap();main.set_title("start")?;`+fail)
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
		if strings.Contains(main, "gourirt.SetAppMenu(") || strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "SetAppMenu") {
			t.Errorf("incomplete setup %s %v", fail, r.Warnings)
		}
	}
}

func TestSetupWindowMenu(t *testing.T) {
	const bar = `
let file=SubmenuBuilder::with_id(state,"file","File").text("open","Open").check("pin","Pinned").build()?;
let menu=Menu::with_id_and_items(state,"bar",&[&file])?;
`
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"existing", `let main=state.get_webview_window("main").unwrap();let view=main.clone();` + bar + `
view.set_menu(menu)?;
state.set_menu(Menu::with_id(state,"new")?)?;
main.hide_menu()?;
view.show_menu()?;
main.remove_menu()?;
`, []string{`window1.SetMenu(gourirt.AppMenu{ID: "bar"`, `ID: "pin"`, `gourirt.SetAppMenu(app, gourirt.AppMenu{ID: "new"`, "window1.HideMenu()", "window1.ShowMenu()", "window1.RemoveMenu()"}},
		{"native", bar + `
let win=tauri::window::WindowBuilder::new(state,"edit").menu(menu)
  .on_menu_event(|w,e|{let _=w.emit("picked",e.id().as_ref());}).build()?;
win.hide_menu()?;
let other=win.clone();
other.set_menu(Menu::with_id(state,"second")?)?;
win.on_menu_event(|w,e|{let _=w.emit("another",e.id().as_ref());});
other.show_menu()?;
win.remove_menu()?;
`, []string{`NewWindowBuilder(app, "edit").Menu(gourirt.AppMenu{ID: "bar"`, `ID: "pin"`, `.OnMenuEvent(func(window gourirt.MenuWindow, id string)`, `"picked"`, `.Build()`, `.HideMenu()`, `.SetMenu(gourirt.AppMenu{ID: "second"`, `.OnMenuEvent(`, `"another"`, `.ShowMenu()`, `.RemoveMenu()`}},
		{"native lookup", `
let win=state.get_window("panel").unwrap();
win.set_menu(Menu::with_id(state,"loaded")?)?;
win.show_menu()?;
`, []string{`GetWindow(app, "panel")`, `.SetMenu(gourirt.AppMenu{ID: "loaded"`, `.ShowMenu()`}},
		{"native optional", `
let _=tauri::window::WindowBuilder::new(state,"frame").menu(Menu::new(state)?).build();
`, []string{`.Menu(gourirt.AppMenu{`, `.BuildOptional(); err != nil`}},
		{"optional", `
let _=View::new(state,"bar",tauri::WebviewUrl::default()).menu(Menu::new(state)?).build();
`, []string{`.Menu(gourirt.AppMenu{`, `.BuildOptional(); err != nil`}},
		{"builder", bar + `
let other=View::from_config(state,&state.config().app.windows[1])?.menu(menu);
let view=other.title("panel").build()?;
view.set_title("ready")?;`, []string{`cfg.App.Windows[1]).Menu(gourirt.AppMenu{ID: "bar"`, `ID: "pin"`, `Title("panel").Build()`, `.SetTitle("ready")`}},
		{"inline", `
View::from_config(state,&state.config().app.windows[1])?
.menu(Menu::with_id(state,"first")?)
.menu(Menu::with_id(state,"second")?).build()?;`, []string{`.Menu(gourirt.AppMenu{ID: "first"`, `.Menu(gourirt.AppMenu{ID: "second"`, `.Build()`}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			source := `use tauri::menu::*;
` + desktopSetupSource(tt.body)
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
			warnings := strings.Join(r.Warnings, " ")
			if strings.Contains(warnings, "WithAppMenu") || strings.Contains(warnings, "WithSetup") || strings.Contains(main, "Add gourirt.WithMenu(") || strings.Contains(main, "\topts = append(opts, gourirt.WithAppMenu(") {
				t.Fatal("wrong menu scope", warnings)
			}
			if strings.Count(main, "func menuBool(") > 1 {
				t.Fatal("duplicate generated helper")
			}
			for _, want := range tt.want {
				_, tail, ok := strings.Cut(main, want)
				if !ok {
					t.Fatalf("missing %s %v", want, r.Warnings)
				}
				main = tail
			}
		})
	}
}
func TestUnsupportedBuilderMenuAlongsideWindowMenu(t *testing.T) {
	source := `use tauri::menu::*;
` + desktopSetupSource(`
    View::from_config(state,&state.config().app.windows[1])?.menu(Menu::new(state)?).build()?;`)
	source = strings.Replace(source, ".setup(", `.menu(|app|legacy(app)).setup(`, 1)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	if !strings.Contains(strings.Join(r.Warnings, " "), "WithAppMenu") || !strings.Contains(main, ".Menu(gourirt.AppMenu{") {
		t.Fatal("missing independent app menu warning", r.Warnings)
	}
}

func TestSetupAppMenuChanges(t *testing.T) {
	const header = "use tauri::menu::*;\n"
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"aliases", `
 let bar = Menu::with_id(state, "메뉴")?;
 bar.set_as_app_menu()?;
 let editor = tauri::window::WindowBuilder::new(state,"editor").build()?;
 Menu::with_id(state, "edit")?.set_as_window_menu(&editor)?;
 state.handle().hide_menu()?;
 state.show_menu().expect("show");
 let _ = state.handle().remove_menu()?;`,
			[]string{"gourirt.SetAppMenu(app,", `ID: "메뉴"`, "gourirt.NewWindowBuilder(", `.SetMenu(gourirt.AppMenu{ID: "edit"`, "gourirt.HideAppMenu(app)", "gourirt.ShowAppMenu(app)", "removed, err := gourirt.RemoveAppMenu(app)", "removed.Close()", `"remove menu in setup: %w"`}},
		{"discard", `
 let main=state.get_webview_window("main").unwrap();
 let _=state.hide_menu();
 let _=state.handle().show_menu().ok();
 let _=state.remove_menu();
 let bar=Menu::new(state)?;
 let _=bar.set_as_window_menu(&main);
 let _=state.set_menu(Menu::new(state)?);
 main.hide_menu()?;
 main.show_menu()?;
 main.remove_menu()?;`, []string{
			"_ = gourirt.HideAppMenu(app)", "_ = gourirt.ShowAppMenu(app)", "removed, _ := gourirt.RemoveAppMenu(app)", "removed.Close()",
			"menu, err := gourirt.NewMenu(app,", `"build menu in setup: %w"`, "removed, _ := gourirt.SetWindowMenu(window", "menu.Close()", "removed.Close()",
			"menu, err := gourirt.NewMenu(app,", "removed, _ := menu.SetAsAppMenu()", "menu.Close()", "removed.Close()", ".HideMenu()", ".ShowMenu()", ".RemoveMenu()"}},
		{"only", `state.show_menu()?;state.hide_menu()?; state.remove_menu()?;`, []string{"gourirt.ShowAppMenu(app)", "gourirt.HideAppMenu(app)", "gourirt.RemoveAppMenu(app)"}},
		{"guard", `#[cfg(target_os="macos")]state.remove_menu()?;
  #[cfg(target_os="windows")] { let x=Menu::new(state)?; x.set_as_app_menu()?; }`, []string{`runtime.GOOS == "darwin"`, "gourirt.RemoveAppMenu(app)", `runtime.GOOS == "windows"`, "gourirt.SetAppMenu(app,"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, header+desktopSetupSource(tc.body))
			for _, want := range tc.want {
				_, rest, ok := strings.Cut(main, want)
				if !ok {
					t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
				}
				main = rest
			}
			if tc.name == "discard" {
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}

func TestSetupAppMenuUnknown(t *testing.T) {
	for _, body := range []string{
		`let old = state.remove_menu()?;`,
		`let previous = Menu::new(state)?.set_as_app_menu()?;`,
		`let x = Menu::new(state)?; x.set_as_app_menu()?; x.set_as_window_menu(&main)?;`,
		`Menu::new(state)?.set_as_window_menu(&other)?;`,
		`let child=state.get_webview("main").unwrap(); Menu::new(state)?.set_as_window_menu(&child)?;`,
		`foreign.show_menu()?;`,
		`let unused=Menu::new(state)?;state.hide_menu()?;`,
		`state.hide_menu().or_else(fallback)?;`,
		`state.remove_menu()?.unwrap().set_as_app_menu()?;`,
		`state.show_menu()?;other_action();`,
	} {
		src := "use tauri::menu::*;\n" + desktopSetupSource(`let main=state.get_webview_window("main").unwrap();main.set_title("before")?;`+body)
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
		if strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "SetAppMenu") {
			t.Errorf("unsafe partial menu setup for %s: %v", body, r.Warnings)
		}
	}
}
