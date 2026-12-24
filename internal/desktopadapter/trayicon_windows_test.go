// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import "testing"

// The icon that Windows has for an application has pixels that can be seen and ones that cannot.
func TestStockTrayImage(t *testing.T) {
	img, err := stockTrayImage()
	if err != nil {
		t.Fatal(err)
	}
	seen, clear := 0, 0
	for i := 3; i < len(img.RGBA()); i += 4 {
		if img.RGBA()[i] == 0 {
			clear++
		} else {
			seen++
		}
	}
	if img.Width() < 16 || img.Width() != img.Height() || len(img.RGBA()) != int(img.Width()*img.Height()*4) || seen == 0 || clear == 0 {
		t.Errorf("%dx%d, %d bytes, %d seen, %d clear", img.Width(), img.Height(), len(img.RGBA()), seen, clear)
	}
}
