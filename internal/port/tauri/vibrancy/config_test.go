// SPDX-License-Identifier: Apache-2.0 OR MIT

package vibrancy

import (
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/windowvibrancy"
)

func TestFromConfig(t *testing.T) {
	if fromConfig(nil) != nil {
		t.Error("nothing is not nothing")
	}
	radius, state, yes := 4.5, EffectStateInactive, true
	given := tauriutils.WindowEffectStateInactive
	got := fromConfig(&tauriutils.WindowEffectsConfig{
		Effects: []tauriutils.WindowEffect{tauriutils.WindowEffectLiquidGlassClear, tauriutils.WindowEffectHudWindow},
		State:   &given, Radius: &radius, Color: &tauriutils.Color{R: 1, G: 2, B: 3, A: 4}, Interactive: true,
	})
	want := &WindowEffectsConfig{
		Effects: []Effect{EffectLiquidGlassClear, EffectHudWindow}, State: &state, Radius: &radius,
		Color: &windowvibrancy.Color{R: 1, G: 2, B: 3, A: 4}, Interactive: &yes,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	// Upstream always gives window-vibrancy a value for interactive.
	if got := fromConfig(&tauriutils.WindowEffectsConfig{}); got.Interactive == nil || *got.Interactive || got.State != nil || got.Color != nil {
		t.Errorf("%+v", got)
	}
}

// A handle of another system, or none, changes nothing and is no error, as upstream.
func TestForeignHandle(t *testing.T) {
	for _, handle := range []any{nil, "handle", uintptr(0), struct{}{}} {
		if err := SetWindowEffects(handle, &tauriutils.WindowEffectsConfig{Effects: []tauriutils.WindowEffect{tauriutils.WindowEffectMica}}); err != nil {
			t.Error(err)
		}
	}
}
