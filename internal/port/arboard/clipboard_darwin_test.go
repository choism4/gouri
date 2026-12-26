//go:build darwin && !ios

package arboard

import (
	"os"
	"path/filepath"
	"testing"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

// own is a pasteboard that nobody else has, so the test leaves the clipboard of the person alone.
func own(t *testing.T) *Clipboard {
	t.Helper()
	c, err := open(func(class pureobjc.ID) pureobjc.ID { return class.Send(objc.Sel("pasteboardWithUniqueName")) })
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() {
		objc.AutoreleasePool(func() { c.pasteboard.Send(objc.Sel("releaseGlobally")) })
		c.Close()
	})
	return c
}

func (c *Clipboard) typed(kind string) (s string, ok bool) {
	objc.AutoreleasePool(func() {
		if v := c.pasteboard.Send(objc.Sel("stringForType:"), objc.NSString(kind)); v != 0 {
			s, ok = objc.GoString(v), true
		}
	})
	return s, ok
}

func TestPasteboard(t *testing.T) {
	c := own(t)
	nothing := func(when string) {
		t.Helper()
		if s, err := c.Text(); err != ErrContentNotAvailable {
			t.Errorf("text %s: %q, %v", when, s, err)
		}
	}
	if err := c.Clear(); err != nil {
		t.Fatal(err)
	}
	nothing("of an empty clipboard")
	if _, err := c.Image(); err != ErrContentNotAvailable {
		t.Error(err)
	}
	for _, want := range []string{"한국어 😀\r\nline", "", "nul\x00nul"} {
		if err := c.SetText(want); err != nil {
			t.Fatal(err)
		}
		if got, err := c.Text(); err != nil || got != want {
			t.Errorf("%q, %v, want %q", got, err, want)
		}
	}
	if _, marked := c.typed(typeConcealed); marked {
		t.Error("ordinary text has the mark of a secret")
	}
	if err := c.SetSecret("s3"); err != nil {
		t.Fatal(err)
	}
	if got, err := c.Text(); err != nil || got != "s3" {
		t.Error(got, err)
	}
	if _, marked := c.typed(typeConcealed); !marked {
		t.Error("the secret has no mark")
	}
	alt := "é"
	if err := c.SetHTML("<b>é</b>", &alt); err != nil {
		t.Fatal(err)
	}
	if got, err := c.Text(); err != nil || got != alt {
		t.Error(got, err)
	}
	if got, _ := c.typed(typeHTML); got != appleHTML("<b>é</b>") {
		t.Error(got)
	}
	if err := c.SetHTML("<b>é</b>", nil); err != nil {
		t.Fatal(err)
	}
	nothing("beside HTML alone")
}

func TestPasteboardImage(t *testing.T) {
	c := own(t)
	want := sample(37, 23)
	if err := c.SetImage(want); err != nil {
		t.Fatal(err)
	}
	got, err := c.Image()
	same3(t, got, want, err)
	if _, err := c.Text(); err != ErrContentNotAvailable {
		t.Error(err)
	}
	if err := c.SetImage(ImageData{2, 2, make([]byte, 4)}); err != ErrConversionFailure {
		t.Error(err)
	}
	same3(t, func() ImageData { i, _ := c.Image(); return i }(), want, nil) // A bad image does not empty it.

	// A file that another program puts there as PNG: the system makes the TIFF.
	b, err := encodePNG(want)
	if err != nil {
		t.Fatal(err)
	}
	objc.AutoreleasePool(func() {
		c.clear()
		c.pasteboard.Send(objc.Sel("setData:forType:"), objc.NSData(b), objc.NSString("public.png"))
	})
	got, err = c.Image()
	if err != nil || got.Width != 37 || got.Height != 23 {
		t.Error(got.Width, got.Height, err)
	}
	if dir := os.Getenv("ARBOARD_TIFF_DIR"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, "png.rgba"), got.Bytes, 0o600)
	}
}

// Cocoa has no string for such text. The clipboard must not be empty after it.
func TestPasteboardInvalidText(t *testing.T) {
	c := own(t)
	bad := "caf\xe9"
	if err := c.SetText(bad); err != nil {
		t.Fatal(err)
	}
	if s, err := c.Text(); s != "caf\uFFFD" || err != nil {
		t.Errorf("%q %v", s, err)
	}
	if err := c.SetHTML(bad, &bad); err != nil {
		t.Fatal(err)
	}
	if s, err := c.Text(); s != "caf\uFFFD" || err != nil {
		t.Errorf("%q %v", s, err)
	}
}
