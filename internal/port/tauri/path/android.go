// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/path/android.rs.

package path

import (
	"errors"
	"log/slog"
	"strings"
)

// AndroidPlugin holds the shared plugin handle without importing the app.
type AndroidPlugin interface {
	RunMobilePlugin(command string, payload, dst any) error
}

func (r *PathResolver) Clone() *PathResolver { v := *r; return &v }
func (r *PathResolver) androidCall(command string, payload, dst any) error {
	if r.Android == nil {
		return errors.New("Android path plugin is unavailable")
	}
	return r.Android.RunMobilePlugin(command, payload, dst)
}
func (r *PathResolver) callResolve(command string) (string, error) {
	var result struct {
		Path *string `json:"path"`
	}
	if err := r.androidCall(command, nil, &result); err != nil {
		return "", err
	}
	if result.Path == nil {
		return "", errors.New("failed to deserialize response: missing path")
	}
	return *result.Path, nil
}
func (r *PathResolver) androidFileName(p string) (string, bool) {
	if !strings.HasPrefix(p, "content://") && !strings.HasPrefix(p, "file://") {
		return rustFileName(p, "android")
	}
	var result struct {
		Name *string `json:"name"`
	}
	if err := r.androidCall("getFileNameFromUri", map[string]string{"uri": p}, &result); err != nil {
		slog.Error("failed to get file name from URI", "error", err)
		return "", false
	}
	if result.Name == nil {
		return "", false
	}
	return *result.Name, true
}
