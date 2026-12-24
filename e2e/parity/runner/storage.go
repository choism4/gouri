package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/choism4/gouri/e2e/parity/oracle"
)

const parityIdentifier = "io.github.choism4.gouri.parity"

// storageDirs holds fresh, empty per-run directories created by the storage
// scenario so runs never share state or touch pre-existing user folders.
type storageDirs struct {
	root         string
	home         string
	localAppData string
	appData      string
}

func newStorageDirs(parent, runID string) (*storageDirs, error) {
	if parent == "" {
		return nil, errors.New("scratch parent directory is required")
	}
	root, err := os.MkdirTemp(parent, "storage-"+runID+"-")
	if err != nil {
		return nil, err
	}
	d := &storageDirs{
		root:         root,
		home:         filepath.Join(root, "home"),
		localAppData: filepath.Join(root, "localappdata"),
		appData:      filepath.Join(root, "appdata"),
	}
	if runtime.GOOS == "windows" {
		// On Windows, SHGetKnownFolderPath(FOLDERID_LocalAppData) expands
		// %USERPROFILE%\AppData\Local and fails with ERROR_PATH_NOT_FOUND
		// (0x80070003) if that subdirectory does not exist under USERPROFILE,
		// causing both Tauri and Gouri to fall back to <exe>.WebView2.
		d.localAppData = filepath.Join(d.home, "AppData", "Local")
		d.appData = filepath.Join(d.home, "AppData", "Roaming")
	}
	checkDirs := []string{d.home, d.localAppData, d.appData}
	if runtime.GOOS == "windows" {
		checkDirs = []string{d.localAppData, d.appData}
	}
	for _, dir := range []string{d.home, d.localAppData, d.appData} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			_ = os.RemoveAll(root)
			return nil, err
		}
	}
	for _, dir := range checkDirs {
		if err := requireEmptyDir(dir); err != nil {
			_ = os.RemoveAll(root)
			return nil, err
		}
	}
	return d, nil
}

func requireEmptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("storage directory %q is not empty at start (%d entries)", dir, len(entries))
	}
	return nil
}

func (d *storageDirs) env() []string {
	if d == nil {
		return nil
	}
	return []string{
		"HOME=" + d.home,
		"USERPROFILE=" + d.home,
		"CFFIXED_USER_HOME=" + d.home,
		"LOCALAPPDATA=" + d.localAppData,
		"APPDATA=" + d.appData,
	}
}

// storageCandidates returns every standard data/cache/WebView folder that
// Tauri or Gouri may use for identifier and binaryName on goos.
func storageCandidates(goos, home, localAppData, appData, identifier, binaryName string) []string {
	var out []string
	add := func(parts ...string) {
		if parts[0] == "" {
			return
		}
		out = append(out, filepath.Join(parts...))
	}
	switch goos {
	case "darwin":
		if home != "" {
			add(home, "Library", "WebKit", identifier)
			if binaryName != "" && binaryName != identifier {
				add(home, "Library", "WebKit", binaryName)
			}
			add(home, "Library", "Application Support", identifier)
			add(home, "Library", "Caches", identifier)
			add(home, "Library", "HTTPStorages", identifier+".binarycookies")
		}
	case "windows":
		if localAppData != "" {
			add(localAppData, identifier)
			add(localAppData, identifier, "EBWebView")
			add(localAppData, "Gouri", identifier)
			add(localAppData, "Gouri", identifier, "WebView2")
		}
		if appData != "" {
			add(appData, identifier)
		}
	}
	return out
}

// normalizeStoragePath strips machine-specific prefixes so traces compare
// across runners without leaking usernames or home directories.
func normalizeStoragePath(p, home, localAppData, appData string) string {
	norm := func(s string) string { return strings.ReplaceAll(s, "\\", "/") }
	np := norm(p)
	for _, pair := range [][2]string{
		{norm(localAppData), "<localappdata>"},
		{norm(appData), "<appdata>"},
		{norm(home), "<home>"},
	} {
		prefix := strings.TrimRight(pair[0], "/")
		if prefix != "" && (strings.EqualFold(np, prefix) || strings.HasPrefix(strings.ToLower(np), strings.ToLower(prefix)+"/")) {
			return pair[1] + np[len(prefix):]
		}
	}
	return np
}

func existingStorageDirs(bin string, dirs *storageDirs) []string {
	home, localAppData, appData := "", "", ""
	if dirs != nil {
		home, localAppData, appData = dirs.home, dirs.localAppData, dirs.appData
	} else {
		home, _ = os.UserHomeDir()
		localAppData = os.Getenv("LOCALAPPDATA")
		appData = os.Getenv("APPDATA")
	}
	base := ""
	if bin != "" {
		base = filepath.Base(bin)
	}
	var found []string
	for _, cand := range storageCandidates(runtime.GOOS, home, localAppData, appData, parityIdentifier, base) {
		if _, err := os.Stat(cand); err == nil {
			n := normalizeStoragePath(cand, home, localAppData, appData)
			if !slices.Contains(found, n) {
				found = append(found, n)
			}
		}
	}
	slices.Sort(found)
	return found
}

// stopStorageWriter asks writer to exit cleanly via destroy so WebKit/WebView2
// flushes storage, reports any error or timeout before forcing termination, and
// calls stop() to guarantee cleanup.
func stopStorageWriter(writer *app, wait time.Duration) []string {
	var problems []string
	_, askErr := writer.ask("main", "win", map[string]any{"window": "main", "method": "destroy"}, 2*time.Second)
	exitedCleanly := false
	select {
	case <-writer.exited:
		exitedCleanly = true
	case <-time.After(wait):
	}
	if askErr != nil && !(errors.Is(askErr, errNoAnswer) && exitedCleanly) {
		problems = append(problems, fmt.Sprintf("writer destroy failed: %v", askErr))
	}
	if !exitedCleanly {
		problems = append(problems, fmt.Sprintf("writer did not exit within %s after destroy; forced stop", wait))
	} else if writer.cmd != nil && writer.cmd.ProcessState != nil && writer.cmd.ProcessState.ExitCode() != 0 {
		problems = append(problems, fmt.Sprintf("writer exited with code %d", writer.cmd.ProcessState.ExitCode()))
	}
	writer.stop()
	return problems
}

// storageScenario writes localStorage, IndexedDB, and a cookie from the Tauri
// build, exits it cleanly so the web engine flushes to disk, then starts the
// reader build (Tauri in the reference trace, Gouri in the subject trace) with
// the same identifier and records what it reads plus both apps' data folders.
func storageScenario(r *run) {
	r.step("write", func() error {
		if r.storage == nil {
			return errors.New("storage directories were not initialized for this run")
		}
		for _, dir := range []string{r.storage.home, r.storage.localAppData, r.storage.appData} {
			if _, statErr := os.Stat(dir); statErr != nil {
				return statErr
			}
		}
		v, err := r.app.ask("main", "storageWrite", map[string]any{"token": r.storageToken}, 15*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("storage.write", r.app.tidy(v))
		return nil
	})
	r.step("read", func() error {
		writer := r.app
		if writer.cmd != nil && writer.cmd.Process != nil {
			logWebView2Info("writer", r.opts.tauri, writer.cmd.Process.Pid, r.storage, writer.cmd.Env, writer.stderr.String())
		}
		if probs := stopStorageWriter(writer, 10*time.Second); len(probs) > 0 {
			r.stepProblems = append(r.stepProblems, probs...)
		}
		writerDirs := existingStorageDirs(r.opts.tauri, r.storage)

		reader, err := startApp(r.opts, r.readerBin, mainWindowJSON(), r.sentinel)
		if err != nil {
			return fmt.Errorf("start reader: %w", err)
		}
		r.app = reader
		if err := reader.waitPage("main", "ready", 40*time.Second); err != nil {
			return err
		}
		v, err := reader.ask("main", "storageRead", nil, 15*time.Second)
		if err != nil {
			return err
		}
		if reader.cmd != nil && reader.cmd.Process != nil {
			logWebView2Info("reader", r.readerBin, reader.cmd.Process.Pid, r.storage, reader.cmd.Env, reader.stderr.String())
		}
		readerDirs := existingStorageDirs(r.readerBin, r.storage)
		r.putFactMap("storage.read", reader.tidy(v))
		r.putFact("storage.writer.folders", strings.Join(writerDirs, ", "))
		r.putFact("storage.reader.folders", strings.Join(readerDirs, ", "))
		return nil
	})
}

func mainWindowJSON() string {
	s := scenario{}
	return s.config()
}

func (r *run) putFact(key string, val any) {
	if r.extraFacts == nil {
		r.extraFacts = map[string]any{}
	}
	r.extraFacts[key] = val
}

func (r *run) putFactMap(prefix string, val any) {
	if r.extraFacts == nil {
		r.extraFacts = map[string]any{}
	}
	oracle.Flatten(prefix, val, r.extraFacts)
}
