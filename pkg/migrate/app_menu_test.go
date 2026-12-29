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
		if strings.Contains(main, "gourirt.WithAppMenu(") || !strings.Contains(strings.Join(r.Warnings, " "), "WithAppMenu") {
			t.Errorf("lost manual menu warning for %s %v", s, r.Warnings)
		}
	}
}
