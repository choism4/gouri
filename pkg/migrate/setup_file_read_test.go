package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupFSRead(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupFSCargo, scopeSource(`
 let w=app.get_webview_window("main").unwrap();
 let files=w.fs();
 let dir=app.path().app_data_dir()?;
 let title=files.read_to_string(dir.join("title.txt")).unwrap_or("Untitled".to_owned());
 w.set_title(title.trim())?;
 if let Ok(raw)=app.fs().read(dir.join("draft.bin")){
   if raw.len()==4 && !raw.is_empty(){w.set_title("Four bytes")?;}
 }else{
   w.set_title("Unavailable")?;
 }
 if files.read_to_string(dir.join("draft.bin")).is_err(){w.set_title("Binary")?;}
 if files.read(dir.join("empty")).is_ok(){w.set_title("Ready")?;}
 let _ = app.fs().read(dir.join("ignore"));
 let _ = files.read_to_string(dir.join("needed"))?;
 `))
	for _, want := range []string{`tauriplugin.FSFor(app)`, `.ReadToString(tauricmd.LocalFilePath(`, `.Read(tauricmd.LocalFilePath(`,
		`= "Untitled"`, `.SetTitle(strings.TrimSpace(fileContent`, `len(fileContent`, `.SetTitle("Four bytes")`,
		`.SetTitle("Unavailable")`, `.SetTitle("Binary")`, `.SetTitle("Ready")`, `_, _ = files`, `return fileContent`} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s: %v", want, r.Warnings)
		}
	}
	if strings.Contains(main, ".AllowFile(") || strings.Contains(main, ".AllowDirectory(") {
		t.Fatal("native reads must not change webview scope")
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupFSReadState(t *testing.T) {
	src := `
 use std::vec::Vec as Buffer;
 type Byte = u8;
 type Saved<T> = Buffer<T>;
 #[tauri::command]
 fn load(saved:tauri::State<'_,Vec<u8>>, label:tauri::State<'_,String>) -> Vec<u8>{saved.inner().clone()}
 #[tauri::command]
 fn alias(data:tauri::State<'_,Saved<Byte>>, locked:tauri::State<'_,std::sync::Mutex<std::vec::Vec<u8>>>) {}
 ` + scopeSource(`
 let dir=app.path().app_data_dir()?;
 let raw=app.fs().read(dir.join("draft.bin")).unwrap_or_default();
 app.manage(raw);
 if let Ok(label)=app.fs().read_to_string(dir.join("title.txt")){
  app.handle().manage(label.trim().to_string());
 }
 `)
	src = strings.Replace(src, ".run(", ".invoke_handler(tauri::generate_handler![load,alias]).run(", 1)
	r, main := pluginApp(t, setupActionsConfig, setupFSCargo, src)
	for _, part := range []string{`= []byte{}`, `gourirt.Manage(app, tauricmd.Bytes(fileContent`, `gourirt.Manage(app, strings.TrimSpace(fileContent`} {
		if !strings.Contains(main, part) {
			t.Errorf("missing %s: %v", part, r.Warnings)
		}
	}
	data, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`stateSaved tauricmd.State[tauricmd.Bytes]`, `stateLabel tauricmd.State[string]`, `stateData tauricmd.State[tauricmd.Bytes]`, `stateLocked tauricmd.State[tauricmd.Mutex[tauricmd.Bytes]]`} {
		if !strings.Contains(string(data), part) {
			t.Errorf("missing %s: %v", part, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestManagedAppVectorIsDistinct(t *testing.T) {
	r, _ := pluginApp(t, setupActionsConfig, setupFSCargo, `
 use other::Vec;
 #[tauri::command] fn read(bytes:tauri::State<'_,Vec<u8>>) {}
 fn main(){tauri::Builder::default().invoke_handler(tauri::generate_handler![read]).run(tauri::generate_context!()).unwrap()}
 `)
	data, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "tauricmd.State[Managed") || strings.Contains(string(data), "tauricmd.State[tauricmd.Bytes]") {
		t.Fatal("unrelated Vec must not share the standard byte vector registration")
	}
}

func TestSetupFSReadUnsupported(t *testing.T) {
	for _, body := range []string{
		`let x=unbound.fs().read("path")?;`,
		`let x=app.fs().read(dynamic())?;`,
		`let x=app.fs().read("path").unwrap_or_else(recover);`,
		`if let Ok(text)=app.fs().read_to_string("path"){w.set_title(&text)?;}app.manage(text);`,
		`let x=app.fs().read_to_string("path")?;app.manage(x.trim());`,
		`let x=app.fs().read("path")?;w.set_title(&x)?;`,
		`if let Ok(w)=app.fs().read("path"){w.set_title("invalid")?;}`,
		`let x=app.fs().read("path")?; if x.len()==unknown() { w.show()?; }`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupFSCargo, scopeSource(`let w=app.get_webview_window("main").unwrap();w.set_title("Before")?;`+body))
		var code strings.Builder
		for _, line := range strings.Split(main, "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "//") {
				code.WriteString(line)
				code.WriteByte('\n')
			}
		}
		if strings.Contains(code.String(), `.SetTitle("Before")`) || strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "port the Rust setup callback") {
			t.Errorf("accepted partial file setup %s: %v", body, r.Warnings)
		}
	}
}
