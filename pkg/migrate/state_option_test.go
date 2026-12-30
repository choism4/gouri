package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagedOptionState(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `
 use tauri::{State,Manager,async_runtime::RwLock};
 use std::sync::{Arc,Mutex};
 use std::option::Option as Maybe;
 type Recent = Arc<Mutex<Maybe<String>>>;
 struct Draft{title:Mutex<Option<String>>,pages:Option<u16>,text:Maybe<Vec<u8>>}
 #[tauri::command] fn get(doc:State<'_,Recent>,draft:State<'_,Draft>,index:State<'_,Option<u8>>,queue:State<'_,RwLock<Maybe<Vec<String>>>>){}
 fn main(){tauri::Builder::default()
 .manage(Arc::new(Mutex::new(None::<String>)))
 .manage(Some(0u8))
 .manage(RwLock::new(Maybe::<Vec<String>>::default()))
 .setup(|app|{app.manage(Draft{title:Mutex::new(Some("".to_owned())), pages:Maybe::Some(10),text:None});Ok(())})
 .invoke_handler(tauri::generate_handler![get]).run(tauri::generate_context!()).unwrap()}
 `)
	backend, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`gourirt.WithState(tauricmd.NewArc(tauricmd.Mutex[*string]{Value: (*string)(nil)}))`,
		`gourirt.WithState(gourirt.Some(uint8(0)))`,
		`gourirt.WithState(tauricmd.AsyncRwLock[*[]string]{Value: (*[]string)(nil)})`,
		`Title: tauricmd.Mutex[*string]{Value: gourirt.Some("")}`,
		`Pages: gourirt.Some(uint16(10))`,
		`Text: (*tauricmd.Bytes)(nil)`,
		`stateDoc tauricmd.State[tauricmd.Arc[tauricmd.Mutex[*string]]]`,
		`stateDraft tauricmd.State[ManagedDraft]`,
		`stateIndex tauricmd.State[*uint8]`,
		`stateQueue tauricmd.State[tauricmd.AsyncRwLock[*[]string]]`,
	} {
		if !strings.Contains(main+string(backend), want) {
			t.Errorf("missing %q: %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}
func TestManagedOptionConstructors(t *testing.T) {
	for expr, want := range map[string]string{
		`Option::<String>::None`:                                   `(*string)(nil)`,
		`std::option::Option::<u16>::Some(2)`:                      `gourirt.Some(uint16(2))`,
		`Some::<i64>(-7)`:                                          `gourirt.Some(int64(-7))`,
		`Option::Some(false)`:                                      `gourirt.Some(false)`,
		`None::<std::collections::HashMap<String,i32>>`:            `(*map[string]int32)(nil)`,
		`Some(None::<u8>)`:                                         `gourirt.Some((*uint8)(nil))`,
		`std::sync::Mutex::<Option<String>>::new(None)`:            `tauricmd.Mutex[*string]{Value: (*string)(nil)}`,
		`tauri::async_runtime::RwLock::<Option<u8>>::new(Some(2))`: `tauricmd.AsyncRwLock[*uint8]{Value: gourirt.Some(uint8(2))}`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `fn main(){tauri::Builder::default().manage(`+expr+`).run(tauri::generate_context!()).unwrap()}`)
		if !strings.Contains(main, "gourirt.WithState("+want+")") {
			t.Errorf("%s: missing %s: %v", expr, want, r.Warnings)
		}
	}
}
func TestUnresolvedManagedOption(t *testing.T) {
	for _, expr := range []string{
		`Some(load())`, `custom::Some("x")`, `other::Option::<i8>::None`, `None::<Unknown>`, `Some::<u8>(400)`,
		`Draft{name:Some(load())}`, `Draft{name:None::<u32>}`, `std::sync::Mutex::<Option<bool>>::new(Some(2))`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `struct Draft{name: Option<String>}
 fn main(){tauri::Builder::default().manage(`+expr+`).run(tauri::generate_context!()).unwrap()}`)
		if strings.Contains(main, "gourirt.WithState(") || !strings.Contains(strings.Join(r.Warnings, " "), "port Rust manage calls") {
			t.Errorf("accepted %s: %v", expr, r.Warnings)
		}
	}
}
