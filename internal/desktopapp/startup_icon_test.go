//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"bytes"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

func TestStartupWindowIcon(t *testing.T) {
	ctx := &tauri.Context{DefaultIcon: &rt.Icon{Width: 1, Height: 1, RGBA: []byte{0, 0, 0, 255}}}
	s := Startup{}
	old := ctx.DefaultIcon
	s.applyWindowIcon(ctx)
	if ctx.DefaultIcon != old {
		t.Fatal("lost bundled icon")
	}
	pixels := []byte{1, 2, 3, 127}
	icon := image.New(pixels, 1, 1)
	s.SetDefaultWindowIcon(&icon)
	pixels[0] = 9
	for i := 0; i < 2; i++ {
		s.applyWindowIcon(ctx)
		if ctx.DefaultIcon == nil || !bytes.Equal(ctx.DefaultIcon.RGBA, []byte{1, 2, 3, 127}) {
			t.Fatal("shared icon buffer")
		}
		ctx.DefaultIcon.RGBA[1] = 8
	}
	s.SetDefaultWindowIcon(nil)
	s.applyWindowIcon(ctx)
	if ctx.DefaultIcon != nil {
		t.Fatal("clearing context icon restored the bundled icon")
	}
}
