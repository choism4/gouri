package main

import (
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

func existingStorageDirs(bin string) []string {
	home, _ := os.UserHomeDir()
	localAppData := os.Getenv("LOCALAPPDATA")
	appData := os.Getenv("APPDATA")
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

// storageScenario writes localStorage, IndexedDB, and a cookie from the Tauri
// build, exits it cleanly so the web engine flushes to disk, then starts the
// reader build (Tauri in the reference trace, Gouri in the subject trace) with
// the same identifier and records what it reads plus both apps' data folders.
func storageScenario(r *run) {
	r.step("write", func() error {
		v, err := r.app.ask("main", "storageWrite", map[string]any{"token": r.storageToken}, 15*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("storage.write", r.app.tidy(v))
		return nil
	})
	r.step("read", func() error {
		writer := r.app
		// Ask the writer to exit cleanly so WebKit/WebView2 flushes storage.
		_, _ = writer.ask("main", "win", map[string]any{"window": "main", "method": "destroy"}, 2*time.Second)
		select {
		case <-writer.exited:
		case <-time.After(10 * time.Second):
		}
		writer.stop()
		writerDirs := existingStorageDirs(r.opts.tauri)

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
		readerDirs := existingStorageDirs(r.readerBin)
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
