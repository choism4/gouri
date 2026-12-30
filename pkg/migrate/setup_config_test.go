package migrate

import (
	"strings"
	"testing"
)

func TestSetupWindowSelection(t *testing.T) {
	const conf = `{"identifier":"org.example.configured","app":{"windows":[{"label":"main"},{"label":"other","create":false}]}}`
	for _, tc := range []struct{ selector, want string }{
		{`&state.config().app.windows[1usize]`, "cfg.App.Windows[1]"},
		{`state.config().app.windows.get(1).unwrap()`, "cfg.App.Windows[1]"},
		{`state.config().app.windows.first().ok_or("window")?`, "cfg.App.Windows[0]"},
		{`state.handle().config().app.windows.last().expect("other")`, "len(cfg.App.Windows) - 1"},
		{`state.config().app.windows.iter().find(|w| w.label.as_str()=="other").unwrap()`, `cfg.App.Windows[i].Label == "other"`},
		{`state.config().app.windows.iter().find(|w| check(w)).unwrap()`, ""},
		{`state.config().app.windows.get(1).unwrap_or_else(default_window)`, ""},
		{`state.config().app.windows.last().expect(message())`, ""},
		{`other.config().app.windows.first().unwrap()`, ""},
		{`state.config().app.windows.get(index()).unwrap()`, ""},
	} {
		body := `View::from_config(state.handle(),` + tc.selector + `)?.title("Viewer").build()?;`
		report, main := pluginApp(t, conf, "", desktopSetupSource(body))
		if tc.want == "" {
			if strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(report.Warnings, " "), "WithSetup") {
				t.Errorf("partial setup for %s: %v", tc.selector, report.Warnings)
			}
		} else if !strings.Contains(main, tc.want) || !strings.Contains(main, `.Title("Viewer").Build()`) {
			t.Errorf("missing %q in %s: %v", tc.want, tc.selector, report.Warnings)
		}
	}
}

func TestSetupWindowConfigBindings(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want []string
	}{
		{`let cfg=state.config().app.windows.iter().find(|w|"tools"==w.label).expect("setting");View::from_config(state,cfg)?.build()?;`, []string{`cfg.App.Windows[i].Label == "tools"`, "if !(windowIndex1 >= 0", "cfg.App.Windows[windowIndex1]"}},
		{`let local=state.config().app.windows.get(1).unwrap().clone();View::from_config(state,&local)?.build()?;`, []string{"if 1 >= len(cfg.App.Windows)", "cfg.App.Windows[1]"}},
		{`if let Some(cfg)=state.config().app.windows.get(1).cloned(){View::from_config(state,&cfg)?.title("Yes").build()?;} else {View::from_config(state,&state.config().app.windows[0])?.title("No").build()?;}`, []string{"windowIndex1 := 1", "if windowIndex1 >= 0", "cfg.App.Windows[windowIndex1]", `Title("Yes")`, "} else {", `Title("No")`}},
		{`let c=state.config().app.windows.last().unwrap();if let Some(main)=state.get_webview_window("main"){View::from_config(state,c)?.build()?;}`, []string{"windowIndex1 := len(cfg.App.Windows) - 1", "cfg.App.Windows[windowIndex1]"}},
		{`if let Some(w)=state.config().app.windows.first(){} View::from_config(state,w)?.build()?;`, nil},
		{`let c=&state.config().app.windows[0];let c=get_config();View::from_config(state,c)?.build()?;`, nil},
		{`let mut c=state.config().app.windows[1].clone();c.title=load_name();View::from_config(state,&c)?.build()?;`, nil},
		{`if let Some(c)=state.config().app.windows.iter().find(|w| w.label==runtime_label()){View::from_config(state,c)?.build()?;}`, nil},
	} {
		report, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(tc.src))
		if tc.want == nil {
			if strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(report.Warnings, " "), "WithSetup") {
				t.Errorf("unexpected automatic setup %s %v", tc.src, report.Warnings)
			}
			continue
		}
		for _, part := range tc.want {
			_, rest, ok := strings.Cut(main, part)
			if !ok {
				t.Errorf("missing %q in %s %v", part, tc.src, report.Warnings)
				break
			}
			main = rest
		}
	}
}

func TestSetupWindowConfigClones(t *testing.T) {
	cases := []struct {
		src  string
		want []string
	}{
		{`let mut copy=state.config().app.windows[1].clone();
          copy.width=427.;copy.label="left".into();
          let mut second=copy.clone();
          second.title="Next".to_owned();
          View::from_config(state,&second)?.build()?;
          View::from_config(state,&copy)?.build()?;`,
			[]string{"windowOptions1 := cfg.App.Windows[1]", "window := &windowOptions1", "427", `window.Label = "left"`, "windowOptions4 := windowOptions1", "window := &windowOptions4", `window.Title = "Next"`, "FromConfig(app, windowOptions4)", "FromConfig(app, windowOptions1)"}},
		{`if let Some(mut w)=state.config().app.windows.get(1).cloned(){w.decorations=false; View::from_config(state,&w)?.build()?;}`,
			[]string{"if windowIndex1 >= 0", "windowOptions1 := cfg.App.Windows[windowIndex1]", "window.Decorations = &v", "FromConfig(app, windowOptions1)"}},
		{`let mut c=state.config().app.windows[1].clone();c.label=next_label();View::from_config(state,&c)?.build()?;`, nil},
		{`let mut c=state.config().app.windows[1].clone();c.width+=1.;View::from_config(state,&c)?.build()?;`, nil},
		{`let mut c=state.config().app.windows[1].clone();c.title=custom_title();tauri::window::WindowBuilder::from_config(state,&c)?.build()?;`, nil},
	}
	for _, tc := range cases {
		report, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(tc.src))
		if tc.want == nil {
			if strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(report.Warnings, " "), "WithSetup") {
				t.Errorf("partial copy for %s %v", tc.src, report.Warnings)
			}
			continue
		}
		for _, part := range tc.want {
			_, rest, ok := strings.Cut(main, part)
			if !ok {
				t.Errorf("missing %q in %s %v", part, tc.src, report.Warnings)
				break
			}
			main = rest
		}
	}
}
