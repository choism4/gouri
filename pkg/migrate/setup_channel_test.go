package migrate

import (
	"strings"
	"testing"
)

func TestChannelInterceptorMigration(t *testing.T) {
	const prelude = `use tauri::ipc::InvokeResponseBody as Body;
fn main() {
 tauri::Builder::default()
 .channel_interceptor(|_,_,_,_| true)
 .channel_interceptor(`
	const tail = `)
 .setup(|app| {app.get_webview_window("main").unwrap().hide()?; Ok(())})
 .run(tauri::generate_context!()).unwrap();
}`
	for _, tc := range []struct{ source, want string }{
		{`move |window, _, _, _| window.label() == "main"`, `view.Label() == "main"`},
		{`|_,id,_,_| -> bool { return id.0 != 4_294_967_295u32; }`, `callback != 4294967295`},
		{`|_, _, position, _| position >= 1_000usize`, `index >= 1000`},
		{`|_,_,_,data| matches!(data, Body::Raw(_))`, `body.Kind == gourirt.InvokeResponseBodyRaw`},
		{`|_,_,_,data| {matches!(data, tauri::ipc::InvokeResponseBody::Json(_))}`, `body.Kind == gourirt.InvokeResponseBodyJSON`},
		{`|_,_,_,_| false`, `false`},
		{`|_, _, i, body| { log(i, body); i == 1 }`, ""},
		{`|_, _, i, _| i == 1 || i == 2`, "(index == 1 || index == 2)"},
		{`|_, _, i, _| i == 1 || opaque(i)`, ""},
		{`|_, _, _, body| matches!(body, other::Raw(_))`, ""},
		{`forward_messages`, ""},
	} {
		t.Run(tc.source, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `use tauri::Manager;
`+prelude+tc.source+tail)
			warn := strings.Contains(strings.Join(r.Warnings, " "), "WithChannelInterceptor")
			if !strings.Contains(main, `.Hide()`) {
				t.Fatalf("lost setup: %v", r.Warnings)
			}
			count := strings.Count(main, "gourirt.WithChannelInterceptor(")
			if tc.want == "" {
				if count != 0 || !warn {
					t.Fatalf("partial interceptor: %d, warnings %v", count, r.Warnings)
				}
				return
			}
			if count != 1 || warn || !strings.Contains(main, "return "+tc.want) {
				t.Fatalf("want %s, got %d handlers, warnings %v", tc.want, count, r.Warnings)
			}
			if strings.Contains(tc.want, "Raw") {
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}
