// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Copyright 2022 The Arboard contributors
//
// Translated from arboard 3.7.0, src/platform/windows.rs, mod image_data.

package arboard

import (
	"slices"

	"github.com/choism4/gouri/internal/port/tauri/image"
)

const dibV5Size = 124

// encodeDIBV5 makes the content of CF_DIBV5: a BITMAPV5HEADER and the pixels, the lowest row first. A negative height
// would say that the highest row is first, but Word and WordPad cannot paste such an image.
func encodeDIBV5(img ImageData) []byte {
	const (
		bitfields = 3
		sRGB      = 0x73524742
		gmImages  = 4 // LCS_GM_IMAGES
	)
	stride := 4 * img.Width
	b := make([]byte, dibV5Size+len(img.Bytes))
	for at, v := range map[int]uint32{
		0: dibV5Size, 4: uint32(img.Width), 8: uint32(img.Height), 12: 1 | 32<<16, 16: bitfields, 20: uint32(len(img.Bytes)),
		40: 0x00ff0000, 44: 0x0000ff00, 48: 0x000000ff, 52: 0xff000000, 56: sRGB, 108: gmImages,
	} {
		le.PutUint32(b[at:], v)
	}
	for y := range img.Height {
		from, to := img.Bytes[y*stride:][:stride], b[dibV5Size+(img.Height-1-y)*stride:][:stride]
		for x := 0; x < stride; x += 4 {
			to[x], to[x+1], to[x+2], to[x+3] = from[x+2], from[x+1], from[x], from[x+3]
		}
	}
	return b
}

// decodeDIBV5 is read_cf_dibv5.
func decodeDIBV5(data []byte) (ImageData, error) {
	if len(data) < dibV5Size {
		return ImageData{}, unknown("When reading the DIBV5 data, it contained fewer bytes than the BITMAPV5HEADER size. This is invalid.")
	}
	// Without bit fields, "the high byte in each DWORD is not used". Chrome, and the programs that are made with it, send
	// such headers with the transparency in that byte all the same, and with a mask for it.
	u32 := func(at int) uint32 { return le.Uint32(data[at:]) }
	if le.Uint16(data[14:]) == 32 && u32(16) == 0 && u32(52) == 0xff000000 {
		// Such a header has no masks behind it, but the decoder skips the place of three.
		data = slices.Concat(data[:dibV5Size], make([]byte, 12), data[dibV5Size:])
		le.PutUint32(data[16:], 3)
		if u32(40) == 0 && u32(44) == 0 && u32(48) == 0 {
			le.PutUint32(data[40:], 0xff0000)
			le.PutUint32(data[44:], 0xff00)
			le.PutUint32(data[48:], 0xff)
		}
	}
	return fromImage(image.FromDIB(data))
}
