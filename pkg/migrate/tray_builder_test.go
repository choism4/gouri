package migrate

import (
	"strings"
	"testing"
)

const trayCargo = `[package]
name="desktop"
version="0.1.0"
[dependencies]
tauri={version="2",features=["tray-icon"]}
`

func TestSetupTrayBuilder(t *testing.T) {
	source := `use tauri::{menu::{Menu,MenuItem},tray::TrayIconBuilder as Icon,Emitter};
` + desktopSetupSource(`
 let win=state.get_webview_window("main").unwrap();
 win.set_title("before")?;
 let inspect=MenuItem::with_id(state,"inspect","Details",true,None::<&str>)?;
 let menu=Menu::with_items(state,&[&inspect])?;
 let _tray=Icon::with_id("status")
    .icon(state.default_window_icon().unwrap().clone())
    .icon_as_template(true).menu(&menu).show_menu_on_left_click(false)
    .tooltip("상태").title("").on_menu_event(|a,e|{let _=a.emit("picked",e.id().as_ref());})
    .build(state.handle())?;
 win.set_title("after")?;
 #[cfg(target_os="macos")]{
    let _=tauri::tray::TrayIconBuilder::new()
     .autosave_name("setting").show_menu_on_right_click(false)
     .icon_templated(state.handle().default_window_icon().cloned().unwrap()).build(state);
 }`)
	r, main := pluginApp(t, setupActionsConfig, trayCargo, source)
	if strings.Contains(strings.Join(r.Warnings, " "), "port Rust") || strings.Contains(main, "\topts = append(opts, gourirt.WithAppMenu(") || strings.Contains(main, "gourirt.SetAppMenu(") {
		t.Fatalf("unexpected app menu or warning: %v", r.Warnings)
	}
	for _, want := range []string{`gourirt.WithSetup(`, `.SetTitle("before")`,
		`if err := gourirt.AddTrayIcon(app, gourirt.TrayIconOptions{`, `ID: trayString("status")`,
		"DefaultWindowIcon: true", "IconAsTemplate: true", "Menu: &gourirt.AppMenu{", `ID: "inspect"`,
		"ShowMenuOnLeftClick: menuBool(false)", `Tooltip: trayString("상태")`, `Title: trayString("")`,
		"OnMenuEvent: func(app gourirt.MenuApp, id string)", `app.Emit("picked", id)`, `.SetTitle("after")`,
		`if runtime.GOOS == "darwin"`, "_ = gourirt.AddTrayIcon(app,", `AutosaveName: trayString("setting")`,
		"ShowMenuOnRightClick: menuBool(false)", "DefaultWindowIcon: true", "IconAsTemplate: true",
	} {
		_, tail, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %s, warnings %v", want, r.Warnings)
		}
		main = tail
	}
}

func TestSetupTrayCalls(t *testing.T) {
	for _, v := range []struct{ chain, want string }{
		{`::new().build(state)?`, `if err := gourirt.AddTrayIcon(app, gourirt.TrayIconOptions{})`},
		{`::with_id("main").menu_on_left_click(false).build(state).unwrap()`, `ShowMenuOnLeftClick: menuBool(false)`},
		{`::new().menu(&tauri::menu::MenuBuilder::new(state).text("ok","OK").build()?).build(state).expect("tray")`, `ID: "ok"`},
	} {
		r, main := pluginApp(t, setupActionsConfig, trayCargo, desktopSetupSource("let _=tauri::tray::TrayIconBuilder"+v.chain+";"))
		if !strings.Contains(main, v.want) || strings.Contains(strings.Join(r.Warnings, " "), "AddTrayIcon") {
			t.Errorf("chain %s, want %s, warnings %v", v.chain, v.want, r.Warnings)
		}
	}
}

func TestSetupTrayNativeOptions(t *testing.T) {
	source := `use tauri::{tray::TrayIconBuilder as Tray, menu::NativeIcon as Symbol};
const PATH: &str = "tray-cache";
` + desktopSetupSource(`
	Tray::with_id("status").temp_dir_path(PATH).native_icon(Symbol::Folder).tooltip("Status").build(state)?;
	Tray::new().native_icon(tauri::menu::NativeIcon::Add).icon_as_template(true)
		.icon(state.default_window_icon().unwrap().clone()).build(state)?;`)
	r, main := pluginApp(t, setupActionsConfig, trayCargo, source)
	for _, want := range []string{`TempDirPath: trayString("tray-cache")`, `NativeIcon: trayString("Folder")`, `Tooltip: trayString("Status")`, `IconAsTemplate: true`, `DefaultWindowIcon: true`} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s, warnings %v", want, r.Warnings)
		}
	}
	if strings.Count(main, "gourirt.AddTrayIcon(") != 2 || strings.Count(main, "NativeIcon:") != 1 {
		t.Errorf("unexpected tray icons in %s", main)
	}
}

func TestSetupTrayNeedsCompleteSource(t *testing.T) {
	const build = `tauri::tray::TrayIconBuilder::with_id("status")`
	for _, stmt := range []string{
		build + ".build(other)?;",
		build + ".build(state).or_else(recover)?;",
		build + ".title(localized()).build(state)?;",
		build + ".menu(&other).build(state)?;",
		build + ".icon(other.default_window_icon().unwrap().clone()).build(state)?;",
		build + ".icon(custom()).build(state)?;",
		build + ".native_icon(other::NativeIcon::Folder).build(state)?;",
		build + ".native_icon(resolve_icon()).build(state)?;",
		build + ".temp_dir_path(cache_dir()).build(state)?;",
		build + ".icon(state.default_window_icon().unwrap().clone()).native_icon(tauri::menu::NativeIcon::Folder).build(state)?;",
		build + ".on_menu_event(|a,e|dispatch(a,e)).build(state)?;",
		build + ".on_tray_icon_event(|t,e|show(t,e)).build(state)?;",
		build + ".build(state)?; use_other();",
		"let icon=" + build + ".build(state)?; icon.set_visible(false)?;",
		"let state=" + build + ".build(state)?;",
		"let unused=tauri::menu::Menu::new(state)?; " + build + ".build(state)?;",
	} {
		source := desktopSetupSource(`state.get_webview_window("main").unwrap().show()?;` + stmt)
		r, main := pluginApp(t, setupActionsConfig, trayCargo, source)
		warnings := strings.Join(r.Warnings, " ")
		if strings.Contains(main, "gourirt.WithSetup(") || strings.Contains(warnings, "WithAppMenu") || !strings.Contains(warnings, "gourirt.AddTrayIcon") {
			t.Errorf("unexpected partial setup for %q, warnings %v", stmt, r.Warnings)
		}
	}
}

func TestSetupTrayMenuHandlersStayTogether(t *testing.T) {
	source := desktopSetupSource(`tauri::tray::TrayIconBuilder::new().on_menu_event(|a,e|{a.exit(2);}).build(state)?;`)
	source = strings.Replace(source, ".setup(", `.on_menu_event(|a,e|dispatch(a,e)).setup(`, 1)
	r, main := pluginApp(t, setupActionsConfig, trayCargo, source)
	if !strings.Contains(main, "gourirt.AddTrayIcon(") || strings.Contains(main, "OnMenuEvent:") || !strings.Contains(strings.Join(r.Warnings, " "), "on_menu_event") {
		t.Error("partial listeners", r.Warnings)
	}
}
