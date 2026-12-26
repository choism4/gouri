package arboard

import (
	"os"
	"testing"
)

func TestWindowsClipboard(t *testing.T) {
	if os.Getenv("GOURI_GUI_TESTS") != "1" {
		t.Skip("GOURI_GUI_TESTS=1 is not set; the test changes the clipboard")
	}
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	text := func(want string) {
		t.Helper()
		if got, err := c.Text(); err != nil || got != want {
			t.Errorf("%q, %v, want %q", got, err, want)
		}
	}
	has := func(name string) (b []byte) {
		t.Helper()
		format, err := register(name)
		do(err)
		do(with(func() (err error) {
			if available(format) {
				b, err = data(format)
			}
			return err
		}))
		return b
	}
	const secret = "ExcludeClipboardContentFromMonitorProcessing"
	do(c.Clear())
	if s, err := c.Text(); err != ErrContentNotAvailable {
		t.Error(s, err)
	}
	if _, err := c.Image(); err != ErrContentNotAvailable {
		t.Error(err)
	}
	for _, want := range []string{"한국어 😀\r\nline", ""} {
		do(c.SetText(want))
		text(want)
	}
	do(c.SetText("until\x00here"))
	text("until")
	if has(secret) != nil {
		t.Error("ordinary text has the mark of a secret")
	}
	do(c.SetSecret("s3"))
	text("s3")
	if len(has(secret)) < 4 {
		t.Error("the secret has no mark")
	}
	alt := "é"
	do(c.SetHTML("<b>é</b>", &alt))
	text(alt)
	if got, want := string(has("HTML Format")), wrapHTML("<b>é</b>"); len(got) < len(want) || got[:len(want)] != want {
		t.Errorf("%q", got)
	}
	do(c.SetHTML("<b>é</b>", nil))
	text("")

	want := sample(37, 23)
	do(c.SetImage(want))
	got, err := c.Image()
	same3(t, got, want, err)
	if s, err := c.Text(); err != ErrContentNotAvailable {
		t.Error(s, err)
	}
	if len(has("PNG")) == 0 {
		t.Error("no PNG")
	}
	// Only the bitmap, as most programs of Windows give it.
	do(with(func() error {
		do(empty())
		return put(cfDIBV5, encodeDIBV5(want))
	}))
	got, err = c.Image()
	same3(t, got, want, err)
	// An old kind of bitmap, of which Windows makes a CF_DIBV5.
	const cfDIB = 8
	dib := make([]byte, 40+4*6)
	for at, v := range map[int]uint32{0: 40, 4: 3, 8: 2, 12: 1 | 32<<16} {
		le.PutUint32(dib[at:], v)
	}
	for i := range 6 {
		copy(dib[40+4*i:], []byte{byte(3 * i), byte(3*i + 1), byte(3*i + 2), 0})
	}
	do(with(func() error {
		do(empty())
		return put(cfDIB, dib)
	}))
	got, err = c.Image()
	same3(t, got, ImageData{3, 2, []byte{
		11, 10, 9, 255, 14, 13, 12, 255, 17, 16, 15, 255,
		2, 1, 0, 255, 5, 4, 3, 255, 8, 7, 6, 255,
	}}, err)
	do(c.Clear())
}
