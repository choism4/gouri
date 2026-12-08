//go:build gate4

package gate4

import (
	"reflect"
	"strings"
	"testing"
)

// TestImageModuleRoundTrip drives @tauri-apps/api/image through the real
// webview transport: Image.new's Uint8Array (nested in the invoke args) must
// reach plugin:image|new as bytes, rgba() must come back as an ArrayBuffer,
// fromBytes must decode a PNG sent as an ArrayBuffer, and Resource.close
// (plugin:resources|close) must drop the image.
func TestImageModuleRoundTrip(t *testing.T) {
	a := LaunchWithoutInput(t)
	var out struct {
		RID  uint32 `json:"rid"`
		RGBA []int  `json:"rgba"`
		Size struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"size"`
		PNGRGBA    []int  `json:"pngRgba"`
		AfterClose string `json:"afterClose"`
		Error      string `json:"error"`
	}
	a.Page("main", "imageRoundTrip", nil, &out)
	if out.Error != "" {
		t.Fatalf("image round trip rejected: %s", out.Error)
	}
	if want := []int{1, 2, 3, 4, 5, 6, 7, 8}; !reflect.DeepEqual(out.RGBA, want) {
		t.Fatalf("Image.new rgba() = %v, want %v", out.RGBA, want)
	}
	if out.Size.Width != 2 || out.Size.Height != 1 {
		t.Fatalf("size() = %+v, want 2x1", out.Size)
	}
	if want := []int{10, 20, 30, 40}; !reflect.DeepEqual(out.PNGRGBA, want) {
		t.Fatalf("Image.fromBytes(png) rgba() = %v, want %v", out.PNGRGBA, want)
	}
	if !strings.Contains(out.AfterClose, "is invalid") {
		t.Fatalf("size() after close = %q, want a bad resource id error", out.AfterClose)
	}
	a.AssertAlive()
}
