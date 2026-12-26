// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-fs 2.7.1, src/file_path.rs.

package tauripluginfs

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/url"
)

var errInvalidPathURL = errors.New("URL is not a valid path")

// safeFilePath is SafeFilePath: a URL, or a path without "..".
type safeFilePath struct {
	url  *url.URL
	path string
}

func parseSafeFilePath(s string) (safeFilePath, error) {
	// Schemes of one letter are drives of Windows. A URL that cannot be a base (no / after the scheme) is a relative path
	// such as notes:2024.txt.
	if u, err := url.Parse(s); err == nil && len(u.Scheme()) != 1 && !u.CannotBeABase() {
		return safeFilePath{url: u}, nil
	}
	p, err := path.NewSafePathBuf(s)
	if err != nil {
		return safeFilePath{}, fmt.Errorf("Unsafe PathBuf: %w", err)
	}
	return safeFilePath{path: p.String()}, nil
}

func (p safeFilePath) intoPath() (string, error) {
	if p.url == nil {
		return p.path, nil
	}
	if file, ok := p.url.ToFilePath(); ok {
		return file, nil
	}
	return "", errInvalidPathURL
}

func (p *safeFilePath) UnmarshalJSON(data []byte) (err error) {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	s, ok := v.(string)
	if !ok {
		return ipc.InvalidType(v, "a string representing an file URL or a path")
	}
	if *p, err = parseSafeFilePath(s); err != nil {
		return fmt.Errorf("invalid value: string %s, expected %w", strconv.Quote(s), err)
	}
	return nil
}
