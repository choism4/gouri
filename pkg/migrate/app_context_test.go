package migrate

import (
	"strings"
	"testing"
)

func TestApplicationContextBinding(t *testing.T) {
	const source = `use tauri::Manager;
    HEADER
    fn main(){
       STMT
       let app=tauri::Builder::default()
        .setup(|a|{a.get_webview_window("main").unwrap().set_title("Prepared")?;Ok(())})
        .build(ARG).unwrap();
       app.run(|a,e| if let tauri::RunEvent::Ready=e {
         if let Some(w)=a.get_webview_window("main"){w.set_title("Loaded").unwrap();}
       });
    }`
	for _, tc := range []struct {
		name, header, stmt, arg string
	}{
		{"ordinary", "", `let context=tauri::generate_context!();`, "context"},
		{"typed", "", `let mut cfg:tauri::Context<tauri::Wry>=tauri::generate_context!();`, "cfg,"},
		{"local use", "", `use tauri::generate_context as load;let cx=load!();`, "cx"},
		{"module use", `use tauri::generate_context as load;`, `let c=load!();`, "c"},
		{"alias", `use tauri as desktop;`, `let c=desktop::generate_context!();`, "c"},
		{"separate builder", "", `let c=tauri::generate_context!();let builder=tauri::Builder::default();`, "c"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := strings.NewReplacer("STMT", tc.stmt, "HEADER", tc.header, "ARG", tc.arg).Replace(source)
			if tc.name == "separate builder" {
				s = strings.Replace(s, "let app=tauri::Builder::default()", "let app=builder", 1)
			}
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, s)
			if !strings.Contains(main, `.SetTitle("Prepared")`) || !strings.Contains(main, `.SetTitle("Loaded")`) || strings.Contains(strings.Join(r.Warnings, " "), "WithRunEvent") {
				t.Fatalf("lost setup or run handler: %v", r.Warnings)
			}
			if tc.name == "ordinary" {
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}

func TestApplicationContextUnknown(t *testing.T) {
	for _, src := range []string{
		`let ctx=other::generate_context!();`,
		`let ctx=tauri::generate_context!(); let ctx=custom();`,
		`let ctx=tauri::generate_context!(); configure(&ctx);`,
		`let ctx=tauri::generate_context!("custom.conf.json");`,
		`let ctx={ let ctx=tauri::generate_context!(); custom(ctx) };`,
		`if enabled{let ctx=tauri::generate_context!();} let ctx=custom();`,
		`let other=tauri::generate_context!();`,
	} {
		fn := pluginFunction{body: " main(){" + src + " tauri::Builder::default().run(ctx).unwrap();}"}
		original := fn.body
		fn.bindAppContext(&rustModule{path: "crate"}, nil, "")
		if fn.body != original {
			t.Errorf("rewrote unrelated or modified context %s", src)
		}
	}
}
