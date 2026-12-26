// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-plugin-persisted-scope 2.4.3, src/lib.rs.

// Package tauripluginpersistedscope translates tauri-plugin-persisted-scope 2.4.3: what a person has allowed the pages to use
// while the application ran, by choosing or dropping it, is allowed again at the next start.
package tauripluginpersistedscope

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	"github.com/choism4/gouri/internal/port/tauripluginfs"
)

const (
	stateFile      = ".persisted-scope"
	assetStateFile = ".persisted-scope-asset"
)

// Init is init. assets is its feature protocol-asset.
func Init(assets bool) *tauri.Plugin {
	return &tauri.Plugin{
		Name: "persisted-scope",
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			folder, err := app.Path().AppDataDir()
			if err != nil {
				return nil //nolint:nilerr // Tauri goes on without the plugin
			}
			files := tauripluginfs.Scope(app)
			if files == nil {
				slog.Warn("the plugin fs has to be added before persisted-scope, which does nothing without it")
			}
			// The scope of the asset protocol is there if the configuration turns the protocol on.
			var protocol *scope.Scope
			if s, ok := app.AssetProtocolScope().(interface{ FsScope() *scope.Scope }); ok && assets {
				protocol = s.FsScope()
			}
			for _, s := range []*state{{scope: files, folder: folder, name: stateFile}, {scope: protocol, folder: folder, name: assetStateFile}} {
				if s.scope != nil {
					_ = s.scope.ForbidFile(s.path())
				}
			}
			for _, s := range []*state{{scope: files, folder: folder, name: stateFile}, {scope: protocol, folder: folder, name: assetStateFile}} {
				if s.scope != nil {
					s.restore()
					s.scope.Listen(func(scope.Event) { s.save() })
				}
			}
			return nil
		},
	}
}

// state is a scope and its file.
type state struct {
	scope        *scope.Scope
	folder, name string
	saving       sync.Mutex
}

func (s *state) path() string { return rustpath.Host.Join(s.folder, s.name) }

func (s *state) restore() {
	if _, err := os.Stat(s.path()); err != nil {
		return
	}
	var allowed, forbidden []string
	if data, err := os.ReadFile(s.path()); err == nil {
		if allowed, forbidden, err = decode(data); err != nil {
			allowed, forbidden = nil, nil
		}
	}
	for _, p := range allowed {
		add(fixPattern(p), s.scope.AllowFile, s.scope.AllowDirectory)
	}
	for _, p := range forbidden {
		add(fixPattern(p), s.scope.ForbidFile, s.scope.ForbidDirectory)
	}
	s.save()
}

// save is save_scopes.
func (s *state) save() {
	s.saving.Lock()
	defer s.saving.Unlock()
	if err := os.MkdirAll(s.folder, 0o777); err != nil { //nolint:gosec // as create_dir_all, with the umask
		return
	}
	_ = os.WriteFile(s.path(), encode(s.scope.AllowedPatternStrings(), s.scope.ForbiddenPatternStrings()), 0o666) //nolint:gosec // as File::create, with the umask
}

// add is allow_path and forbid_path.
func add(pattern string, file func(string) error, directory func(string, bool) error) {
	switch {
	case strings.HasSuffix(pattern, "**"):
		_ = directory(fixDirectory(pattern), true)
	case strings.HasSuffix(pattern, "*"):
		_ = directory(fixDirectory(pattern), false)
	default:
		_ = file(pattern)
	}
}

// fixDirectory takes the * or ** from the end of a path.
func fixDirectory(path string) string {
	if rustpath.Host.EndsWith(path, "*") || rustpath.Host.EndsWith(path, "**") {
		if parent, ok := rustpath.Host.Parent(path); ok {
			return parent
		}
	}
	return path
}

// The escapes of a pattern, and the beginnings of paths of Windows that were escaped twice.
var patterns = [...][2]string{
	{"[[]", "["}, {"[]]", "]"}, {"[?]", "?"}, {"[*]", "*"}, {`\?\?`, `\?`}, {`\\?\\?\`, `\\?\`}, {`\\?\\\?\`, `\\?\`},
}

// fixPattern undoes the escapes until there are none.
func fixPattern(s string) string {
	for {
		fixed, found := replaceAll(s)
		if !found {
			return fixed
		}
		s = fixed
	}
}

// replaceAll is replace_all of AhoCorasick with its MatchKind::Standard: of two matches that overlap, the one that ends
// first counts.
func replaceAll(s string) (out string, found bool) {
	var b strings.Builder
	begin := 0
	for end := 1; end <= len(s); end++ {
		longest := -1
		for i, p := range patterns {
			if strings.HasSuffix(s[begin:end], p[0]) && (longest < 0 || len(p[0]) > len(patterns[longest][0])) {
				longest = i
			}
		}
		if longest >= 0 {
			b.WriteString(s[begin : end-len(patterns[longest][0])])
			b.WriteString(patterns[longest][1])
			begin, found = end, true
		}
	}
	b.WriteString(s[begin:])
	return b.String(), found
}

// encode is bincode::serialize for Scope: two lists of strings, with each length before it in 8 bytes.
func encode(lists ...[]string) []byte {
	var b []byte
	for _, list := range lists {
		b = binary.LittleEndian.AppendUint64(b, uint64(len(list)))
		for _, s := range list {
			b = binary.LittleEndian.AppendUint64(b, uint64(len(s)))
			b = append(b, s...)
		}
	}
	return b
}

var errState = errors.New("the file is not a scope")

// decode is bincode::deserialize for Scope. It ignores what is behind the two lists.
func decode(b []byte) (allowed, forbidden []string, err error) {
	number := func() (uint64, bool) {
		if len(b) < 8 {
			return 0, false
		}
		n := binary.LittleEndian.Uint64(b)
		b = b[8:]
		return n, true
	}
	for _, list := range []*[]string{&allowed, &forbidden} {
		count, ok := number()
		if !ok {
			return nil, nil, errState
		}
		for range count {
			size, ok := number()
			if !ok || size > uint64(len(b)) || !utf8.Valid(b[:size]) {
				return nil, nil, errState
			}
			*list = append(*list, string(b[:size]))
			b = b[size:]
		}
	}
	return allowed, forbidden, nil
}
