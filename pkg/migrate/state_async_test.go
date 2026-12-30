package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAsyncManagedState(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo+`tokio={version="1", features=["sync"]}`, `
 use std::sync::{Arc,Mutex};
 use tauri::{State,Manager,async_runtime::Mutex as Async};
 use tokio::sync::RwLock;
 type Shared<T> = Arc<tauri::async_runtime::RwLock<T>>;
 mod model {
  use tauri::async_runtime::Mutex;
  pub struct Data { pub count: Mutex<u8>,pub labels: tokio::sync::RwLock<Vec<String>> }
 }
 use model::Data;
 #[tauri::command]
 async fn load(shared:State<'_,Async<i32>>, own:State<'_,Mutex<i32>>, list:State<'_,Shared<Vec<String>>>, user:State<'_,Data>)->Result<(),String>{Ok(())}
 fn main(){tauri::Builder::default()
  .manage(Mutex::new(1))
  .manage(tokio::sync::Mutex::new(9i32))
  .manage(Data{count:tokio::sync::Mutex::new(2),labels:tauri::async_runtime::RwLock::new(Vec::new())})
  .setup(|app|{app.manage(Arc::new(RwLock::new(vec!["one".to_string()])));Ok(())})
  .invoke_handler(tauri::generate_handler![load]).run(tauri::generate_context!()).unwrap()}
 `)
	backend, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`gourirt.WithState(tauricmd.Mutex[int32]{Value: int32(1)})`,
		`gourirt.WithState(tauricmd.AsyncMutex[int32]{Value: int32(9)})`,
		`tauricmd.AsyncMutex[uint8]{Value: uint8(2)}`,
		`tauricmd.AsyncRwLock[[]string]{Value: []string{}}`,
		`tauricmd.NewArc(tauricmd.AsyncRwLock[[]string]{Value: []string{"one"}})`,
		`stateShared tauricmd.State[tauricmd.AsyncMutex[int32]]`,
		`stateOwn tauricmd.State[tauricmd.Mutex[int32]]`,
		`stateList tauricmd.State[tauricmd.Arc[tauricmd.AsyncRwLock[[]string]]]`,
		`stateUser tauricmd.State[ManagedData]`,
	} {
		if !strings.Contains(main+string(backend), want) {
			t.Errorf("missing %s: %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestUnresolvedAsyncState(t *testing.T) {
	for _, v := range []string{
		`other::async_runtime::Mutex::new(42i32)`,
		`tokio::sync::Mutex::new(current_value())`,
		`tauri::async_runtime::RwLock::with_max_readers(1i32, 3)`,
		`Model{n:std::sync::Mutex::new(3i32)}`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `
 use tauri::async_runtime::Mutex;
 struct Model{n:Mutex<i32>}
 fn main(){tauri::Builder::default().manage(`+v+`).run(tauri::generate_context!()).unwrap()}
 `)
		if strings.Contains(main, "gourirt.WithState(") || !strings.Contains(strings.Join(r.Warnings, " "), "port Rust manage calls") {
			t.Errorf("accepted %s: %v", v, r.Warnings)
		}
	}
}
