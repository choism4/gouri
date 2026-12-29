// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-fs 2.7.1, src/lib.rs and src/desktop.rs.

package tauripluginfs

import (
	"errors"
	"io"
	"os"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/rustio"
	fsfile "github.com/choism4/gouri/internal/port/tauripluginfs/filepath"
)

// FileSystem is the desktop plugin registered on the application.
type FileSystem = plugin

// OpenOptions configures a backend file handle. All options start false,
// as with OpenOptions::new. The JS open command has its own defaults.
type OpenOptions struct{ options openOptions }

func NewOpenOptions() *OpenOptions                   { return &OpenOptions{} }
func (o *OpenOptions) Read(b bool) *OpenOptions      { o.options.read = b; return o }
func (o *OpenOptions) Write(b bool) *OpenOptions     { o.options.write = b; return o }
func (o *OpenOptions) Append(b bool) *OpenOptions    { o.options.append = b; return o }
func (o *OpenOptions) Truncate(b bool) *OpenOptions  { o.options.truncate = b; return o }
func (o *OpenOptions) Create(b bool) *OpenOptions    { o.options.create = b; return o }
func (o *OpenOptions) CreateNew(b bool) *OpenOptions { o.options.createNew = b; return o }

// Mode sets the permissions used when creating a file on Unix.
func (o *OpenOptions) Mode(mode uint32) *OpenOptions { o.options.mode = &mode; return o }

// CustomFlags applies additional Unix flags chosen by the native backend.
// Never derive these flags from a frontend request.
func (o *OpenOptions) CustomFlags(flags int) *OpenOptions { o.options.customFlags = flags; return o }

func pathOrErr(path fsfile.FilePath) (string, error) {
	if scheme := path.Scheme(); scheme != "" && scheme != "file" {
		return "", errors.New("cannot use a URL to load files on desktop and iOS")
	}
	name, err := path.IntoPath()
	if err != nil {
		return "", errors.New("invalid file URL")
	}
	return name, nil
}

// Open uses native backend privileges. Close the returned file when done.
func (p *plugin) Open(path fsfile.FilePath, options *OpenOptions) (*os.File, error) {
	name, err := pathOrErr(path)
	if err != nil {
		return nil, err
	}
	if options == nil {
		options = NewOpenOptions()
	}
	file, err := openFile(name, options.options)
	return file, rustio.Error(err)
}

// Read returns all bytes without any encoding conversion.
func (p *plugin) Read(path fsfile.FilePath) ([]byte, error) {
	file, err := p.Open(path, NewOpenOptions().Read(true))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	b, err := io.ReadAll(file)
	if err != nil {
		return nil, rustio.Error(err)
	}
	return b, nil
}

// ReadToString requires valid UTF-8.
func (p *plugin) ReadToString(path fsfile.FilePath) (string, error) {
	b, err := p.Read(path)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(b) {
		return "", errors.New("stream did not contain valid UTF-8")
	}
	return string(b), nil
}
