package migrate

import (
	"strings"
	"testing"
)

func TestSetupGeometry(t *testing.T) {
	source := `use tauri::{LogicalSize as Dim, LogicalPosition as Point, PhysicalPosition, Size, Position, Theme};
` + desktopSetupSource(`let w=state.get_webview_window("main").unwrap();
 w.set_position(Point::new(-11.5, 1.0e2))?;
 w.set_size(Size::Logical(Dim::new(4_02.5_f64,267.25)))?;
 w.set_min_size(Some(tauri::PhysicalSize::new(00_200u32, 180)))?;
 w.set_max_size(Some(Size::Logical(Dim::new(920.0, 610.0))))?;
 w.set_position(Position::Physical(PhysicalPosition::new(-40_i32, 108)))?;
 w.set_size(tauri::PhysicalSize::new(321, 267))?;
 w.set_min_size(None::<Size>)?;
 w.set_max_size(None::<tauri::Size>)?;
 w.set_theme(Some(Theme::Dark))?;
 w.set_theme(None)?;
 w.set_zoom(0.85)?;`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`.SetPosition(gourirt.LogicalPosition{X: -11.5, Y: 100})`,
		`.SetSize(gourirt.LogicalSize{Width: 402.5, Height: 267.25})`,
		`.SetMinSize(gourirt.PhysicalSize{Width: 200, Height: 180})`,
		`.SetMaxSize(gourirt.LogicalSize{Width: 920, Height: 610})`,
		`.SetPosition(gourirt.PhysicalPosition{X: -40, Y: 108})`,
		`.SetSize(gourirt.PhysicalSize{Width: 321, Height: 267})`,
		`.SetMinSize(nil)`,
		`.SetMaxSize(nil)`,
		`.SetTheme(gourirt.ThemeDark)`,
		`.SetTheme(gourirt.ThemeSystem)`,
		`.SetZoom(0.85)`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupGeometryDefersUnknownUnits(t *testing.T) {
	for _, method := range []string{
		`set_size(other::LogicalSize::new(1.0,2.0))`,
		`set_size(tauri::LogicalSize::new(width(),2.0))`,
		`set_size(tauri::Size::Physical(tauri::LogicalSize::new(300,200)))`,
		`set_size(tauri::LogicalPosition::new(300.0,200.0))`,
		`set_size(tauri::PhysicalSize::new(-1, 100))`,
		`set_size(tauri::PhysicalSize::new(4294967296, 120))`,
		`set_position(tauri::PhysicalPosition::new(-2147483649, 0))`,
		`set_min_size(None::<other::Size>)`, `set_min_size(get_limits())`,
		`set_theme(Some(detect()))`, `set_zoom(1e900)`, `set_zoom(user.zoom)`,
	} {
		t.Run(method, func(t *testing.T) {
			source := desktopSetupSource(`let w=state.get_webview_window("main").unwrap();w.show()?;w.` + method + `?;`)
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, "\n"), "WithSetup") {
				t.Fatalf("partial or missing setup warning: %v", r.Warnings)
			}
		})
	}
}
