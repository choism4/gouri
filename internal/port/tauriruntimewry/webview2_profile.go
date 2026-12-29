// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.14.0, src/webview2_profile.rs.

package tauriruntimewry

import (
	"bytes"
	"encoding/hex"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/port/tauriruntime"
)

const (
	browserDataDir          = "EBWebView"
	profileDirPrefix        = "WV2Profile_"
	removedProfileDirPrefix = "TauriRemovedProfile_"
)

func (h WryHandle) FetchProfileIdentifiers(dirs []string, cb func([][16]byte)) error {
	if h.context.system.OS() != OSWindows {
		return h.FetchDataStoreIdentifiers(cb)
	}
	if cb == nil {
		return errNil("callback")
	}
	cb(webview2ProfileIdentifiers(dirs))
	return nil
}

func webview2ProfileIdentifiers(dirs []string) [][16]byte {
	ids := make(map[[16]byte]struct{})
	for _, dir := range dirs {
		entries, _ := os.ReadDir(filepath.Join(dir, browserDataDir))
		for _, entry := range entries {
			name, ok := strings.CutPrefix(entry.Name(), profileDirPrefix)
			if !ok || !entry.IsDir() || len(name) != 32 {
				continue
			}
			var id [16]byte
			if _, err := hex.Decode(id[:], []byte(name)); err == nil {
				ids[id] = struct{}{}
			}
		}
	}
	return slices.SortedFunc(maps.Keys(ids), func(a, b [16]byte) int { return bytes.Compare(a[:], b[:]) })
}

func (h WryHandle) RemoveProfile(dirs []string, id [16]byte, cb func(error)) error {
	if h.context.system.OS() != OSWindows {
		return h.RemoveDataStore(id, cb)
	}
	if cb == nil {
		return errNil("callback")
	}
	dirs = slices.Clone(dirs)
	return h.RunOnMainThread(func() {
		h.context.mainThread.windows.removeProfile(dirs, id, cb)
	})
}

// Check the running controllers and rename the profile in the same main
// thread turn. A new view may open the original path as soon as we return.
func (s *windowsStore) removeProfile(dirs []string, id [16]byte, cb func(error)) {
	name := hex.EncodeToString(id[:])
	for _, wid := range s.ids() {
		window := s.get(wid)
		if window == nil {
			continue
		}
		for _, view := range window.webviews {
			if view == nil || view.WebView == nil {
				continue
			}
			if source, ok := view.Inner().(interface{ ProfileName() (string, error) }); ok {
				if current, err := source.ProfileName(); err == nil && strings.EqualFold(current, name) {
					cb(tauriruntime.ProfileInUseError{Label: view.label})
					return
				}
			}
		}
	}
	suffix := strconv.FormatInt(max(0, time.Now().UnixNano()), 10)
	slices.Sort(dirs)
	dirs = slices.Compact(dirs)
	for _, dir := range dirs {
		browser := filepath.Join(dir, browserDataDir)
		profile := filepath.Join(browser, profileDirPrefix+name)
		if _, err := os.Stat(profile); err == nil {
			removed := filepath.Join(browser, removedProfileDirPrefix+name+"_"+suffix)
			if err := os.Rename(profile, removed); err != nil {
				cb(tauriruntime.FailedToRemoveProfileError{Err: err})
				return
			}
		}
	}
	go func() {
		for _, dir := range dirs {
			removeRetiredProfiles(filepath.Join(dir, browserDataDir))
		}
		cb(nil)
	}()
}

// Retry directories retained by a previous browser process. Never remove
// a live profile by its original name.
func removeRetiredProfiles(browser string) {
	entries, _ := os.ReadDir(browser)
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), removedProfileDirPrefix) {
			continue
		}
		path := filepath.Join(browser, entry.Name())
		if err := os.RemoveAll(path); err != nil {
			slog.Warn("failed to delete removed profile directory", "path", path, "error", err)
		}
	}
}
