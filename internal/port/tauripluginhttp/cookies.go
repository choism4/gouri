// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-http 2.9.0, src/reqwest_cookie_store.rs and src/lib.rs.

package tauripluginhttp

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sync"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/cookiestore"
	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/url"
)

const cookiesFilename = ".cookies"

// cookieJar is CookieStoreMutex.
type cookieJar struct {
	path string

	mu    sync.Mutex
	store *cookiestore.Store
	saves int // how many times the store was written out

	writing sync.Mutex
	written int // the last of the saves in the file
	content []byte
}

// openCookieJar reads the file. One that is no cookie store counts as empty.
func openCookieJar(folder string) (*cookieJar, error) {
	if err := os.MkdirAll(folder, 0o755); err != nil { //nolint:gosec // The folder has more than the cookies.
		return nil, rustio.Error(err)
	}
	jar := &cookieJar{path: filepath.Join(folder, cookiesFilename)}
	file, err := os.OpenFile(jar.path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return nil, rustio.Error(err)
	}
	defer file.Close()
	if data, err := io.ReadAll(file); err == nil {
		jar.store, _ = cookiestore.Load(data)
	}
	if jar.store == nil {
		jar.store = &cookiestore.Store{}
	}
	return jar, nil
}

// SetCookies is for reqwest.CookieStore. The file gets the cookies a little later.
func (j *cookieJar) SetCookies(headers []string, u *url.URL) {
	j.mu.Lock()
	for _, header := range headers {
		if utf8.ValidString(header) {
			_ = j.store.Set(header, u) // One that is not valid is left out.
		}
	}
	j.mu.Unlock()
	go j.save()
}

// Cookies is for reqwest.CookieStore.
func (j *cookieJar) Cookies(u *url.URL) string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.store.Header(u)
}

// save writes the file, unless a later save already has. It leaves a file with the same cookies alone: the save of the last
// answer may come after that at the end of the application, and the process could end while the file is empty.
func (j *cookieJar) save() {
	j.mu.Lock()
	data, err := j.store.Save()
	j.saves++
	number := j.saves
	j.mu.Unlock()
	if err != nil {
		return
	}
	j.writing.Lock()
	defer j.writing.Unlock()
	if number > j.written {
		j.written = number
		if j.content == nil || !bytes.Equal(data, j.content) {
			j.content = nil
			if os.WriteFile(j.path, data, 0o600) == nil { // Tauri says nothing about an error either.
				j.content = data
			}
		}
	}
}
