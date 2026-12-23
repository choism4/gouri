// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package scope

import (
	"errors"
	"testing"
)

type fakeWinFSAPI struct {
	openFn          func(string) (uintptr, error)
	closeFn         func(uintptr) error
	getFileInfoFn   func(uintptr) error
	getFinalPathFn  func(uintptr) (string, error)
	findFirstFileFn func(string) (bool, error)
	isAccessFn      func(error) bool
	canonicalizeFn  func(string) (string, error)

	seenOpen  []string
	seenClose []uintptr
}

func (f *fakeWinFSAPI) Open(p string) (uintptr, error) {
	f.seenOpen = append(f.seenOpen, p)
	return f.openFn(p)
}

func (f *fakeWinFSAPI) Close(h uintptr) error {
	f.seenClose = append(f.seenClose, h)
	if f.closeFn != nil {
		return f.closeFn(h)
	}
	return nil
}

func (f *fakeWinFSAPI) GetFileInfo(h uintptr) error {
	if f.getFileInfoFn != nil {
		return f.getFileInfoFn(h)
	}
	return nil
}

func (f *fakeWinFSAPI) GetFinalPath(h uintptr) (string, error) {
	return f.getFinalPathFn(h)
}

func (f *fakeWinFSAPI) FindFirstFile(p string) (bool, error) {
	if f.findFirstFileFn != nil {
		return f.findFirstFileFn(p)
	}
	return false, errors.New("not found")
}

func (f *fakeWinFSAPI) IsAccessOrSharingErr(err error) bool {
	if f.isAccessFn != nil {
		return f.isAccessFn(err)
	}
	return false
}

func (f *fakeWinFSAPI) Canonicalize(p string) (string, error) {
	if f.canonicalizeFn != nil {
		return f.canonicalizeFn(p)
	}
	return "", errors.New("canonicalize failed")
}

func TestWindowsResolvePropagatesGetFinalPathErrorAfterMetadata(t *testing.T) {
	errDenied := errors.New("ERROR_ACCESS_DENIED")
	api := &fakeWinFSAPI{
		openFn:         func(string) (uintptr, error) { return 42, nil },
		getFileInfoFn:  func(uintptr) error { return nil },
		getFinalPathFn: func(uintptr) (string, error) { return "", errDenied },
	}
	const target = `\\?\C:\share\file.txt`
	s := newEmptyForOS(true)
	if err := s.AllowFile(target); err != nil {
		t.Fatal(err)
	}
	s.resolveFn = func(p string, _ bool) (string, error) {
		return tryResolveWindowsWithAPI(p, api)
	}
	if _, err := tryResolveWindowsWithAPI(target, api); !errors.Is(err, errDenied) {
		t.Fatalf("expected GetFinalPath error %v, got %v", errDenied, err)
	}
	if s.IsAllowed(target) {
		t.Fatal("IsAllowed must be false when GetFinalPathNameByHandleW fails after positive metadata")
	}
	if !s.IsForbidden(target) {
		t.Fatal("IsForbidden must be true when GetFinalPathNameByHandleW fails after positive metadata")
	}
	if len(api.seenClose) == 0 || api.seenClose[0] != 42 {
		t.Fatalf("opened handle was not closed: %v", api.seenClose)
	}
}

func TestWindowsResolveAccessOrSharingFallbackUsesFindFirstFile(t *testing.T) {
	errSharing := errors.New("ERROR_SHARING_VIOLATION")
	errCanon := errors.New("canonicalize refused")
	apiExists := &fakeWinFSAPI{
		openFn:          func(string) (uintptr, error) { return 0, errSharing },
		isAccessFn:      func(err error) bool { return errors.Is(err, errSharing) },
		findFirstFileFn: func(string) (bool, error) { return true, nil },
		canonicalizeFn:  func(string) (string, error) { return "", errCanon },
	}
	s := newEmptyForOS(true)
	if err := s.AllowFile(`C:\allow\locked.txt`); err != nil {
		t.Fatal(err)
	}
	s.resolveFn = func(p string, _ bool) (string, error) {
		return tryResolveWindowsWithAPI(p, apiExists)
	}
	if _, err := tryResolveWindowsWithAPI(`C:\allow\locked.txt`, apiExists); !errors.Is(err, errCanon) {
		t.Fatalf("expected canonicalize error %v, got %v", errCanon, err)
	}
	if s.IsAllowed(`C:\allow\locked.txt`) {
		t.Fatal("IsAllowed must be false when FindFirstFile confirms existence and canonicalize fails")
	}
	if !s.IsForbidden(`C:\allow\locked.txt`) {
		t.Fatal("IsForbidden must be true when FindFirstFile confirms existence and canonicalize fails")
	}

	// When FindFirstFile reports missing, keep raw spelling with nil error.
	errDenied := errors.New("ERROR_ACCESS_DENIED")
	apiMissing := &fakeWinFSAPI{
		openFn:          func(string) (uintptr, error) { return 0, errDenied },
		isAccessFn:      func(err error) bool { return errors.Is(err, errDenied) },
		findFirstFileFn: func(string) (bool, error) { return false, errors.New("ERROR_FILE_NOT_FOUND") },
	}
	got, err := tryResolveWindowsWithAPI(`C:\allow\missing.txt`, apiMissing)
	if err != nil || got != `C:\allow\missing.txt` {
		t.Fatalf("expected raw path with nil err when FindFirstFile misses, got (%q, %v)", got, err)
	}
}

func TestWindowsResolvePreservesVerbatimPathsByteForByte(t *testing.T) {
	const verbatim = `\\?\C:\dir\a..b\file `
	api := &fakeWinFSAPI{
		openFn:         func(string) (uintptr, error) { return 0, errors.New("ERROR_FILE_NOT_FOUND") },
		getFinalPathFn: func(uintptr) (string, error) { return "", nil },
	}
	got, err := tryResolveWindowsWithAPI(verbatim, api)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(api.seenOpen) != 1 || api.seenOpen[0] != verbatim {
		t.Fatalf("expected verbatim path %q passed unchanged to Open, got %q", verbatim, api.seenOpen)
	}
	if got != verbatim {
		t.Fatalf("expected raw verbatim path %q returned, got %q", verbatim, got)
	}
}

func TestWindowsResolveDeviceMetadataFailureKeepsRawPath(t *testing.T) {
	api := &fakeWinFSAPI{
		openFn:         func(string) (uintptr, error) { return 7, nil },
		getFileInfoFn:  func(uintptr) error { return errors.New("ERROR_INVALID_PARAMETER") },
		getFinalPathFn: func(uintptr) (string, error) { return "", errors.New("must not be called") },
	}
	got, err := tryResolveWindowsWithAPI(`\\.\NUL`, api)
	if err != nil || got != `\\.\NUL` {
		t.Fatalf("expected (\\\\.\\NUL, nil) on GetFileInfo failure, got (%q, %v)", got, err)
	}
	if len(api.seenClose) != 1 || api.seenClose[0] != 7 {
		t.Fatalf("device handle was not closed: %v", api.seenClose)
	}
}
