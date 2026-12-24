// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/class/wry_download_delegate.rs. The functions it calls are
// in download.go.

package wkwebview

type wryDownloadDelegateIvars struct {
	// One of them can be nil. path is where the file goes, and can be changed.
	started   func(url string, path *string) bool
	completed func(url string, path *string, success bool)
	failed    func(url, message string) // of wry.Extension, can be nil
}

// downloadDecideDestination is
// download:decideDestinationUsingResponse:suggestedFilename:completionHandler:.
func downloadDecideDestination(self, download ID, suggestedFilename string, handler ID) {
	answered(downloadDelegates, self, "decideDestination", nil,
		func(d *wryDownloadDelegateIvars) *string { return downloadPolicy(d, download, suggestedFilename) },
		func(destination *string) {
			var url ID
			if destination != nil {
				url = sys.FileURLWithPath(*destination)
				defer sys.Release(url)
			}
			sys.CallBlockID(handler, url)
		})
}

// downloadFinished is downloadDidFinish:.
func downloadFinished(self, download ID) {
	enterObject(downloadDelegates, self, "downloadDidFinish", func(d *wryDownloadDelegateIvars) {
		downloadDidFinish(d, download)
	})
}

// downloadFailed is download:didFailWithError:resumeData:.
func downloadFailed(self, download ID, description string) {
	enterObject(downloadDelegates, self, "downloadDidFail", func(d *wryDownloadDelegateIvars) {
		downloadDidFail(d, download, description)
	})
}

// newWryDownloadDelegate returns an owned object, or 0.
func newWryDownloadDelegate(started func(string, *string) bool, completed func(string, *string, bool)) ID {
	return newObject(downloadDelegates, &wryDownloadDelegateIvars{started: started, completed: completed},
		sys.AllocWryDownloadDelegate, sys.InitObject, func() {})
}
