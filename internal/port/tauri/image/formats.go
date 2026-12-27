// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Format detection follows image 0.25.10, src/io/free_functions.rs.

package image

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// The image crate distinguishes a known format without a decoder from data
// with no recognized signature. Paths and IPC byte arrays use the same check.
func formatOf(data []byte) string {
	switch {
	case bytes.HasPrefix(data, pngMagic):
		return "Png"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "WebP"
	case len(data) >= 12 && data[0] == 0 && data[1] == 0 && string(data[4:12]) == "ftypavif":
		return "Avif"
	case len(data) >= 2 && data[0] == 'P' && data[1] >= '1' && data[1] <= '7':
		return "Pnm"
	}
	for _, t := range [...]struct{ magic, format string }{
		{"\xff\xd8\xff", "Jpeg"}, {"GIF87a", "Gif"}, {"GIF89a", "Gif"},
		{"MM\x00*", "Tiff"}, {"II*\x00", "Tiff"}, {"DDS ", "Dds"},
		{"BM", "Bmp"}, {"\x00\x00\x01\x00", "Ico"}, {"#?RADIANCE", "Hdr"},
		{"\x76\x2f\x31\x01", "OpenExr"}, {"qoif", "Qoi"}, {"farbfeld", "Farbfeld"},
	} {
		if bytes.HasPrefix(data, []byte(t.magic)) {
			return t.format
		}
	}
	return ""
}

func (d Decoder) decode(data []byte) (Image, error) {
	format := formatOf(data)
	switch format {
	case "":
		return Image{}, errors.New("failed to process image: The image format could not be determined")
	case "Png":
		return decodePNG(data)
	case "Ico":
		if d == AllFormats {
			if len(data) < 6 {
				return Image{}, errIncompleteImage
			}
			return decodeICO(data)
		}
	case "Bmp":
		if d == AllFormats {
			return decodeBMP(data)
		}
	}
	return Image{}, fmt.Errorf("failed to process image: The image format %s is not supported", format)
}

var errIncompleteImage = errors.New("failed to process image: failed to fill whole buffer")

// The ICO feature pulls in the BMP decoder. The file header stores the
// absolute pixel offset, unlike clipboard DIBs and icon entries.
func decodeBMP(data []byte) (Image, error) {
	const fileHeader = 14
	if len(data) < fileHeader+4 {
		return Image{}, errIncompleteImage
	}
	pixels := uint64(binary.LittleEndian.Uint32(data[10:14]))
	if pixels < fileHeader || pixels > uint64(len(data)) {
		return Image{}, errIncompleteImage
	}
	d, err := readDIB(data[fileHeader:])
	if err != nil {
		return Image{}, err
	}
	if d.width > 0xffff || d.height > 0xffff || uint64(d.width)*uint64(d.height) > 512<<20/4 {
		return Image{}, errors.New("failed to process image: Memory limit exceeded")
	}
	if uint64(d.stride())*uint64(d.height) > uint64(len(data))-pixels {
		return Image{}, errIncompleteImage
	}
	rgba, err := d.rgba(data[pixels:], false)
	if err != nil {
		return Image{}, err
	}
	return NewOwned(rgba, uint32(d.width), uint32(d.height)), nil
}
