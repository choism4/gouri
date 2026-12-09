//go:build windows

package plugin

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
)

// writeImage puts "PNG" and CF_DIBV5 on the real clipboard, readImage reads
// them back, a bitmap another program put up as a plain CF_DIB is read
// through the CF_DIBV5 Windows synthesizes, and text is not an image.
func TestWindowsClipboardImageRoundTrip(t *testing.T) {
	guitest.Require(t)
	b := &windowsClipboardBackend{}
	ctx := context.Background()
	want := &Image{RGBA: []byte{255, 0, 0, 255, 0, 255, 0, 128, 0, 0, 255, 0, 9, 8, 7, 6}, Width: 2, Height: 2}
	if err := b.WriteImage(ctx, want); err != nil {
		t.Fatalf("WriteImage: %v", err)
	}
	pngFmt, err := pngClipboardFormat()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []uintptr{pngFmt, cfDIBV5} {
		if avl, _, _ := procIsClipboardFormatAvl.Call(f); avl == 0 {
			t.Fatalf("format %d missing after WriteImage", f)
		}
	}
	got, err := b.ReadImage(ctx)
	if err != nil {
		t.Fatalf("ReadImage: %v", err)
	}
	if got.Width != 2 || got.Height != 2 || !bytes.Equal(got.RGBA, want.RGBA) {
		t.Fatalf("ReadImage = %v, want %v", got.RGBA, want.RGBA)
	}

	// A 1x1 24-bit CF_DIB (BITMAPINFOHEADER), as older programs copy.
	dib := make([]byte, 40+4)
	binary.LittleEndian.PutUint32(dib[0:], 40)
	binary.LittleEndian.PutUint32(dib[4:], 1)
	binary.LittleEndian.PutUint32(dib[8:], 1)
	binary.LittleEndian.PutUint16(dib[12:], 1)
	binary.LittleEndian.PutUint16(dib[14:], 24)
	copy(dib[40:], []byte{30, 20, 10, 0}) // BGR + row padding
	if err := openWinClipboardWithRetry(); err != nil {
		t.Fatal(err)
	}
	_, _, _ = procEmptyClipboard.Call()
	setErr := winSetClipboardBytes(8 /* CF_DIB */, dib)
	_, _, _ = procCloseClipboard.Call()
	if setErr != nil {
		t.Fatal(setErr)
	}
	got, err = b.ReadImage(ctx)
	if err != nil {
		t.Fatalf("ReadImage of a CF_DIB: %v", err)
	}
	if !bytes.Equal(got.RGBA, []byte{10, 20, 30, 255}) {
		t.Fatalf("CF_DIB pixel = %v", got.RGBA)
	}

	if err := b.WriteText(ctx, "not an image"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ReadImage(ctx); err == nil || !strings.Contains(err.Error(), ClipboardContentNotAvailableMessage) {
		t.Fatalf("ReadImage of text = %v, want %q", err, ClipboardContentNotAvailableMessage)
	}
}
