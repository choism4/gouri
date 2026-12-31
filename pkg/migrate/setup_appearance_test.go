package migrate

import (
	"strings"
	"testing"
)

func TestWindowAppearanceInSetup(t *testing.T) {
	source := `use tauri::{image::Image as Picture,window::{WindowBuilder as Frame, EffectsBuilder as Look, Effect as Style, EffectState, Color}};
` + desktopSetupSource(`
let panel=View::new(state,"preview",tauri::WebviewUrl::default())
    .effects(Look::new().effects([Style::Mica, Style::Blur]).radius(6.).clear_effects()
        .effects(vec![Style::LiquidGlassClear,Style::Sidebar]).effect(Style::Blur)
        .state(EffectState::Inactive).state(EffectState::Active)
        .interactive(true).color(Color(0x11,0x22,0,255)).build())
    .icon(Picture::new(&[255,0,9,0xff],1u32,1))?
    .build()?;
panel.set_icon(state.default_window_icon().unwrap().clone())?;
panel.set_effects(None)?;
let frame=Frame::new(state,"editor")
    .icon(state.handle().default_window_icon().cloned().unwrap()).unwrap()
    .effects(Look::new().effect(Style::Acrylic).build())
    .build()?;
frame.set_icon(Picture::new_owned(vec![0,0,255,255],1,1))?;
frame.set_overlay_icon(Some(Picture::new(&[128,0,48,255],1,1)))?;
frame.set_overlay_icon(None)?;
frame.set_effects(Some(Look::new().effect(Style::HeaderView).build()))?;
panel.set_effects(Look::new().state(EffectState::FollowsWindowActiveState).build())?;
let _=Frame::new(state,"optional").icon(state.default_window_icon().unwrap().clone())?.build();
`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	if strings.Contains(main, "WindowEffectMica") || strings.Contains(main, "WindowEffectStateInactive") {
		t.Fatal("discarded effects retained")
	}
	for _, part := range []string{
		`.Effects(gourirt.WindowEffectsConfig{Effects: []gourirt.WindowEffect{gourirt.WindowEffectLiquidGlassClear, gourirt.WindowEffectSidebar, gourirt.WindowEffectBlur}`,
		`State: gourirt.Some(gourirt.WindowEffectStateActive)`,
		`Radius: gourirt.Some(float64(6))`,
		`Color: &gourirt.WindowColor{R: 17, G: 34, B: 0, A: 255}`,
		`Interactive: true`,
		`.Icon(gourirt.NewImage([]byte{255, 0, 9, 255}, 1, 1)).Build()`,
		`.SetIcon(gourirt.DefaultWindowIcon(app))`,
		`.SetEffects(nil)`,
		`NewWindowBuilder(app, "editor").Icon(gourirt.DefaultWindowIcon(app)).Effects(`,
		`gourirt.WindowEffectAcrylic`,
		`.SetIcon(gourirt.NewImage([]byte{0, 0, 255, 255}, 1, 1))`,
		`.SetOverlayIcon(gourirt.NewImage([]byte{128, 0, 48, 255}, 1, 1))`,
		`.SetOverlayIcon(nil)`,
		`.SetEffects(&gourirt.WindowEffectsConfig{Effects: []gourirt.WindowEffect{gourirt.WindowEffectHeaderView}`,
		`gourirt.WindowEffectStateFollowsWindowActiveState`,
		`.Icon(gourirt.DefaultWindowIcon(app)).BuildOptional()`,
	} {
		_, tail, ok := strings.Cut(main, part)
		if !ok {
			t.Fatalf("missing %q, warnings %v", part, r.Warnings)
		}
		main = tail
	}
	vetGenerated(t, r.OutputDir)
}

func TestUnknownWindowAppearanceDefersSetup(t *testing.T) {
	for _, edit := range []string{
		`.icon(state.default_window_icon().unwrap().clone()).or_else(try_next)?`,
		`.icon(other.default_window_icon().unwrap().clone())?`,
		`.icon(tauri::image::Image::new(&[read(),0,0,0],1,1))?`,
		`.icon(tauri::image::Image::new_owned(vec![0,0,0,256],1,1))?`,
		`.icon(other::Image::new(&[1,2,3,4],1,1))?`,
		`.icon(tauri::image::Image::new_owned(vec![0,0,1,2],width(),1))?`,
		`.effects(other::EffectsBuilder::new().build())`,
		`.effects(Look::new().effect(other::Effect::Mica).build())`,
		`.effects(Look::new().effects(choices()).build())`,
		`.effects(Look::new().radius(radius()).build())`,
		`.effects(Look::new().interactive(active).build())`,
		`.effects(Look::new().state(tauri::window::Effect::Mica).build())`,
		`.effects(Look::new().color(tauri::window::Color(0,1,2,260)).build())`,
		`.effects(Look::new().other().build())`,
	} {
		t.Run(edit, func(t *testing.T) {
			source := `use tauri::window::EffectsBuilder as Look;
` + desktopSetupSource(`let w=state.get_webview_window("main").unwrap();w.hide()?;View::new(state,"child",tauri::WebviewUrl::default())`+edit+`.build()?;`)
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "WithSetup") {
				t.Fatalf("partial setup or no warning: %v", r.Warnings)
			}
		})
	}
}
