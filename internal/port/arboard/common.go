// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Copyright 2022 The Arboard contributors
//
// The project to which this file belongs is licensed under either of
// the Apache 2.0 or the MIT license at the licensee's choice. The terms
// and conditions of the chosen license apply to this file.
//
// Translated from arboard 3.7.0, src/lib.rs, src/common.rs and encode_as_png of src/platform/linux/mod.rs.

// Package arboard is a translation of arboard 3.7.0, the clipboard library of tauri-plugin-clipboard-manager. It has
// what the plugin uses: text, HTML, images and secrets on the ordinary clipboard. Lists of files, reading HTML and the
// other selections of X11 are not here.
package arboard

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/tauri/image"
)

// Error is arboard::Error. A page gets its text.
type Error struct{ text string }

func (e *Error) Error() string { return e.text }

var (
	// ErrContentNotAvailable says that the clipboard is empty or has something else.
	ErrContentNotAvailable = &Error{"The clipboard contents were not available in the requested format or the clipboard is empty."}
	// ErrClipboardNotSupported says that this session has no clipboard.
	ErrClipboardNotSupported = &Error{"The selected clipboard is not supported with the current system configuration."}
	// ErrClipboardOccupied says that another program keeps the clipboard open.
	ErrClipboardOccupied = &Error{"The native clipboard is not accessible due to being held by another party."}
	// ErrConversionFailure says that the content is not valid text, or not an image that can be read.
	ErrConversionFailure = &Error{"The image or the text that was about the be transferred to/from the clipboard could not be converted to the appropriate format."}
)

func unknown(description string) error {
	return &Error{"Unknown error while interacting with the clipboard: " + description}
}

// ImageData is arboard::ImageData: rows from the top, four bytes for each pixel, alpha not multiplied into the colours.
type ImageData struct {
	Width, Height int
	Bytes         []byte
}

// valid stands for the assertions of the libraries that encode the image.
func (i ImageData) valid() bool {
	return i.Width > 0 && i.Height > 0 && i.Width <= 1<<31-1 && i.Height <= 1<<31-1 && len(i.Bytes)/4/i.Width == i.Height && len(i.Bytes)%(4*i.Width) == 0
}

func fromImage(img image.Image, err error) (ImageData, error) {
	if err != nil {
		return ImageData{}, ErrConversionFailure
	}
	return ImageData{int(img.Width()), int(img.Height()), img.RGBA()}, nil
}

func validText(b []byte) (string, error) {
	if !utf8.Valid(b) {
		return "", ErrConversionFailure
	}
	return string(b), nil
}

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

func decodePNG(data []byte) (ImageData, error) {
	if !bytes.HasPrefix(data, pngSignature) {
		return ImageData{}, ErrConversionFailure
	}
	return fromImage(image.FromBytes(data))
}

// encodePNG is encode_as_png. The PNG has always four channels, also if the image has no transparent pixel, for which
// image/png would leave the alpha channel out.
func encodePNG(img ImageData) ([]byte, error) {
	if !img.valid() {
		return nil, ErrConversionFailure
	}
	var data bytes.Buffer
	z, err := zlib.NewWriterLevel(&data, zlib.BestSpeed)
	if err != nil {
		return nil, ErrConversionFailure
	}
	stride := 4 * img.Width
	row := make([]byte, 1+stride)
	row[0] = 1 // Each byte is the difference to the pixel before it.
	for y := range img.Height {
		src := img.Bytes[y*stride:][:stride]
		copy(row[1:5], src)
		for i := 4; i < stride; i++ {
			row[1+i] = src[i] - src[i-4]
		}
		if _, err := z.Write(row); err != nil {
			return nil, ErrConversionFailure
		}
	}
	if err := z.Close(); err != nil {
		return nil, ErrConversionFailure
	}
	return img.wrapPNG(data.Bytes()), nil
}

// wrapPNG writes the signature, header, compressed rows and checksums.
func (img ImageData) wrapPNG(idat []byte) []byte {
	out := bytes.NewBuffer(make([]byte, 0, len(idat)+57))
	chunk := func(kind string, data []byte) {
		head := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
		out.Write(append(head, kind...))
		out.Write(data)
		sum := crc32.Update(crc32.ChecksumIEEE([]byte(kind)), crc32.IEEETable, data)
		out.Write(binary.BigEndian.AppendUint32(nil, sum))
	}
	out.Write(pngSignature)
	head := binary.BigEndian.AppendUint32(nil, uint32(img.Width))
	head = binary.BigEndian.AppendUint32(head, uint32(img.Height))
	chunk("IHDR", append(head, 8, 6, 0, 0, 0)) // 8 bits, RGBA

	chunk("IDAT", idat)
	chunk("IEND", nil)
	return out.Bytes()
}
