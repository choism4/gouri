package main

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestTheCandidateWindowIsFound(t *testing.T) {
	fill := func(img *image.Gray, r image.Rectangle, y uint8) {
		draw.Draw(img, r, image.NewUniform(color.Gray{Y: y}), image.Point{}, draw.Src)
	}
	window, field := image.Rect(100, 50, 700, 500), image.Rect(110, 200, 380, 230)
	screen := func(changes ...image.Rectangle) *image.Gray {
		img := image.NewGray(image.Rect(0, 0, 800, 600))
		fill(img, img.Bounds(), 200)
		for _, r := range changes {
			fill(img, r, 90)
		}
		return img
	}
	text, clock := image.Rect(112, 202, 140, 228), image.Rect(720, 560, 790, 600)
	for name, c := range map[string]struct {
		now  image.Image
		want image.Rectangle
	}{
		"nothing":                {screen(), image.Rectangle{}},
		"text and a clock":       {screen(text, clock), image.Rectangle{}},
		"a small mark":           {screen(image.Rect(300, 300, 320, 380)), image.Rectangle{}},
		"a window":               {screen(text, image.Rect(120, 240, 280, 420)), image.Rect(120, 240, 280, 420)},
		"reaching out of it":     {screen(image.Rect(600, 240, 780, 420)), image.Rect(600, 240, 700, 420)},
		"a barely visible shade": {func() image.Image { i := screen(); fill(i, image.Rect(200, 300, 400, 400), 190); return i }(), image.Rectangle{}},
	} {
		if got := covering(screen(), c.now, window, field); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestAViewIsKnownByItsColour(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for want, c := range map[string]color.NRGBA{
		"above": {0x20, 0x60, 0xe0, 255}, "through": {0xd0, 0x8a, 0x35, 255}, // through another colour profile
		"below": {0x20, 0xa0, 0x40, 255}, "beside": {0xa0, 0x30, 0xc0, 255}, "other #fff": {0xfa, 0xfa, 0xfa, 255}, "other #fdd": {0xff, 0xdd, 0xdd, 255},
	} {
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		if got := viewColor(img, point{10, 10}, 2); got != want {
			t.Errorf("%v is %q, want %q", c, got, want)
		}
	}
	if got := viewColor(img, point{30, 10}, 2); got != "outside the screen" {
		t.Errorf("a point beside the screen is %q", got)
	}
}

// TestAFailedStartPutsTheSetupBack covers both ways to fail before a run exists.
func TestAFailedStartPutsTheSetupBack(t *testing.T) {
	for _, failing := range []bool{true, false} {
		var restored int
		s := scenario{name: "x", setup: func(_ *hands, u *undo) error {
			u.push("the input method", func() error { restored++; return nil })
			if failing {
				return constraint{"no input method"}
			}
			return nil
		}, blocked: func(*run) error { t.Error("asked without an app"); return nil }}
		in := &hands{Injector: &fakeHands{}}
		err := checkBlocked(options{tauri: "/nonexistent/app", scratch: t.TempDir()}, in, s)
		if errors.As(err, new(constraint)) != failing || err == nil {
			t.Errorf("setup fails %t: %v", failing, err)
		}
		if restored != 1 {
			t.Errorf("setup fails %t: put back %d times", failing, restored)
		}
	}
}

// TestKoreanIsNeverTakenForGranted: a machine without the input method must
// block every scenario that needs it.
func TestKoreanIsNeverTakenForGranted(t *testing.T) {
	n := 0
	onEveryOS(func(string) {
		for _, s := range imeScenarios() {
			n++
			if s.setup == nil || s.blocked == nil {
				t.Errorf("%s does not ask whether the machine can type Korean", s.name)
			}
		}
	})
	if n != 8 {
		t.Errorf("%d scenarios, want 4 on each system", n)
	}
}
