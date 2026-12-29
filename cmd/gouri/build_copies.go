package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Go keeps every compiled package for five days and has no limit for the size
// of its build cache. The compiled package of an application contains the pages
// that it embeds, so each saved page would leave one more copy of the whole
// frontend there. Gouri therefore removes the copies that a new build replaced.
//
// Only packages of the application's own module are concerned. If something
// still needs a removed copy, Go compiles that package again.

// buildNotesDir is where Gouri writes down which copies the last build of an
// application used.
var buildNotesDir = func() (string, error) {
	dir, err := os.UserCacheDir()
	return filepath.Join(dir, "gouri", "builds"), err
}

// buildNotesAge is how long the note of an application is kept that nobody
// builds any more. Go has removed the copies by then.
const buildNotesAge = 7 * 24 * time.Hour

// compiledCopy matches the end of the path of a compiled package in the cache
// of Go. Nothing else is ever removed.
var compiledCopy = regexp.MustCompile(`[/\\][0-9a-f]{2}[/\\][0-9a-f]{64}-d$`)

// dropReplacedCopies runs after a build. It removes the compiled packages of the
// application that the build before used and this one did not. It has to see the
// same files as the build. A failure costs only disk space, so it is not
// reported.
func dropReplacedCopies(projectDir string, release bool, inputs ...string) {
	args := append([]string{"list", "-deps", "-export", "-f", "{{if and .Module .Module.Main}}{{.Export}}{{end}}"},
		goBuildFlags(projectDir, release)...)
	args = append(args, inputs...)
	cmd := exec.Command("go", append(args, ".")...)
	cmd.Dir = projectDir
	cmd.Env = goEnv()
	out, err := cmd.Output()
	if err != nil {
		return
	}
	var now []string
	for path := range strings.Lines(string(out)) {
		if path = strings.TrimRight(path, "\r\n"); compiledCopy.MatchString(path) {
			now = append(now, path)
		}
	}
	notes, err := buildNotesDir()
	if err != nil || len(now) == 0 || os.MkdirAll(notes, 0o755) != nil {
		return
	}
	id := sha256.Sum256([]byte(projectDir + "\x00" + resolveTargetOS() + "\x00" + resolveTargetArch()))
	note := filepath.Join(notes, hex.EncodeToString(id[:16])+".json")
	var before []string
	if body, err := os.ReadFile(note); err == nil {
		_ = json.Unmarshal(body, &before)
	}
	for _, path := range before {
		if compiledCopy.MatchString(path) && !slices.Contains(now, path) {
			_ = os.Remove(path)
		}
	}
	body, err := json.Marshal(now)
	if err != nil || os.WriteFile(note, body, 0o644) != nil {
		return
	}
	entries, _ := os.ReadDir(notes)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() && time.Since(info.ModTime()) > buildNotesAge {
			_ = os.Remove(filepath.Join(notes, e.Name()))
		}
	}
}
