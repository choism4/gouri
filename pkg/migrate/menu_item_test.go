package migrate

import (
	"strings"
	"testing"
)

func TestMenuItemIconSources(t *testing.T) {
	src := menuAppSource(`
 let top=SubmenuBuilder::with_id(app,"root","Root").submenu_native_icon(NativeIcon::Folder)
   .native_icon("add","Add",NativeIcon::Add).icon("file","Open",app.default_window_icon().unwrap().clone()).build()?;
 let sub=Submenu::new_with_icon(app,"Edit",false,app.default_window_icon().cloned())?;
 let mark=IconMenuItem::with_id_and_native_icon(app,"copy","Copy",true,Some(NativeIcon::Folder),Some("Ctrl+C"))?;
 let clear=IconMenuItem::new(app,"Clear",true,None,None::<&str>)?;
 sub.append_items(&[&mark,&clear])?;
 Menu::with_items(app,&[&top,&sub])`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	for _, want := range []string{`gourirt.WithAppMenu(`, `ID: "root"`, `Native: "Folder"`, `Submenu: []core.MenuItem`, `ID: "add"`, `Native: "Add"`, `ID: "file"`, `DefaultWindowIcon: true, AllowMissing: false`, `Label: "Edit"`, `Enabled: menuBool(false)`, `DefaultWindowIcon: true, AllowMissing: true`, `ID: "copy"`, `Accelerator: "Ctrl+C"`, `Native: "Folder"`, `Label: "Clear"`, `Icon: &core.MenuItemIcon{Native: ""}`} {
		_, after, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
		main = after
	}
}

func TestMenuItemIconUnresolved(t *testing.T) {
	for _, expr := range []string{
		`SubmenuBuilder::new(app,"File").submenu_native_icon(other::NativeIcon::Add).build()?`,
		`Submenu::new_with_native_icon(app,"File",true,Some(lookup()))?`,
		`IconMenuItem::with_id(other,"open","Open",true,None,None::<&str>)?`,
		`IconMenuItem::new(app,"Open",true,Some(icon()),None::<&str>)?`,
		`IconMenuItemBuilder::new("Open").icon(other.default_window_icon().unwrap().clone()).build(app)?`,
		`SubmenuBuilder::new(app,"Open").icon("id","text",load_icon()).build()?`,
		`IconMenuItemBuilder::new("Open").icon(app.default_window_icon().unwrap().clone()).native_icon(NativeIcon::Add).build(app)?`,
	} {
		src := menuAppSource(`let x=` + expr + `; Menu::with_items(app,&[&x])`)
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
		if strings.Contains(main, "\topts = append(opts, gourirt.WithAppMenu(") || !strings.Contains(strings.Join(r.Warnings, " "), "WithAppMenu") {
			t.Errorf("partially migrated %s: %v", expr, r.Warnings)
		}
	}
}

func TestMenuItemHandlers(t *testing.T) {
	src := menuAppSource(`
 let save=MenuItemBuilder::with_id("save","저장")
    .handler(|it,_| {let _=it.app_handle().emit("old",());})
    .handler(move |it,ev| {
      if ev.id().as_ref()=="save"{
       let _=it.app_handle().emit("picked",ev.id().0.clone());
       it.set_text("저장 완료").unwrap();
       let _=it.app_handle().emit("picked",it.text().expect("label"));
       it.set_accelerator(Some("CmdOrCtrl+S")).unwrap();
      }
    }).build(app)?;
 let tick=CheckMenuItemBuilder::with_id("tick","Tick").checked(false)
    .handler(|it,_| {
     let _=it.app_handle().emit("toggle",it.id().0.clone());
     it.set_checked(true).unwrap();
     let _=it.app_handle().emit("toggle",it.is_checked().unwrap());
     it.set_enabled(false).unwrap();
     let _=it.app_handle().emit("toggle",it.is_enabled().unwrap());
    }).build(app)?;
 let add=IconMenuItemBuilder::new("Add").native_icon(NativeIcon::Add)
    .handler(|entry,event|{
     if let Some(win)=entry.app_handle().get_webview_window("main"){
      win.set_title("Added").unwrap();
      let _=win.emit("picked",entry.text().unwrap());
     }
    }).build(app)?;
 MenuBuilder::new(app).items(&[&save,&tick,&add]).build()
 `)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	if strings.Count(main, "func(selected core.ActivatedMenuItem, id string)") != 3 || strings.Contains(main, `"old"`) {
		t.Fatalf("handler replacement: %v\n%s", r.Warnings, main)
	}
	for _, s := range []string{"selected.(*gourirt.MenuItem)", `if id == "save"`, `app.Emit("picked", id)`, `item.SetText("저장 완료")`, "item.Text()", "item.SetAccelerator(", "selected.(*gourirt.CheckMenuItem)", "item.ID()", "item.SetChecked(true)", "item.IsChecked()", "item.SetEnabled(false)", "item.IsEnabled()", `Native: "Add"`, "selected.(*gourirt.IconMenuItem)", `app.GetWebviewWindow("main")`, `window.SetTitle("Added")`, "item.Text()"} {
		_, rest, ok := strings.Cut(main, s)
		if !ok {
			t.Fatalf("missing %q after preceding actions: %v\n%s", s, r.Warnings, main)
		}
		main = rest
	}
	vetGenerated(t, r.OutputDir)
}

func TestMenuItemHandlerRequiresCompleteSource(t *testing.T) {
	for _, item := range []string{
		`MenuItemBuilder::new("A").handler(|it,ev|{ it.set_enabled(false).unwrap(); log(ev); })`,
		`MenuItemBuilder::new("A").handler(|it,_|{ let _=other.set_text("B"); })`,
		`CheckMenuItemBuilder::new("A").handler(|it,_|{ let _=it.set_checked(get_value()); })`,
		`IconMenuItemBuilder::new("A").native_icon(make_icon())`,
		`IconMenuItemBuilder::new("A").handler(external_handler)`,
		`MenuItemBuilder::new("A").handler(|it,_| { let _=it.app_handle().emit("clicked",it.text().unwrap_or_default()); })`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, menuAppSource(`let entry=`+item+`.build(app)?; MenuBuilder::new(app).item(&entry).build()`))
		if strings.Contains(main, "\topts = append(opts, gourirt.WithAppMenu(") || !strings.Contains(strings.Join(r.Warnings, " "), "WithAppMenu") {
			t.Errorf("partial tree for %s: %v", item, r.Warnings)
		}
	}
}
