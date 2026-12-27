// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/image/plugin.rs.

package image

import "github.com/choism4/gouri/internal/port/tauri/resources"

// Size mirrors plugin::Size returned by `plugin:image|size`.
type Size struct {
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}

// NewCmd mirrors `plugin:image|new`.
func NewCmd(table *resources.ResourceTable, rgba []byte, width, height uint32) (resources.ResourceId, error) {
	img := NewOwned(rgba, width, height)
	return table.Add(&img), nil
}

// FromBytesCmd mirrors `plugin:image|from_bytes`.
func FromBytesCmd(table *resources.ResourceTable, data []byte) (resources.ResourceId, error) {
	return AllFormats.FromBytesCmd(table, data)
}

func (d Decoder) FromBytesCmd(table *resources.ResourceTable, data []byte) (resources.ResourceId, error) {
	img, err := d.FromBytes(data)
	if err != nil {
		return 0, err
	}
	return table.Add(&img), nil
}

// FromPathCmd mirrors `plugin:image|from_path`.
func FromPathCmd(table *resources.ResourceTable, p string) (resources.ResourceId, error) {
	return AllFormats.FromPathCmd(table, p)
}

func (d Decoder) FromPathCmd(table *resources.ResourceTable, p string) (resources.ResourceId, error) {
	img, err := d.FromPath(p)
	if err != nil {
		return 0, err
	}
	return table.Add(&img), nil
}

// RGBACmd mirrors `plugin:image|rgba`.
func RGBACmd(table *resources.ResourceTable, rid resources.ResourceId) ([]byte, error) {
	img, err := resources.Get[*Image](table, rid)
	if err != nil {
		return nil, err
	}
	cp := make([]byte, len(img.RGBA()))
	copy(cp, img.RGBA())
	return cp, nil
}

// SizeCmd mirrors `plugin:image|size`.
func SizeCmd(table *resources.ResourceTable, rid resources.ResourceId) (Size, error) {
	img, err := resources.Get[*Image](table, rid)
	if err != nil {
		return Size{}, err
	}
	return Size{Width: img.Width(), Height: img.Height()}, nil
}
