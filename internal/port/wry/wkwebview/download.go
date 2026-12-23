// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/download.rs.

package wkwebview

import (
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

// navigationDownloadAction is the download action handler.
func navigationDownloadAction(this *wryNavigationDelegateIvars, download ID) {
	if this.downloadDelegate != 0 {
		sys.DownloadSetDelegate(download, this.downloadDelegate)
	}
}

// navigationDownloadResponse is the download response handler.
func navigationDownloadResponse(this *wryNavigationDelegateIvars, download ID) {
	if this.downloadDelegate != 0 {
		sys.DownloadSetDelegate(download, this.downloadDelegate)
	}
}

// downloadPolicy returns where the file goes, or nil to cancel the download.
//
// Upstream quirk: the number of a second file comes before the first dot of the name, so
// archive.tar.gz becomes "archive (1).tar.gz", and v1.2.txt becomes "v1 (1).2.txt".
func downloadPolicy(this *wryDownloadDelegateIvars, download ID, suggestedFilename string) *string {
	url, ok := requestURLString(sys.DownloadOriginalRequest(download))
	if !ok {
		slog.Warn("wry: canceled a download without a URL") // upstream panics
		return nil
	}
	directory := downloadDir()
	destination := pushPath(directory, suggestedFilename)

	base, ext := suggestedFilename, ""
	if i := strings.IndexByte(suggestedFilename, '.'); i >= 0 {
		base, ext = suggestedFilename[:i], suggestedFilename[i:]
	}

	// WebView2 does not overwrite files but appends numbers
	for counter := 1; exists(destination); counter++ {
		destination = pushPath(filepath.Dir(destination), base+" ("+strconv.Itoa(counter)+")"+ext)
	}

	if this.started == nil {
		return nil
	}
	if !this.started(url, &destination) {
		return nil
	}
	return &destination
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// pushPath is PathBuf::push: an absolute name replaces the directory.
func pushPath(directory, name string) string {
	if filepath.IsAbs(name) || directory == "" {
		return name
	}
	return strings.TrimSuffix(directory, "/") + "/" + name
}

// downloadDir is dirs::download_dir, or the current directory if there is no home.
func downloadDir() string {
	home := os.Getenv("HOME")
	if home == "" {
		if u, err := user.Current(); err == nil {
			home = u.HomeDir
		}
	}
	if home != "" {
		return pushPath(home, "Downloads")
	}
	directory, _ := os.Getwd()
	return directory
}

func downloadDidFinish(this *wryDownloadDelegateIvars, download ID) {
	completeDownload(this, download, true)
}

func downloadDidFail(this *wryDownloadDelegateIvars, download ID, description string) {
	slog.Debug("wry: Download failed with error", "err", description)
	completeDownload(this, download, false)
}

// completeDownload is the end of both functions above.
//
// Upstream quirk: the path is never known here.
func completeDownload(this *wryDownloadDelegateIvars, download ID, success bool) {
	url, ok := requestURLString(sys.DownloadOriginalRequest(download))
	if !ok {
		slog.Warn("wry: a download without a URL has ended", "success", success) // upstream panics
	}
	if this.completed != nil {
		this.completed(url, nil, success)
	}
}
