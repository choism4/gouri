//go:build unix

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriutils

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWriteFileAtomicRLimitLeavesOriginalIntact(t *testing.T) {
	if os.Getenv("GOURI_RLIMIT_CHILD") == "1" {
		dir := os.Getenv("GOURI_RLIMIT_DIR")
		var orig syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &orig); err != nil {
			t.Fatalf("getrlimit: %v", err)
		}
		// Keep Max unchanged so the unprivileged child can restore Cur before
		// returning (otherwise `go test -cover` fails writing coverage metadata).
		lim := syscall.Rlimit{Cur: 24, Max: orig.Max}
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &lim); err != nil {
			t.Fatalf("setrlimit: %v", err)
		}
		defer func() {
			if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &orig); err != nil {
				t.Fatalf("restore rlimit: %v", err)
			}
		}()
		err := UpdateAndroidManifest(func(k string) (string, bool) {
			if k == "TAURI_ANDROID_PROJECT_PATH" {
				return dir, true
			}
			return "", false
		}, "blk", "activity", `<intent-filter><action android:name="android.intent.action.VIEW"/></intent-filter>`)
		if err == nil {
			t.Fatal("expected RLIMIT_FSIZE write error, got nil")
		}
		if err := WriteIfChanged(filepath.Join(dir, "app/src/main/AndroidManifest.xml"), []byte("replacement payload longer than 24 bytes")); err == nil {
			t.Fatal("expected RLIMIT_FSIZE error from WriteIfChanged, got nil")
		}
		return
	}

	dir := t.TempDir()
	mpath := filepath.Join(dir, "app/src/main/AndroidManifest.xml")
	if err := os.MkdirAll(filepath.Dir(mpath), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := "<manifest>\n  <activity>\n    <!-- keep me intact -->\n  </activity>\n</manifest>\n"
	if err := os.WriteFile(mpath, []byte(orig), 0o640); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestWriteFileAtomicRLimitLeavesOriginalIntact$")
	cmd.Env = append(os.Environ(), "GOURI_RLIMIT_CHILD=1", "GOURI_RLIMIT_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child failed: %v\n%s", err, out)
	}
	after, err := os.ReadFile(mpath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != orig {
		t.Fatalf("original file corrupted:\ngot =%q\nwant=%q", after, orig)
	}
	entries, err := os.ReadDir(filepath.Dir(mpath))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected no leaked temp files, got %v err=%v", entries, err)
	}
}
