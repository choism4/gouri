package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"time"
)

// foreignColor is a pixel of the image that another program copies, 4 by 2 and without transparency.
func foreignColor(x, y int) color.NRGBA {
	return color.NRGBA{R: uint8(60 * x), G: uint8(200 * y), B: uint8(255 - 50*x), A: 255}
}

func foreignPNG() ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	for i := range 8 {
		img.SetNRGBA(i%4, i/4, foreignColor(i%4, i/4))
	}
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), err
}

// clipboardFacts says what other programs find on the clipboard: each type with its length and a checksum. Two programs
// can compress the same image in different ways, so of a PNG it is the pixels that count.
func clipboardFacts(all map[string][]byte) map[string]any {
	facts := map[string]any{}
	for name, b := range all {
		what := "bytes"
		if img, err := png.Decode(bytes.NewReader(b)); err == nil {
			what = fmt.Sprintf("PNG %v %T", img.Bounds().Size(), img)
			var pixels []byte
			for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
				for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
					c := color.NRGBA64Model.Convert(img.At(x, y)).(color.NRGBA64)
					pixels = fmt.Append(pixels, c)
				}
			}
			b = pixels
		}
		facts[name] = fmt.Sprintf("%s, %d, %x", what, len(b), sha256.Sum256(b))[:len(what)+30]
	}
	return facts
}

func clipboardScenario(r *run) {
	// call uses the plugin and then looks at the clipboard from outside.
	step := func(name, method string, args map[string]any, before func() error) {
		r.step(name, func() error {
			if before != nil {
				if err := before(); err != nil {
					return err
				}
			}
			v, err := r.app.ask("main", method, args, 10*time.Second)
			if err != nil {
				return err
			}
			r.putFactMap("clipboard", r.app.tidy(v))
			all, err := readClipboard()
			if err != nil {
				return err
			}
			r.putFactMap("system", clipboardFacts(all))
			return nil
		})
	}
	call := func(name, cmd string, args map[string]any) {
		step(name, "invokeRaw", map[string]any{"cmd": "plugin:clipboard-manager|" + cmd, "args": args}, nil)
	}
	var pixels []int
	for i := range 5 * 3 {
		pixels = append(pixels, 17*i, 255-16*i, 5*i, 85*(i%4))
	}
	r.activate()
	call("write-text", "write_text", map[string]any{"text": `한국어 😀 "text"`})
	call("read-text", "read_text", nil)
	step("read-image-of-text", "clipboardImage", nil, nil)
	call("write-html", "write_html", map[string]any{"html": "<b>bold</b> 한국어", "altText": "bold"})
	call("read-text-of-html", "read_text", nil)
	call("write-html-alone", "write_html", map[string]any{"html": "<b>bold</b>"})
	call("read-text-of-html-alone", "read_text", nil)
	call("write-secret", "write_secret", map[string]any{"text": "a secret"})
	call("write-image", "write_image", map[string]any{"image": map[string]any{"rgba": pixels, "width": 5, "height": 3}})
	step("read-image", "clipboardImage", nil, nil)
	call("read-text-of-image", "read_text", nil)
	call("write-image-refused", "write_image", map[string]any{"image": map[string]any{"rgba": "red", "width": 5, "height": 3}})
	call("write-text-without-text", "write_text", nil)
	step("text-of-another-program", "invokeRaw", map[string]any{"cmd": "plugin:clipboard-manager|read_text"},
		func() error { return setClipboard("from another program") })
	step("image-of-another-program", "clipboardImage", nil, setClipboardImage)
	call("clear", "clear", nil)
	call("read-text-of-nothing", "read_text", nil)
}
