package migrate

import "testing"

func TestGeneratedCommandTestSignatures(t *testing.T) {
	const cargo = `[package]
name="app"
[dependencies]
tauri="2"
serde_json={version="1",features=["preserve_order"]}
tauri-plugin-geolocation="2"
`
	for _, tc := range []struct{ name, sig string }{
		{"value", "fn inspect()->serde_json::Value"},
		{"bytes", "fn inspect()->Vec<u8>"},
		{"positions", "fn inspect()->Vec<tauri::Position>"},
		{"options", "fn inspect()->tauri_plugin_geolocation::PositionOptions"},
		{"nested", "fn inspect(input:String)->Option<Vec<serde_json::Value>>"},
		{"input", "fn inspect(input:serde_json::Value)"},
		{"state", "fn inspect(state:tauri::State<'_,tauri_plugin_geolocation::PositionOptions>)"},
		{"typed", "fn inspect(input:tauri_plugin_geolocation::PositionOptions)"},
		{"plain", "fn inspect()->u32"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := pluginApp(t, conf2(""), cargo, `#[tauri::command] `+tc.sig+` {todo!()}
  fn main(){tauri::Builder::default().plugin(tauri_plugin_geolocation::init()).invoke_handler(tauri::generate_handler![inspect]).run(tauri::generate_context!()).unwrap();}`)
			vetGenerated(t, r.OutputDir)
		})
	}
}
