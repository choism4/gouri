package migrate

import (
	"strings"
	"testing"
)

func TestSetupWindowConfigIteration(t *testing.T) {
	const build = `View::from_config(state,w)?.title("Configured").build()?;`
	for _, tc := range []struct {
		body string
		want []string
	}{
		{`for w in &state.config().app.windows{if w.create{continue;}` + build + `}`,
			[]string{"for windowIndex1 := range cfg.App.Windows", "if cfg.App.Windows[windowIndex1].CreatesOnStartup()", "continue", "FromConfig(app, cfg.App.Windows[windowIndex1])"}},
		{`for w in state.handle().config().app.windows.iter().skip(1).take(2).filter(|v|!v.create){` + build + `}`,
			[]string{"windowIndex1 < 1", "windowIndex1-1 >= 2", "CreatesOnStartup()", "continue", "FromConfig(app, cfg.App.Windows[windowIndex1])"}},
		{`for w in state.config().app.windows.iter().filter(|c| "tools"!=c.label){if !w.visible{` + build + `}}`,
			[]string{`cfg.App.Windows[windowIndex1].Label != "tools"`, "!cfg.App.Windows[windowIndex1].IsVisible()", "FromConfig(app, cfg.App.Windows[windowIndex1])"}},
		{`for w in state.config().app.windows.iter().filter(|v|can_open(v)){` + build + `}`, nil},
		{`for w in state.config().app.windows.iter().filter(|v| !v.create).take(1){` + build + `}`, nil},
		{`for w in state.config().app.windows.iter().skip(count()){` + build + `}`, nil},
		{`for w in &other.config().app.windows{` + build + `}`, nil},
		{`for w in &state.config().app.windows{` + build + `}` + build, nil},
		{`for w in &state.config().app.windows{if dynamic(w){continue;}` + build + `}`, nil},
		{`for w in &state.config().app.windows{if w.label=="tools"{custom();}` + build + `}`, nil},
	} {
		report, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(tc.body))
		if tc.want == nil {
			if strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(report.Warnings, " "), "WithSetup") {
				t.Errorf("partial loop for %s %v", tc.body, report.Warnings)
			}
			continue
		}
		for _, part := range tc.want {
			_, rest, ok := strings.Cut(main, part)
			if !ok {
				t.Errorf("missing %q in %s %v", part, tc.body, report.Warnings)
				break
			}
			main = rest
		}
	}
}
