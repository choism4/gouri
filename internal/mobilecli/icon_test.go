// SPDX-License-Identifier: Apache-2.0 OR MIT

package mobilecli

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunIconHelpAndPNG(t *testing.T) {
	root := t.TempDir()
	var out bytes.Buffer
	if err := RunIcon([]string{"--help"}, root, &out); err != nil || !strings.Contains(out.String(), "gouri icon") {
		t.Fatalf("help mismatch: %q %v", out.String(), err)
	}
	src := filepath.Join(root, "app-icon.png")
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 100, G: 150, B: 200, A: 255})
		}
	}
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := RunIcon([]string{"--png", "16,32", "-o", "custom"}, root, &out); err != nil {
		t.Fatalf("RunIcon: %v", err)
	}
	for _, name := range []string{"16x16.png", "32x32.png"} {
		if _, err := os.Stat(filepath.Join(root, "custom", name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
}
