package migrate

import (
	"strings"
	"testing"
)

const setupStoreCargo = setupActionsCargo + `tauri-plugin-store="2.5.1"
serde_json="1"
`

func storeSource(body string) string {
	return `use std::{collections::HashMap,time::Duration as Delay};
 use tauri_plugin_store::{StoreExt,StoreBuilder as Prefs};
 use serde_json::{json,Value};
 const FILE:&str="profile/preferences.json";
 fn main(){tauri::Builder::default()
 .plugin(tauri_plugin_store::Builder::new().build())
 .setup(|app|{` + body + `
 Ok(())
 }).run(tauri::generate_context!()).unwrap()}
`
}

func TestSetupStore(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupStoreCargo, storeSource(`
 let first=app.store(FILE)?;
 first.set("theme","dark");
 first.set("null",Value::Null);
 first.set("ratio",1.25);
 first.set("paths",json!({"한글":[3,1,true,null]}));
 first.save()?;
 let copy=Prefs::new(app.handle(),FILE)
   .default("ignored",true)
   .defaults(HashMap::from([
    ("theme".to_owned(),json!("old")),
    ("id".to_owned(),json!(1234)),
   ]))
   .default("theme","기본값").create_new().override_defaults()
   .disable_auto_save().auto_save(Delay::from_millis(1_200)).build().expect("prefs");
 copy.reset();
 copy.delete("id");
 copy.clear();
 copy.reload_ignore_defaults().unwrap();
 let _=copy.reload();
 app.handle().store("secondary")?.set("flag",false);`))
	if strings.Contains(main, "ignored") || strings.Contains(main, "StoreManualSave()") || strings.Contains(strings.Join(r.Warnings, " "), "port the Rust setup callback") {
		t.Fatalf("wrong setup %v\n%s", r.Warnings, main)
	}
	rest := main
	for _, match := range []string{
		`tauriplugin.OpenStore(app, "profile/preferences.json")`, `.Set("theme", "dark")`, `.Set("null", nil)`, `.Set("ratio", json.RawMessage("1.25"))`,
		`.Set("paths", json.RawMessage("{\"한글\":[3,1,true,null]}"))`, `.Save()`,
		`tauriplugin.OpenStore(app, "profile/preferences.json", tauriplugin.StoreCreateNew(), tauriplugin.StoreOverrideDefaults()`,
		`tauriplugin.StoreDefaults(map[string]any{"id": json.RawMessage("1234"), "theme": "기본값"})`, `tauriplugin.StoreAutoSave(1200*time.Millisecond)`,
		`.Reset()`, `.Delete("id")`, `.Clear()`, `.ReloadIgnoreDefaults()`, `.Reload()`,
		`tauriplugin.OpenStore(app, "secondary")`, `.Set("flag", false)`,
	} {
		_, tail, ok := strings.Cut(rest, match)
		if !ok {
			t.Fatalf("missing %s: %v\n%s", match, r.Warnings, main)
		}
		rest = tail
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupStoreLookup(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupStoreCargo, storeSource(`
 if let Some(existing)=app.get_store(FILE){
    existing.set("opened",true);
 }else{
    if let Ok(s)=app.store_builder(FILE).disable_auto_save().build(){
       s.save()?;
    }
 }
 if let Some(prefs)=app.handle().store("extra").ok(){prefs.clear();}
 `))
	for _, match := range []string{`tauriplugin.GetStore(app, "profile/preferences.json")`, `store1 != nil`, `store1.Set("opened", true)`, "} else {", `tauriplugin.OpenStore(app, "profile/preferences.json", tauriplugin.StoreManualSave())`, `.Save()`, `tauriplugin.OpenStore(app, "extra")`, ".Clear()"} {
		if !strings.Contains(main, match) {
			t.Fatalf("missing %s: %v\n%s", match, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupStoreConditions(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupStoreCargo, storeSource(`
 let prefs = app.store(FILE)?;
 if !prefs.has("theme") { prefs.set("theme", "light"); }
 if prefs.get("active").is_some() {
     if prefs.length() >= 0_2usize { prefs.set("multiple",true); }
 } else {
     if !prefs.is_empty() { prefs.set("seen",true); }
 }
 if let Some(old) = prefs.get("active") {
     prefs.delete("active");
     prefs.set("before",old.clone());
     if let Some(v)=prefs.get("other") { prefs.set("copy",v); }
     prefs.set("after",old);
 }
 if let Some(w)=app.get_webview_window("main"){
    if prefs.get("pinned").and_then(|v| v.as_bool()).unwrap_or(false){
        w.set_title("Pinned")?;
    }else{
        w.set_title("Normal")?;
    }
 }
 if prefs.get("missing").is_none() { prefs.set("added",true); }
 if !prefs.get("active").and_then(|x| x.as_bool()).unwrap_or(true) {
    prefs.delete("added");
 }
 if prefs.get("quiet").and_then(|flag|flag.as_bool()).unwrap_or_default(){ prefs.save()?; }
 `))
	for _, match := range []string{
		`store1.Has("theme")`, `if store1.Has("active")`,
		`store1.Length() >= 2`, `store1.IsEmpty()`, `store1.Get("active", &storeValue`,
		`store1.Delete("active")`, `store1.Set("before", storeValue`,
		`store1.Set("copy", storeValue`, `store1.Set("after", storeValue`,
		`.SetTitle("Pinned")`, `.SetTitle("Normal")`, `store1.Has("missing")`,
		`) == "true"`, `) != "false"`, `store1.Get("quiet",`,
	} {
		if !strings.Contains(main, match) {
			t.Fatalf("missing %s: %v\n%s", match, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupStoreNeedsOriginalFormat(t *testing.T) {
	src := strings.Replace(storeSource(`let s=app.store(FILE)?;s.set("theme","light");s.save()?;`), "Builder::new().build()", "Builder::new().default_deserialize_fn(decode).build()", 1)
	r, main := pluginApp(t, setupActionsConfig, setupStoreCargo, src)
	warnings := strings.Join(r.Warnings, " ")
	if strings.Contains(main, "tauriplugin.OpenStore(") || !strings.Contains(warnings, "tauriplugin.StoreWithCodecs") || !strings.Contains(warnings, "port the Rust setup callback") {
		t.Errorf("store opened without custom decoder or missing warning: %v", r.Warnings)
	}
}

func TestSetupStoreUnsupported(t *testing.T) {
	for _, bad := range []string{
		`let s=other.store("x")?;`, `let s=app.store(dynamic())?;`,
		`let s=app.store_builder(FILE).auto_save(other::Duration::from_secs(10)).build()?;`,
		`let s=app.store_builder(FILE).auto_save(Delay::from_secs(18446744073709551615)).build()?;`,
		`let s=app.store_builder(FILE).defaults(compute()).build()?;`,
		`let s=app.store_builder(FILE).serialize(custom).build()?;`,
		`let s=foreign::StoreBuilder::new(app,"x").build()?;`,
		`store.set("x",json!({"value": dynamic()}));`, `store.set(key(),true);`,
		`let store=other.clone();store.reset();`, `other.set("x","y");`, `if let Some(s)=other.get_store(FILE){s.clear();}`,
		`if let Some(s)=app.get_store(FILE){s.clear();}s.set("x",true);`,
		`if store.has(dynamic()) {store.clear();}`,
		`if store.has("x") && other() {store.clear();}`,
		`if store.length() < limit() {store.clear();}`,
		`if store.length() > 2_147_483_648usize {store.clear();}`,
		`if store.is_empty(){store.clear();}else{other();}`,
		`if other.has("x"){store.clear();}`,
		`if let Some(x)=store.get("x"){store.clear();}else{store.set("new",x);}`,
		`if let Some(x)=store.get("x"){let x=app.store(FILE)?;x.clear();}`,
		`if let Some(x)=store.get("x"){store.set("new",x);}store.set("later",x);`,
		`if store.get("x").and_then(|x|other.as_bool()).unwrap_or(false){store.clear();}`,
		`if store.get("x").and_then(|x|x.as_bool()).unwrap_or(fallback()){store.clear();}`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupStoreCargo, storeSource(`let store=app.store(FILE)?;store.set("theme","light");`+bad))
		if strings.Contains(main, "tauriplugin.OpenStore(") || !strings.Contains(strings.Join(r.Warnings, " "), "port the Rust setup callback") {
			t.Errorf("partially translated %q or failed to warn: %v", bad, r.Warnings)
		}
	}
}
