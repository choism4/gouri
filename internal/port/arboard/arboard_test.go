package arboard

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// sample is an image without any symmetry, with clear, half clear and opaque pixels.
func sample(width, height int) ImageData {
	b := make([]byte, 0, 4*width*height)
	for i := range width * height {
		b = append(b, byte(7*i), byte(13*i+5), byte(255-3*i), byte(85*(i%4)))
	}
	return ImageData{width, height, b}
}

func same3(t *testing.T, got, want ImageData, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if got.Width != want.Width || got.Height != want.Height || !bytes.Equal(got.Bytes, want.Bytes) {
		t.Errorf("%dx%d % x, want %dx%d % x", got.Width, got.Height, got.Bytes[:min(64, len(got.Bytes))], want.Width, want.Height, want.Bytes[:min(64, len(want.Bytes))])
	}
}

func TestPNG(t *testing.T) {
	want := sample(5, 3)
	b, err := encodePNG(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodePNG(b)
	same3(t, got, want, err)
	// image/png reads the same.
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if c := color.NRGBAModel.Convert(img.At(4, 2)).(color.NRGBA); c != (color.NRGBA{98, 187, 213, 170}) {
		t.Error(c)
	}
	// Four channels, also without a transparent pixel.
	b, err = encodePNG(ImageData{1, 1, []byte{1, 2, 3, 255}})
	if err != nil || b[25] != 6 {
		t.Error(b, err)
	}
	for _, bad := range []ImageData{{}, {0, 1, nil}, {1, 0, nil}, {2, 2, make([]byte, 15)}, {1, 1, make([]byte, 8)}, {-1, -1, make([]byte, 4)}} {
		if _, err := encodePNG(bad); err != ErrConversionFailure {
			t.Error(bad, err)
		}
	}
	for _, bad := range [][]byte{nil, []byte("GIF89a"), b[:40]} {
		if _, err := decodePNG(bad); err != ErrConversionFailure {
			t.Error(err)
		}
	}
}

// SHA-256 of the actual Image.rgba() buffers returned by the Rust plugin
// 2.0.1 with image 0.25.10, png 0.18.1, and fdeflate 0.3.7. These compare
// compression, filter decisions and stored block boundaries as well as pixels.
func TestClipboardResourcePNG(t *testing.T) {
	for _, tc := range []struct {
		w, h            int
		pattern, digest string
	}{
		{1, 1, "noise", "a4619d19ff024a1fc60ca602827282e0656f17eb92b6853622e8159cf3569897"},
		{31, 9, "flat", "1deefe09d520ec467b08749d5896a136b260102e8ae0b4f950b0209016cf4916"},
		{513, 10, "alpha", "e2770bb57dae6a5f698b4efde25a0ad24b1fc63d44ade74c15e3fcf12109256a"},
		{128, 130, "noise", "7ac35f020aa76ba40b4f1cd79c3b48aa4abf3572ed6e6e2157be5830fff95976"},
		{64, 255, "zero", "27a3d02cc7378b4b4b33b15b75224aa0e1adf059edc79d58708001fac98dbd83"},
	} {
		img := ImageData{tc.w, tc.h, make([]byte, tc.w*tc.h*4)}
		var seed uint32 = 1133
		for i := range img.Bytes {
			switch tc.pattern {
			case "noise":
				seed = seed*1664525 + 1013904223
				img.Bytes[i] = byte(seed >> 24)
			case "flat":
				img.Bytes[i] = [4]byte{7, 230, 142, 255}[i%4]
			case "alpha":
				if i%4 == 3 {
					img.Bytes[i] = byte(i)
				}
			}
		}
		raw, err := img.ResourcePNG()
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(raw)
		if hex.EncodeToString(digest[:]) != tc.digest {
			t.Errorf("%dx%d %s: %x", tc.w, tc.h, tc.pattern, digest)
		}
		got, err := decodePNG(raw)
		same3(t, got, img, err)
	}
	if _, err := (ImageData{}).ResourcePNG(); err != ErrConversionFailure {
		t.Errorf("empty image: %v", err)
	}
}

func TestPNGKeepsAll16Bits(t *testing.T) {
	img := image.NewNRGBA64(image.Rect(0, 0, 1, 1))
	img.SetNRGBA64(0, 0, color.NRGBA64{0x8000, 0x7f7f, 0x00ff, 0xffff})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	got, err := decodePNG(b.Bytes())
	same3(t, got, ImageData{1, 1, []byte{0x80, 0x7f, 0x01, 0xff}}, err)
}

// The images of the tests of arboard: a part of
// https://commons.wikimedia.org/wiki/File:PNG_transparency_demonstration_1.png as two browsers put it on the clipboard.
const (
	firefoxDIB = "7c000000050000000500000001001800000000005000000000000000000000000000000000000000ff00000000ff00000000ff00000000ff" +
		"4247527300000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000" +
		"000000000000000000000000242f902a446e304a42344a313950370024358a2d4f6234523a3854343e5b3a00254081305858365a363c6037" +
		"42683e00284b7832604a3763333e6a3944713e002a596b32683c396c31407238477b4100"
	firefoxRGBA = "6b592aff3c6832ff316c39ff387240ff417b47ff784b28ff4a6032ff336337ff396a3eff3e7144ff814025ff585830ff365a36ff37603cff" +
		"3e6842ff8a3524ff624f2dff3a5234ff345438ff3a5b3eff902f24ff6e442aff424a30ff314a34ff375039ff"
	chromeDIB = "7c000000050000000500000001002000000000000000000000000000000000000000000000000000000000000000000000000000000000ff" +
		"206e695700000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000004000000" +
		"000000000000000000000000202691c026416f9e2e49446b3249325c374f37641f2e8bbe294c649831513c6e3553356c3c5b3c76203b83bb" +
		"2c56599633593879395f397f3f673f8b23477aba2e5f4c96346336883b693b924171419c25566db82e673f9b346b35983c723ca2447b44ae"
	chromeRGBA = "6d5625b83f672e9b356b34983c723ca2447b44ae7a4723ba4c5f2e96366334883b693b924171419c833b20bb59562c9638593379395f397f" +
		"3f673f8b8b2e1fbe644c29983c51316e3553356c3c5b3c76912620c06f41269e44492e6b3249325c374f3764"
)

func TestDIBV5(t *testing.T) {
	for name, c := range map[string][2]string{"Firefox": {firefoxDIB, firefoxRGBA}, "Chrome": {chromeDIB, chromeRGBA}} {
		t.Run(name, func(t *testing.T) {
			raw := unhex(t, c[0])
			before := bytes.Clone(raw)
			got, err := decodeDIBV5(raw)
			same3(t, got, ImageData{5, 5, unhex(t, c[1])}, err)
			if !bytes.Equal(raw, before) {
				t.Error("the data has changed")
			}
		})
	}
	want := sample(5, 3)
	b := encodeDIBV5(want)
	got, err := decodeDIBV5(b)
	same3(t, got, want, err)
	// The masks once more after the header, as Windows does it.
	b = append(append(bytes.Clone(b[:dibV5Size]), b[40:52]...), b[dibV5Size:]...)
	got, err = decodeDIBV5(b)
	same3(t, got, want, err)

	if _, err := decodeDIBV5(b[:100]); err == nil || !strings.Contains(err.Error(), "fewer bytes than the BITMAPV5HEADER") {
		t.Error(err)
	}
	if _, err := decodeDIBV5(b[:150]); err != ErrConversionFailure {
		t.Error(err)
	}
}

func TestHTML(t *testing.T) {
	page := wrapHTML("<b>한국</b>")
	for name, want := range map[string]string{"StartHTML": "<html>", "StartFragment": "<b>한국</b>\r\n<!--End"} {
		_, rest, _ := strings.Cut(page, name+":")
		at := 0
		for _, d := range rest[:10] {
			at = 10*at + int(d-'0')
		}
		if !strings.HasPrefix(page[at:], want) {
			t.Errorf("%s is %d: %q", name, at, page[at:])
		}
	}
	if !strings.HasSuffix(page, "</html>") || !strings.Contains(page, "EndHTML:0000000207") && len(page) == 207 {
		t.Error(len(page), page)
	}
	if appleHTML("x") != `<html><head><meta http-equiv="content-type" content="text/html; charset=utf-8"></head><body>x</body></html>` {
		t.Error(appleHTML("x"))
	}
}

func TestErrors(t *testing.T) {
	if e := unknown("why"); e.Error() != "Unknown error while interacting with the clipboard: why" || errors.Is(e, ErrClipboardOccupied) {
		t.Error(e)
	}
}
