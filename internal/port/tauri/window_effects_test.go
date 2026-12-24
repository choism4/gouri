// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// TestWindowEffectsGetTheHandle: set_effects gives the handle of the runtime and the effects to the system, on the
// main thread, and nothing for a window without a handle. The application gets no error, as upstream.
func TestWindowEffectsGetTheHandle(t *testing.T) {
	_, win, disp, _, _ := newTestWindowEnv(t, "main")
	before := applyWindowEffects
	t.Cleanup(func() { applyWindowEffects = before })
	type call struct {
		handle  any
		effects *tauriutils.WindowEffectsConfig
	}
	var calls []call
	applyWindowEffects = func(handle any, effects *tauriutils.WindowEffectsConfig) error {
		calls = append(calls, call{handle, effects})
		return errors.New("refused")
	}
	disp.handle = uintptr(7)
	if err := win.SetEffects(&tauriutils.WindowEffectsConfig{Effects: []tauriutils.WindowEffect{tauriutils.WindowEffectMica}}); err != nil {
		t.Error(err)
	}
	if err := win.SetEffects(nil); err != nil {
		t.Error(err)
	}
	if len(calls) != 2 || calls[0].handle != uintptr(7) || calls[0].effects.Effects[0] != tauriutils.WindowEffectMica || calls[1].effects != nil {
		t.Fatalf("%+v", calls)
	}
	calls = nil
	disp.dropMain = true // as after the end of the loop: the task never runs
	_ = win.SetEffects(nil)
	if len(calls) != 0 {
		t.Error("effects outside of the main thread")
	}
	disp.dropMain = false
	disp.err = errors.New("closed")
	_ = win.SetEffects(nil)
	if len(calls) != 0 {
		t.Error("effects for a window without a handle")
	}
}
