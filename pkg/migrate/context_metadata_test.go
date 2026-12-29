package migrate

import (
	"strings"
	"testing"
)

func TestContextMetadata(t *testing.T) {
	const start = `fn main(){let mut ctx=tauri::generate_context!();`
	const end = `tauri::Builder::default().run(ctx).unwrap();}`
	for _, tc := range []struct {
		name, code string
		want       []string
	}{
		{"name", `ctx.package_info_mut().name="Viewer".to_string();`, []string{`meta.PackageInfo.Name = "Viewer"`}},
		{"version", `let pkg=ctx.package_info_mut();pkg.version="3.7.0-rc.2+16".parse().unwrap();pkg.authors="Me";pkg.description="Development";pkg.crate_name="app_demo";`,
			[]string{`meta.PackageInfo.Version = "3.7.0-rc.2+16"`, `meta.PackageInfo.Authors = "Me"`, `meta.PackageInfo.Description = "Development"`, `meta.PackageInfo.CrateName = "app_demo"`}},
		{"config", `let c=ctx.config_mut();c.product_name=Some("App".to_owned());c.version=None;c.identifier="org.example.studio".into();c.app.windows[0].title="Start".into();`, []string{`v := "App"`, `meta.ProductName = &v`, `meta.Version = nil`, `meta.Identifier = "org.example.studio"`, `Title = "Start"`}},
		{"invalid", `ctx.package_info_mut().version="2.1".parse().unwrap();`, nil},
		{"dynamic", `ctx.package_info_mut().name=load_name();`, nil},
		{"mix", `ctx.config_mut().app.windows[0].title="Start".into();ctx.package_info_mut().authors=get_authors();`, nil},
		{"escape", `let p=ctx.package_info_mut();p.description="Test";update(p);`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, start+tc.code+end)
			warn := strings.Contains(strings.Join(r.Warnings, " "), "config_mut")
			if warn != (tc.want == nil) || strings.Contains(main, "gourirt.WithAppMetadata(") == warn || warn && strings.Contains(main, `Title = "Start"`) {
				t.Fatalf("partial or missing context update %s: %v", tc.name, r.Warnings)
			}
			for _, s := range tc.want {
				if !strings.Contains(main, s) {
					t.Errorf("missing %q", s)
				}
			}
			if tc.name == "config" {
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}
