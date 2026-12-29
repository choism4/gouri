// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-fs 2.7.1, src/file_path.rs.

// Package filepath shares the plugin's path types between IPC and the native backend.
package filepath

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strconv"

	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/url"
)

// FilePath is an untagged Tauri file URL or native path. It does not
// imply that the current webview has permission to read the file.
type FilePath struct {
	local string
	uri   *url.URL
}

// Local wraps a native path without interpreting a colon as a URL scheme.
func Local(name string) FilePath { return FilePath{local: name} }

// Parse mirrors FilePath::from_str. One-letter schemes are drive letters.
func Parse(name string) FilePath {
	if u, err := url.Parse(name); err == nil && len(u.Scheme()) != 1 {
		return FilePath{uri: u}
	}
	return Local(name)
}

// AsPath returns only native paths.
func (p FilePath) AsPath() (string, bool) { return p.local, p.uri == nil }

// Scheme is empty for native paths.
func (p FilePath) Scheme() string {
	if p.uri == nil {
		return ""
	}
	return p.uri.Scheme()
}

// IntoPath also converts URLs that represent local paths.
func (p FilePath) IntoPath() (string, error) {
	if p.uri == nil {
		return p.local, nil
	}
	if name, ok := p.uri.ToFilePath(); ok {
		return name, nil
	}
	return "", errors.New("URL is not a valid path")
}

func (p FilePath) Simplified() FilePath {
	if p.uri == nil && runtime.GOOS == "windows" {
		p.local = rustpath.Windows.Simplified(p.local)
	}
	return p
}
func (p FilePath) String() string {
	if p.uri != nil {
		return p.uri.String()
	}
	return p.local
}
func (p FilePath) MarshalJSON() ([]byte, error) { return json.Marshal(p.String()) }
func (p *FilePath) UnmarshalJSON(b []byte) error {
	v, err := serdejson.Parse(b)
	if err != nil {
		return err
	}
	return p.UnmarshalTauriValue(ipc.JSONValue{Value: v})
}

const expecting = "a string representing an file URL or a path"

func (p *FilePath) UnmarshalTauriValue(v ipc.JSONValue) error {
	s, ok := v.Value.(string)
	if !ok {
		return ipc.InvalidType(v.Value, expecting)
	}
	*p = Parse(s)
	return nil
}

// SafeFilePath rejects a parent component in a native path. The URL
// variant is still subject to the plugin's separate permissions and scope.
type SafeFilePath struct{ file FilePath }

func ParseSafe(name string) (SafeFilePath, error) {
	p := Parse(name)
	// Only a base URL counts here. A name like notes:today is a native file.
	if p.uri != nil && !p.uri.CannotBeABase() {
		return SafeFilePath{file: p}, nil
	}
	local, err := path.NewSafePathBuf(name)
	if err != nil {
		return SafeFilePath{}, fmt.Errorf("Unsafe PathBuf: %w", err)
	}
	return SafeFilePath{file: Local(local.String())}, nil
}

func (p SafeFilePath) FilePath() FilePath        { return p.file }
func (p SafeFilePath) AsPath() (string, bool)    { return p.file.AsPath() }
func (p SafeFilePath) IntoPath() (string, error) { return p.file.IntoPath() }
func (p SafeFilePath) Simplified() SafeFilePath  { return SafeFilePath{file: p.file.Simplified()} }
func (p SafeFilePath) String() string            { return p.file.String() }

// The input is a string. The Rust serializer emits the enum tag.
func (p SafeFilePath) MarshalJSON() ([]byte, error) {
	if p.file.uri != nil {
		return json.Marshal(struct{ Url string }{p.String()})
	}
	return json.Marshal(struct{ Path string }{p.String()})
}

func (p *SafeFilePath) UnmarshalJSON(b []byte) error {
	v, err := serdejson.Parse(b)
	if err != nil {
		return err
	}
	return p.UnmarshalTauriValue(ipc.JSONValue{Value: v})
}
func (p *SafeFilePath) UnmarshalTauriValue(v ipc.JSONValue) error {
	s, ok := v.Value.(string)
	if !ok {
		return ipc.InvalidType(v.Value, expecting)
	}
	value, err := ParseSafe(s)
	if err != nil {
		return fmt.Errorf("invalid value: string %s, expected %w", strconv.Quote(s), err)
	}
	*p = value
	return nil
}
