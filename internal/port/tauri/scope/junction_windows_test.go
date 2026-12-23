// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build windows

package scope

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func createJunction(t *testing.T, link, target string) {
	t.Helper()
	cmd := exec.Command("cmd", "/c", "mklink", "/J", link, target)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mklink /J %q %q failed: %v: %s", link, target, err, out)
	}
	t.Cleanup(func() {
		// Remove the junction reparse point itself without touching its target.
		_ = os.Remove(link)
	})
}

func tryCreateSymlink(t *testing.T, link, target string, isDir bool) bool {
	t.Helper()
	args := []string{"/c", "mklink"}
	if isDir {
		args = append(args, "/D")
	}
	args = append(args, link, target)
	cmd := exec.Command("cmd", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Logf("ordinary symlink creation unavailable (%v: %s)", err, strings.TrimSpace(string(out)))
		return false
	}
	t.Cleanup(func() {
		_ = os.Remove(link)
	})
	return true
}

func TestWindowsJunctionsAndAllowForbid(t *testing.T) {
	root := t.TempDir()
	allowDir := filepath.Join(root, "allow")
	secretDir := filepath.Join(root, "secret")
	secretExist := filepath.Join(secretDir, "exist")
	secretMissing := filepath.Join(secretDir, "new")
	secretChainMissing := filepath.Join(secretDir, "chain_missing")
	if err := os.MkdirAll(allowDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(secretExist, 0o755); err != nil {
		t.Fatal(err)
	}
	secretExistFile := filepath.Join(secretExist, "data.txt")
	if err := os.WriteFile(secretExistFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	allowFile := filepath.Join(allowDir, "ok.txt")
	if err := os.WriteFile(allowFile, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	jMissing := filepath.Join(allowDir, "j_missing")
	jExist := filepath.Join(allowDir, "j_exist")
	jChain2 := filepath.Join(allowDir, "j_chain_2")
	jChain1 := filepath.Join(allowDir, "j_chain_1")

	// Register cleanup in reverse order so j_chain_1 is removed before j_chain_2.
	createJunction(t, jMissing, secretMissing)
	createJunction(t, jExist, secretExist)
	createJunction(t, jChain2, secretChainMissing)
	createJunction(t, jChain1, jChain2)

	// Confirm isSymlink returns true for BOTH ordinary and verbatim (\\?\) paths
	// and with trailing separators.
	for _, jp := range []string{jMissing, jExist, jChain2, jChain1} {
		for _, variant := range []string{jp, ensureWindowsVerbatim(jp), jp + `\`, ensureWindowsVerbatim(jp) + `\`} {
			if !isSymlink(variant) {
				t.Fatalf("isSymlink(%q) = false, want true", variant)
			}
		}
	}

	// Non-surrogate reparse point tags must NOT be treated as symlinks.
	if isNameSurrogateReparsePoint(winFileAttrReparsePoint, 0x9000001A) {
		t.Fatal("cloud placeholder tag 0x9000001A must not be treated as symlink")
	}
	if isNameSurrogateReparsePoint(winFileAttrReparsePoint, 0x80000013) {
		t.Fatal("dedup tag 0x80000013 must not be treated as symlink")
	}
	if isNameSurrogateReparsePoint(winFileAttrReparsePoint, 0x8000001B) {
		t.Fatal("AppExecLink tag 0x8000001B must not be treated as symlink")
	}

	// Allow-only scope: allow\**
	allowScope, err := New(nil, staticConfig{
		allow: []string{filepath.Join(allowDir, "**")},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Deny scope: allow\** with forbid secret\**
	denyScope, err := New(nil, staticConfig{
		allow:  []string{filepath.Join(allowDir, "**")},
		forbid: []string{filepath.Join(secretDir, "**")},
	})
	if err != nil {
		t.Fatal(err)
	}

	type testCase struct {
		name        string
		path        string
		wantAllowed bool
		wantForbid  bool
	}
	cases := []testCase{
		{"regular_allowed_file", allowFile, true, false},
		{"junction_missing_target", jMissing, false, true},
		{"junction_missing_target_verbatim", ensureWindowsVerbatim(jMissing), false, true},
		{"junction_missing_target_trailing_sep", jMissing + `\`, false, true},
		{"junction_missing_target_verbatim_trailing_sep", ensureWindowsVerbatim(jMissing) + `\`, false, true},
		{"junction_existing_target", jExist, false, true},
		{"junction_existing_target_verbatim", ensureWindowsVerbatim(jExist), false, true},
		{"junction_existing_target_trailing_sep", jExist + `\`, false, true},
		{"junction_existing_target_verbatim_trailing_sep", ensureWindowsVerbatim(jExist) + `\`, false, true},
		// Tauri 2.12.7 src/scope/fs.rs:463-474 performs a single read_link:
		// j_chain_1 -> j_chain_2 (which itself points to a missing target, so exists() is false).
		{"junction_chain_to_missing", jChain1, true, false},
		{"junction_chain_to_missing_verbatim", ensureWindowsVerbatim(jChain1), true, false},
		{"junction_chain_hop2_missing", jChain2, false, true},
	}

	// Ordinary file & directory symlinks with missing target (if account may create them).
	symFileMissing := filepath.Join(allowDir, "sym_missing")
	if tryCreateSymlink(t, symFileMissing, filepath.Join(secretDir, "sym_new"), false) {
		for _, v := range []string{symFileMissing, ensureWindowsVerbatim(symFileMissing)} {
			if !isSymlink(v) {
				t.Fatalf("isSymlink(%q) = false, want true", v)
			}
		}
		cases = append(cases,
			testCase{"symlink_file_missing_target", symFileMissing, false, true},
			testCase{"symlink_file_missing_target_verbatim", ensureWindowsVerbatim(symFileMissing), false, true},
		)
	}
	symDirMissing := filepath.Join(allowDir, "sym_dir_missing")
	if tryCreateSymlink(t, symDirMissing, filepath.Join(secretDir, "sym_dir_new"), true) {
		for _, v := range []string{symDirMissing, ensureWindowsVerbatim(symDirMissing), symDirMissing + `\`, ensureWindowsVerbatim(symDirMissing) + `\`} {
			if !isSymlink(v) {
				t.Fatalf("isSymlink(%q) = false, want true", v)
			}
		}
		cases = append(cases,
			testCase{"symlink_dir_missing_target", symDirMissing, false, true},
			testCase{"symlink_dir_missing_target_verbatim", ensureWindowsVerbatim(symDirMissing), false, true},
			testCase{"symlink_dir_missing_target_trailing_sep", symDirMissing + `\`, false, true},
			testCase{"symlink_dir_missing_target_verbatim_trailing_sep", ensureWindowsVerbatim(symDirMissing) + `\`, false, true},
		)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := allowScope.IsAllowed(tc.path); got != tc.wantAllowed {
				res, rerr := tryResolveSymlinkAndCanonicalize(tc.path, true)
				t.Errorf("allowScope.IsAllowed(%q) = %v, want %v (resolved=%q err=%v)", tc.path, got, tc.wantAllowed, res, rerr)
			}
			if got := denyScope.IsAllowed(tc.path); got != tc.wantAllowed {
				res, rerr := tryResolveSymlinkAndCanonicalize(tc.path, true)
				t.Errorf("denyScope.IsAllowed(%q) = %v, want %v (resolved=%q err=%v)", tc.path, got, tc.wantAllowed, res, rerr)
			}
			if got := denyScope.IsForbidden(tc.path); got != tc.wantForbid {
				res, rerr := tryResolveSymlinkAndCanonicalize(tc.path, true)
				t.Errorf("denyScope.IsForbidden(%q) = %v, want %v (resolved=%q err=%v)", tc.path, got, tc.wantForbid, res, rerr)
			}
		})
	}

	// Parent folder without list right (RD): CreateFileW(0, ..., FILE_FLAG_OPEN_REPARSE_POINT)
	// must still see the link even when FindFirstFile would fail.
	t.Run("parent_without_list_right", func(t *testing.T) {
		noListDir := filepath.Join(allowDir, "nolist")
		if err := os.MkdirAll(noListDir, 0o755); err != nil {
			t.Fatal(err)
		}
		jNoList := filepath.Join(noListDir, "j_nolist")
		createJunction(t, jNoList, filepath.Join(secretDir, "nolist_missing"))

		whoamiOut, err := exec.Command("whoami").Output()
		if err != nil {
			t.Skipf("whoami unavailable: %v", err)
		}
		user := strings.TrimSpace(string(whoamiOut))
		// Restore list right BEFORE createJunction's cleanup removes jNoList.
		if out, err := exec.Command("icacls", noListDir, "/deny", user+":(RD)").CombinedOutput(); err != nil {
			t.Skipf("icacls deny RD unavailable on this account: %v: %s", err, strings.TrimSpace(string(out)))
		}
		t.Cleanup(func() {
			_ = exec.Command("icacls", noListDir, "/remove:d", user).Run()
		})
		if _, rdErr := os.ReadDir(noListDir); rdErr != nil {
			t.Logf("verified parent list denied: ReadDir(%q) error = %v", noListDir, rdErr)
		} else {
			t.Logf("warning: ReadDir(%q) still succeeded under icacls /deny (RD)", noListDir)
		}
		for _, v := range []string{jNoList, ensureWindowsVerbatim(jNoList), jNoList + `\`, ensureWindowsVerbatim(jNoList) + `\`} {
			if !isSymlink(v) {
				t.Fatalf("isSymlink(%q) = false under parent without RD", v)
			}
			if got := allowScope.IsAllowed(v); got {
				t.Errorf("allowScope.IsAllowed(%q) = true under parent without RD, want false", v)
			}
			if got := denyScope.IsForbidden(v); !got {
				t.Errorf("denyScope.IsForbidden(%q) = false under parent without RD, want true", v)
			}
		}
	})

	// Verify AllowFile, AllowDirectory, ForbidFile, ForbidDirectory on real Windows paths + junctions.
	s := newEmptyForOS(true)
	if err := s.AllowDirectory(allowDir, true); err != nil {
		t.Fatal(err)
	}
	if !s.IsAllowed(allowFile) {
		t.Fatalf("AllowDirectory recursive should allow %q", allowFile)
	}
	if s.IsAllowed(jMissing) || s.IsAllowed(ensureWindowsVerbatim(jMissing)) {
		t.Fatalf("AllowDirectory must refuse junction to missing secret %q", jMissing)
	}
	if s.IsAllowed(jExist) {
		t.Fatalf("AllowDirectory must refuse junction to existing secret %q", jExist)
	}
	if !s.IsAllowed(jChain1) {
		t.Fatalf("AllowDirectory single-read_link chain %q should match allow dir", jChain1)
	}
	if err := s.ForbidFile(allowFile); err != nil {
		t.Fatal(err)
	}
	if s.IsAllowed(allowFile) || !s.IsForbidden(allowFile) {
		t.Fatalf("ForbidFile should forbid %q", allowFile)
	}
	if err := s.ForbidDirectory(secretDir, true); err != nil {
		t.Fatal(err)
	}
	if !s.IsForbidden(jMissing) || !s.IsForbidden(ensureWindowsVerbatim(jMissing)) || !s.IsForbidden(jExist) || !s.IsForbidden(secretExistFile) {
		t.Fatalf("ForbidDirectory(secretDir, true) must forbid junctions and files targeting secret")
	}
	sFile := newEmptyForOS(true)
	if err := sFile.AllowFile(allowFile); err != nil {
		t.Fatal(err)
	}
	if !sFile.IsAllowed(allowFile) || sFile.IsAllowed(jMissing) {
		t.Fatalf("AllowFile should allow only %q", allowFile)
	}
	// Ensure target directory wasn't touched.
	if _, err := os.Stat(secretExistFile); err != nil {
		t.Fatalf("secretExistFile missing: %v", err)
	}
}
