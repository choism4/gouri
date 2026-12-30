package migrate

import (
	"strings"
	"testing"
)

const dialogCargo = `[package]
name="app"
[dependencies]
tauri={version="2", features=["unstable"]}
tauri-plugin-dialog="2"
`

func checkSetupDialog(t *testing.T, stmt string, want ...string) {
	t.Helper()
	const start = `use tauri::{Manager,Emitter};
use tauri_plugin_dialog::{DialogExt,MessageDialogButtons as B,MessageDialogKind as K,MessageDialogResult as R};
use tauri_plugin_dialog::MessageDialogButtons::OkCancel;
const TEXT:&str="Confirm?";
fn main(){tauri::Builder::default().plugin(tauri_plugin_dialog::init()).setup(|app|{
let w=app.get_webview_window("main").unwrap();
w.set_title("Before")?;
`
	const end = `Ok(())}).run(tauri::generate_context!()).unwrap();}`
	r, main := pluginApp(t, setupActionsConfig, dialogCargo, start+stmt+end)
	if len(want) == 0 {
		if strings.Contains(main, "tauriplugin.DialogFor(") || strings.Contains(main, `.SetTitle("Before")`) {
			t.Fatal("emitted a partial setup with an unresolved dialog")
		}
		return
	}
	rest := main
	for _, part := range append([]string{`.SetTitle("Before")`, "tauriplugin.DialogFor(app)"}, want...) {
		_, tail, ok := strings.Cut(rest, part)
		if !ok {
			t.Fatalf("missing %q in order, warnings %q", part, r.Warnings)
		}
		rest = tail
	}
	vetGenerated(t, r.OutputDir)
}

func TestDialogSetup(t *testing.T) {
	for _, tc := range []struct {
		name, stmt string
		want       []string
	}{
		{"question", `app.dialog().message(TEXT).title("Question").kind(K::Warning).buttons(OkCancel).parent(&w).show(move |answer| { if answer {w.set_title("Yes").unwrap();}else{let _=w.set_resizable(false);w.set_title("No").unwrap();} });`, []string{`.Message("Confirm?").Title("Question").Kind(tauriplugin.DialogWarning)`, "tauriplugin.DialogOKCancel", "Parent(window1).Show(func(answer bool)", "if answer {", `window1.SetTitle("Yes")`, "panic(err)", "} else {", "_ = window1.SetResizable(false)", `window1.SetTitle("No")`}},
		{"custom", `w.dialog().message("Save?").buttons(B::YesNoCancelCustom("保存".into(),"Undo".to_owned(),String::from("취소"),)).show(move|yes|if !yes {let _=w.hide();});`, []string{`.Buttons(tauriplugin.ButtonYesNoCancelCustom("保存", "Undo", "취소")).Show(func(answer bool)`, "if !answer {", "_ = window1.Hide()"}},
		{"handle", `app.handle().dialog().message("Ready").show(move |_| w.show().expect("show"));`, []string{".Show(func(answer bool)", "window1.Show()", "panic(err)"}},
		{"window", `let v=app.get_window("reader").unwrap();v.dialog().message("Hi").parent(&v).show(move|done|{let _=v.set_focus();});`, []string{".Parent(window3).Show(func(answer bool)", "window3.SetFocus()"}},
		{"ignored result", `app.dialog().message("Done").show(|_|{});`, []string{`.Message("Done").Show(func(answer bool)`}},
		{"foreign buttons", `app.dialog().message(TEXT).buttons(other::MessageDialogButtons::OkCancel).show(|_|{});`, nil},
		{"dynamic title", `app.dialog().message(TEXT).title(title()).show(|_|{});`, nil},
		{"unknown branch", `app.dialog().message(TEXT).show(move|v|{if v {let _=w.show();}else{log_no();}});`, nil},
		{"shadow", `app.dialog().message(TEXT).show(move|w|{let _=w.show();});`, nil},
		{"partial", `app.dialog().message(TEXT).show(move|v|{let _=w.show();save(v);});`, nil},
		{"missing parent", `app.dialog().message(TEXT).parent(&missing).show(|_|{});`, nil},
		{"unhandled", `app.dialog().message(TEXT).blocking_show();`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) { checkSetupDialog(t, tc.stmt, tc.want...) })
	}
}

func TestDialogResult(t *testing.T) {
	const prefix = `app.dialog().message(TEXT).show_with_result(move|out|`
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"match", `match out{R::Ok|R::Yes=>w.show().unwrap(),R::Custom(s)=>w.set_title(&s).unwrap(),_=>{let _=w.hide();}}`, []string{".ShowWithResult(func(answer tauriplugin.MessageDialogResult)", "answer.Kind == tauriplugin.DialogResultOK || answer.Kind == tauriplugin.DialogResultYes", "window1.Show()", "answer.Kind == tauriplugin.DialogResultCustom", "window1.SetTitle(answer.Label)", "_ = window1.Hide()"}},
		{"equals", `if out==R::Cancel{w.hide().unwrap();}else{w.show().unwrap();}`, []string{"if answer.Kind == tauriplugin.DialogResultCancel", "window1.Hide()", "} else {", "window1.Show()"}},
		{"matches", `if matches!(out,R::No|R::Cancel){w.hide().unwrap();}`, []string{"if answer.Kind == tauriplugin.DialogResultNo || answer.Kind == tauriplugin.DialogResultCancel", "window1.Hide()"}},
		{"custom", `{if let R::Custom(title)=out{let _=w.set_title(&title);}}`, []string{"if answer.Kind == tauriplugin.DialogResultCustom", "window1.SetTitle(answer.Label)"}},
		{"emit", `{w.emit("answer",out).unwrap();let _=w.show();}`, []string{`window1.Emit("answer", answer)`, "window1.Show()"}},
		{"wrong enum", `match out {other::R::Ok=>w.show().unwrap(),_=>{}}`, nil},
		{"guard", `match out {R::Custom(s) if s=="okay"=>w.show().unwrap(),_=>{}}`, nil},
		{"extra effect", `match out {R::No=>{log();w.hide().unwrap();},_=>{}}`, nil},
		{"shadow", `if let R::Custom(w)=out {let _=w.show();}`, nil},
		{"out of scope", `if let R::Custom(x)=out {w.show().unwrap();}else{w.set_title(&x).unwrap();}`, nil},
		{"unknown payload", `{w.emit("answer",choose()).unwrap();}`, nil},
		{"boolean", `if out{w.show().unwrap();}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) { checkSetupDialog(t, prefix+tc.body+");", tc.want...) })
	}
}
