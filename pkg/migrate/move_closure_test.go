package migrate

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// move and the closure delimiter are separate tokens even with no space.
// Changing trivia must preserve the bindings and the closure body.
func TestMoveClosureTokens(t *testing.T) {
	for _, tt := range []struct {
		name, source string
		parser       *regexp.Regexp
	}{
		{"setup", "move |app|{", setupClosure},
		{"menu", "move |app| build(app)", menuClosure},
		{"channel", "move |view,id,at,body| true", channelClosure},
		{"startup", ".setup(move |app|", appSetup},
		{"window event", "move |window,event| handler()", eventClosure},
		{"setup forwarding", "move |app| start(app)", setupForward},
		{"plugin setup", "move |app,api|{", pluginSetupClosure},
		{"protocol", "move |ctx,request,responder|{}", protocolClosure},
		{"log format", "move |out,message,record|{}", logFormatter},
		{"app callback", "move |app,key,state| {}", instanceClosure},
	} {
		want := tt.parser.FindStringSubmatch(tt.source)
		if want == nil {
			t.Errorf("%s: missing spaced closure", tt.name)
			continue
		}
		for _, sep := range []string{"", "\t", "\n"} {
			expr := strings.Replace(tt.source, "move ", "move"+sep, 1)
			got := tt.parser.FindStringSubmatch(expr)
			if got == nil || !slices.Equal(got[1:], want[1:]) || strings.TrimPrefix(expr, got[0]) != strings.TrimPrefix(tt.source, want[0]) {
				t.Errorf("%s: changed bindings for %q", tt.name, expr)
			}
		}
		if tt.parser.MatchString(strings.Replace(tt.source, "move ", "movement", 1)) {
			t.Errorf("%s: matched a different identifier", tt.name)
		}
	}
}

func TestCompactMoveApp(t *testing.T) {
	source := `use tauri::Manager;
 fn main(){tauri::Builder::default()
 .channel_interceptor(move |view,_,_,_| view.label()=="tools")
 .setup(move |app|{app.get_webview_window("main").unwrap().set_title("Restored")?;Ok(())})
 .run(tauri::generate_context!()).unwrap()}
 `
	_, spaced := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	r, compact := pluginApp(t, setupActionsConfig, setupActionsCargo, strings.ReplaceAll(source, "move |", "move|"))
	if !strings.Contains(spaced, `SetTitle("Restored")`) || !strings.Contains(spaced, "WithChannelInterceptor") || spaced != compact {
		t.Fatalf("compact move closure changed the generated app: %v", r.Warnings)
	}
	vetGenerated(t, r.OutputDir)
}
