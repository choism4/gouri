package migrate

import (
	"strings"
	"testing"
)

const instanceCargo = `[package]
name="reader"
version="1.0.0"
[dependencies]
tauri="2"
once={package="tauri-plugin-single-instance",version="2",features=["semver","deep-link"]}`

func TestSecondLaunchCallback(t *testing.T) {
	for _, c := range []struct {
		plugin string
		wants  []string
	}{
		{`once::init(move |app,args,cwd|{
			if let Some(win)=app.get_webview_window("main") {
				let _=win.show();
				win.unminimize().unwrap();
				let _=win.set_focus();
				let _=win.emit("open-file",(args,cwd));
			}
		})`, []string{`if window, ok := app.GetWebviewWindow("main"); ok`, `_ = window.Show()`, `window.Unminimize()`, `_ = window.SetFocus()`, `window.Emit("open-file", []any{args, cwd})`}},
		{`Unique::new().dbus_id("org.example.reader").callback(|owner,cli,dir|{
			let frame=owner.get_webview_window("main").expect("missing frame");
			frame.set_title("Restored").unwrap();
			owner.emit_to("main","second-launch",cli.clone()).unwrap();
			let _=frame.emit_to(frame.label(),"cwd",dir.as_str());
		}).build()`, []string{`window, ok := app.GetWebviewWindow("main")`, `window.SetTitle("Restored")`, `gourirt.EmitTo(app, "main", "second-launch", args)`, `gourirt.EmitTo(window, window.Label(), "cwd", cwd)`, `tauriplugin.DBusID("org.example.reader")`}},
		{`only(|app,cli,_|app.emit("open",cli).unwrap())`, []string{`app.Emit("open", args)`}},
	} {
		src := `use once::{init as only, Builder as Unique};fn main(){tauri::Builder::default().plugin(` + c.plugin + `).run(tauri::generate_context!()).unwrap();}`
		r, main := pluginApp(t, conf2(""), instanceCargo, src)
		if strings.Contains(strings.Join(r.Warnings, " "), "callback of tauri_plugin_single_instance") {
			t.Fatal(r.Warnings)
		}
		for _, want := range append([]string{"tauriplugin.SingleInstanceWithApp(", "gourirt.AppHandleFor(manager)", "tauriplugin.ForwardDeepLinks()", "tauriplugin.SingleInstanceSemver()"}, c.wants...) {
			if strings.Count(main, want) != 1 {
				t.Fatalf("missing or duplicated %s in %s", want, main)
			}
		}
		vetGenerated(t, r.OutputDir)
	}
}

func TestSecondLaunchManualCallback(t *testing.T) {
	for _, cb := range []string{
		`|app,args,_|{app.emit("page",args).unwrap();unhandled();}`,
		`|app,args,_|{if let Some(args)=app.get_webview_window("main"){let _=args.show();}}`,
		`|app,args,cwd|{if let Some(w)=other.get_webview_window("main"){let _=w.show();}}`,
		`|app,args,cwd|{let w=app.get_webview_window("main").unwrap();if open(args){w.show().unwrap();}}`,
		`|app,args,cwd|{let _=app.emit("page",(args,cwd.to_uppercase()));}`,
		`custom_callback`,
	} {
		src := `fn main(){tauri::Builder::default().plugin(once::Builder::new().callback(` + cb + `).dbus_id("org.example.reader").build()).run(tauri::generate_context!()).unwrap();}`
		r, main := pluginApp(t, conf2(""), instanceCargo, src)
		if strings.Contains(main, "SingleInstanceWithApp(") || !strings.Contains(main, `tauriplugin.DBusID("org.example.reader")`) || !strings.Contains(strings.Join(r.Warnings, " "), "callback of tauri_plugin_single_instance") {
			t.Fatal(cb, r.Warnings, main)
		}
	}
}

func TestSecondLaunchEmptyCallback(t *testing.T) {
	for _, plugin := range []string{`once::init(|_,_,_|{})`, `once::Builder::new().build()`} {
		r, main := pluginApp(t, conf2(""), instanceCargo, `fn main(){tauri::Builder::default().plugin(`+plugin+`).run(tauri::generate_context!()).unwrap();}`)
		if !strings.Contains(main, "tauriplugin.SingleInstance(nil,") || strings.Contains(strings.Join(r.Warnings, " "), "callback of tauri_plugin_single_instance") {
			t.Fatal(plugin, r.Warnings, main)
		}
	}
}

func TestSecondLaunchPayload(t *testing.T) {
	const src = `use tauri::Emitter;
	use serde_json::json;
	mod wire {
		#[derive(serde::Serialize, Clone)]
		#[serde(rename_all="camelCase")]
		pub struct Event {
			#[serde(rename(serialize="folder",deserialize="pwd"))]
			pub dir:String,
			pub launch_args:Vec<String>
		}
	}
	use wire::Event as Payload;
	fn main(){tauri::Builder::default()
		.plugin(once::init(|app,argv,dir|{
			let _=app.get_webview_window("main").unwrap().set_focus();
			app.emit("typed",Payload{launch_args:argv.clone(),dir:dir.clone()}).unwrap();
			app.emit("dynamic",json!({"args":argv,"cwd":dir})).unwrap();
		})).run(tauri::generate_context!()).unwrap();}`
	r, main := pluginApp(t, conf2(""), instanceCargo, src)
	for _, want := range []string{`window.SetFocus()`, `app.Emit("typed", struct`, `json:"folder"`, `json:"launchArgs"`, `}{cwd, args}`, `app.Emit("dynamic", map[string]any{"args": args, "cwd": cwd})`} {
		if !strings.Contains(main, want) {
			t.Fatalf("missing %q in %s, %v", want, main, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSecondLaunchCustomSerializer(t *testing.T) {
	for _, record := range []string{
		`#[serde(tag="kind")] struct Data{args:Vec<String>}`,
		`struct Data{#[serde(serialize_with="custom")] args:Vec<String>}`,
		`struct Data{#[serde(flatten)] args:Vec<String>}`,
		`struct Data{#[serde(skip_serializing)] args:Vec<String>}`,
		`struct Data{#[cfg(windows)] args:Vec<String>}`,
		`struct Data{args:Vec<String>,other:String}`,
	} {
		src := `#[derive(serde::Serialize, Clone)]` + record + `
        fn main(){tauri::Builder::default().plugin(once::init(|app,args,_|{
          let _=app.emit("page", Data{args});
        })).run(tauri::generate_context!()).unwrap();}`
		r, main := pluginApp(t, conf2(""), instanceCargo, src)
		if strings.Contains(main, "SingleInstanceWithApp(") || !strings.Contains(strings.Join(r.Warnings, " "), "callback of tauri_plugin_single_instance") {
			t.Fatal(record, r.Warnings, main)
		}
	}
}
