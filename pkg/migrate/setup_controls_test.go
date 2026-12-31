package migrate

import (
	"strings"
	"testing"
)

func TestSetupControls(t *testing.T) {
	source := `use tauri::{CursorIcon as Pointer, UserAttentionType, LogicalUnit, PhysicalUnit, WindowSizeConstraints as Limits, Url as Address};
use tauri::window::{ProgressBarState as Progress, ProgressBarStatus as Status};
` + desktopSetupSource(`let w=state.get_webview_window("main").unwrap();
w.set_title("Editor")?;
w.set_simple_fullscreen(false)?;
w.set_cursor_icon(Pointer::Crosshair)?;
w.set_cursor_grab(false)?;
w.set_cursor_position(tauri::LogicalPosition::new(33.0,46.5))?;
let _=w.request_user_attention(Some(UserAttentionType::Informational));
w.request_user_attention(None)?;
w.set_badge_count(Some(-1_200_i64))?;
w.set_badge_count(Some(0))?;
w.set_badge_count(None)?;
w.set_badge_label(Some("Ready".to_string())).unwrap();
w.set_progress_bar(Progress{status: Some(Status::Normal), progress:Some(39)})?;
w.set_progress_bar(Progress{progress:None,status: Some(Status::None)})?;
w.set_size_constraints(Limits{
 min_width: Some(LogicalUnit::new(316.0).into()),
 min_height: Some(PhysicalUnit::new(205).into()),
 ..Default::default()
})?;
w.set_size(tauri::LogicalSize::new(231.0,137.0))?;
w.set_fullscreen_on_monitor(tauri::PhysicalPosition::new(-33.75,201.0))?;
w.set_size_constraints(Limits::default())?;
w.navigate(Address::parse("tauri://localhost/#2")?)?;
w.clear_all_browsing_data().ok();
w.print()?;
w.start_dragging().unwrap();`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`window1.SetTitle("Editor")`, `window1.SetSimpleFullscreen(false)`,
		`.SetCursorIcon(gourirt.CursorIconCrosshair)`, `.SetCursorGrab(false)`,
		`.SetCursorPosition(gourirt.LogicalPosition{X: 33, Y: 46.5})`,
		`_ = window1.RequestUserAttention(gourirt.Some(gourirt.UserAttentionTypeInformational))`,
		`.RequestUserAttention(nil)`, `.SetBadgeCount(gourirt.Some(int64(-1200)))`,
		`.SetBadgeCount(gourirt.Some(int64(0)))`, `.SetBadgeCount(nil)`,
		`.SetBadgeLabel(gourirt.Some("Ready"))`,
		`.SetProgressBar(gourirt.ProgressBarState{Status: gourirt.Some(gourirt.ProgressBarStatusNormal), Progress: gourirt.Some(uint64(39))})`,
		`.SetProgressBar(gourirt.ProgressBarState{Progress: nil, Status: gourirt.Some(gourirt.ProgressBarStatusNone)})`,
		`.SetSizeConstraints(gourirt.WindowSizeConstraints{MinWidth: gourirt.LogicalUnit(316), MinHeight: gourirt.PhysicalUnit(205)})`,
		`.SetSize(gourirt.LogicalSize{Width: 231, Height: 137})`,
		`.SetFullscreenOnMonitor(gourirt.PhysicalPositionF64{X: -33.75, Y: 201})`,
		`.SetSizeConstraints(gourirt.WindowSizeConstraints{})`,
		`.Navigate("tauri://localhost/#2")`, `_ = window1.ClearAllBrowsingData()`, `.Print()`, `.StartDragging()`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupControlsDeferUnsupportedValues(t *testing.T) {
	for _, call := range []string{
		`set_cursor_icon(other::CursorIcon::Hand)`,
		`set_cursor_icon(tauri::CursorIcon::Unknown)`,
		`set_cursor_position(get_point())`,
		`set_badge_count(Some(9_223_372_036_854_775_808))`,
		`set_badge_count(Some(badge()))`,
		`set_badge_label(Some(label.to_string()))`,
		`request_user_attention(Some(other::UserAttentionType::Critical))`,
		`set_progress_bar(tauri::window::ProgressBarState{status:None,progress:Some(-1)})`,
		`set_progress_bar(tauri::window::ProgressBarState{status:None,progress:Some(0),status:None})`,
		`set_size_constraints(tauri::WindowSizeConstraints{min_height:None,..limits})`,
		`set_size_constraints(tauri::WindowSizeConstraints{min_width:Some(other::LogicalUnit::new(1.0).into()),..Default::default()})`,
		`set_size_constraints(tauri::WindowSizeConstraints{min_width:None})`,
		`set_fullscreen_on_monitor(tauri::LogicalPosition::new(0.0,0.0))`,
		`navigate(tauri::Url::parse("relative/path")?)`,
		`navigate(tauri::Url::parse(dynamic_url())?)`,
		`navigate(other::Url::parse("tauri://localhost").unwrap())`,
	} {
		t.Run(call, func(t *testing.T) {
			src := desktopSetupSource(`let w=state.get_webview_window("main").unwrap();w.show()?;w.` + call + `?;`)
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, "\n"), "WithSetup") {
				t.Fatalf("partial setup or no warning for %s: %v", call, r.Warnings)
			}
		})
	}
}

func TestWindowBuilderControls(t *testing.T) {
	source := `use tauri::{LogicalUnit,PhysicalUnit,WindowSizeConstraints as Limits, Url, WebviewUrl, window::WindowBuilder as Frame, webview::WebviewBuilder as Child};
use std::path::PathBuf;
` + desktopSetupSource(`let owner=state.get_webview_window("main").unwrap();
let preview=View::new(state,"panel",WebviewUrl::App("panel.html".into()))
 .transient_for(&owner)?.title("Preview")
 .inner_size_constraints(Limits{min_width:Some(LogicalUnit::new(311.5).into()),..Default::default()})
 .data_directory(PathBuf::from("panel"))
 .proxy_url(Url::parse("http://localhost:8000")?)
 .extensions_path("extra")
 .limit_navigations_to_app_bound_domains(true)
 .build()?;
let frame=Frame::new(state,"frame").inner_size_constraints(Limits{max_height:Some(PhysicalUnit::new(278).into()),..Default::default()}).build()?;
let second=Frame::new(state,"second").owner(&frame)?.build()?;
let child=Child::new("document",WebviewUrl::default())
 .data_directory("document".into()).extensions_path("extra").proxy_url(Url::parse("http://localhost:8001").unwrap());
second.add_child(child,tauri::LogicalPosition::new(0.,0.),tauri::LogicalSize::new(200.,119.))?;`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`.TransientFor(window1).Title("Preview")`,
		`.InnerSizeConstraints(gourirt.WindowSizeConstraints{MinWidth: gourirt.LogicalUnit(311.5)})`,
		`.DataDirectory("panel").ProxyURL("http://localhost:8000").ExtensionsPath("extra").LimitNavigationsToAppBoundDomains(true)`,
		`.InnerSizeConstraints(gourirt.WindowSizeConstraints{MaxHeight: gourirt.PhysicalUnit(278)})`,
		`.Owner(window3).Build()`,
		`.DataDirectory("document").ExtensionsPath("extra").ProxyURL("http://localhost:8001")`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestWindowBuilderDefersUnknownSettings(t *testing.T) {
	for _, call := range []string{
		`data_directory(other::PathBuf::from("extra"))`,
		`data_directory(select_path())`,
		`proxy_url(tauri::Url::parse("relative").unwrap())`,
		`proxy_url(proxy())`,
		`extensions_path(get_path())`,
		`inner_size_constraints(loaded_limits)`,
		`transient_for(&unknown)?`,
		`owner(&get_window())?`,
	} {
		t.Run(call, func(t *testing.T) {
			src := desktopSetupSource(`let w=state.get_webview_window("main").unwrap();w.hide()?;View::new(state,"tools",tauri::WebviewUrl::default()).` + call + `.build()?;`)
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, "\n"), "WithSetup") {
				t.Fatalf("partial setup or no warning for %s: %v", call, r.Warnings)
			}
		})
	}
}
