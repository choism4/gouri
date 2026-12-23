// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package scope

// winFSAPI abstracts the Win32 operations used by tryCanonicalizeIfExistsWindows
// so every error and fallback branch can be tested directly on any OS without
// bypassing the resolution logic.
type winFSAPI interface {
	Open(path string) (uintptr, error)
	Close(h uintptr) error
	GetFileInfo(h uintptr) error
	GetFinalPath(h uintptr) (string, error)
	FindFirstFile(path string) (bool, error)
	IsAccessOrSharingErr(err error) bool
	Canonicalize(path string) (string, error)
}

// tryResolveWindowsWithAPI matches tauri 2.12.7 src/scope/fs.rs:469-480 and
// Rust 1.98.1 library/std/src/sys/fs/windows.rs:1500-1555,1584-1601:
//   - Only a negative existence check keeps the raw spelling.
//   - On ERROR_ACCESS_DENIED or ERROR_SHARING_VIOLATION from CreateFileW, fall
//     back to FindFirstFileW (matching Rust's metadata fallback with
//     FindFirstFileExW) to detect an existing entry; if found, canonicalize
//     and propagate any error.
//   - Once existence is established by GetFileInformationByHandle, any error
//     from GetFinalPathNameByHandleW is propagated (never discarded), so
//     IsAllowed returns false and IsForbidden returns true.
//   - Already-verbatim paths (\\?\...) are passed through unchanged, matching
//     Rust library/std/src/sys/path/windows.rs:112-121.
func tryResolveWindowsWithAPI(p string, api winFSAPI) (string, error) {
	h, err := api.Open(p)
	if err != nil {
		if api.IsAccessOrSharingErr(err) {
			if found, ferr := api.FindFirstFile(p); ferr == nil && found {
				return api.Canonicalize(p)
			}
		}
		// Does not exist (matches path.exists() == false).
		return p, nil
	}
	defer api.Close(h)

	// Verify file info can be queried (fails on device handles like \\.\NUL /
	// \\.\COM2, matching Rust std::fs::metadata returning Err -> exists() == false).
	if err := api.GetFileInfo(h); err != nil {
		return p, nil
	}

	finalPath, err := api.GetFinalPath(h)
	if err != nil {
		return "", err
	}
	return finalPath, nil
}
